package main

// J1CTLH2CAP STALL WATCHDOG (9 Dec 2026; bot msg_9d9abc08c4ee (2); throwaway lane ab/job1cap-20261209, not for merge).
//
// This module is servers/celeris_j1x (celeris ed45d14e, #1581) plus the watchdog: stallwatch*.go are new and server.go is changed in four places
// (marked "stallwatch:"); every other file is byte-identical to celeris_j1x (servers/j1cap_arms_test.go checks it).
//
// WHAT: the HTTP/2 cell of Job 1 (get-json-h2) stopped ALL of its 128 streams for 2.85 s (epoll, candidate x) and 10.3 s and 1.58 s (four-free-Ps
// arm), with the process burning exactly two CPUs, one little CPU in a system-call spin and one big CPU in a user-mode spin, every other CPU
// idle (CUT/BUILDER-REPORTS-20261205/read-1581-loss-cause-REPORT.md section 4). Nobody looked inside the process while it happened. This watchdog does.
//
// RULE (the bot's words): no request completed for 300 ms while connections are open -> ONCE per event, AT MOST THREE per window:
//
//	stall-<column>-<n>.threads.txt     per thread of the process (/proc/self/task/<tid>): name, state, last CPU, user and system time, switches,
//	                                   wchan, syscall (and the kernel stack of a running thread), taken at detection (A) and ~250 ms later (B),
//	                                   with the A->B difference per thread (which two threads spin, and on which CPUs)
//	stall-<column>-<n>.goroutines.txt  runtime/pprof goroutine profile, debug=2 (every goroutine, full stack), with a header written BEFORE the dump
//	                                   starts and a footer after it, so a dump that never returns (stop-the-world that does not finish) is visible
//	server.log                         ONE line "STALLWATCH event=<n> t=<UTC RFC3339 ms> ..." at detection; a start line (the proof the dog is armed and
//	                                   where it writes) and a shutdown summary line, neither an event line.
//
// A PROCESS-WIDE STOP (the four gate events look like one: one thread in the runtime's stop loop, one goroutine that cannot be preempted, every
// other P stopped) stops this watchdog's own ticker with the world, so no silence can be counted while it lasts. The first tick after the world
// restarts comes 300 ms or more after the previous one: that is an event of its own kind ("late", gap_ms between the receive times, sched_gap_ms between the scheduled times the Ticker delivered: Go 1.23 and later delivers the scheduled time, so it can read 50 ms after a stop that the receive time shows in full) under the same cap and the same
// traffic rule. Its records are made AFTER the stop, so the snapshot A is not the stall: the evidence is (1) the runtime's own stop-the-world pause
// histograms (runtime/metrics /sched/pauses/*, no stop-the-world to read; a pause of 100 ms or more, counted in the server.log line as stw_ge_100ms,
// proves a stop that lasted) and (2) the 1 Hz thread baseline (stat fields only, about 25 small reads a second): the A snapshot minus the baseline is
// the CPU every thread used while the process could not tick, i.e. the spinning threads and their CPUs. A column with a zero-throughput second in its
// 1 Hz series but no STALLWATCH line cannot be a stall this watchdog saw: it is a runtime-wide stop that did not even end inside the column.
//
// WINDOW: the benchmark starts a fresh server process per column and a column here runs ONE cell, so a window is the process lifetime. There is no
// cell-boundary signal in the server. The respawn supervisor can start the process again inside one column: the cap counts the stall-<column>-* files
// already in the folder at start, so the three-per-window cap holds across a respawn.
//
// WHERE: the folder of server.log. The harness starts the server inside `( ... ) > <cell_dir>/server.log 2>&1` (ansible/tasks/run_bench_cell.yml), so the
// server's stdout and stderr ARE that file and dirname(readlink /proc/self/fd/1) is the cell folder, which bench.yml tars whole and the workflow uploads.
// No new environment variable reaches the harness. Files are created 0644 (the server runs as root; the tar runs as the ansible user).
//
// COST: nothing is added to the engine or the router. Each of the eight route handlers is wrapped (registerRoutes): after the handler returns, two
// atomic LOADS of two cache lines that change once per 50 ms (a read-mostly line pair) and, once per 50 ms tick per loop at most, one store. No
// atomic read-modify-write, no lock, no allocation on the request path; one more call frame. The watchdog goroutine wakes every 50 ms and reads
// atomics; a second goroutine reads srv.EngineInfo() every 100 ms (the call the observer's /debug/vars already makes each second) for the open-
// connection count, so that a Metrics() that blocks cannot block the watchdog. GOMAXPROCS, affinities and the Config are untouched.
//
// FALSE EVENTS: an event needs traffic BEFORE the silence (at least 15 of the 20 ticks, one second, before the silent stretch had a completed request),
// so the quiet between connect and the first request, or after the load stopped, is not an event; the shutdown summary counts those silences.
// A client pause longer than 300 ms in the middle of load with connections open still fires: the thread delta in the .threads.txt separates it
// (nothing spins) from the signature (two spinning threads).

import (
	"fmt"
	"io"
	"log"
	"math/bits"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/goceleris/celeris"
)

const (
	stallTick       = 50 * time.Millisecond  // watchdog period
	stallSilenceTk  = 6                      // consecutive silent ticks: 300 ms
	stallLeadTicks  = 20                     // the second before the silence
	stallLeadMin    = 15                     // busy ticks needed in it
	stallMaxEvents  = 3                      // dumps per window
	stallSampleB    = 250 * time.Millisecond // second thread snapshot after the first
	stallSampleEach = 100 * time.Millisecond // EngineInfo sampler period
	stallBaseEvery  = 20                     // ticks between thread baselines: 1 s
	stallColumnEnv  = "PROBATORIUM_CELERIS_SF_COLUMN"
	stallDirEnv     = "PROBATORIUM_CELERIS_STALL_DIR" // test and manual override; the bench never sets it
)

// stampLines holds the two words the request path reads, each on its own 128-byte span: epoch is written by the watchdog once per tick, seen by the
// first handler to return in each tick.
type stampLines struct {
	_     [128]byte
	epoch atomic.Uint64
	_     [120]byte
	seen  atomic.Uint64
	_     [120]byte
}

// stallEvent is one detected stall, handed to capture.
type stallEvent struct {
	N          int       // 1-based within the window
	At         time.Time // detection
	SilentMS   int64     // silence at detection, as the ticks measured it
	LeadBusy   int       // busy ticks of the stallLeadTicks before the silence
	Conns      int64
	EngineReqs uint64
	MetricsAge time.Duration // age of the Conns / EngineReqs reading
	Kind       string        // "silent": 300 ms of ticks without a completed request; "late": the watchdog's own tick came 300 ms or more late (the world was stopped)
	GapMS      int64         // late: the gap between two ticks as RECEIVED (time.Now() at receive)
	SchedGapMS int64         // late: the gap between the same two ticks' SCHEDULED times (the value a Ticker delivers)
}

// stallBase is the 1 Hz thread baseline (stat fields only): the A snapshot minus it says which threads used CPU while the process could not tick.
type stallBase struct {
	at   time.Time
	text string
}

// stallSinks are everything capture touches outside the process's memory; tests replace them.
type stallSinks struct {
	logf        func(format string, args ...any)
	writeFile   func(name string, data []byte) error // a new file in the artifact folder
	appendFile  func(name string, data []byte) error
	threads     func() string            // one snapshot of /proc/self/task
	threadsLite func() string            // the same, stat fields only (the 1 Hz baseline)
	pauses      func() (int64, string)   // runtime stop-the-world pause histograms: pauses of 100 ms or more, and the text
	threadDiff  func(a, b string) string // the A->B table
	goroutines  func(w io.Writer) error  // runtime/pprof goroutine profile, debug=2
	sleep       func(time.Duration)
	now         func() time.Time
}

type stallWatch struct {
	st     stampLines
	dir    string // "" = no folder: the line is logged, no file is written
	column string
	sinks  stallSinks

	// metrics reading, written by the sampler, read by the watchdog
	conns      atomic.Int64
	engineReqs atomic.Uint64
	metricsAt  atomic.Int64 // unix nano of the last reading; 0 = none yet

	// owned by the goroutine that calls step
	hist       uint64    // bit i = the tick i ticks ago had a completed request
	silent     int       // consecutive silent ticks
	lastSched  time.Time // the previous tick's scheduled time
	lastTick   time.Time // the previous tick (received): a gap of 300 ms or more is a "late" event (a process-wide stop stops the watchdog too)
	suppress   bool      // a late event was raised: no silent event until a request completes again
	base       atomic.Pointer[stallBase]
	lastBusy   time.Time    // the tick that last saw a completed request: the silence is measured from it on the clock (a starved watchdog coalesces ticks)
	events     atomic.Int64 // events in this window (including files found at start); written by step only, read by Summary
	idleSilent atomic.Int64 // silences of 300 ms or more that did not qualify
	captured   atomic.Int64
}

func newStallWatch(dir, column string, existing int, s stallSinks) *stallWatch {
	w := &stallWatch{dir: dir, column: column, sinks: s}
	w.events.Store(int64(existing))
	w.st.epoch.Store(1)
	return w
}

// Wrap returns h followed by the completion stamp. A nil watch returns h unchanged.
func (w *stallWatch) Wrap(h celeris.HandlerFunc) celeris.HandlerFunc {
	if w == nil {
		return h
	}
	return func(c *celeris.Context) error {
		err := h(c)
		w.stamp()
		return err
	}
}

// stamp is the request path's whole cost: two loads, and a store only for the first handler to return in a tick.
func (w *stallWatch) stamp() {
	e := w.st.epoch.Load()
	if w.st.seen.Load() != e {
		w.st.seen.Store(e)
	}
}

// step is one 50 ms tick with one time (the fake-clock tests); run uses stepAt. conns is the open-connection reading. It returns the event to capture, if this tick is the one that completes 300 ms of
// silence in a stretch that is an event and the window still has room, OR if this tick itself came 300 ms or more after the previous one: while the
// Go runtime has the world stopped, the ticker goroutine is stopped with it, and the first tick after the world restarts is the only sign. It reads
// the stamp, moves the epoch on, and touches nothing else.
func (w *stallWatch) step(now time.Time, conns int64) (stallEvent, bool) {
	return w.stepAt(now, now, conns)
}

// stepAt is step with the tick's two times: now is time.Now() taken at receive, sched the value the Ticker delivered. Since Go 1.23 that value is the
// SCHEDULED time (time.sendTime subtracts how late the send was), so after a stop or a descheduling it can read about one period after the previous
// tick and hide the gap; the receive time cannot. A late event fires when EITHER gap is 300 ms or more, and the event carries both: with the
// stop-the-world histogram beside them the reader separates three cases: world stopped (a pause of 100 ms or more in the histogram; both gaps large),
// watchdog goroutine not run with no world stop (receive gap large, scheduled gap about 50 ms, no long pause), and requests silent with the watchdog
// on time (kind=silent, no late event).
func (w *stallWatch) stepAt(now, sched time.Time, conns int64) (stallEvent, bool) {
	prev, prevSched := w.lastTick, w.lastSched
	w.lastTick, w.lastSched = now, sched
	var gap, schedGap time.Duration
	if !prev.IsZero() {
		gap, schedGap = now.Sub(prev), sched.Sub(prevSched)
	}
	late := gap >= stallSilenceTk*stallTick || schedGap >= stallSilenceTk*stallTick
	leadBefore := bits.OnesCount64(w.hist & (1<<stallLeadTicks - 1))
	e := w.st.epoch.Load()
	busy := w.st.seen.Load() == e
	w.st.epoch.Store(e + 1)
	w.hist <<= 1
	if busy {
		w.hist |= 1
		w.silent = 0
		w.lastBusy = now
		w.suppress = false
	} else {
		w.silent++
	}
	if late {
		w.suppress = true
		ev, ok := w.raise(now, conns, "late", leadBefore, gap.Milliseconds(), gap.Milliseconds())
		ev.SchedGapMS = schedGap.Milliseconds()
		return ev, ok
	}
	if busy || w.silent != stallSilenceTk || w.suppress {
		return stallEvent{}, false
	}
	lead := bits.OnesCount64((w.hist >> uint(w.silent)) & (1<<stallLeadTicks - 1))
	return w.raise(now, conns, "silent", lead, w.silentMS(now), 0)
}

// raise decides whether a silence or a late tick is an event: connections open, traffic before it, room in the window.
func (w *stallWatch) raise(now time.Time, conns int64, kind string, lead int, silentMS, gapMS int64) (stallEvent, bool) {
	if conns <= 0 || lead < stallLeadMin {
		w.idleSilent.Add(1)
		return stallEvent{}, false
	}
	if w.events.Load() >= stallMaxEvents {
		return stallEvent{}, false
	}
	n := int(w.events.Add(1))
	ev := stallEvent{N: n, At: now, SilentMS: silentMS, LeadBusy: lead, Conns: conns, EngineReqs: w.engineReqs.Load(), Kind: kind, GapMS: gapMS}
	if at := w.metricsAt.Load(); at != 0 {
		ev.MetricsAge = now.Sub(time.Unix(0, at))
	}
	return ev, true
}

// silentMS is the silence on the clock since the last busy tick (the tick count times the period before there was one).
func (w *stallWatch) silentMS(now time.Time) int64 {
	if w.lastBusy.IsZero() {
		return int64(w.silent) * stallTick.Milliseconds()
	}
	return now.Sub(w.lastBusy).Milliseconds()
}

func stallStamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z07:00") }

func (w *stallWatch) name(n int, kind string) string {
	return fmt.Sprintf("stall-%s-%d.%s.txt", w.column, n, kind)
}

// capture writes the three records of one event. Order matters: nothing here may wait on the Go runtime before the records that do not need it
// are on disk (the stall may be a stop-the-world, which the goroutine dump needs): thread snapshot A and the server.log line first, then the
// goroutine dump, then snapshot B.
func (w *stallWatch) capture(ev stallEvent) {
	s := w.sinks
	a := s.threads()
	stwN, stwText := s.pauses()
	files := "none"
	if w.dir != "" {
		files = w.name(ev.N, "threads") + "," + w.name(ev.N, "goroutines")
		hdr := fmt.Sprintf("# %s snapshot A at %s (kind=%s: no request completed for >= %d ms or the watchdog tick came that late; %d connections open)\n",
			strings.TrimSuffix(w.name(ev.N, "threads"), ".txt"), stallStamp(ev.At), ev.Kind, ev.SilentMS, ev.Conns)
		body := a + "\n# runtime stop-the-world pauses (runtime/metrics histograms; any pause of 100 ms or more is a stop that lasted):\n" + stwText
		if b := w.base.Load(); b != nil {
			body += fmt.Sprintf("\n# threads that used CPU between the 1 Hz baseline (taken %s, %d ms before A; stat fields only) and A, busiest first (ticks of 10 ms): for a late event this is the stall itself\n%s",
				stallStamp(b.at), ev.At.Sub(b.at).Milliseconds(), s.threadDiff(b.text, a))
		}
		if err := s.writeFile(w.name(ev.N, "threads"), []byte(hdr+body)); err != nil {
			s.logf("STALLWATCH event=%d write %s: %v", ev.N, w.name(ev.N, "threads"), err)
		}
	}
	s.logf("STALLWATCH event=%d t=%s kind=%s column=%s silent_ms=%d gap_ms=%d sched_gap_ms=%d lead_busy=%d/%d conns=%d engine_reqs=%d metrics_age_ms=%d stw_ge_100ms=%d dir=%q files=%s",
		ev.N, stallStamp(ev.At), ev.Kind, w.column, ev.SilentMS, ev.GapMS, ev.SchedGapMS, ev.LeadBusy, stallLeadTicks, ev.Conns, ev.EngineReqs, ev.MetricsAge.Milliseconds(), stwN, w.dir, files)
	w.captured.Add(1)
	if w.dir == "" {
		return
	}
	gname := w.name(ev.N, "goroutines")
	if err := s.writeFile(gname, []byte(fmt.Sprintf("# %s: goroutine profile (debug=2) STARTED at %s; if this is the only line, the dump did not return (a stop-the-world that does not finish)\n", gname, stallStamp(s.now())))); err == nil {
		var buf strings.Builder
		derr := s.goroutines(&buf)
		_ = s.appendFile(gname, []byte(buf.String()))
		_ = s.appendFile(gname, []byte(fmt.Sprintf("# DONE at %s err=%v\n", stallStamp(s.now()), derr)))
	}
	s.sleep(stallSampleB)
	b := s.threads()
	_ = s.appendFile(w.name(ev.N, "threads"), []byte(fmt.Sprintf("\n# snapshot B at %s (%d ms after the detection tick's reading)\n%s\n# A -> B: the threads that ran between the two, by CPU time used (ticks of 10 ms)\n%s",
		stallStamp(s.now()), stallSampleB.Milliseconds(), b, s.threadDiff(a, b))))
}

// stallDirFrom resolves the artifact folder: the override, else the folder of the file stdout points at, which must be server.log.
func stallDirFrom(getenv func(string) string, readlink func(string) (string, error)) (dir, why string) {
	if d := getenv(stallDirEnv); d != "" {
		return d, "env"
	}
	for _, fd := range []string{"/proc/self/fd/1", "/proc/self/fd/2"} {
		p, err := readlink(fd)
		if err != nil {
			continue
		}
		if filepath.Base(p) == "server.log" && filepath.IsAbs(p) {
			return filepath.Dir(p), fd
		}
	}
	return "", "stdout and stderr are not a server.log"
}

// stallColumn is the column name for file names: the SF column variable, restricted to [A-Za-z0-9._-].
func stallColumn(getenv func(string) string) string {
	c := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, getenv(stallColumnEnv))
	if c == "" {
		return "col"
	}
	return c
}

// stallExisting counts the events already captured for column in dir (the *.threads.txt files).
func stallExisting(dir, column string) int {
	if dir == "" {
		return 0
	}
	m, _ := filepath.Glob(filepath.Join(dir, "stall-"+column+"-*.threads.txt"))
	return len(m)
}

// startStallWatch arms the watchdog for srv. It never fails the server: a problem is logged and the process runs as celeris_j1x does.
func startStallWatch(srv *celeris.Server, getenv func(string) string) *stallWatch {
	dir, why := stallDirFrom(getenv, os.Readlink)
	col := stallColumn(getenv)
	w := newStallWatch(dir, col, stallExisting(dir, col), realStallSinks(dir))
	log.Printf("STALLWATCH at=start t=%s dir=%q (%s) column=%s threshold_ms=%d tick_ms=%d cap=%d existing=%d goos=%s", stallStamp(time.Now()), dir, why, col,
		stallSilenceTk*stallTick.Milliseconds(), stallTick.Milliseconds(), stallMaxEvents, w.events.Load(), runtime.GOOS)
	go w.sampleLoop(func() (int64, uint64, bool) {
		info := srv.EngineInfo()
		if info == nil {
			return 0, 0, false
		}
		return info.Metrics.ActiveConnections, info.Metrics.RequestCount, true
	})
	go w.run()
	return w
}

// sampleLoop publishes the engine's connection and request counts. A Metrics() that blocks leaves metricsAt behind; the event line carries its age.
func (w *stallWatch) sampleLoop(get func() (int64, uint64, bool)) {
	t := time.NewTicker(stallSampleEach)
	defer t.Stop()
	for range t.C {
		if c, r, ok := get(); ok {
			w.conns.Store(c)
			w.engineReqs.Store(r)
			w.metricsAt.Store(time.Now().UnixNano())
		}
	}
}

// run is the watchdog goroutine: tick, step, and on an event hand the capture to its own goroutine (the loop keeps ticking while a dump blocks).
func (w *stallWatch) run() {
	t := time.NewTicker(stallTick)
	defer t.Stop()
	k := 0
	// The value a Ticker delivers is the tick's SCHEDULED time (Go 1.23 and later: time.sendTime subtracts how late the send was), so after a stop it
	// can hide the stop: every instant used for a decision is time.Now() at receive, and the scheduled value is carried beside it (stepAt).
	for sched := range t.C {
		now := time.Now()
		k++
		if k%stallBaseEvery == 1 {
			w.base.Store(&stallBase{at: now, text: w.sinks.threadsLite()})
		}
		if ev, ok := w.stepAt(now, sched, w.conns.Load()); ok {
			go w.capture(ev)
		}
	}
}

// Summary is the shutdown line.
func (w *stallWatch) Summary() {
	if w == nil {
		return
	}
	log.Printf("STALLWATCH at=shutdown t=%s events=%d captured=%d idle_silences=%d", stallStamp(time.Now()), w.events.Load(), w.captured.Load(), w.idleSilent.Load())
}

func realStallSinks(dir string) stallSinks {
	return stallSinks{
		logf: log.Printf,
		writeFile: func(name string, data []byte) error {
			return os.WriteFile(filepath.Join(dir, name), data, 0o644)
		},
		appendFile: func(name string, data []byte) error {
			f, err := os.OpenFile(filepath.Join(dir, name), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = f.Write(data)
			return err
		},
		threads:     procThreads,
		threadsLite: procThreadsLite,
		pauses:      stwPauses,
		threadDiff:  procThreadDiff,
		goroutines:  goroutineProfile,
		sleep:       time.Sleep,
		now:         time.Now,
	}
}

// stallRegistrar registers GET and POST routes with their handler followed by the completion stamp of stallRoutes (identity when it is nil).
type stallRegistrar struct{ srv *celeris.Server }

func (r stallRegistrar) GET(path string, h celeris.HandlerFunc) { r.srv.GET(path, stallRoutes.Wrap(h)) }
func (r stallRegistrar) POST(path string, h celeris.HandlerFunc) {
	r.srv.POST(path, stallRoutes.Wrap(h))
}
