//go:build !linux

package main

import "errors"

// sampleLoopConns reads /proc: Linux only (the bench hosts).
func sampleLoopConns(int) ([]int, error) { return nil, errors.New("per-loop counts need Linux /proc") }
