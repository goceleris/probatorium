package main

import (
	"strings"
	"testing"
)

// A real /proc/<pid>/task/<tid>/stat line from a thread whose name holds a space and a parenthesis: the name ends at the LAST ")".
const statFixture = "4242 (ev loop (3) x) R 1 4242 4242 0 -1 4194560 100 0 0 0 8512 1190 0 0 20 0 15 0 123456 1234567890 1000 18446744073709551615 1 1 0 0 0 0 0 0 2143420159 0 0 0 -1 9 0 0 0 0 0 0 0 0 0 0 0 0 0\n"

func TestParseTaskStat(t *testing.T) {
	st, err := parseTaskStat(statFixture)
	if err != nil {
		t.Fatal(err)
	}
	if st.Tid != 4242 || st.Comm != "ev loop (3) x" || st.State != 'R' || st.Utime != 8512 || st.Stime != 1190 || st.CPU != 9 {
		t.Fatalf("%+v", st)
	}
	for _, bad := range []string{"", "12 no parens R", "12 (x) R 1 2"} {
		if _, err := parseTaskStat(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestParseStatusSwitches(t *testing.T) {
	v, n := parseStatusSwitches("Name:\tx\nvoluntary_ctxt_switches:\t77\nnonvoluntary_ctxt_switches:\t5\n")
	if v != 77 || n != 5 {
		t.Fatal(v, n)
	}
}

func TestThreadDiffNamesTheSpinners(t *testing.T) {
	a := threadsHeader + "10\tloop-2\tR\t2\t100\t200\t1\t1\t0\tmmap\n11\tloop-7\tR\t7\t500\t10\t1\t1\t0\trunning\n12\tidle\tS\t1\t5\t5\t1\t1\tep_poll\tepoll_wait\n"
	b := threadsHeader + "10\tloop-2\tR\t2\t110\t288\t1\t1\t0\tmmap\n11\tloop-7\tR\t7\t585\t12\t1\t1\t0\trunning\n12\tidle\tS\t1\t5\t5\t1\t1\tep_poll\tepoll_wait\n"
	d := procThreadDiff(a, b)
	lines := strings.Split(strings.TrimSpace(d), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[1], "10\tloop-2\t10\t88\t2\t2") || !strings.HasPrefix(lines[2], "11\tloop-7\t85\t2\t7\t7") {
		t.Fatalf("diff:\n%s", d)
	}
	if strings.Contains(d, "idle") {
		t.Fatal("an idle thread is listed")
	}
	if !strings.Contains(procThreadDiff(a, a), "no thread used CPU time") {
		t.Fatal("empty diff is not said")
	}
}

func TestStwPausesReadsTheRuntimeHistograms(t *testing.T) {
	n, text := stwPauses()
	if n < 0 || strings.Count(text, "\n") != 4 {
		t.Fatalf("%d %q", n, text)
	}
	if strings.Contains(text, "/sched/pauses/total/gc:seconds n/a") {
		t.Log("this Go runtime has no /sched/pauses/total/gc:seconds: printed as n/a")
	} else if !strings.Contains(text, "/sched/pauses/total/gc:seconds n=") {
		t.Fatalf("no total/gc line: %q", text)
	}
}
