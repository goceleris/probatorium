//go:build !linux

package main

// Off Linux there is no /proc/self/task: the thread records say so; the goroutine profile still works.
func procThreads() string     { return "# no /proc/self/task on this OS\n" }
func procThreadsLite() string { return "# no /proc/self/task on this OS\n" }
