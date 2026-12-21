package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// ITM98VAL lane (21 Dec 2026; this branch only): a timing's arms may be separated by a comma as well as by a space, because the queue dispatcher splits a
// queue line on spaces. The plan is the same either way: the same arms in the same order, the same counterbalanced sequence.
func TestTimingArmsAcceptCommas(t *testing.T) {
	run := func(ref string) (int, string, map[string]string) {
		return runPlan(t, map[string]string{
			"IN_TARGET": "cluster", "IN_MODE": "timing", "IN_SHARDS": "4", "IN_CELERIS_REF": ref, "IN_TIMING": "cpus=4",
		})
	}
	codeS, logS, outS := run("MAIN=" + testSHA + " CHG=" + branchSHA)
	codeC, logC, outC := run("MAIN=" + testSHA + ",CHG=" + branchSHA)
	if codeS != 0 || codeC != 0 {
		t.Fatalf("space form exit %d (%s), comma form exit %d (%s)", codeS, logS, codeC, logC)
	}
	for _, k := range []string{"matrix", "refs", "celeris_ref"} {
		if outS[k] != outC[k] {
			t.Errorf("output %s differs: space %q, comma %q", k, outS[k], outC[k])
		}
	}
	want := "MAIN:1:42001 CHG:1:42001 CHG:2:42002 MAIN:2:42002 MAIN:3:42003 CHG:3:42003 CHG:4:42004 MAIN:4:42004"
	for _, e := range matrixOf(t, outC) {
		if e["sequence"] != want {
			t.Errorf("%v sequence %q, want %q", e["arch"], e["sequence"], want)
		}
	}
	for _, bad := range []string{"MAIN=" + testSHA, "MAIN=" + testSHA + ",", "MAIN=" + testSHA + ",MAIN=" + branchSHA, "MAIN=" + testSHA + ",pull/1=" + branchSHA} {
		if code, log, _ := run(bad); code == 0 {
			t.Errorf("refused input accepted: %q\n%s", bad, log)
		} else if !strings.Contains(log, "celeris_ref") {
			t.Errorf("refusal of %q does not name celeris_ref:\n%s", bad, log)
		}
	}
}

// ITM98VAL lane: a timing whose one extra token is the lane's plan keeps the job's own CPU set instead of picking a class. The fixture host has two CPUs, so a
// pin to 4 primary CPUs of the fastest class cannot be satisfied: without the lane's token every observation is refused (the repo's own rule), with it every
// observation runs, pinned (taskset) to the CPU list the process is allowed to run on, which is a no-op pin.
func TestTimingHostJobItm98Unpinned(t *testing.T) {
	own := ""
	if b, err := os.ReadFile("/proc/self/status"); err == nil {
		if m := regexp.MustCompile(`(?m)^Cpus_allowed_list:\s*(\S+)`).FindSubmatch(b); m != nil {
			own = string(m[1])
		}
	}
	if own == "" {
		t.Skip("no Cpus_allowed_list in /proc/self/status")
	}
	for _, tc := range []struct {
		env     string
		refused bool
	}{{"", true}, {"CELERIS_SWLOSS_PLAN=itm98val", false}, {"CELERIS_SWLOSS_PLAN=itm98valsmoke", false}, {"CELERIS_SWLOSS_PLAN=smoke", true}} {
		h := newTimingHost(t, "A", "B")
		h.env["STRESS_SEQUENCE"] = "A:1:11 B:1:11"
		h.env["STRESS_CPUS"] = "4"
		h.env["STRESS_ENV"] = tc.env
		out, code := runBash(t, h.dir, h.env, `bash "$1"`, script(t, "cluster-host.sh"))
		for _, arm := range []string{"A", "B"} {
			log, err := os.ReadFile(filepath.Join(h.env["STRESS_LOG_DIR"], arm+"__"+h.env["STRESS_ARCH"]+"__1.log"))
			if err != nil {
				t.Fatalf("env %q: %v\n%s", tc.env, err, out)
			}
			refused := strings.Contains(string(log), "stress-refused:")
			if refused != tc.refused {
				t.Errorf("env %q arm %s: refused=%v, want %v (exit %d)\n%s", tc.env, arm, refused, tc.refused, code, log)
			}
			if !tc.refused && !strings.Contains(string(log), "stress-header: cpuset="+own+"\n") {
				t.Errorf("env %q arm %s: the cpuset header is not the job's own list %q:\n%s", tc.env, arm, own, log)
			}
		}
		if (code != 0) != tc.refused {
			t.Errorf("env %q: exit %d, want refused=%v", tc.env, code, tc.refused)
		}
	}
}
