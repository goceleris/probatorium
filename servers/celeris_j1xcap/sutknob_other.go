//go:build !linux

package main

// JOB 2 cause lane: PROBATORIUM_SUT_CPUS is Linux-only (the bench host is Linux); elsewhere setting it fails at start.

import "errors"

const sutMaxCPUs = 1024

func applyAffinityAllThreads(map[int]bool) (int, int, int, error) {
	return 0, 0, 0, errors.New("thread affinity is supported on linux only")
}

func checkAffinityAllThreads(map[int]bool) (affinityCheck, error) {
	return affinityCheck{singleCPUs: map[int]bool{}, union: map[int]bool{}, singleCounts: "none"}, nil
}
