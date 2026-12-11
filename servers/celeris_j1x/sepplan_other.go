//go:build !linux

package main

import "errors"

// narrowCallingThread: PROBATORIUM_SEP_PLAN_CPUS is Linux-only; elsewhere setting it fails at start.
func narrowCallingThread(map[int]bool) (int, map[int]bool, error) {
	return 0, nil, errors.New("thread affinity is supported on linux only")
}
