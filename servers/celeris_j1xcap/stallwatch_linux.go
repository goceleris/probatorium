//go:build linux

package main

// The procfs reads of the stall watchdog (stallwatch.go): every thread of this process, one snapshot.

import (
	"os"
	"sort"
	"strings"
)

func readTrim(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return "?"
	}
	return strings.TrimSpace(string(b))
}

// readTasks reads every thread of this process.
func readTasks() []taskStat {
	ents, err := os.ReadDir("/proc/self/task")
	if err != nil {
		return nil
	}
	var out []taskStat
	for _, e := range ents {
		base := "/proc/self/task/" + e.Name() + "/"
		b, err := os.ReadFile(base + "stat")
		if err != nil {
			continue // the thread ended
		}
		t, err := parseTaskStat(string(b))
		if err != nil {
			continue
		}
		if st, err := os.ReadFile(base + "status"); err == nil {
			t.Vol, t.Invol = parseStatusSwitches(string(st))
		}
		t.Wchan = readTrim(base + "wchan")
		t.Syscall = readTrim(base + "syscall")
		if t.State == 'R' || t.State == 'D' {
			t.Stack = readTrim(base + "stack") // needs root; "?" otherwise
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Tid < out[j].Tid })
	return out
}

// procThreads is the snapshot text.
func procThreads() string { return formatTasks(readTasks()) }
