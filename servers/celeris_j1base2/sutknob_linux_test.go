//go:build linux

package main

import (
	"runtime"
	"sort"
	"sync"
	"syscall"
	"testing"
)

// lockedThreads starts n goroutines that each lock an OS thread and wait on stop, so the process has at least n more threads.
func lockedThreads(n int, stop chan struct{}, pin func()) *sync.WaitGroup {
	var ready, done sync.WaitGroup
	ready.Add(n)
	done.Add(n)
	for range n {
		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			if pin != nil {
				pin()
			}
			ready.Done()
			<-stop
			done.Done()
		}()
	}
	ready.Wait()
	return &done
}

// TestSUTCPUsMaskOnAllThreads applies a mask that leaves one allowed CPU out to every thread of this process, starts more threads
// after it (they must inherit it), pins one thread to a single CPU of the set (a loop's pattern: a subset, not bad), and asserts that
// the check finds every thread inside the set. It then restores the full mask and asserts the check now finds threads outside it.
func TestSUTCPUsMaskOnAllThreads(t *testing.T) {
	full, err := getThreadAffinity(0)
	if err != nil {
		t.Fatal(err)
	}
	allowed := full.cpus()
	if len(allowed) < 2 {
		t.Skip("needs at least 2 allowed CPUs")
	}
	cpus := make([]int, 0, len(allowed))
	for c := range allowed {
		cpus = append(cpus, c)
	}
	sort.Ints(cpus)
	left := cpus[len(cpus)-1]
	set := map[int]bool{}
	for _, c := range cpus[:len(cpus)-1] {
		set[c] = true
	}
	restore := func() {
		tids, _ := listThreads()
		for _, tid := range tids {
			_ = setThreadAffinity(tid, &full)
		}
	}
	defer restore()

	stop := make(chan struct{})
	before := lockedThreads(6, stop, nil)

	threads, changed, passes, err := applyAffinityAllThreads(set)
	if err != nil {
		t.Fatal(err)
	}
	if changed == 0 || threads < 7 {
		t.Fatalf("apply: threads %d changed %d passes %d", threads, changed, passes)
	}

	after := lockedThreads(6, stop, nil)
	first := cpus[0]
	pinned := lockedThreads(1, stop, func() {
		m := maskOf(map[int]bool{first: true})
		if err := setThreadAffinity(0, &m); err != nil {
			t.Errorf("pin: %v", err)
		}
	})

	res, err := checkAffinityAllThreads(set)
	if err != nil {
		t.Fatal(err)
	}
	if res.bad != 0 {
		t.Fatalf("%d of %d threads outside %s after the apply (left out: CPU %d)", res.bad, res.threads, formatCPUs(set), left)
	}
	if res.threads < 13 || res.single < 1 || !res.singleCPUs[first] {
		t.Fatalf("check: threads %d single %d single CPUs %s", res.threads, res.single, formatCPUs(res.singleCPUs))
	}
	if res.union[left] {
		t.Fatalf("CPU %d (left out) is in some thread's mask", left)
	}
	t.Logf("apply: %d threads, %d set, %d passes; check: %d threads, %d single (%s), union %s", threads, changed, passes, res.threads, res.single, res.singleCounts, formatCPUs(res.union))

	restore()
	res2, err := checkAffinityAllThreads(set)
	if err != nil {
		t.Fatal(err)
	}
	if res2.bad == 0 {
		t.Fatalf("after the restore the check finds no thread outside %s", formatCPUs(set))
	}
	close(stop)
	before.Wait()
	after.Wait()
	pinned.Wait()
}

// TestSetThreadAffinityRejectsEmpty is the kernel's answer to an empty mask: EINVAL, so a bad set can never silently unpin.
func TestSetThreadAffinityRejectsEmpty(t *testing.T) {
	var m cpuMask
	if err := setThreadAffinity(0, &m); err != syscall.EINVAL {
		t.Fatalf("empty mask: %v, want EINVAL", err)
	}
}
