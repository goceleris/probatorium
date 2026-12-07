package main

// WINDOW COUNTERS (throwaway lane ab/prof2-ws-*, not for merge; evidence CUT/PROF2-LANE-BUILD-20261202.md).
//
// This file, counters_linux.go, counters_other.go, cpuprofile.go and the two test files are byte-identical in servers/celeris and servers/celeris_v1511
// (servers/prof_arms_test.go pins it), so the two binaries count themselves with the very same code.
//
// OFF unless PROBATORIUM_CELERIS_COUNTERS=1 (the column's own SUTEnv, set by servers/prof_arms.go on EVERY column of the lane, the plain ones too). It is read once
// at process start into ctrEnabled; when off nothing here runs: no goroutine, no read, no output.
//
// When on, cpuprofile.go's window (armed at the first /ws upgrade, opened profDelay = 10 s later, closed profWindow = 25 s after that or by SIGTERM) takes TWO
// snapshots of the process, one at the window start and one at its end, and prints ONE line (log.Printf, so into server.log) after the end snapshot:
//
//	[prof-probe] counters prof=<0|1> reason=<timer|signal> start_unixnano=<n> stop_unixnano=<n> elapsed=<go duration> <name>=<start>><end> ...
//
// every quantity as "<value at the start>><value at the end>" (the reader takes the difference; n/a where the source is missing, e.g. /proc on another OS):
//
//	from /proc/self/io (process-wide):      syscr syscw rchar wchar
//	  syscr/syscw count read(2)/readv(2) and write(2)/writev(2) calls (every call, an EAGAIN read too, an eventfd/timerfd wake-up read too); rchar/wchar the bytes asked
//	  to be moved by those calls. They do NOT count epoll_wait, futex, recv/send, io_uring_enter (an io_uring engine reads and writes through the ring: its syscr/syscw
//	  stay about 0), so "more epoll_wait calls" shows only indirectly, as sleeps and wakes (nvcsw).
//	from getrusage(RUSAGE_SELF) (all threads): utime_ns stime_ns nvcsw nivcsw minflt majflt
//	  utime/stime are the kernel's tick-sampled split of the exact total CPU time; nvcsw = voluntary context switches (a thread that went to sleep: a blocking epoll_wait,
//	  a futex park), nivcsw = involuntary (preempted).
//	from runtime/metrics (the Go runtime's own numbers):   gor (/sched/goroutines, instant values), gc_cycles (/gc/cycles/total), and in CPU seconds the estimates
//	  cpu_user_s cpu_gc_s cpu_idle_s cpu_scavenge_s cpu_total_s (/cpu/classes/*: Go scheduler P-time, an estimate, not OS CPU time; compare only with one another).
//
// The snapshot is taken immediately before pprof.StartCPUProfile (start) and immediately before pprof.StopCPUProfile (end), before any log line or the profile block is
// written, so neither the base64 block (30-140 KB of wchar) nor the stop's own cost is inside the window. Every column prints the same "start" line inside the window.

import (
	"fmt"
	"os"
	"runtime/metrics"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	ctrEnv = "PROBATORIUM_CELERIS_COUNTERS"
	// ctrNA marks a value that could not be read.
	ctrNA = int64(-1)
)

var ctrEnabled = os.Getenv(ctrEnv) == "1"

// ctrIOKeys are the /proc/self/io entries printed, in this order.
var ctrIOKeys = [...]string{"syscr", "syscw", "rchar", "wchar"}

// ctrMetrics are the runtime/metrics names printed, each under its key; isInt marks a count (printed as an integer), the others are cpu-seconds floats.
var ctrMetrics = [...]struct {
	key, name string
	isInt     bool
}{
	{"gor", "/sched/goroutines:goroutines", true},
	{"gc_cycles", "/gc/cycles/total:gc-cycles", true},
	{"cpu_user_s", "/cpu/classes/user:cpu-seconds", false},
	{"cpu_gc_s", "/cpu/classes/gc/total:cpu-seconds", false},
	{"cpu_idle_s", "/cpu/classes/idle:cpu-seconds", false},
	{"cpu_scavenge_s", "/cpu/classes/scavenge/total:cpu-seconds", false},
	{"cpu_total_s", "/cpu/classes/total:cpu-seconds", false},
}

// ctrSnap is one snapshot. Integer quantities are ctrNA when unreadable; metOK says whether a runtime metric is there.
type ctrSnap struct {
	at    time.Time
	io    [len(ctrIOKeys)]int64
	ru    [6]int64 // utime_ns stime_ns nvcsw nivcsw minflt majflt
	ruOK  bool
	met   [len(ctrMetrics)]float64
	metOK [len(ctrMetrics)]bool
}

var ctrRUKeys = [...]string{"utime_ns", "stime_ns", "nvcsw", "nivcsw", "minflt", "majflt"}

// ctrParseIO reads the text of /proc/self/io; a key that is absent stays ctrNA.
func ctrParseIO(text string) (v [len(ctrIOKeys)]int64) {
	for i := range v {
		v[i] = ctrNA
	}
	for _, ln := range strings.Split(text, "\n") {
		k, val, ok := strings.Cut(ln, ":")
		if !ok {
			continue
		}
		for i, want := range ctrIOKeys {
			if strings.TrimSpace(k) == want {
				if n, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64); err == nil {
					v[i] = n
				}
			}
		}
	}
	return v
}

func tvNanos(sec, usec int64) int64 { return sec*1e9 + usec*1e3 }

// ctrTake takes a snapshot of the whole process.
func ctrTake() ctrSnap {
	var s ctrSnap
	s.at = time.Now()
	s.io = ctrParseIO("")
	if b, err := os.ReadFile("/proc/self/io"); err == nil {
		s.io = ctrParseIO(string(b))
	}
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err == nil {
		s.ruOK = true
		s.ru = [6]int64{tvNanos(int64(ru.Utime.Sec), int64(ru.Utime.Usec)), tvNanos(int64(ru.Stime.Sec), int64(ru.Stime.Usec)),
			int64(ru.Nvcsw), int64(ru.Nivcsw), int64(ru.Minflt), int64(ru.Majflt)}
	}
	samples := make([]metrics.Sample, 0, len(ctrMetrics))
	idx := make([]int, 0, len(ctrMetrics))
	known := ctrKnownMetrics()
	for i, m := range ctrMetrics {
		if known[m.name] {
			samples = append(samples, metrics.Sample{Name: m.name})
			idx = append(idx, i)
		}
	}
	metrics.Read(samples)
	for j, sm := range samples {
		switch sm.Value.Kind() {
		case metrics.KindUint64:
			s.met[idx[j]], s.metOK[idx[j]] = float64(sm.Value.Uint64()), true
		case metrics.KindFloat64:
			s.met[idx[j]], s.metOK[idx[j]] = sm.Value.Float64(), true
		}
	}
	return s
}

// ctrKnownMetrics is the set of metric names this Go runtime has (a name it lacks prints n/a instead of failing).
func ctrKnownMetrics() map[string]bool {
	m := map[string]bool{}
	for _, d := range metrics.All() {
		m[d.Name] = true
	}
	return m
}

func ctrPair(a, b int64) string {
	if a == ctrNA || b == ctrNA {
		return "n/a"
	}
	return strconv.FormatInt(a, 10) + ">" + strconv.FormatInt(b, 10)
}

func ctrPairF(a, b float64, ok, isInt bool) string {
	if !ok {
		return "n/a"
	}
	if isInt {
		return strconv.FormatInt(int64(a), 10) + ">" + strconv.FormatInt(int64(b), 10)
	}
	return strconv.FormatFloat(a, 'f', 6, 64) + ">" + strconv.FormatFloat(b, 'f', 6, 64)
}

// ctrLine is the "[prof-probe] counters ..." line (without the log prefix) of a window c0..c1.
func ctrLine(prof bool, reason string, c0, c1 ctrSnap) string {
	var b strings.Builder
	p := 0
	if prof {
		p = 1
	}
	fmt.Fprintf(&b, "[prof-probe] counters prof=%d reason=%s start_unixnano=%d stop_unixnano=%d elapsed=%s", p, reason, c0.at.UnixNano(), c1.at.UnixNano(), c1.at.Sub(c0.at).Round(time.Millisecond))
	for i, k := range ctrIOKeys {
		fmt.Fprintf(&b, " %s=%s", k, ctrPair(c0.io[i], c1.io[i]))
	}
	for i, k := range ctrRUKeys {
		if c0.ruOK && c1.ruOK {
			fmt.Fprintf(&b, " %s=%s", k, ctrPair(c0.ru[i], c1.ru[i]))
		} else {
			fmt.Fprintf(&b, " %s=n/a", k)
		}
	}
	for i, m := range ctrMetrics {
		fmt.Fprintf(&b, " %s=%s", m.key, ctrPairF(c0.met[i], c1.met[i], c0.metOK[i] && c1.metOK[i], m.isInt))
	}
	return b.String()
}
