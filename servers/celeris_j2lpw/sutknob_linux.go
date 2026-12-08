//go:build linux

package main

// JOB 2 cause lane: the thread-affinity side of PROBATORIUM_SUT_CPUS (see sutknob.go). Raw sched_setaffinity/sched_getaffinity on
// each thread id of /proc/self/task, with a 1024-CPU mask, so the module needs no new dependency.

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

const sutMaxCPUs = 1024

type cpuMask [sutMaxCPUs / 64]uint64

func maskOf(set map[int]bool) cpuMask {
	var m cpuMask
	for c := range set {
		m[c/64] |= 1 << (uint(c) % 64)
	}
	return m
}

func (m *cpuMask) cpus() map[int]bool {
	out := map[int]bool{}
	for i, w := range m {
		for b := 0; b < 64; b++ {
			if w&(1<<uint(b)) != 0 {
				out[i*64+b] = true
			}
		}
	}
	return out
}

func setThreadAffinity(tid int, m *cpuMask) error {
	_, _, e := syscall.RawSyscall(syscall.SYS_SCHED_SETAFFINITY, uintptr(tid), unsafe.Sizeof(*m), uintptr(unsafe.Pointer(m)))
	if e != 0 {
		return e
	}
	return nil
}

func getThreadAffinity(tid int) (cpuMask, error) {
	var m cpuMask
	_, _, e := syscall.RawSyscall(syscall.SYS_SCHED_GETAFFINITY, uintptr(tid), unsafe.Sizeof(m), uintptr(unsafe.Pointer(&m)))
	if e != 0 {
		return m, e
	}
	return m, nil
}

func listThreads() ([]int, error) {
	ents, err := os.ReadDir("/proc/self/task")
	if err != nil {
		return nil, err
	}
	tids := make([]int, 0, len(ents))
	for _, e := range ents {
		if tid, err := strconv.Atoi(e.Name()); err == nil {
			tids = append(tids, tid)
		}
	}
	return tids, nil
}

// applyAffinityAllThreads sets set on every thread, pass after pass, until one pass finds every thread already on exactly set (a thread
// created during a pass by a thread not yet masked would otherwise keep the old mask). A thread that exits meanwhile (ESRCH) is skipped.
func applyAffinityAllThreads(set map[int]bool) (threads, changed, passes int, err error) {
	want := maskOf(set)
	for passes = 1; passes <= 50; passes++ {
		tids, err := listThreads()
		if err != nil {
			return 0, changed, passes, err
		}
		setThisPass := 0
		for _, tid := range tids {
			have, err := getThreadAffinity(tid)
			if errors.Is(err, syscall.ESRCH) {
				continue
			}
			if err != nil {
				return len(tids), changed, passes, fmt.Errorf("sched_getaffinity(%d): %w", tid, err)
			}
			if have == want {
				continue
			}
			if err := setThreadAffinity(tid, &want); err != nil {
				if errors.Is(err, syscall.ESRCH) {
					continue
				}
				return len(tids), changed, passes, fmt.Errorf("sched_setaffinity(%d, %s): %w", tid, formatCPUs(set), err)
			}
			setThisPass++
			changed++
		}
		if setThisPass == 0 {
			return len(tids), changed, passes, nil
		}
	}
	return 0, changed, passes, fmt.Errorf("threads still outside %s after 50 passes", formatCPUs(set))
}

// checkAffinityAllThreads reads every thread's mask. A thread is bad when set is not nil and its mask has a CPU outside set.
func checkAffinityAllThreads(set map[int]bool) (affinityCheck, error) {
	res := affinityCheck{singleCPUs: map[int]bool{}, union: map[int]bool{}}
	tids, err := listThreads()
	if err != nil {
		return res, err
	}
	counts := map[int]int{}
	for _, tid := range tids {
		m, err := getThreadAffinity(tid)
		if errors.Is(err, syscall.ESRCH) {
			continue
		}
		if err != nil {
			return res, fmt.Errorf("sched_getaffinity(%d): %w", tid, err)
		}
		res.threads++
		cpus := m.cpus()
		outside := false
		for c := range cpus {
			res.union[c] = true
			if set != nil && !set[c] {
				outside = true
			}
		}
		if outside {
			res.bad++
		}
		if len(cpus) == 1 {
			res.single++
			for c := range cpus {
				res.singleCPUs[c] = true
				counts[c]++
			}
		}
	}
	keys := make([]int, 0, len(counts))
	for c := range counts {
		keys = append(keys, c)
	}
	sort.Ints(keys)
	parts := make([]string, 0, len(keys))
	for _, c := range keys {
		parts = append(parts, strconv.Itoa(c)+":"+strconv.Itoa(counts[c]))
	}
	res.singleCounts = strings.Join(parts, "+")
	if res.singleCounts == "" {
		res.singleCounts = "none"
	}
	return res, nil
}
