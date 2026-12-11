package main

// Fold mode: `<this binary> -stallcap-fold -cell <cell folder>`, run on the bench host after the columns, as root. It runs perf script
// over the cell's perf dumps and writes, per stall and for the control dump, a text file with the call stacks per thread. The SUT is
// built with -ldflags=-s -w, so perf prints its user frames as addresses; this IS the same binary, so the Go runtime's own table names
// them (linux/arm64 and amd64 builds are not position independent). A kernel frame perf cannot name is looked up in the host's own
// kernel map (stallcap_kmap.go; no sysctl is changed to get names). The text this writes holds names only, never a kernel address.
// The raw dumps are removed by the teardown script after this has run.
//
// STACK FORMAT: kernel frames, leaf first, ';' joined, then '|', then user frames, leaf first.

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

const (
	scBeforeNS  = int64(1000e6) // window before the stall
	scAfterNS   = int64(300e6)  // window after it
	scControlNS = int64(2000e6) // the control window: the 2 s before the control signal
	scBucketNS  = int64(100e6)
	scSlowLo    = 2 // msr1: CPUs 2-5 are the slow cores
	scSlowHi    = 5
)

type scFrame struct {
	IP       uint64
	Sym, Dso string
}

type scPerfSample struct {
	Comm          string
	Pid, Tid, CPU int
	Time          int64
	Frames        []scFrame
}

var (
	scHeadRe  = regexp.MustCompile(`^\s*(\S.*?)\s+(-?\d+)/(-?\d+)\s+\[(\d+)\]\s+(\d+)\.(\d+):`)
	scFrameRe = regexp.MustCompile(`^\s+([0-9a-f]+)\s+(.*?)\s+\((.*)\)\s*$`)
)

// scParsePerfScript reads `perf script --ns -F comm,pid,tid,cpu,time,ip,sym,dso`. A line it cannot read is counted, never dropped
// without a trace.
func scParsePerfScript(r io.Reader, emit func(*scPerfSample)) (samples, unparsed int, err error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	var cur *scPerfSample
	flush := func() {
		if cur != nil {
			samples++
			emit(cur)
			cur = nil
		}
	}
	for sc.Scan() {
		ln := sc.Text()
		if strings.TrimSpace(ln) == "" {
			flush()
			continue
		}
		if m := scFrameRe.FindStringSubmatch(ln); m != nil && cur != nil {
			ip, e := strconv.ParseUint(m[1], 16, 64)
			if e == nil {
				cur.Frames = append(cur.Frames, scFrame{IP: ip, Sym: m[2], Dso: m[3]})
				continue
			}
		}
		if m := scHeadRe.FindStringSubmatch(ln); m != nil {
			flush()
			s := &scPerfSample{Comm: m[1]}
			s.Pid, _ = strconv.Atoi(m[2])
			s.Tid, _ = strconv.Atoi(m[3])
			s.CPU, _ = strconv.Atoi(m[4])
			sec, _ := strconv.ParseInt(m[5], 10, 64)
			frac := (m[6] + "000000000")[:9]
			ns, _ := strconv.ParseInt(frac, 10, 64)
			s.Time = sec*1e9 + ns
			cur = s
			continue
		}
		unparsed++
	}
	flush()
	return samples, unparsed, sc.Err()
}

// scUserName names an address of this binary. leaf: the address is the interrupted instruction, not a return address.
func scUserName(ip uint64, leaf bool) []string {
	pc := uintptr(ip)
	if leaf {
		pc++
	}
	frames := runtime.CallersFrames([]uintptr{pc})
	var out []string
	for {
		f, more := frames.Next()
		if f.Function != "" {
			out = append(out, f.Function)
		}
		if !more {
			break
		}
	}
	if len(out) == 0 {
		return []string{scUserUnnamed}
	}
	return out
}

func scIsKernel(ip uint64) bool { return ip >= 1<<63 }

func scClean(s string) string {
	return strings.NewReplacer(";", ":", "|", "!", "\n", " ", "\t", " ").Replace(s)
}

// scStack renders one sample. userName is scUserName for the SUT (nil: use what perf printed); res names the kernel frames. No
// address of either side is written.
func scStack(s *scPerfSample, sutPID int, userName func(uint64, bool) []string, res *scResolver) string {
	var k, u []string
	for _, f := range s.Frames {
		if scIsKernel(f.IP) {
			k = append(k, res.name(f))
			continue
		}
		switch {
		case s.Pid == sutPID && userName != nil:
			for _, n := range userName(f.IP, len(u) == 0) {
				u = append(u, scClean(n))
			}
		case f.Sym != "" && f.Sym != "[unknown]":
			u = append(u, scClean(f.Sym))
		default:
			u = append(u, scClean(filepath.Base(f.Dso))+":"+scUserUnnamed)
		}
	}
	return scRedact(strings.Join(k, ";") + "|" + strings.Join(u, ";"))
}

// scKV reads the key=value words of a STALLCAP line (quoted values are not needed and are left in pieces).
func scKV(line string) map[string]string {
	m := map[string]string{}
	for _, w := range strings.Fields(line) {
		if k, v, ok := strings.Cut(w, "="); ok {
			if _, dup := m[k]; !dup {
				m[k] = v
			}
		}
	}
	return m
}

type scEvent struct {
	N                   int
	Start, Confirm, End int64
	Open                bool // no end line: the window is closed 3 s after the confirm
	Dumps               []string
}

type scLogFacts struct {
	SUTPid        int
	Anchor        uint64
	Events        []*scEvent
	ControlSignal int64
	Mode          string
}

func scReadHelperLog(r io.Reader) scLogFacts {
	var f scLogFacts
	byN := map[int]*scEvent{}
	ev := func(n int) *scEvent {
		if byN[n] == nil {
			byN[n] = &scEvent{N: n}
			f.Events = append(f.Events, byN[n])
		}
		return byN[n]
	}
	num := func(s string) int64 { v, _ := strconv.ParseInt(s, 10, 64); return v }
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		ln := sc.Text()
		if !strings.HasPrefix(ln, "STALLCAP ") {
			continue
		}
		w := strings.Fields(ln)
		if len(w) < 2 {
			continue
		}
		kv := scKV(ln)
		switch {
		case w[1] == "at=start":
			f.SUTPid = int(num(kv["sut_pid"]))
		case w[1] == "page":
			f.Anchor, _ = strconv.ParseUint(strings.TrimPrefix(kv["sut_anchor"], "0x"), 16, 64)
		case w[1] == "perf" && len(w) > 2 && strings.HasPrefix(w[2], "mode="):
			// "perf mode=X ..." is the mode that ran; "perf record mode=X ..." lines are failed starts.
			f.Mode = strings.TrimSuffix(strings.TrimPrefix(w[2], "mode="), ":")
		case strings.HasPrefix(w[1], "event="):
			e := ev(int(num(kv["event"])))
			switch kv["phase"] {
			case "confirm":
				e.Start, e.Confirm = num(kv["last_busy_mono_ns"]), num(kv["confirm_mono_ns"])
			case "end":
				e.End = num(kv["end_mono_ns"])
			}
		case w[1] == "dump":
			file := kv["file"]
			if kv["label"] == "control" {
				f.ControlSignal = num(kv["signal_mono_ns"])
				continue
			}
			if file == "" || file == "none" || file == "rolling" || kv["label"] == "exit" {
				continue
			}
			e := ev(int(num(kv["event"])))
			e.Dumps = append(e.Dumps, file)
		}
	}
	for _, e := range f.Events {
		if e.End == 0 {
			e.Open, e.End = true, e.Confirm+3e9
		}
	}
	return f
}

type scKept struct {
	t        int64
	tid, pid int
	cpu      int
	comm     string
	s        *scPerfSample // the frames, until every dump is read and the kernel map can be used
	stack    string        // names only
}

type scWindow struct {
	lo, hi, start, end int64
	kept               []scKept
	seen               map[[2]int64]bool
	dumps              map[string]bool
}

func (w *scWindow) add(k scKept, dump string) {
	if k.t < w.lo || k.t > w.hi {
		return
	}
	w.dumps[dump] = true
	key := [2]int64{k.t, int64(k.tid)} // D and E hold the same samples twice
	if w.seen[key] {
		return
	}
	w.seen[key] = true
	w.kept = append(w.kept, k)
}

func newScWindow(lo, start, end, hi int64) *scWindow {
	return &scWindow{lo: lo, hi: hi, start: start, end: end, seen: map[[2]int64]bool{}, dumps: map[string]bool{}}
}

func scTop(m map[string]int, n int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		if m[a] != m[b] {
			return m[b] - m[a]
		}
		return strings.Compare(a, b)
	})
	if n > 0 && len(keys) > n {
		keys = keys[:n]
	}
	return keys
}

// scWriteWindow writes one folded file.
func scWriteWindow(out io.Writer, head string, w *scWindow, sutPID int) {
	type thr struct {
		comm            string
		cpus            map[string]int
		inStall, window int
		stacks          map[string]int
		buckets         map[int64]map[string]int
		bucketCPU       map[int64]map[string]int
	}
	threads := map[int]*thr{}
	others := map[string]int{}
	withK, withU := map[int]bool{}, map[int]bool{}
	unnamedK, namedK := 0, 0
	for _, k := range w.kept {
		kpart, upart, _ := strings.Cut(k.stack, "|")
		for _, fr := range strings.Split(kpart, ";") {
			if fr == "" {
				continue
			}
			if fr == scKernelUnnamed {
				unnamedK++
			} else {
				namedK++
			}
		}
		in := k.t >= w.start && k.t <= w.end
		if k.pid != sutPID {
			if in && k.cpu >= scSlowLo && k.cpu <= scSlowHi {
				others[fmt.Sprintf("cpu=%d pid=%d tid=%d comm=%q", k.cpu, k.pid, k.tid, k.comm)]++
			}
			continue
		}
		if kpart != "" {
			withK[k.tid] = true
		}
		if upart != "" && !strings.HasPrefix(upart, scUserUnnamed) {
			withU[k.tid] = true
		}
		t := threads[k.tid]
		if t == nil {
			t = &thr{comm: k.comm, cpus: map[string]int{}, stacks: map[string]int{}, buckets: map[int64]map[string]int{}, bucketCPU: map[int64]map[string]int{}}
			threads[k.tid] = t
		}
		t.window++
		rel := k.t - w.start
		if rel < 0 {
			rel -= scBucketNS - 1
		}
		b := rel / scBucketNS * (scBucketNS / 1e6)
		if t.buckets[b] == nil {
			t.buckets[b], t.bucketCPU[b] = map[string]int{}, map[string]int{}
		}
		t.buckets[b][k.stack]++
		t.bucketCPU[b][strconv.Itoa(k.cpu)]++
		if in {
			t.inStall++
			t.stacks[k.stack]++
			t.cpus[strconv.Itoa(k.cpu)]++
		}
	}
	fmt.Fprintf(out, "%s samples=%d sut_threads=%d threads_with_kernel_frames=%d threads_with_named_user_frames=%d window_kernel_frames_named=%d window_kernel_frames_unnamed=%d\n",
		head, len(w.kept), len(threads), len(withK), len(withU), namedK, unnamedK)
	tids := make([]int, 0, len(threads))
	for tid := range threads {
		tids = append(tids, tid)
	}
	slices.SortFunc(tids, func(a, b int) int {
		if threads[a].inStall != threads[b].inStall {
			return threads[b].inStall - threads[a].inStall
		}
		return a - b
	})
	for _, tid := range tids {
		t := threads[tid]
		cpu := "-1"
		if top := scTop(t.cpus, 1); len(top) == 1 {
			cpu = top[0]
		}
		class := "fast"
		if c, _ := strconv.Atoi(cpu); c >= scSlowLo && c <= scSlowHi {
			class = "slow"
		}
		if cpu == "-1" {
			class = "none"
		}
		fmt.Fprintf(out, "THREAD tid=%d comm=%q cpu=%s class=%s stall_samples=%d window_samples=%d\n", tid, t.comm, cpu, class, t.inStall, t.window)
		limit := 5
		if t.inStall >= 20 {
			limit = 0 // every stack: the reader computes shares over them
		}
		for _, s := range scTop(t.stacks, limit) {
			fmt.Fprintf(out, "STACK tid=%d count=%d stack=%s\n", tid, t.stacks[s], s)
		}
	}
	for _, tid := range tids {
		t := threads[tid]
		if t.inStall < 20 {
			continue
		}
		bs := make([]int64, 0, len(t.buckets))
		for b := range t.buckets {
			bs = append(bs, b)
		}
		slices.Sort(bs)
		for _, b := range bs {
			total := 0
			for _, n := range t.buckets[b] {
				total += n
			}
			for _, s := range scTop(t.buckets[b], 3) {
				fmt.Fprintf(out, "BUCKET tid=%d rel_ms=%d cpu=%s total=%d count=%d stack=%s\n", tid, b, scTop(t.bucketCPU[b], 1)[0], total, t.buckets[b][s], s)
			}
		}
	}
	for _, o := range scTop(others, 40) {
		fmt.Fprintf(out, "OTHER %s count=%d\n", o, others[o])
	}
}

// scMaps opens the host's kernel maps; a nil reader means it could not be opened.
type scMaps struct{ kallsyms, systemMap string }

func (p scMaps) open() (k, s io.Reader, done func()) {
	var files []*os.File
	get := func(path string) io.Reader {
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		files = append(files, f)
		return f
	}
	k, s = get(p.kallsyms), get(p.systemMap)
	return k, s, func() {
		for _, f := range files {
			f.Close()
		}
	}
}

// scFoldCell does the work; script opens the perf script output of one dump.
func scFoldCell(cell string, script func(dump string) (io.ReadCloser, func() error, error), userName func(uint64, bool) []string, maps scMaps, logf func(string, ...any)) error {
	lf, err := os.Open(filepath.Join(cell, scHelperLogName))
	if err != nil {
		return err
	}
	facts := scReadHelperLog(lf)
	lf.Close()
	column := scColumnFromCell(cell)
	perfDir := filepath.Join(cell, scPerfDirName)
	dumps, _ := filepath.Glob(filepath.Join(perfDir, "perf.data.*"))
	kept, _ := filepath.Glob(filepath.Join(perfDir, "keep", "perf.data.*"))
	dumps = append(dumps, kept...)
	dumps = slices.DeleteFunc(dumps, func(p string) bool { return strings.HasSuffix(p, ".gz") })
	slices.Sort(dumps)

	var windows []*scWindow
	for _, e := range facts.Events {
		windows = append(windows, newScWindow(e.Start-scBeforeNS, e.Start, e.End, e.End+scAfterNS))
	}
	var control *scWindow
	if facts.ControlSignal != 0 {
		c := facts.ControlSignal
		control = newScWindow(c-scControlNS, c-scControlNS, c, c)
	}
	unparsed, total, failed := 0, 0, 0
	for _, d := range dumps {
		rel, _ := filepath.Rel(perfDir, d)
		rc, wait, err := script(d)
		if err != nil {
			logf("fold dump=%s error=%q", rel, err)
			failed++
			continue
		}
		n, u, perr := scParsePerfScript(rc, func(s *scPerfSample) {
			inAny := control != nil && s.Time >= control.lo && s.Time <= control.hi
			for _, w := range windows {
				inAny = inAny || (s.Time >= w.lo && s.Time <= w.hi)
			}
			if !inAny {
				return
			}
			k := scKept{t: s.Time, tid: s.Tid, pid: s.Pid, cpu: s.CPU, comm: s.Comm, s: s}
			for _, w := range windows {
				w.add(k, rel)
			}
			if control != nil {
				control.add(k, rel)
			}
		})
		rc.Close()
		werr := wait()
		total += n
		unparsed += u
		logf("fold dump=%s samples=%d unparsed_lines=%d read_error=%q perf_script_error=%q", rel, n, u, fmt.Sprint(perr), fmt.Sprint(werr))
		if werr != nil || perr != nil {
			failed++
		}
	}
	// Name the frames now that every dump is read: working out the load offset for System.map needs the samples.
	all := windows
	if control != nil {
		all = append(slices.Clone(windows), control)
	}
	var chains [][]uint64
	for _, w := range all {
		for _, k := range w.kept {
			var c []uint64
			for _, f := range k.s.Frames {
				if scIsKernel(f.IP) {
					c = append(c, f.IP)
				}
			}
			if len(c) > 1 {
				chains = append(chains, c)
			}
		}
	}
	ks, sm, done := maps.open()
	res := scNewResolver(ks, sm, chains)
	done()
	for _, w := range all {
		for i := range w.kept {
			w.kept[i].stack = scStack(w.kept[i].s, facts.SUTPid, userName, res)
			w.kept[i].s = nil
		}
	}
	logf("fold column=%s %s", column, res.status())
	if res.unnamed > 0 {
		logf("fold KERNEL NAMES FAILED for %d frames: they are written as %s, and no address is written (%s)", res.unnamed, scKernelUnnamed, strings.Join(res.why, "; "))
	}
	write := func(name, head string, w *scWindow) error {
		f, err := os.Create(filepath.Join(cell, name))
		if err != nil {
			return err
		}
		var ds []string
		for d := range w.dumps {
			ds = append(ds, d)
		}
		slices.Sort(ds)
		scWriteWindow(f, head+" dumps="+strings.Join(ds, ",")+" unparsed_lines="+strconv.Itoa(unparsed)+" "+res.status(), w, facts.SUTPid)
		if res.unnamed > 0 {
			fmt.Fprintf(f, "KERNEL-NAMES FAILED frames_unnamed=%d reason=%q\n", res.unnamed, strings.Join(res.why, "; "))
		}
		logf("fold wrote %s samples=%d", name, len(w.kept))
		return f.Close()
	}
	anchor := "unknown"
	if facts.Anchor != 0 && userName != nil {
		anchor = strconv.FormatBool(facts.Anchor == stallcapAnchorPC())
	}
	for i, e := range facts.Events {
		head := fmt.Sprintf("STALLFOLD version=1 kind=event column=%s event=%d sut_pid=%d start_ns=%d confirm_ns=%d end_ns=%d open=%t perf_mode=%s anchor_match=%s",
			column, e.N, facts.SUTPid, e.Start, e.Confirm, e.End, e.Open, facts.Mode, anchor)
		if err := write(fmt.Sprintf("stallcap-%s-%d.folded.txt", column, e.N), head, windows[i]); err != nil {
			return err
		}
	}
	if control != nil {
		head := fmt.Sprintf("STALLFOLD version=1 kind=control column=%s event=0 sut_pid=%d start_ns=%d confirm_ns=0 end_ns=%d open=false perf_mode=%s anchor_match=%s",
			column, facts.SUTPid, control.start, control.end, facts.Mode, anchor)
		if err := write(fmt.Sprintf("stallcap-%s-control.folded.txt", column), head, control); err != nil {
			return err
		}
	}
	logf("fold done column=%s events=%d dumps=%d samples=%d unparsed_lines=%d failed_dumps=%d", column, len(facts.Events), len(dumps), total, unparsed, failed)
	return nil
}

func scColumnFromCell(cell string) string {
	b := filepath.Base(cell)
	if _, after, ok := strings.Cut(b, "-"); ok {
		b = after
	}
	return stallcapColumn(b)
}

func stallcapFold(args []string) int {
	fs := flag.NewFlagSet("stallcap-fold", flag.ContinueOnError)
	cell := fs.String("cell", "", "the cell folder")
	perfBin := fs.String("perf", "perf", "the perf command")
	kallsyms := fs.String("kallsyms", "/proc/kallsyms", "the running kernel's symbols")
	release, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	systemMap := fs.String("system-map", "/boot/System.map-"+strings.TrimSpace(string(release)), "used when kallsyms reads all zeros")
	if err := fs.Parse(args); err != nil || *cell == "" {
		fmt.Fprintln(os.Stderr, "stallcap-fold: -cell is needed")
		return 2
	}
	perfDir := filepath.Join(*cell, scPerfDirName)
	script := func(dump string) (io.ReadCloser, func() error, error) {
		// -f: the dumps have already been given to the ansible user, and perf refuses another owner's file without it.
		cmd := exec.Command(*perfBin, "script", "-f", "--ns", "-i", dump, "-F", "comm,pid,tid,cpu,time,ip,sym,dso")
		cmd.Env = scPerfEnv(os.Environ(), perfDir)
		cmd.Dir = perfDir
		errf, err := os.OpenFile(filepath.Join(perfDir, "script.stderr"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return nil, nil, err
		}
		cmd.Stderr = errf
		out, err := cmd.StdoutPipe()
		if err != nil {
			errf.Close()
			return nil, nil, err
		}
		if err := cmd.Start(); err != nil {
			errf.Close()
			return nil, nil, err
		}
		return out, func() error { defer errf.Close(); return cmd.Wait() }, nil
	}
	say := func(f string, a ...any) { fmt.Println(scRedact(fmt.Sprintf("STALLCAP "+f, a...))) }
	if err := scFoldCell(*cell, script, scUserName, scMaps{*kallsyms, *systemMap}, say); err != nil {
		say("fold error=%q", err)
		return 1
	}
	return 0
}
