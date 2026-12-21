package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// ITM98VAL lane (21 Dec 2026; this branch only, never for the probatorium main branch): the CPU set a host job gives its observations, for the lane's two plans,
// another timing plan and a stress plan, on a fixture shaped like msr1 (12 CPUs: cpus 0 and 1 at capacity 1024, 6 and 7 at 905, 8 and 9 at 866, 10 and 11 at 984, the
// four little cores 2 to 5 at 279; the host facts of the ACC98 run). It logs one line per input (the table the lane's dry run prints) and asserts that only the lane's
// own token changes the set. With ITM98_TABLE_BASE=1 (the table is run against the BASE copy of the scripts, which has no lane token) the two lane rows are only printed.
func TestTimingHostJobItm98CpusetTable(t *testing.T) {
	own := ""
	if b, err := os.ReadFile("/proc/self/status"); err == nil {
		if m := regexp.MustCompile(`(?m)^Cpus_allowed_list:\s*(\S+)`).FindSubmatch(b); m != nil {
			own = string(m[1])
		}
	}
	if own == "" {
		t.Skip("no Cpus_allowed_list in /proc/self/status")
	}
	base := os.Getenv("ITM98_TABLE_BASE") == "1"
	msr1 := slices.Concat(cluster(0, 2, 1024, midrA720, 2600000), cluster(2, 4, 279, midrA520, 1800000), cluster(6, 2, 905, midrA720, 2300000),
		cluster(8, 2, 866, midrA720, 2200000), cluster(10, 2, 984, midrA720, 2500000))
	type row struct {
		label, mode, env string
		want             string // "own", "pick" or "none" (a stress plan has no pin)
		lane             bool
	}
	for _, r := range []row{
		{"itm98val plan, timing", "timing", "CELERIS_SWLOSS_PLAN=itm98val", "own", true},
		{"itm98valsmoke plan, timing", "timing", "CELERIS_SWLOSS_PLAN=itm98valsmoke", "own", true},
		{"another timing plan (acc98)", "timing", "CELERIS_SWLOSS_PLAN=acc98", "pick", false},
		{"a timing with no extra", "timing", "", "pick", false},
		{"a timing with an unrelated variable", "timing", "CELERIS_SWLOSS_CYCLES=5", "pick", false},
		{"a stress plan with the lane's token", "stress", "CELERIS_SWLOSS_PLAN=itm98val", "none", false},
		{"a stress plan, no extra", "stress", "", "none", false},
	} {
		h := newTimingHost(t, "A", "B")
		h.env["STRESS_SYSFS"] = fakeSysfs(t, msr1)
		h.env["STRESS_CPUS"] = "1"
		h.env["STRESS_ENV"] = r.env
		h.env["STRESS_MODE"] = r.mode
		h.env["STRESS_SEQUENCE"] = "A:1:11 B:1:11"
		if r.mode == "stress" {
			h.env["STRESS_CASE_SHAS"] = "A=" + h.sha
			h.env["STRESS_SEQUENCE"] = "A:1:11"
		}
		out, code := runBash(t, h.dir, h.env, `bash "$1"`, script(t, "cluster-host.sh"))
		log, _ := os.ReadFile(filepath.Join(h.env["STRESS_LOG_DIR"], "A__"+h.env["STRESS_ARCH"]+"__1.log"))
		facts, _ := os.ReadFile(h.env["STRESS_FACTS"])
		got := "(no cpuset header: no pin)"
		if m := regexp.MustCompile(`(?m)^stress-header: cpuset=(.*)$`).FindSubmatch(log); m != nil {
			got = string(m[1])
		}
		refused := strings.Contains(string(log), "stress-refused:")
		line := fmt.Sprintf("CPUSET [%s] STRESS_MODE=%s STRESS_ENV=%q => observation cpuset=%q refused=%v exit=%d (the job's own allowed list here is %s)", r.label, r.mode, r.env, got, refused, code, own)
		t.Log(line)
		fmt.Println(line)
		if r.lane && base {
			continue
		}
		switch r.want {
		case "own":
			if got != own || refused {
				t.Errorf("%s: cpuset %q refused %v, want the job's own list %q\n%s", r.label, got, refused, own, out)
			}
		case "pick":
			if got != "1" || refused {
				t.Errorf("%s: cpuset %q refused %v, want today's pick \"1\" (cpu1: the fastest class is cpus 0 and 1, cpu0's core excluded)\n%s", r.label, got, refused, out)
			}
		case "none":
			if !strings.Contains(got, "no cpuset header") || refused {
				t.Errorf("%s: cpuset %q refused %v, want no pin\n%s", r.label, got, refused, out)
			}
			_ = facts
		}
	}
}
