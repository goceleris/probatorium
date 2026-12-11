//go:build linux

package main

// The helper: this binary in a second process, as root, started by the harness for a capture column. It reads the shared page every
// 10 ms, runs perf record (a flight recorder) and perf stat, samples /proc during a silence, and tells perf and the SUT when to write
// what they hold. It ends, and ends its perf children, when the SUT is gone, on SIGTERM or SIGINT, or after -max-life seconds.

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var scLog = log.New(os.Stdout, "", 0)

// Every line goes through scRedact: perf's stderr is quoted into this log, which reaches the artifact and the job log.
func scSay(format string, a ...any) { scLog.Print(scRedact(fmt.Sprintf("STALLCAP "+format, a...))) }

// scUTC is the wall clock of a CLOCK_MONOTONIC time.
func scUTC(mono int64) string {
	return stallcapUTC(time.Now().Add(time.Duration(mono - stallcapMono())))
}

type scChild struct {
	cmd  *exec.Cmd
	done chan struct{}
	err  error
}

func (c *scChild) running() bool {
	if c == nil {
		return false
	}
	select {
	case <-c.done:
		return false
	default:
		return true
	}
}

// stop sends SIGINT (perf writes its last file), waits up to grace, then SIGKILL.
func (c *scChild) stop(grace time.Duration) string {
	if c == nil {
		return "never-started"
	}
	how := "had-exited"
	if c.running() {
		how = "sigint"
		_ = c.cmd.Process.Signal(syscall.SIGINT)
		select {
		case <-c.done:
		case <-time.After(grace):
			how = "sigkill"
			_ = c.cmd.Process.Kill()
			<-c.done
		}
	}
	return fmt.Sprintf("%s(%v)", how, c.err)
}

// scSpawn starts children from one thread that lives as long as the process: Pdeathsig follows the forking THREAD, not the process.
type scSpawnReq struct {
	cmd *exec.Cmd
	res chan error
}

func scSpawner() chan<- scSpawnReq {
	ch := make(chan scSpawnReq)
	go func() {
		runtime.LockOSThread()
		for r := range ch {
			r.res <- r.cmd.Start()
		}
	}()
	return ch
}

type scHelper struct {
	cell, column, perfDir, perfBin string
	sutPID                         int
	spawn                          chan<- scSpawnReq
	record, stat                   *scChild
	mode                           string
}

func (h *scHelper) start(args []string, stderrName string) (*scChild, error) {
	errf, err := os.OpenFile(filepath.Join(h.perfDir, stderrName), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	defer errf.Close()
	cmd := exec.Command(h.perfBin, args...)
	cmd.Dir = h.perfDir
	cmd.Env = scPerfEnv(os.Environ(), h.perfDir)
	cmd.Stdout, cmd.Stderr = errf, errf
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	res := make(chan error, 1)
	h.spawn <- scSpawnReq{cmd, res}
	if err := <-res; err != nil {
		return nil, err
	}
	c := &scChild{cmd: cmd, done: make(chan struct{})}
	go func() { c.err = cmd.Wait(); close(c.done) }()
	return c, nil
}

// startRecord starts perf record in the given mode and says whether it is still there 700 ms later.
func (h *scHelper) startRecord(mode string) bool {
	c, err := h.start(scRecordArgs(mode, h.perfDir), "record.stderr")
	if err != nil {
		scSay("perf record mode=%s error=%q", mode, err)
		return false
	}
	h.record = c
	h.writePIDs()
	select {
	case <-c.done:
		scSay("perf record mode=%s exited at once error=%q stderr=%q", mode, fmt.Sprint(c.err), scTail(filepath.Join(h.perfDir, "record.stderr"), 600))
		return false
	case <-time.After(700 * time.Millisecond):
	}
	h.mode = mode
	scSay("perf mode=%s record_pid=%d args=%q", mode, c.cmd.Process.Pid, strings.Join(scRecordArgs(mode, h.perfDir), " "))
	return true
}

// startStat starts perf stat and says whether it is still there 500 ms later.
func (h *scHelper) startStat(args []string, events string) bool {
	began := stallcapMono()
	c, err := h.start(args, "stat.stderr")
	if err != nil {
		scSay("perf stat events=%s error=%q", events, err)
		return false
	}
	h.stat = c
	h.writePIDs()
	select {
	case <-c.done:
		scSay("perf stat events=%s exited at once error=%q stderr=%q", events, fmt.Sprint(c.err), scTail(filepath.Join(h.perfDir, "stat.stderr"), 600))
		return false
	case <-time.After(500 * time.Millisecond):
	}
	scSay("perfstat stat_pid=%d stat_start_mono_ns=%d events=%s file=%s", c.cmd.Process.Pid, began, events, scPerfStatName)
	return true
}

func (h *scHelper) writePIDs() {
	var s string
	for _, c := range []*scChild{h.record, h.stat} {
		if c != nil {
			s += strconv.Itoa(c.cmd.Process.Pid) + "\n"
		}
	}
	_ = os.WriteFile(filepath.Join(h.perfDir, scPerfPIDName), []byte(s), 0o644)
}

func (h *scHelper) dumps() []string {
	m, _ := filepath.Glob(filepath.Join(h.perfDir, "perf.data.*"))
	var out []string
	for _, p := range m {
		out = append(out, filepath.Base(p))
	}
	slices.Sort(out)
	return out
}

// perfDump signals perf and waits for the file. ok=false: no file within 2 s.
func (h *scHelper) perfDump(label string, event int) bool {
	if !h.record.running() {
		scSay("dump label=%s event=%d file=none reason=%q", label, event, "perf record is not running")
		return false
	}
	if h.mode != scModeOverwrite {
		scSay("dump label=%s event=%d file=rolling signal_mono_ns=%d", label, event, stallcapMono())
		return true
	}
	before := h.dumps()
	t0 := stallcapMono()
	_ = h.record.cmd.Process.Signal(syscall.SIGUSR2)
	for stallcapMono()-t0 < 2e9 {
		time.Sleep(50 * time.Millisecond)
		if nf := scNewFiles(before, h.dumps()); len(nf) > 0 {
			time.Sleep(150 * time.Millisecond)
			var size int64
			if st, err := os.Stat(filepath.Join(h.perfDir, nf[0])); err == nil {
				size = st.Size()
			}
			scSay("dump label=%s event=%d file=%s bytes=%d signal_mono_ns=%d waited_ms=%d", label, event, nf[0], size, t0, (stallcapMono()-t0)/1e6)
			return true
		}
	}
	scSay("dump label=%s event=%d file=none signal_mono_ns=%d waited_ms=2000 stderr=%q", label, event, t0, scTail(filepath.Join(h.perfDir, "record.stderr"), 400))
	return false
}

// keep (rolling mode) hard-links the files that exist now, so that rotation cannot drop the ones that cover the event.
func (h *scHelper) keep(event int) {
	if h.mode != scModeRolling {
		return
	}
	dir := filepath.Join(h.perfDir, "keep")
	_ = os.MkdirAll(dir, 0o755)
	n := 0
	for _, f := range h.dumps() {
		if err := os.Link(filepath.Join(h.perfDir, f), filepath.Join(dir, f)); err == nil {
			n++
		}
	}
	scSay("keep event=%d linked=%d", event, n)
}

func scRead(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return "?"
	}
	return strings.TrimSpace(string(b))
}

func scTail(p string, n int) string {
	b, _ := os.ReadFile(p)
	if len(b) > n {
		b = b[len(b)-n:]
	}
	return string(b)
}

func scFileSHA(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return "?"
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "?"
	}
	return hex.EncodeToString(h.Sum(nil))
}

func scAlive(pid int) bool {
	t, err := scParseStat(scRead(fmt.Sprintf("/proc/%d/stat", pid)))
	return err == nil && t.State != "Z" && t.State != "X"
}

// scSampler reads /proc for the SUT's threads. One goroutine owns it.
type scSampler struct {
	pid  int
	prev map[int]uint64
	buf  strings.Builder
}

type scSampleReq struct {
	op    string // "sample", "flush", "discard"
	kind  string
	full  bool
	host  bool
	event int
}

func (s *scSampler) sample(kind string, full, host bool) {
	mono := stallcapMono()
	base := fmt.Sprintf("/proc/%d/task", s.pid)
	ents, err := os.ReadDir(base)
	if err != nil {
		return
	}
	fmt.Fprintf(&s.buf, "== sample kind=%s mono_ns=%d utc=%s threads=%d\n", kind, mono, scUTC(mono), len(ents))
	for _, e := range ents {
		d := base + "/" + e.Name() + "/"
		t, err := scParseStat(scRead(d + "stat"))
		if err != nil {
			continue
		}
		used := t.UTime + t.STime
		old, seen := s.prev[t.Tid]
		s.prev[t.Tid] = used
		if !full && (!seen || old == used) {
			continue
		}
		fmt.Fprintf(&s.buf, "tid=%d comm=%q state=%s cpu=%d utime=%d stime=%d read_mono_ns=%d %s wchan=%s syscall_nr=%s\n",
			t.Tid, t.Comm, t.State, t.CPU, t.UTime, t.STime, stallcapMono(), scStatusFields(scRead(d+"status")), scRead(d+"wchan"), scSyscallNumber(scRead(d+"syscall")))
		if st := scRead(d + "stack"); st != "?" && st != "" {
			fmt.Fprintf(&s.buf, "  stack: %s\n", strings.ReplaceAll(st, "\n", " <- "))
		}
	}
	if host {
		fmt.Fprintf(&s.buf, "== host kind=%s mono_ns=%d\n", kind, stallcapMono())
		for _, ln := range strings.Split(scRead("/proc/stat"), "\n") {
			if strings.HasPrefix(ln, "cpu") {
				s.buf.WriteString(ln + "\n")
			}
		}
		s.buf.WriteString("-- softirqs\n" + scRead("/proc/softirqs") + "\n-- interrupts\n" + scRead("/proc/interrupts") + "\n")
	}
}

func (s *scSampler) run(ch <-chan scSampleReq, cell, column string, done chan<- struct{}) {
	for r := range ch {
		switch r.op {
		case "sample":
			s.sample(r.kind, r.full, r.host)
		case "flush":
			name := fmt.Sprintf("stallcap-%s-%d.proc.txt", column, r.event)
			if err := os.WriteFile(filepath.Join(cell, name), []byte(scRedact(s.buf.String())), 0o644); err != nil {
				scSay("proc file=%s error=%q", name, err)
			} else {
				scSay("proc event=%d file=%s bytes=%d", r.event, name, s.buf.Len())
			}
			s.buf.Reset()
		case "discard":
			s.buf.Reset()
		}
	}
	close(done)
}

// scChownTree gives everything under root that this capture made to the owner of the cell folder: the harness tars as that user.
func scChownTree(cell string) {
	st, err := os.Stat(cell)
	if err != nil {
		return
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return
	}
	_ = filepath.Walk(cell, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		base := filepath.Base(p)
		rel, _ := filepath.Rel(cell, p)
		if !strings.HasPrefix(rel, "stallcap") && !strings.HasPrefix(base, "trace-") {
			return nil
		}
		_ = os.Lchown(p, int(sys.Uid), int(sys.Gid))
		if fi.Mode()&os.ModeSymlink == 0 {
			if fi.IsDir() {
				_ = os.Chmod(p, 0o755)
			} else {
				_ = os.Chmod(p, 0o644)
			}
		}
		return nil
	})
}

func stallcapHelper(args []string) int {
	fs := flag.NewFlagSet("stallcap-helper", flag.ContinueOnError)
	cell := fs.String("cell", "", "the cell folder")
	sutPID := fs.Int("sut-pid", 0, "the SUT's pid")
	maxLife := fs.Int("max-life", 900, "end after this many seconds whatever happens")
	ctlTrace := fs.String("control-trace", "0", "1: also take the control trace dump")
	perfBin := fs.String("perf", "perf", "the perf command")
	if err := fs.Parse(args); err != nil || *cell == "" || *sutPID <= 1 {
		fmt.Fprintln(os.Stderr, "stallcap-helper: -cell and -sut-pid are needed")
		return 2
	}
	runtime.GOMAXPROCS(2)
	stop := make(chan os.Signal, 4)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	if err := os.WriteFile(filepath.Join(*cell, scHelperPIDName), []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644); err != nil {
		scSay("error=%q", err)
		return 1
	}
	h := &scHelper{cell: *cell, perfDir: filepath.Join(*cell, scPerfDirName), perfBin: *perfBin, sutPID: *sutPID}
	for _, d := range []string{h.perfDir, filepath.Join(h.perfDir, "home"), filepath.Join(h.perfDir, "buildid"), filepath.Join(h.perfDir, "tmp")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			scSay("error=%q", err)
			return 1
		}
	}
	defer scChownTree(*cell)
	self, _ := os.Executable()
	ver := exec.Command(h.perfBin, "--version")
	ver.Env = scPerfEnv(os.Environ(), h.perfDir)
	vout, verr := ver.CombinedOutput()
	now := stallcapMono()
	scSay("at=start role=helper pid=%d uid=%d sut_pid=%d perf=%q perf_err=%q kptr_restrict=%s paranoid=%s max_sample_rate=%s mlock_kb=%s uname=%q boot_id=%s binary_sha256=%s anchor=0x%x mono_ns=%d utc=%s",
		os.Getpid(), os.Getuid(), *sutPID, strings.TrimSpace(string(vout)), fmt.Sprint(verr),
		scRead("/proc/sys/kernel/kptr_restrict"), scRead("/proc/sys/kernel/perf_event_paranoid"),
		scRead("/proc/sys/kernel/perf_event_max_sample_rate"), scRead("/proc/sys/kernel/perf_event_mlock_kb"),
		scRead("/proc/sys/kernel/osrelease"), scRead("/proc/sys/kernel/random/boot_id"), scFileSHA(self), stallcapAnchorPC(), now, scUTC(now))

	// The SUT creates the page before it listens, and the harness starts this helper after the bind probe.
	var page stallcapPage
	for deadline := time.Now().Add(10 * time.Second); ; {
		if mem, err := stallcapMapFile(filepath.Join(*cell, stallcapPageName), false); err == nil {
			p, err := newStallcapPage(mem)
			if err == nil && p.load(scOffMagic) == stallcapMagic && p.load(scOffPid) == uint64(*sutPID) {
				page = p
				break
			}
			_ = syscall.Munmap(mem)
		}
		if time.Now().After(deadline) {
			scSay("error=%q exit reason=no-page", "no page with this SUT pid within 10 s")
			return 1
		}
		select {
		case <-stop:
			scSay("exit reason=signal-before-page")
			return 0
		case <-time.After(100 * time.Millisecond):
		}
	}
	column := scColumnFromCell(*cell)
	h.column = column
	h.spawn = scSpawner()
	scSay("page ok column=%s sut_start_mono_ns=%d sut_anchor=0x%x fr=%d", column, page.load(scOffStartMono), page.load(scOffAnchor), page.load(scOffFRState))

	if !h.startRecord(scModeOverwrite) && !h.startRecord(scModeRolling) {
		h.mode = "none"
		scSay("perf mode=none: no call stacks in this column")
	}
	statPath := filepath.Join(*cell, scPerfStatName)
	// perf mounts tracefs itself if it is asked for a tracepoint and tracefs is not mounted. That would change the host, so the
	// tracepoints are asked for only when it is mounted already.
	traced := scTracefsMounted(scRead("/proc/mounts"))
	if !traced {
		scSay("perfstat tracefs is not mounted: no tracepoint is asked for (the capture mounts nothing), so no SIGURG count in this column")
	}
	if !(traced && h.startStat(scStatArgs(*sutPID, statPath), "full")) && !h.startStat(scStatSoftwareArgs(*sutPID, statPath), "software-only") {
		scSay("perfstat none: no counts in this column")
	}

	det := &scDetector{}
	sch := &scSchedule{start: int64(page.load(scOffStartMono)), controlTrace: *ctlTrace == "1"}
	smp := &scSampler{pid: *sutPID, prev: map[int]uint64{}}
	samples := make(chan scSampleReq, 64)
	smpDone := make(chan struct{})
	go smp.run(samples, *cell, column, smpDone)
	dropped := 0
	sample := func(r scSampleReq) {
		select {
		case samples <- r:
		default:
			dropped++
		}
	}
	// Dumps run on their own goroutine so that the 10 ms tick never waits for perf.
	work := make(chan scAction, 64)
	workDone := make(chan struct{})
	go func() {
		defer close(workDone)
		for a := range work {
			switch a.What {
			case "perf-dump":
				if !h.perfDump(a.Label, a.Event) && a.Label == "control" && h.mode == scModeOverwrite {
					scSay("perf fallback: the control signal produced no file within 2 s; restarting without --overwrite (stop=%s)", h.record.stop(10*time.Second))
					if !h.startRecord(scModeRolling) {
						h.mode = "none"
						scSay("perf mode=none: no call stacks from here on")
					}
				}
			case "trace-dump":
				if page.load(scOffFRState) != 1 {
					scSay("fr-signal label=%s event=%d skipped: the flight recorder is not running", a.Label, a.Event)
				} else if scAlive(*sutPID) {
					err := syscall.Kill(*sutPID, syscall.SIGUSR1)
					scSay("fr-signal label=%s event=%d mono_ns=%d error=%q", a.Label, a.Event, stallcapMono(), fmt.Sprint(err))
				}
			case "keep":
				h.keep(a.Event)
			}
		}
	}()
	act := func(a scAction) {
		select {
		case work <- a:
		default:
			scSay("dropped action %s %s event=%d: the work queue is full", a.What, a.Label, a.Event)
		}
	}

	ready := stallcapMono()
	scSay("ready mono_ns=%d utc=%s", ready, scUTC(ready))
	tick := time.NewTicker(scTickMS * time.Millisecond)
	defer tick.Stop()
	var lastSample, lastAlive, lastConfirm int64
	reason := ""
	for reason == "" {
		select {
		case s := <-stop:
			reason = "signal-" + s.String()
		case <-tick.C:
			now := stallcapMono()
			busy := page.tick()
			for _, o := range det.tick(now, busy, page.conns()) {
				switch o.Kind {
				case scSuspect:
					sample(scSampleReq{op: "sample", kind: "suspect", full: true, host: true})
					lastSample = now
					scSay("suspect last_busy_mono_ns=%d mono_ns=%d silent_ms=%d lead=%d conns=%d", o.LastBusy, o.At, o.SilentMS, o.Lead, o.Conns)
				case scConfirm:
					lastConfirm = now
					for _, a := range sch.onConfirm(o.N, now) {
						act(a)
					}
					sample(scSampleReq{op: "sample", kind: "confirm", full: true})
					scSay("event=%d phase=confirm last_busy_mono_ns=%d confirm_mono_ns=%d silent_ms=%d lead=%d conns=%d last_busy_utc=%s confirm_utc=%s",
						o.N, o.LastBusy, o.At, o.SilentMS, o.Lead, o.Conns, scUTC(o.LastBusy), scUTC(o.At))
				case scEnd:
					sch.onEnd(o.N, now)
					sample(scSampleReq{op: "sample", kind: "end", full: true, host: true})
					sample(scSampleReq{op: "flush", event: o.N})
					scSay("event=%d phase=end last_busy_mono_ns=%d confirm_mono_ns=%d end_mono_ns=%d silent_ms=%d last_busy_utc=%s end_utc=%s",
						o.N, o.LastBusy, lastConfirm, o.At, o.SilentMS, scUTC(o.LastBusy), scUTC(o.At))
				case scShort:
					sample(scSampleReq{op: "discard"})
					scSay("short last_busy_mono_ns=%d silent_ms=%d conns=%d utc=%s", o.LastBusy, o.SilentMS, o.Conns, scUTC(o.LastBusy))
				case scCapped:
					sample(scSampleReq{op: "discard"})
					scSay("capped last_busy_mono_ns=%d silent_ms=%d: %d events already taken", o.LastBusy, o.SilentMS, scMaxEvents)
				}
			}
			for _, a := range sch.due(now, !det.busyState()) {
				act(a)
			}
			if (det.state == scSuspect || det.state == scConfirm) && now-lastSample >= 50e6 {
				lastSample = now
				sample(scSampleReq{op: "sample", kind: "during"})
			}
			if now-lastAlive >= 100e6 {
				lastAlive = now
				if !scAlive(*sutPID) {
					reason = "sut-gone"
				} else if now-ready > int64(*maxLife)*1e9 {
					reason = "max-life"
				}
			}
		}
	}
	// An event still open when the helper ends keeps its samples.
	if det.state == scConfirm {
		sample(scSampleReq{op: "flush", event: det.events})
		scSay("event=%d phase=open-at-exit mono_ns=%d", det.events, stallcapMono())
	}
	close(work)
	<-workDone
	close(samples)
	<-smpDone
	before := h.dumps()
	rec := h.record.stop(10 * time.Second)
	st := h.stat.stop(5 * time.Second)
	// rolling mode: an event that ended less than 6 s ago has not had its files linked yet
	for _, n := range sch.pendingKeeps() {
		h.keep(n)
	}
	for _, f := range scNewFiles(before, h.dumps()) {
		var size int64
		if s, err := os.Stat(filepath.Join(h.perfDir, f)); err == nil {
			size = s.Size()
		}
		scSay("dump label=exit event=0 file=%s bytes=%d", f, size)
	}
	scSay("exit reason=%s events=%d record=%q stat=%q record_running=%t stat_running=%t samples_dropped=%d mono_ns=%d",
		reason, det.events, rec, st, h.record.running(), h.stat.running(), dropped, stallcapMono())
	return 0
}
