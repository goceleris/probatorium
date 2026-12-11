package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

//go:noinline
func scFixtureLoopFunc() {}

// scPS is one sample in the layout of `perf script --ns -F comm,pid,tid,cpu,time,ip,sym,dso`. The fixture is synthetic: the smoke run
// shows whether the host's perf prints the same layout (the fold counts and reports every line it cannot read).
func scPS(comm string, pid, tid, cpu int, ns int64, frames ...string) string {
	s := fmt.Sprintf("%16s %7d/%-7d [%03d] %5d.%09d: \n", comm, pid, tid, cpu, ns/1e9, ns%1e9)
	for _, f := range frames {
		s += "\t" + f + "\n"
	}
	return s + "\n"
}

func TestStallcapParsePerfScript(t *testing.T) {
	text := scPS("celeris_j1xpc", 100, 101, 3, 5_000_000_123,
		"ffff800080012345 do_notify_resume ([kernel.kallsyms])",
		"ffff800080099999 [unknown] ([kernel.kallsyms])",
		"           4a1b20 [unknown] (/tmp/celeris-bench/competitors/celeris_j1xpc)") +
		"this line is not perf output\n" +
		scPS("kworker/3:1-eve", 33, 33, 3, 5_000_100_000, "ffff800080012000 worker_thread ([kernel.kallsyms])") +
		scPS("swapper", 0, 0, 7, 5_000_200_000, "ffff800080012999 default_idle_call ([kernel.kallsyms])")
	var got []*scPerfSample
	n, bad, err := scParsePerfScript(strings.NewReader(text), func(s *scPerfSample) { got = append(got, s) })
	if err != nil || n != 3 || bad != 1 {
		t.Fatalf("samples %d unparsed %d err %v", n, bad, err)
	}
	s := got[0]
	if s.Comm != "celeris_j1xpc" || s.Pid != 100 || s.Tid != 101 || s.CPU != 3 || s.Time != 5_000_000_123 || len(s.Frames) != 3 {
		t.Fatalf("%+v", s)
	}
	name := func(ip uint64, leaf bool) []string { return []string{fmt.Sprintf("fn_%x_%t", ip, leaf)} }
	if st := scStack(s, 100, name); st != "do_notify_resume;0xffff800080099999|fn_4a1b20_true" {
		t.Fatal(st)
	}
	// another process: its user frames are not looked up in this binary
	if st := scStack(s, 999, name); st != "do_notify_resume;0xffff800080099999|celeris_j1xpc:0x4a1b20" {
		t.Fatal(st)
	}
	if got[1].Comm != "kworker/3:1-eve" {
		t.Fatal(got[1].Comm)
	}
}

// The user frames of a stripped binary are named through the Go runtime's own table.
func TestStallcapUserNames(t *testing.T) {
	pc := uint64(reflect.ValueOf(scFixtureLoopFunc).Pointer())
	n := scUserName(pc, true)
	if len(n) != 1 || !strings.HasSuffix(n[0], "scFixtureLoopFunc") {
		t.Fatalf("%v", n)
	}
	if n := scUserName(0x10, true); n[0] != "0x10" {
		t.Fatalf("%v", n)
	}
}

const scFixtureLog = `STALLCAP at=start role=helper pid=900 uid=0 sut_pid=100 perf="perf version 7.0.14" perf_err="<nil>" kptr_restrict=1 mono_ns=1000000000
STALLCAP page ok column=col sut_start_mono_ns=1000000000 sut_anchor=0x0 fr=1
STALLCAP perf mode=overwrite record_pid=901 args="record -a"
STALLCAP ready mono_ns=1100000000
STALLCAP dump label=control event=0 file=perf.data.ctl bytes=10 signal_mono_ns=26000000000 waited_ms=100
STALLCAP suspect last_busy_mono_ns=30000000000 mono_ns=30100000000 silent_ms=100 lead=100 conns=32
STALLCAP event=1 phase=confirm last_busy_mono_ns=30000000000 confirm_mono_ns=30300000000 silent_ms=300 lead=100 conns=32 last_busy_utc=x confirm_utc=y
STALLCAP dump label=D event=1 file=perf.data.d bytes=10 signal_mono_ns=30300000000 waited_ms=100
STALLCAP event=1 phase=end last_busy_mono_ns=30000000000 confirm_mono_ns=30300000000 end_mono_ns=31000000000 silent_ms=1000 last_busy_utc=x end_utc=y
STALLCAP dump label=E event=1 file=perf.data.e bytes=10 signal_mono_ns=31200000000 waited_ms=100
STALLCAP dump label=exit event=0 file=perf.data.exit bytes=10
STALLCAP exit reason=signal-terminated events=1
`

func TestStallcapReadHelperLog(t *testing.T) {
	f := scReadHelperLog(strings.NewReader(scFixtureLog))
	if f.SUTPid != 100 || f.Mode != "overwrite" || f.ControlSignal != 26e9 || f.ControlFile != "perf.data.ctl" || len(f.ExitFiles) != 1 || len(f.Events) != 1 {
		t.Fatalf("%+v", f)
	}
	e := f.Events[0]
	if e.N != 1 || e.Start != 30e9 || e.Confirm != 30.3e9 || e.End != 31e9 || e.Open || len(e.Dumps) != 2 {
		t.Fatalf("%+v", e)
	}
	// no end line: the window is closed after the confirm and marked open; a failed first start does not name the mode
	g := scReadHelperLog(strings.NewReader("STALLCAP perf record mode=overwrite exited at once error=x\nSTALLCAP perf mode=rolling record_pid=1\n" +
		"STALLCAP event=1 phase=confirm last_busy_mono_ns=5 confirm_mono_ns=300000005\n"))
	if g.Mode != "rolling" || !g.Events[0].Open || g.Events[0].End != 3300000005 {
		t.Fatalf("%+v %+v", g, g.Events[0])
	}
	// rolling mode has no dump file per signal, but the control mark must still be read: the control fold is cut around it
	r := scReadHelperLog(strings.NewReader("STALLCAP perf mode=rolling record_pid=1\nSTALLCAP dump label=control event=0 file=rolling signal_mono_ns=26000000000\n"))
	if r.ControlSignal != 26e9 || r.ControlFile != "" {
		t.Fatalf("%+v", r)
	}
}

func TestStallcapFoldCell(t *testing.T) {
	cell := filepath.Join(t.TempDir(), "00-col")
	perf := filepath.Join(cell, scPerfDirName)
	if err := os.MkdirAll(perf, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cell, scHelperLogName), []byte(scFixtureLog), 0o644); err != nil {
		t.Fatal(err)
	}
	loop := func(ns int64) string {
		return scPS("celeris_j1xpc", 100, 101, 3, ns, "ffff800080012345 do_notify_resume ([kernel.kallsyms])", "           4a1b20 [unknown] (/x/celeris_j1xpc)")
	}
	other := func(ns int64) string {
		return scPS("celeris_j1xpc", 100, 102, 10, ns, "           4b0000 [unknown] (/x/celeris_j1xpc)")
	}
	var d, e strings.Builder
	for i := 0; i < 60; i++ { // 60 samples of each thread inside the stall
		ns := int64(30e9) + int64(i)*5e6
		d.WriteString(loop(ns) + other(ns+1000))
		e.WriteString(loop(ns) + other(ns+1000)) // E holds the same samples again
	}
	e.WriteString(loop(29.5e9) + loop(31.2e9) + loop(40e9)) // before, after, and outside the window
	d.WriteString(scPS("ksoftirqd/3", 33, 33, 3, 30.5e9, "ffff800080012000 net_rx_action ([kernel.kallsyms])"))
	files := map[string]string{
		"perf.data.d": d.String(), "perf.data.e": e.String(),
		"perf.data.ctl":  loop(25e9) + other(25.5e9),
		"perf.data.exit": loop(44e9),
	}
	for n := range files {
		if err := os.WriteFile(filepath.Join(perf, n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	script := func(p string) (io.ReadCloser, func() error, error) {
		return io.NopCloser(strings.NewReader(files[filepath.Base(p)])), func() error { return nil }, nil
	}
	name := func(ip uint64, _ bool) []string {
		return []string{map[uint64]string{0x4a1b20: "runtime.sigtramp", 0x4b0000: "runtime.suspendG"}[ip]}
	}
	var logs []string
	if err := scFoldCell(cell, script, name, func(f string, a ...any) { logs = append(logs, fmt.Sprintf(f, a...)) }); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(cell, "stallcap-col-1.folded.txt"))
	if err != nil {
		t.Fatal(err, logs)
	}
	s := string(b)
	for _, want := range []string{
		"STALLFOLD version=1 kind=event column=col event=1 sut_pid=100 start_ns=30000000000",
		`THREAD tid=101 comm="celeris_j1xpc" cpu=3 class=slow stall_samples=60 window_samples=62`,
		`THREAD tid=102 comm="celeris_j1xpc" cpu=10 class=fast stall_samples=60 window_samples=60`,
		"STACK tid=101 count=60 stack=do_notify_resume|runtime.sigtramp",
		"STACK tid=102 count=60 stack=|runtime.suspendG",
		"BUCKET tid=101 rel_ms=-500 ",
		`OTHER cpu=3 pid=33 tid=33 comm="ksoftirqd/3" count=1`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	c, err := os.ReadFile(filepath.Join(cell, "stallcap-col-control.folded.txt"))
	if err != nil || !strings.Contains(string(c), "threads_with_kernel_frames=1 threads_with_named_user_frames=2 kernel_frames_named=1 kernel_frames_raw=0") {
		t.Errorf("control: %v\n%s", err, c)
	}
	for _, n := range []string{"perf.data.ctl.notar", "perf.data.exit.notar", "perf.data.d", "perf.data.e"} {
		if _, err := os.Stat(filepath.Join(perf, n)); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
}

// A dump perf script cannot read: nothing is set aside, so the raw files all travel.
func TestStallcapFoldKeepsRawWhenADumpFails(t *testing.T) {
	cell := filepath.Join(t.TempDir(), "00-col")
	perf := filepath.Join(cell, scPerfDirName)
	_ = os.MkdirAll(perf, 0o755)
	_ = os.WriteFile(filepath.Join(cell, scHelperLogName), []byte(scFixtureLog), 0o644)
	_ = os.WriteFile(filepath.Join(perf, "perf.data.ctl"), nil, 0o644)
	script := func(string) (io.ReadCloser, func() error, error) {
		return io.NopCloser(strings.NewReader("")), func() error { return fmt.Errorf("exit 1") }, nil
	}
	if err := scFoldCell(cell, script, nil, func(string, ...any) {}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(perf, "perf.data.ctl")); err != nil {
		t.Fatal("the control dump was set aside although it could not be read")
	}
}
