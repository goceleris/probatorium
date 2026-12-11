package main

// SEP1581 lane (11 Dec 2026; throwaway branch ab/sep1581-20261211, not for merge): place the event loops on chosen CPUs WITHOUT
// confining the rest of the process.
//
//	PROBATORIUM_SEP_PLAN_CPUS  a CPU list ("0-5+10-11", as PROBATORIUM_SUT_CPUS writes it). Unset or empty: nothing happens.
//
// celeris plans its loops from the affinity mask of the THREAD THAT CALLS Listen (internal/platform/cpuplan_linux.go, PlanWorkerCPUs:
// sched_getaffinity(0)). main() calls srv.Start() on the main goroutine, and Start calls Listen on that goroutine. So init() locks the
// main goroutine to its thread (an init() that calls runtime.LockOSThread makes main() run on that thread) and narrows that ONE thread:
// the plan puts the loops on the listed CPUs, each loop then pins its own thread, and every other thread (handlers, drivers, GC) keeps
// the process's CPUs. LockOSThread comes BEFORE the mask: it starts Go's template thread while this thread still has the full mask, and
// every thread the locked main goroutine needs later is cloned by the template thread, so none inherits the narrow mask.
//
// This is NOT PROBATORIUM_SUT_CPUS, which masks every thread; setting both refuses to start. PROBATORIUM_CELERIS_WORKERS must equal the
// number of listed CPUs (one loop per CPU: fewer would leave CPUs out, more would double up), and GOMAXPROCS must be explicit.
// The proof is in server.log: the SEPPLAN line, then SUTKNOB at=after-start with single=<n> loop_cpus=<the list> union=<all CPUs>.

import (
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"
)

const (
	sepPlanEnv       = "PROBATORIUM_SEP_PLAN_CPUS"
	sepPlanLogPrefix = "SEPPLAN"
)

// sepPlanConfig parses the switch; nil, nil when unset. It refuses the shapes that would not be "one loop on each listed CPU".
func sepPlanConfig(getenv func(string) string) (map[int]bool, error) {
	raw := strings.TrimSpace(getenv(sepPlanEnv))
	if raw == "" {
		return nil, nil
	}
	set, err := parseCPUList(raw)
	if err != nil {
		return nil, fmt.Errorf("%s=%q: %w", sepPlanEnv, raw, err)
	}
	if strings.TrimSpace(getenv(sutCPUsEnv)) != "" {
		return nil, fmt.Errorf("%s and %s are both set: the process mask would confine what %s leaves free", sepPlanEnv, sutCPUsEnv, sepPlanEnv)
	}
	if strings.TrimSpace(getenv("GOMAXPROCS")) == "" {
		return nil, fmt.Errorf("%s is set but GOMAXPROCS is not", sepPlanEnv)
	}
	workers, err := workersFromEnv(getenv)
	if err != nil {
		return nil, err
	}
	if workers != len(set) {
		return nil, fmt.Errorf("%s lists %d CPUs but %s gives %d loops: they must be equal", sepPlanEnv, len(set), workersEnv, workers)
	}
	return set, nil
}

// sepPlanApply locks the calling goroutine to its thread, then narrows that thread, and checks the kernel's answer. It never unlocks.
func sepPlanApply(set map[int]bool, lock func(), narrow func(map[int]bool) (int, map[int]bool, error)) (int, error) {
	lock()
	tid, got, err := narrow(set)
	if err != nil {
		return tid, err
	}
	if formatCPUs(got) != formatCPUs(set) {
		return tid, fmt.Errorf("the thread's mask is %s after setting %s", formatCPUs(got), formatCPUs(set))
	}
	return tid, nil
}

func init() {
	set, err := sepPlanConfig(os.Getenv)
	if err != nil {
		log.Fatalf("celeris: %v", err)
	}
	if set == nil {
		return
	}
	tid, err := sepPlanApply(set, runtime.LockOSThread, narrowCallingThread)
	if err != nil {
		log.Fatalf("celeris: %s: %v", sepPlanEnv, err)
	}
	log.Printf("%s at=init tid=%d thread_cpus=%s workers_env=%q gomaxprocs=%d numcpu=%d (this one thread plans the loops; no other thread is masked)",
		sepPlanLogPrefix, tid, formatCPUs(set), os.Getenv(workersEnv), runtime.GOMAXPROCS(0), runtime.NumCPU())
}
