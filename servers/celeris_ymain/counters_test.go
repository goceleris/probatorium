package main

import (
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestCtrParseIO(t *testing.T) {
	v := ctrParseIO("rchar: 1000\nwchar: 2000\nsyscr: 30\nsyscw: 40\nread_bytes: 5\nwrite_bytes: 6\ncancelled_write_bytes: 0\n")
	if v != [4]int64{30, 40, 1000, 2000} { // order of ctrIOKeys: syscr syscw rchar wchar
		t.Errorf("parsed %v", v)
	}
	if v := ctrParseIO(""); v != [4]int64{ctrNA, ctrNA, ctrNA, ctrNA} {
		t.Errorf("empty text parsed to %v, want all n/a", v)
	}
	if v := ctrParseIO("syscr: x\nwchar: 7\n"); v != [4]int64{ctrNA, ctrNA, ctrNA, 7} {
		t.Errorf("partial text parsed to %v", v)
	}
}

func TestCtrLineFormat(t *testing.T) {
	t0 := time.Unix(1000, 0)
	c0 := ctrSnap{at: t0, io: [4]int64{10, 20, 300, 400}, ru: [6]int64{1_000_000_000, 500_000_000, 5, 1, 100, 0}, ruOK: true}
	c1 := ctrSnap{at: t0.Add(25 * time.Second), io: [4]int64{110, 2020, 5300, 90400}, ru: [6]int64{9_000_000_000, 3_500_000_000, 905, 21, 150, 0}, ruOK: true}
	c0.met[0], c1.met[0], c0.metOK[0], c1.metOK[0] = 12, 140, true, true // gor
	c0.met[2], c1.met[2], c0.metOK[2], c1.metOK[2] = 1.5, 10.25, true, true
	l := ctrLine(true, "timer", c0, c1)
	for _, want := range []string{"[prof-probe] counters prof=1 reason=timer start_unixnano=1000000000000 stop_unixnano=1025000000000 elapsed=25s ", " syscr=10>110 ", " syscw=20>2020 ", " rchar=300>5300 ", " wchar=400>90400 ",
		" utime_ns=1000000000>9000000000 ", " stime_ns=500000000>3500000000 ", " nvcsw=5>905 ", " nivcsw=1>21 ", " minflt=100>150 ", " majflt=0>0 ", " gor=12>140 ", " cpu_user_s=1.500000>10.250000 ", " gc_cycles=n/a "} {
		if !strings.Contains(l+" ", want) {
			t.Errorf("line lacks %q:\n%s", want, l)
		}
	}
	if strings.Contains(l, "\n") {
		t.Errorf("the counters line is not one line: %q", l)
	}
	// unreadable sources print n/a, never fail
	n := ctrLine(false, "signal", ctrSnap{at: t0, io: [4]int64{ctrNA, ctrNA, ctrNA, ctrNA}}, ctrSnap{at: t0, io: [4]int64{ctrNA, ctrNA, ctrNA, ctrNA}})
	if !strings.Contains(n, " prof=0 ") || !strings.Contains(n, " syscr=n/a ") || !strings.Contains(n, " utime_ns=n/a ") {
		t.Errorf("n/a line: %s", n)
	}
}

// A real snapshot: the rusage and runtime parts work on any OS, /proc/self/io on Linux (n/a elsewhere); two snapshots around some work show it.
func TestCtrTakeIsSane(t *testing.T) {
	c0 := ctrTake()
	buf := make([]byte, 0, 1<<20)
	for i := 0; i < 2000; i++ {
		buf = append(buf, byte(i))
	}
	burnCPU(60 * time.Millisecond)
	c1 := ctrTake()
	if !c0.ruOK || !c1.ruOK || c1.ru[0]+c1.ru[1] <= c0.ru[0]+c0.ru[1] {
		t.Errorf("rusage not readable or CPU time did not grow: %v -> %v", c0.ru, c1.ru)
	}
	if !c1.metOK[0] || c1.met[0] < 1 {
		t.Errorf("/sched/goroutines not readable or < 1: %v %v", c1.metOK[0], c1.met[0])
	}
	if runtime.GOOS == "linux" {
		for i, k := range ctrIOKeys {
			if c0.io[i] == ctrNA || c1.io[i] < c0.io[i] {
				t.Errorf("%s: %d -> %d", k, c0.io[i], c1.io[i])
			}
		}
	}
	if !c1.at.After(c0.at) {
		t.Error("snapshot times do not advance")
	}
	_ = buf
	if l := ctrLine(false, "timer", c0, c1); !regexp.MustCompile(`elapsed=\S+ syscr=\S+ syscw=\S+ rchar=\S+ wchar=\S+ utime_ns=\d+>\d+ stime_ns=\d+>\d+ nvcsw=\d+>\d+ nivcsw=\d+>\d+ minflt=\d+>\d+ majflt=\d+>\d+ gor=\d+>\d+`).MatchString(l) {
		t.Errorf("line shape: %s", l)
	}
}

// The runtime metric names of the lane exist in this Go (a missing one would print n/a for the whole run).
func TestCtrMetricNamesExist(t *testing.T) {
	known := ctrKnownMetrics()
	for _, m := range ctrMetrics {
		if !known[m.name] {
			t.Errorf("runtime/metrics has no %s", m.name)
		}
	}
}

func TestCtrBusyPollReadbackShape(t *testing.T) {
	r := ctrBusyPollReadback()
	if runtime.GOOS == "linux" {
		if !regexp.MustCompile(`^socket_fds=\d+ values=([0-9]+:\d+(,[0-9]+:\d+)*)?$`).MatchString(r) {
			t.Errorf("readback %q", r)
		}
	} else if r != "n/a" {
		t.Errorf("readback %q off Linux", r)
	}
}
