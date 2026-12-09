package main

// The pure half of the stall watchdog's thread records (stallwatch.go): the row type, the parsers of /proc/<pid>/task/<tid>/{stat,status}, the
// formatter and the A->B table, and the goroutine profile. No file is read here, so the tests run on any OS; the reads are stallwatch_linux.go.

import (
	"fmt"
	"io"
	"runtime/metrics"
	"runtime/pprof"
	"sort"
	"strconv"
	"strings"
)

// taskStat is one thread's row.
type taskStat struct {
	Tid        int
	Comm       string
	State      byte
	CPU        int // field 39, the CPU it last ran on
	Utime      uint64
	Stime      uint64 // fields 14 and 15, clock ticks (USER_HZ 100)
	Vol, Invol uint64 // from status
	Wchan      string
	Syscall    string
	Stack      string // kernel stack, only for a thread in state R or D
}

// parseTaskStat parses /proc/<pid>/task/<tid>/stat. The name sits between the first "(" and the LAST ")" (it may hold spaces and parentheses);
// the fields after it start at field 3, the state.
func parseTaskStat(text string) (taskStat, error) {
	var t taskStat
	open := strings.IndexByte(text, '(')
	cl := strings.LastIndexByte(text, ')')
	if open < 0 || cl < open {
		return t, fmt.Errorf("no (comm) in %q", text)
	}
	tid, err := strconv.Atoi(strings.TrimSpace(text[:open]))
	if err != nil {
		return t, fmt.Errorf("tid: %v", err)
	}
	t.Tid, t.Comm = tid, text[open+1:cl]
	f := strings.Fields(text[cl+1:])
	if len(f) < 37 { // field 39 is f[36]
		return t, fmt.Errorf("%d fields after the name, need 37", len(f))
	}
	t.State = f[0][0]
	u := func(i int) uint64 { v, _ := strconv.ParseUint(f[i], 10, 64); return v }
	t.Utime, t.Stime = u(11), u(12)
	cpu, err := strconv.Atoi(f[36])
	if err != nil {
		return t, fmt.Errorf("processor: %v", err)
	}
	t.CPU = cpu
	return t, nil
}

// parseStatusSwitches reads the two context-switch counters of /proc/<pid>/task/<tid>/status.
func parseStatusSwitches(text string) (vol, invol uint64) {
	for _, ln := range strings.Split(text, "\n") {
		k, v, ok := strings.Cut(ln, ":")
		if !ok {
			continue
		}
		n, _ := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
		switch k {
		case "voluntary_ctxt_switches":
			vol = n
		case "nonvoluntary_ctxt_switches":
			invol = n
		}
	}
	return
}

const threadsHeader = "tid\tname\tstate\tcpu\tutime\tstime\tvol_sw\tinvol_sw\twchan\tsyscall\n"

func formatTasks(ts []taskStat) string {
	var b strings.Builder
	b.WriteString(threadsHeader)
	for _, t := range ts {
		fmt.Fprintf(&b, "%d\t%s\t%c\t%d\t%d\t%d\t%d\t%d\t%s\t%s\n", t.Tid, t.Comm, t.State, t.CPU, t.Utime, t.Stime, t.Vol, t.Invol, t.Wchan, t.Syscall)
	}
	for _, t := range ts {
		if t.Stack != "" && t.Stack != "?" {
			fmt.Fprintf(&b, "# kernel stack of tid %d (%s, state %c):\n# %s\n", t.Tid, t.Comm, t.State, strings.ReplaceAll(t.Stack, "\n", "\n# "))
		}
	}
	return b.String()
}

// parseThreadsText reads back the rows formatTasks wrote (the tab-separated lines).
func parseThreadsText(s string) map[int]taskStat {
	m := map[int]taskStat{}
	for _, ln := range strings.Split(s, "\n") {
		f := strings.Split(ln, "\t")
		if len(f) < 10 || f[0] == "tid" {
			continue
		}
		tid, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		t := taskStat{Tid: tid, Comm: f[1], State: f[2][0]}
		t.CPU, _ = strconv.Atoi(f[3])
		t.Utime, _ = strconv.ParseUint(f[4], 10, 64)
		t.Stime, _ = strconv.ParseUint(f[5], 10, 64)
		t.Wchan, t.Syscall = f[8], f[9]
		m[tid] = t
	}
	return m
}

// procThreadDiff is the table of CPU time used between snapshots a and b, busiest first, threads present in both.
func procThreadDiff(a, b string) string {
	am, bm := parseThreadsText(a), parseThreadsText(b)
	type row struct {
		t      taskStat
		du, ds uint64
		cpuA   int
		stA    byte
	}
	var rows []row
	for tid, tb := range bm {
		ta, ok := am[tid]
		if !ok {
			continue
		}
		rows = append(rows, row{t: tb, du: tb.Utime - ta.Utime, ds: tb.Stime - ta.Stime, cpuA: ta.CPU, stA: ta.State})
	}
	sort.Slice(rows, func(i, j int) bool {
		si, sj := rows[i].du+rows[i].ds, rows[j].du+rows[j].ds
		if si != sj {
			return si > sj
		}
		return rows[i].t.Tid < rows[j].t.Tid
	})
	var out strings.Builder
	out.WriteString("tid\tname\tdutime\tdstime\tcpu_A\tcpu_B\tstate_A\tstate_B\tsyscall_B\n")
	for _, r := range rows {
		if r.du+r.ds == 0 {
			continue
		}
		fmt.Fprintf(&out, "%d\t%s\t%d\t%d\t%d\t%d\t%c\t%c\t%s\n", r.t.Tid, r.t.Comm, r.du, r.ds, r.cpuA, r.t.CPU, r.stA, r.t.State, r.t.Syscall)
	}
	if len(rows) > 0 && out.Len() == len("tid\tname\tdutime\tdstime\tcpu_A\tcpu_B\tstate_A\tstate_B\tsyscall_B\n") {
		out.WriteString("# no thread used CPU time between A and B\n")
	}
	return out.String()
}

// goroutineProfile writes every goroutine with its full stack (debug=2).
func goroutineProfile(w io.Writer) error { return pprof.Lookup("goroutine").WriteTo(w, 2) }

// stwMetricNames are the runtime's stop-the-world histograms: how long stopping the world took, and how long the world was stopped in all.
var stwMetricNames = []string{"/sched/pauses/stopping/gc:seconds", "/sched/pauses/stopping/other:seconds", "/sched/pauses/total/gc:seconds", "/sched/pauses/total/other:seconds"}

// stwPauses reads them (no stop-the-world: runtime/metrics) and returns how many pauses of 100 ms or more they hold, with a line per histogram
// (n/a where this Go runtime has no such metric). A healthy process has none of 100 ms or more; one such pause proves a stop that lasted.
func stwPauses() (int64, string) {
	known := map[string]bool{}
	for _, d := range metrics.All() {
		known[d.Name] = true
	}
	var out strings.Builder
	var ge100 int64
	for _, name := range stwMetricNames {
		if !known[name] {
			fmt.Fprintf(&out, "%s n/a\n", name)
			continue
		}
		sm := []metrics.Sample{{Name: name}}
		metrics.Read(sm)
		if sm[0].Value.Kind() != metrics.KindFloat64Histogram {
			fmt.Fprintf(&out, "%s n/a\n", name)
			continue
		}
		h := sm[0].Value.Float64Histogram()
		var total, big uint64
		maxLo := 0.0
		for i, c := range h.Counts {
			total += c
			if c > 0 && h.Buckets[i] >= 0.1 {
				big += c
			}
			if c > 0 {
				maxLo = h.Buckets[i]
			}
		}
		ge100 += int64(big)
		fmt.Fprintf(&out, "%s n=%d ge_100ms=%d highest_nonempty_bucket_from_s=%g\n", name, total, big, maxLo)
	}
	return ge100, out.String()
}
