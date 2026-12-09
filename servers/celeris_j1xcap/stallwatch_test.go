package main

import (
	"fmt"
	"github.com/goceleris/celeris"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSinks records what capture does. No goroutines, no sleeps: step is driven tick by tick with a fake clock.
type fakeSinks struct {
	mu    sync.Mutex
	logs  []string
	files map[string]string
	order []string // "log", "threadsA", "goroutines" in the order they happened
	slept []time.Duration
	now   time.Time
}

func newFake() *fakeSinks {
	return &fakeSinks{files: map[string]string{}, now: time.Date(2026, 12, 9, 19, 20, 54, 123e6, time.UTC)}
}

func (f *fakeSinks) sinks() stallSinks {
	return stallSinks{
		logf: func(format string, args ...any) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.logs = append(f.logs, fmt.Sprintf(format, args...))
			f.order = append(f.order, "log")
		},
		writeFile: func(n string, d []byte) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			if _, dup := f.files[n]; dup {
				return fmt.Errorf("%s written twice", n)
			}
			f.files[n] = string(d)
			f.order = append(f.order, "write "+n)
			return nil
		},
		appendFile: func(n string, d []byte) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.files[n] += string(d)
			return nil
		},
		threads:     func() string { return "tid\tname\n1\tfake\n" },
		threadsLite: func() string { return "lite\n" },
		pauses:      func() (int64, string) { return 1, "STWTEXT\n" },
		threadDiff:  func(a, b string) string { return "DIFF\n" },
		goroutines: func(w io.Writer) error {
			_, err := io.WriteString(w, "goroutine 1 [running]:\nmain.fake()\n")
			return err
		},
		sleep: func(d time.Duration) { f.slept = append(f.slept, d) },
		now:   func() time.Time { return f.now },
	}
}

// drive runs ticks of the fake workload: busy[i] says whether a handler returned during tick i (the fake request counter: stamp() is what a
// wrapped handler calls). conns is the open-connection reading. It returns the events step raised, captured as the run loop would.
func drive(w *stallWatch, f *fakeSinks, busy []bool, conns int64) []stallEvent {
	var evs []stallEvent
	t := f.now
	for _, b := range busy {
		if b {
			w.stamp()
		}
		t = t.Add(stallTick)
		if ev, ok := w.step(t, conns); ok {
			evs = append(evs, ev)
			w.capture(ev)
		}
	}
	return evs
}

func run(n int, v bool) []bool {
	r := make([]bool, n)
	for i := range r {
		r[i] = v
	}
	return r
}

func cat(parts ...[]bool) []bool {
	var out []bool
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func TestStallOneDumpPerEvent(t *testing.T) {
	f := newFake()
	w := newStallWatch("/art", "pj1cp-001-epoll-l2-xcap", 0, f.sinks())
	// 2 s of load, then the counter stops for 3 s (60 ticks) with 32 connections open, then load again.
	evs := drive(w, f, cat(run(40, true), run(60, false), run(40, true)), 32)
	if len(evs) != 1 {
		t.Fatalf("a 3 s stall gave %d events, want exactly 1", len(evs))
	}
	ev := evs[0]
	if ev.N != 1 || ev.SilentMS != 300 || ev.LeadBusy != 20 || ev.Conns != 32 {
		t.Fatalf("event %+v", ev)
	}
	if len(f.logs) != 1 {
		t.Fatalf("server.log lines: %d, want 1: %q", len(f.logs), f.logs)
	}
	line := f.logs[0]
	for _, want := range []string{"STALLWATCH event=1 t=2026-12-09T", "Z kind=silent column=pj1cp-001-epoll-l2-xcap", "silent_ms=300", "conns=32",
		"files=stall-pj1cp-001-epoll-l2-xcap-1.threads.txt,stall-pj1cp-001-epoll-l2-xcap-1.goroutines.txt"} {
		if !strings.Contains(line, want) {
			t.Errorf("log line lacks %q: %s", want, line)
		}
	}
	if !strings.Contains(line, ".") || !strings.Contains(stallStamp(time.Date(2026, 12, 9, 19, 20, 54, 123e6, time.UTC)), "19:20:54.123Z") {
		t.Errorf("timestamp is not RFC3339 UTC with milliseconds")
	}
	th, ok := f.files["stall-pj1cp-001-epoll-l2-xcap-1.threads.txt"]
	if !ok || !strings.Contains(th, "snapshot A") || !strings.Contains(th, "snapshot B") || !strings.Contains(th, "DIFF") {
		t.Fatalf("threads file: %q", th)
	}
	gr := f.files["stall-pj1cp-001-epoll-l2-xcap-1.goroutines.txt"]
	if !strings.Contains(gr, "STARTED at") || !strings.Contains(gr, "main.fake()") || !strings.Contains(gr, "# DONE at") {
		t.Fatalf("goroutines file: %q", gr)
	}
	// order: thread snapshot A on disk and the log line BEFORE the goroutine dump (which needs the runtime)
	if len(f.order) < 3 || f.order[0] != "write stall-pj1cp-001-epoll-l2-xcap-1.threads.txt" || f.order[1] != "log" {
		t.Fatalf("capture order %q", f.order)
	}
	if len(f.slept) != 1 || f.slept[0] != stallSampleB {
		t.Fatalf("snapshot B delay %v", f.slept)
	}
}

func TestStallAtMostThreePerWindow(t *testing.T) {
	f := newFake()
	w := newStallWatch("/art", "c", 0, f.sinks())
	var all []bool
	for i := 0; i < 5; i++ {
		all = append(all, cat(run(30, true), run(20, false))...)
	}
	evs := drive(w, f, all, 32)
	if len(evs) != 3 || len(f.logs) != 3 {
		t.Fatalf("five events in a window gave %d dumps and %d lines, want 3 and 3", len(evs), len(f.logs))
	}
	for i, ev := range evs {
		if ev.N != i+1 {
			t.Errorf("event %d numbered %d", i, ev.N)
		}
	}
	if _, ok := f.files["stall-c-4.threads.txt"]; ok {
		t.Error("a fourth dump was written")
	}
}

func TestStallCapSurvivesARespawn(t *testing.T) {
	f := newFake()
	w := newStallWatch("/art", "c", 2, f.sinks()) // two stall files already in the folder at start
	evs := drive(w, f, cat(run(30, true), run(20, false), run(30, true), run(20, false)), 32)
	if len(evs) != 1 || evs[0].N != 3 {
		t.Fatalf("after two earlier events: %+v, want one event numbered 3", evs)
	}
}

func TestStallNotAnEvent(t *testing.T) {
	cases := []struct {
		name  string
		busy  []bool
		conns int64
	}{
		{"no connections open", cat(run(40, true), run(30, false)), 0},
		{"silence before any request", run(60, false), 32},
		{"a 250 ms gap", cat(run(40, true), run(5, false), run(40, true)), 32},
		{"too little traffic before the silence", cat(run(10, false), run(10, true), run(10, false)), 32},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake()
			w := newStallWatch("/art", "c", 0, f.sinks())
			if evs := drive(w, f, c.busy, c.conns); len(evs) != 0 || len(f.logs) != 0 || len(f.files) != 0 {
				t.Fatalf("events %d, lines %d, files %d, want none", len(evs), len(f.logs), len(f.files))
			}
		})
	}
}

func TestStallExactlyAtThreshold(t *testing.T) {
	// five silent ticks (250 ms) is no event, six (300 ms) is.
	f := newFake()
	w := newStallWatch("", "c", 0, f.sinks())
	if evs := drive(w, f, cat(run(40, true), run(5, false), run(1, true)), 4); len(evs) != 0 {
		t.Fatalf("250 ms gave an event")
	}
	if evs := drive(w, f, cat(run(40, true), run(6, false)), 4); len(evs) != 1 {
		t.Fatalf("300 ms gave %d events", len(evs))
	}
}

func TestStallNoFolderLogsOnly(t *testing.T) {
	f := newFake()
	w := newStallWatch("", "c", 0, f.sinks())
	evs := drive(w, f, cat(run(40, true), run(30, false)), 32)
	if len(evs) != 1 || len(f.logs) != 1 || len(f.files) != 0 || !strings.Contains(f.logs[0], "files=none") {
		t.Fatalf("no folder: events %d lines %q files %d", len(evs), f.logs, len(f.files))
	}
}

func TestStallDirFrom(t *testing.T) {
	rl := func(m map[string]string) func(string) (string, error) {
		return func(p string) (string, error) {
			if v, ok := m[p]; ok {
				return v, nil
			}
			return "", os.ErrNotExist
		}
	}
	none := func(string) string { return "" }
	cell := "/home/ubuntu/bench/20261209T200000-bench-msr1/03-pj1cp-001-epoll-l2-xcap"
	if d, _ := stallDirFrom(none, rl(map[string]string{"/proc/self/fd/1": cell + "/server.log"})); d != cell {
		t.Errorf("fd 1 -> %q", d)
	}
	if d, _ := stallDirFrom(none, rl(map[string]string{"/proc/self/fd/1": "/dev/null", "/proc/self/fd/2": cell + "/server.log"})); d != cell {
		t.Errorf("fd 2 -> %q", d)
	}
	if d, why := stallDirFrom(none, rl(map[string]string{"/proc/self/fd/1": "/dev/pts/3", "/proc/self/fd/2": "pipe:[123]"})); d != "" || why == "" {
		t.Errorf("a terminal gave %q", d)
	}
	if d, _ := stallDirFrom(none, rl(map[string]string{"/proc/self/fd/1": "relative/server.log"})); d != "" {
		t.Errorf("a relative path gave %q", d)
	}
	if d, _ := stallDirFrom(func(k string) string { return map[string]string{stallDirEnv: "/x"}[k] }, rl(nil)); d != "/x" {
		t.Errorf("override gave %q", d)
	}
}

func TestStallColumnAndExisting(t *testing.T) {
	if c := stallColumn(func(string) string { return "pj1cp-001-epoll-l2-xcap" }); c != "pj1cp-001-epoll-l2-xcap" {
		t.Error(c)
	}
	if c := stallColumn(func(string) string { return "a b/../c" }); strings.ContainsAny(c, " /") {
		t.Error(c)
	}
	if c := stallColumn(func(string) string { return "" }); c != "col" {
		t.Error(c)
	}
	d := t.TempDir()
	for _, n := range []string{"stall-c-1.threads.txt", "stall-c-2.threads.txt", "stall-c-1.goroutines.txt", "stall-other-1.threads.txt"} {
		if err := os.WriteFile(filepath.Join(d, n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if n := stallExisting(d, "c"); n != 2 {
		t.Errorf("existing = %d, want 2", n)
	}
}

// The request path: a wrapped handler stamps, the hot path allocates nothing and does no read-modify-write.
func TestStallStampDoesNotAllocate(t *testing.T) {
	w := newStallWatch("", "c", 0, newFake().sinks())
	if n := testing.AllocsPerRun(1000, w.stamp); n != 0 {
		t.Fatalf("stamp allocates %v", n)
	}
	var nilw *stallWatch
	nilw.Summary() // nil-safe, as tests and the identity Wrap rely on it
}

// The real sinks write 0644 files in the folder, a thread snapshot and a goroutine dump of this very process.
func TestStallRealSinksWriteFiles(t *testing.T) {
	d := t.TempDir()
	s := realStallSinks(d)
	s.sleep = func(time.Duration) {}
	var lines []string
	s.logf = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	w := newStallWatch(d, "pj1cp-009-iouring-l2-xcap", 0, s)
	w.capture(stallEvent{N: 1, At: time.Now(), SilentMS: 300, LeadBusy: 20, Conns: 32})
	for _, k := range []string{"threads", "goroutines"} {
		p := filepath.Join(d, "stall-pj1cp-009-iouring-l2-xcap-1."+k+".txt")
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o644 {
			t.Errorf("%s mode %v, want 0644", p, st.Mode().Perm())
		}
	}
	g, _ := os.ReadFile(filepath.Join(d, "stall-pj1cp-009-iouring-l2-xcap-1.goroutines.txt"))
	if !strings.Contains(string(g), "goroutine ") || !strings.Contains(string(g), "TestStallRealSinksWriteFiles") {
		t.Errorf("the goroutine dump does not show this test's own stack")
	}
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "STALLWATCH event=1 ") {
		t.Errorf("lines %q", lines)
	}
}

// Wrap: the handler's own error comes back unchanged, and the stamp follows the handler's return (not its start).
func TestStallWrapStampsAfterTheHandler(t *testing.T) {
	w := newStallWatch("", "c", 0, newFake().sinks())
	sentinel := fmt.Errorf("handler error")
	var stampedDuring bool
	h := w.Wrap(func(c *celeris.Context) error {
		stampedDuring = w.st.seen.Load() == w.st.epoch.Load()
		return sentinel
	})
	if err := h(nil); err != sentinel {
		t.Fatalf("error %v", err)
	}
	if stampedDuring || w.st.seen.Load() != w.st.epoch.Load() {
		t.Fatalf("stamped during %v, after %v", stampedDuring, w.st.seen.Load() == w.st.epoch.Load())
	}
	var nilw *stallWatch
	if err := nilw.Wrap(func(c *celeris.Context) error { return sentinel })(nil); err != sentinel {
		t.Fatalf("nil watch: %v", err)
	}
}

// A process-wide stop stops the watchdog's ticker with the world: the first tick after the restart is the only sign. A tick that comes 300 ms or
// more after the previous one is an event of its own kind ("late") with the gap on the clock, under the same cap and the same traffic rule.
func lateRun(t *testing.T, gap time.Duration, conns int64) (*stallWatch, *fakeSinks, []stallEvent) {
	t.Helper()
	f := newFake()
	w := newStallWatch("/art", "c", 0, f.sinks())
	w.base.Store(&stallBase{at: f.now, text: "lite\n"})
	var evs []stallEvent
	at := f.now
	for i := 0; i < 30; i++ {
		w.stamp()
		at = at.Add(stallTick)
		if ev, ok := w.step(at, conns); ok {
			evs = append(evs, ev)
		}
	}
	w.stamp() // the world restarts with a request that completed just before the stop
	at = at.Add(gap)
	if ev, ok := w.step(at, conns); ok {
		evs = append(evs, ev)
		w.capture(ev)
	}
	return w, f, evs
}

func TestStallLateTickIsAnEvent(t *testing.T) {
	_, f, evs := lateRun(t, 2*time.Second, 32)
	if len(evs) != 1 || evs[0].Kind != "late" || evs[0].GapMS != 2000 || evs[0].SilentMS != 2000 || evs[0].N != 1 {
		t.Fatalf("a tick 2 s late: %+v", evs)
	}
	if len(f.logs) != 1 || !strings.Contains(f.logs[0], "kind=late column=c silent_ms=2000 gap_ms=2000") || !strings.Contains(f.logs[0], "stw_ge_100ms=1") {
		t.Fatalf("log %q", f.logs)
	}
	th := f.files["stall-c-1.threads.txt"]
	if !strings.Contains(th, "STWTEXT") || !strings.Contains(th, "1 Hz baseline") || !strings.Contains(th, "DIFF") {
		t.Fatalf("threads file lacks the pauses or the baseline difference: %q", th)
	}
}

func TestStallLateTickBelowThresholdIsNot(t *testing.T) {
	if _, _, evs := lateRun(t, 250*time.Millisecond, 32); len(evs) != 0 {
		t.Fatalf("a tick 250 ms after the last: %+v", evs)
	}
	if _, _, evs := lateRun(t, 2*time.Second, 0); len(evs) != 0 {
		t.Fatalf("a late tick with no connections open: %+v", evs)
	}
}

func TestStallLateThenSilenceIsOneEvent(t *testing.T) {
	f := newFake()
	w := newStallWatch("/art", "c", 0, f.sinks())
	at := f.now
	var evs []stallEvent
	step := func(d time.Duration, busy bool) {
		if busy {
			w.stamp()
		}
		at = at.Add(d)
		if ev, ok := w.step(at, 32); ok {
			evs = append(evs, ev)
		}
	}
	for i := 0; i < 30; i++ {
		step(stallTick, true)
	}
	step(3*time.Second, false) // the late tick, no request completed
	for i := 0; i < 20; i++ {  // and the silence goes on
		step(stallTick, false)
	}
	if len(evs) != 1 || evs[0].Kind != "late" {
		t.Fatalf("late then 1 s more silence: %+v, want the one late event", evs)
	}
	for i := 0; i < 20; i++ { // traffic again, then a new silence is a new event
		step(stallTick, true)
	}
	for i := 0; i < 8; i++ {
		step(stallTick, false)
	}
	if len(evs) != 2 || evs[1].Kind != "silent" || evs[1].N != 2 {
		t.Fatalf("a later silence: %+v", evs)
	}
}

func TestStallLateCountsInTheCap(t *testing.T) {
	f := newFake()
	w := newStallWatch("/art", "c", 2, f.sinks())
	w.events.Store(3)
	at := f.now
	for i := 0; i < 30; i++ {
		w.stamp()
		at = at.Add(stallTick)
		w.step(at, 32)
	}
	w.stamp()
	if _, ok := w.step(at.Add(5*time.Second), 32); ok {
		t.Fatal("a fourth event")
	}
}

// Ticks delivered with their SCHEDULED values on the 50 ms grid but RECEIVED late (the Ticker's value is the scheduled time since Go 1.23, so a stop or a
// descheduling hides in it): the receive gap alone raises the late event, once per stall, under the cap, and the event carries both gaps.
func TestStallLateReceivedWithScheduledOnTime(t *testing.T) {
	f := newFake()
	w := newStallWatch("/art", "c", 0, f.sinks())
	sched, recv := f.now, f.now
	var evs []stallEvent
	tick := func(recvAfter time.Duration, busy bool) {
		if busy {
			w.stamp()
		}
		sched = sched.Add(stallTick) // the scheduled value: always on the grid
		recv = recv.Add(recvAfter)
		if ev, ok := w.stepAt(recv, sched, 32); ok {
			evs = append(evs, ev)
			w.capture(ev)
		}
	}
	for stall := 1; stall <= 5; stall++ {
		for i := 0; i < 30; i++ {
			tick(stallTick, true)
		}
		tick(2*time.Second, true) // received 2 s late, scheduled 50 ms after the last
		for i := 0; i < 3; i++ {
			tick(stallTick, false)
		}
	}
	if len(evs) != stallMaxEvents || len(f.logs) != stallMaxEvents {
		t.Fatalf("five late receives gave %d events and %d lines, want %d (the cap)", len(evs), len(f.logs), stallMaxEvents)
	}
	for i, ev := range evs {
		if ev.Kind != "late" || ev.N != i+1 || ev.GapMS != 2000 || ev.SchedGapMS != 50 {
			t.Fatalf("event %d: %+v, want late, gap 2000 received, 50 scheduled", i, ev)
		}
	}
	if !strings.Contains(f.logs[0], "kind=late column=c silent_ms=2000 gap_ms=2000 sched_gap_ms=50 ") {
		t.Fatalf("log line %q", f.logs[0])
	}
}

// The opposite: scheduled values far apart but received on time cannot happen with a Ticker, and a one-sided gap still counts (either gap).
func TestStallLateScheduledGapAloneCounts(t *testing.T) {
	f := newFake()
	w := newStallWatch("/art", "c", 0, f.sinks())
	at := f.now
	for i := 0; i < 30; i++ {
		w.stamp()
		at = at.Add(stallTick)
		w.stepAt(at, at, 32)
	}
	w.stamp()
	at = at.Add(stallTick)
	ev, ok := w.stepAt(at, at.Add(time.Second), 32)
	if !ok || ev.Kind != "late" || ev.SchedGapMS != 1050 || ev.GapMS != 50 {
		t.Fatalf("%+v %v", ev, ok)
	}
}
