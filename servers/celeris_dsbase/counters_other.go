//go:build !linux

package main

// Non-Linux half of the window counters (see counters.go; byte-identical in servers/celeris and servers/celeris_v1511): SO_BUSY_POLL is a Linux socket option.

func ctrBusyPollReadback() string { return "n/a" }
