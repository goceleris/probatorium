//go:build linux

package main

import (
	"fmt"
	"syscall"
)

// narrowCallingThread sets the calling thread's CPU mask to set and returns the thread id and the mask the kernel then reports.
func narrowCallingThread(set map[int]bool) (int, map[int]bool, error) {
	tid := syscall.Gettid()
	want := maskOf(set)
	if err := setThreadAffinity(tid, &want); err != nil {
		return tid, nil, fmt.Errorf("sched_setaffinity(%d, %s): %w", tid, formatCPUs(set), err)
	}
	have, err := getThreadAffinity(tid)
	if err != nil {
		return tid, nil, fmt.Errorf("sched_getaffinity(%d): %w", tid, err)
	}
	return tid, have.cpus(), nil
}
