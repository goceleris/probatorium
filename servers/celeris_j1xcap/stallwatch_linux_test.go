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
	ts := readTasks()
	if len(ts) == 0 || ts[0].Comm == "" {
		t.Fatalf("tasks %+v", ts)
	}
}
