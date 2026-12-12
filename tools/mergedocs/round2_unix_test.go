//go:build unix

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func signalScratchTest(t *testing.T, name string) {
	sig := map[string]syscall.Signal{"SIGINT": syscall.SIGINT, "SIGTERM": syscall.SIGTERM}[name]
	tmp := filepath.Join(t.TempDir(), ".mergedocs-out-1")
	must(t, os.MkdirAll(filepath.Join(tmp, "sub"), 0o755))
	must(t, os.WriteFile(filepath.Join(tmp, "results.json"), []byte("partial"), 0o644))
	got := make(chan int, 1)
	old := exitFn
	exitFn = func(c int) { got <- c }
	defer func() { exitFn = old }()
	stop := removeOnSignal(tmp)
	defer stop()
	must(t, syscall.Kill(os.Getpid(), sig))
	select {
	case c := <-got:
		want := map[string]int{"SIGINT": 130, "SIGTERM": 143}[name]
		if c != want {
			t.Fatalf("exit code %d, want %d", c, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the signal was not handled")
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatalf("scratch directory still there: %v", err)
	}
}
