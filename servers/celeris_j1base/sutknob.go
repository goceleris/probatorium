package main

// JOB 2 cause lane knobs (throwaway branch ab/job2cause-*, not for merge). Identical in every servers/celeris_j2* module of the lane.
//
//	PROBATORIUM_SUT_CPUS               a CPU list ("0-1+6-11"; '+', '.' or ',' separate the parts, a-b is a range). At the very start of
//	                                   main(), before celeris starts, every thread in /proc/self/task gets that affinity (threads Go
//	                                   creates later inherit it). Unset or empty: nothing is changed. The column env cannot carry a
//	                                   comma (probatorium's SUT env charset), hence '+'.
//	GOMAXPROCS                         must be set too when PROBATORIUM_SUT_CPUS is: Go re-reads the affinity count once a second and
//	                                   would lower GOMAXPROCS to the masked count mid-run (runtime sysmonUpdateGOMAXPROCS); an explicit
//	                                   GOMAXPROCS turns that off. The knob refuses to start otherwise.
//	PROBATORIUM_SUT_DRIVERS_NOENGINE=1 the postgres, redis and memcached handles are opened WITHOUT WithEngine(srv) (driver_handlers.go).
//
// Every column logs, with or without a knob, three SUTKNOB lines: at=start, at=after-start (5 s after start, once the loops run) and
// at=shutdown (on the signal, before Shutdown). The checks only READ the masks, never set them: a loop thread pinned to one CPU of the
// set is a subset and is fine. Each check line gives the threads seen, how many are outside the set (bad=), the CPUs of the threads
// pinned to exactly one CPU (the event loops: loop_cpus=, single=) and runtime.GOMAXPROCS(0).

import (
	"fmt"
	"log"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	sutCPUsEnv       = "PROBATORIUM_SUT_CPUS"
	sutDriversNoEnv  = "PROBATORIUM_SUT_DRIVERS_NOENGINE"
	sutKnobLogPrefix = "SUTKNOB"
)

// sutCPUSet is the parsed PROBATORIUM_SUT_CPUS; nil when unset.
var sutCPUSet map[int]bool

// parseCPUList parses "0-1+6-11" (separators '+', '.', ','). Empty gives nil, nil.
func parseCPUList(raw string) (map[int]bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	set := map[int]bool{}
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == '+' || r == '.' || r == ',' }) {
		lo, hi, isRange := strings.Cut(part, "-")
		a, err := strconv.Atoi(lo)
		if err != nil || a < 0 {
			return nil, fmt.Errorf("%s=%q: bad CPU %q", sutCPUsEnv, raw, part)
		}
		b := a
		if isRange {
			b, err = strconv.Atoi(hi)
			if err != nil || b < a {
				return nil, fmt.Errorf("%s=%q: bad range %q", sutCPUsEnv, raw, part)
			}
		}
		if b >= sutMaxCPUs {
			return nil, fmt.Errorf("%s=%q: CPU %d above %d", sutCPUsEnv, raw, b, sutMaxCPUs-1)
		}
		for c := a; c <= b; c++ {
			set[c] = true
		}
	}
	if len(set) == 0 {
		return nil, fmt.Errorf("%s=%q: no CPU", sutCPUsEnv, raw)
	}
	return set, nil
}

// formatCPUs renders a set the way the kernel does ("0-1,6-11").
func formatCPUs(set map[int]bool) string {
	if len(set) == 0 {
		return "none"
	}
	cpus := make([]int, 0, len(set))
	for c := range set {
		cpus = append(cpus, c)
	}
	sort.Ints(cpus)
	var parts []string
	for i := 0; i < len(cpus); {
		j := i
		for j+1 < len(cpus) && cpus[j+1] == cpus[j]+1 {
			j++
		}
		if j == i {
			parts = append(parts, strconv.Itoa(cpus[i]))
		} else {
			parts = append(parts, strconv.Itoa(cpus[i])+"-"+strconv.Itoa(cpus[j]))
		}
		i = j + 1
	}
	return strings.Join(parts, ",")
}

// sutKnobConfig parses PROBATORIUM_SUT_CPUS and refuses a mask without an explicit GOMAXPROCS.
func sutKnobConfig(getenv func(string) string) (map[int]bool, error) {
	set, err := parseCPUList(getenv(sutCPUsEnv))
	if err != nil {
		return nil, err
	}
	if set != nil && strings.TrimSpace(getenv("GOMAXPROCS")) == "" {
		return nil, fmt.Errorf("%s is set but GOMAXPROCS is not: Go would lower GOMAXPROCS to the masked CPU count within a second; set GOMAXPROCS explicitly", sutCPUsEnv)
	}
	return set, nil
}

// sutKnobStart runs first in main(). It applies PROBATORIUM_SUT_CPUS (if set) to every thread and logs the at=start line.
func sutKnobStart(getenv func(string) string) {
	set, err := sutKnobConfig(getenv)
	if err != nil {
		log.Fatalf("celeris: %v", err)
	}
	gmpEnv := getenv("GOMAXPROCS")
	threads, changed, passes := 0, 0, 0
	if set != nil {
		threads, changed, passes, err = applyAffinityAllThreads(set)
		if err != nil {
			log.Fatalf("celeris: %s: %v", sutCPUsEnv, err)
		}
		sutCPUSet = set
	}
	log.Printf("%s at=start cpus_env=%q mask=%s threads=%d set=%d passes=%d gomaxprocs=%d numcpu=%d gomaxprocs_env=%q drivers_noengine=%q",
		sutKnobLogPrefix, getenv(sutCPUsEnv), formatCPUs(set), threads, changed, passes, runtime.GOMAXPROCS(0), runtime.NumCPU(), gmpEnv, getenv(sutDriversNoEnv))

	sutIRQLog("start") // Job 1 gate lane, round 2 (sutirq.go): the interrupt map, when PROBATORIUM_SUT_IRQMAP is set
}

// sutKnobCheck reads every thread's mask (never sets it) and logs one line. It reports the number of threads outside the set.
func sutKnobCheck(at string) int {
	sutIRQLog(at) // Job 1 gate lane, round 2 (sutirq.go): the interrupt map, when PROBATORIUM_SUT_IRQMAP is set
	res, err := checkAffinityAllThreads(sutCPUSet)
	if err != nil {
		log.Printf("%s at=%s error=%q gomaxprocs=%d", sutKnobLogPrefix, at, err.Error(), runtime.GOMAXPROCS(0))
		return -1
	}
	log.Printf("%s at=%s threads=%d ok=%d bad=%d single=%d loop_cpus=%s single_cpu_counts=%s union=%s gomaxprocs=%d",
		sutKnobLogPrefix, at, res.threads, res.threads-res.bad, res.bad, res.single, formatCPUs(res.singleCPUs), res.singleCounts, formatCPUs(res.union), runtime.GOMAXPROCS(0))
	return res.bad
}

// sutKnobAfterStart schedules the at=after-start check.
func sutKnobAfterStart() {
	time.AfterFunc(5*time.Second, func() { sutKnobCheck("after-start") })
}

// sutDriversNoEngine reports PROBATORIUM_SUT_DRIVERS_NOENGINE=1.
func sutDriversNoEngine() bool { return strings.TrimSpace(os.Getenv(sutDriversNoEnv)) == "1" }

type affinityCheck struct {
	threads      int
	bad          int
	single       int
	singleCPUs   map[int]bool
	singleCounts string // "cpu:threads" for the single-CPU threads, sorted by CPU
	union        map[int]bool
}
