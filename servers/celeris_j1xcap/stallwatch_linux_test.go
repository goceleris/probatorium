//go:build linux

package main

import (
	"strings"
	"testing"
)

func TestProcThreadsOfThisProcess(t *testing.T) {
	a := procThreads()
	if !strings.HasPrefix(a, threadsHeader) || len(parseThreadsText(a)) == 0 {
		t.Fatalf("snapshot %q", a)
	}
	ts := readTasks(true)
	if len(ts) == 0 || ts[0].Comm == "" {
		t.Fatalf("tasks %+v", ts)
	}
}

func TestProcThreadsLiteIsStatOnly(t *testing.T) {
	l := procThreadsLite()
	m := parseThreadsText(l)
	if len(m) == 0 {
		t.Fatalf("lite snapshot %q", l)
	}
	for _, r := range m {
		if r.Wchan != "-" || r.Syscall != "-" {
			t.Fatalf("lite row reads more than stat: %+v", r)
		}
	}
}
