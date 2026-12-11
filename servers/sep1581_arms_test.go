package servers

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// sepCheckLine checks one queue line against the plan: byte-identical to SepQueueLine, with the first difference explained.
func sepCheckLine(line string) error {
	want := SepQueueLine()
	if line == want {
		return nil
	}
	f, w := strings.Split(strings.TrimRight(line, "\n"), "\t"), strings.Split(strings.TrimRight(want, "\n"), "\t")
	if len(f) != 4 || f[0] != w[0] || f[1] != w[1] || f[2] != w[2] {
		return errors.New("label, ref or workflow differ")
	}
	return errors.New("the dispatch fields differ from SepPlan")
}

func TestSepColumns(t *testing.T) {
	// the environment of each arm, spelled out (not derived from SepEnv)
	wantEnv := map[string]map[string]string{
		"base":     {J1IRQEnv: "1"},
		"x":        {J1IRQEnv: "1"},
		"xp4":      {J1IRQEnv: "1", "GOMAXPROCS": "16", "PROBATORIUM_CELERIS_WORKERS": "12"},
		"x8mixg12": {J1IRQEnv: "1", "GOMAXPROCS": "12", "PROBATORIUM_CELERIS_WORKERS": "8", "PROBATORIUM_SEP_PLAN_CPUS": "0-5+10-11"},
		"x8mixg8":  {J1IRQEnv: "1", "GOMAXPROCS": "8", "PROBATORIUM_CELERIS_WORKERS": "8", "PROBATORIUM_SEP_PLAN_CPUS": "0-5+10-11"},
	}
	plan := SepPlan()
	cc := 0
	var names []string
	for _, c := range plan {
		cc += len(c.Cells)
		names = append(names, c.Name)
		r, ok := Registry[c.Name]
		if !ok {
			t.Fatalf("%s not registered", c.Name)
		}
		wantDir, wantPin := "servers/celeris_j1x", j1PinX
		if c.Arm == "base" {
			wantDir, wantPin = "servers/celeris_j1base", j1PinBase
		}
		gb := r.Bin.(GoBinary)
		if r.FrameworkVersion != wantPin || gb.ModuleDir != wantDir || len(gb.BuildTags) != 0 {
			t.Fatalf("%s: version %q bin %+v", c.Name, r.FrameworkVersion, gb)
		}
		if c.Engine != "epoll" || !strings.HasPrefix(r.Engine, "epoll-") || !strings.HasSuffix(c.Base, "-h1-async") {
			t.Fatalf("%s: engine %s base %s", c.Name, c.Engine, c.Base)
		}
		want := maps.Clone(wantEnv[c.Arm])
		want[SFColumnEnv] = c.Name
		if !maps.Equal(r.SUTEnv, want) {
			t.Fatalf("%s: env %v, want %v", c.Name, r.SUTEnv, want)
		}
		for k, v := range r.SUTEnv {
			if !j1EnvValueRE.MatchString(v) {
				t.Fatalf("%s: env %s=%q outside the SUT env charset", c.Name, k, v)
			}
		}
		if !slices.Equal(c.Cells, []string{"driver-mc-get", "driver-redis-get", "ws-echo"}) {
			t.Fatalf("%s: cells %v", c.Name, c.Cells)
		}
	}
	if !sort.StringsAreSorted(names) || cc != 90 || len(plan) != 30 {
		t.Fatalf("%d cell-columns in %d columns, want 90 in 30 (sorted names: %v)", cc, len(plan), sort.StringsAreSorted(names))
	}
	// the knob the x8mix columns set is the one the module reads
	b, err := os.ReadFile(filepath.Join("celeris_j1x", "sepplan.go"))
	if err != nil || !strings.Contains(string(b), `"`+SepPlanEnvName+`"`) {
		t.Fatalf("celeris_j1x/sepplan.go does not read %s: %v", SepPlanEnvName, err)
	}
}

// TestSepRotation: six windows of the five arms; every pair of arms in each order three times; equal mean slot; no arm in a position
// more than twice; no arm twice in a row.
func TestSepRotation(t *testing.T) {
	plan := SepPlan()
	if len(plan) != 30 {
		t.Fatalf("%d columns", len(plan))
	}
	var rows [6][]string
	slot := map[string]int{}
	for i, c := range plan {
		rows[i/5] = append(rows[i/5], c.Arm)
		slot[c.Arm] += i
		if i > 0 && plan[i-1].Arm == c.Arm {
			t.Fatalf("%s runs twice in a row at column %d", c.Arm, i+1)
		}
	}
	arms := []string{"base", "x", "x8mixg12", "x8mixg8", "xp4"}
	for w, r := range rows {
		s := slices.Clone(r)
		sort.Strings(s)
		if !slices.Equal(s, arms) {
			t.Fatalf("window %d holds %v", w+1, r)
		}
	}
	for _, a := range arms {
		if slot[a] != slot["base"] {
			t.Fatalf("mean slot differs: %v", slot)
		}
		for p := range 5 {
			n := 0
			for _, r := range rows {
				if r[p] == a {
					n++
				}
			}
			if n > 2 {
				t.Fatalf("%s takes position %d %d times", a, p+1, n)
			}
		}
		for _, b := range arms {
			if a == b {
				continue
			}
			n := 0
			for _, r := range rows {
				if slices.Index(r, a) < slices.Index(r, b) {
					n++
				}
			}
			if n != 3 {
				t.Fatalf("%s runs before %s in %d windows, want 3", a, b, n)
			}
		}
	}
}

// TestSepQueueFile checks the queue TSV (SEP_QUEUE_DIR; skipped when unset): byte-identical to the plan's line.
func TestSepQueueFile(t *testing.T) {
	dir := os.Getenv("SEP_QUEUE_DIR")
	if dir == "" {
		t.Skip("SEP_QUEUE_DIR unset")
	}
	b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+SepLabel+".tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := sepCheckLine(string(b)); err != nil {
		t.Fatal(err)
	}
}

// TestSepQueueFileNegative: the checker rejects wrong queues.
func TestSepQueueFileNegative(t *testing.T) {
	good := SepQueueLine()
	if err := sepCheckLine(good); err != nil {
		t.Fatal(err)
	}
	bads := map[string]string{
		"swapped column":   strings.Replace(good, "ws-echo/psep2-001-epoll-lr-base", "ws-echo/psep2-001-epoll-lr-x", 1),
		"dropped cell":     strings.Replace(good, "driver-redis-get/psep2-002-epoll-lr-x,", "", 1),
		"missing module":   strings.ReplaceAll(good, "celeris_j1base,", ""),
		"changed ref":      strings.Replace(good, SepRef, "ab/job1split-20261209", 1),
		"extra field":      strings.Replace(good, "-f publish=false", "-f publish=false -f sampler_interval=0.05", 1),
		"arm 5 as arm 4":   strings.ReplaceAll(good, "psep2-005-epoll-lr-x8mixg8", "psep2-005-epoll-lr-x8mixg12"),
		"r1 columns":       strings.ReplaceAll(good, "psep2-", "psep-"),
		"other target":     strings.Replace(good, "target=msr1", "target=msa2-server", 1),
		"the r1 label":     strings.Replace(good, SepLabel, "SEP1581arm64-r1", 1),
		"a window dropped": good[:strings.Index(good, ",driver-mc-get/psep2-026-")] + "\n",
	}
	for name, line := range bads {
		if line == good {
			t.Fatalf("%s: the mutation changed nothing", name)
		}
		if err := sepCheckLine(line); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
}
