package servers

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// j1spCheckLine checks one queue line against the plan: it must be byte-identical to J1SPQueueLine, and it explains the first difference.
func j1spCheckLine(line string) error {
	want := J1SPQueueLine()
	if line == want {
		return nil
	}
	f, w := strings.Split(strings.TrimRight(line, "\n"), "\t"), strings.Split(strings.TrimRight(want, "\n"), "\t")
	if len(f) != 4 || f[0] != w[0] || f[1] != w[1] || f[2] != w[2] {
		return errors.New("label, ref or workflow differ")
	}
	kv := func(s string) map[string]string {
		m := map[string]string{}
		t := strings.Fields(s)
		for i := 0; i+1 < len(t); i += 2 {
			k, v, _ := strings.Cut(t[i+1], "=")
			m[k] = v
		}
		return m
	}
	a, b := kv(f[3]), kv(w[3])
	for k, v := range b {
		if a[k] != v {
			if k == "cells" {
				return errors.New("cells differ from J1SPPlan")
			}
			return errors.New("field " + k + " differs")
		}
	}
	return errors.New("fields differ (extra field or spacing)")
}

func TestJ1SPColumns(t *testing.T) {
	plan := J1SPPlan()
	cc := 0
	var names []string
	for _, c := range plan {
		cc += len(c.Cells)
		names = append(names, c.Name)
		r, ok := Registry[c.Name]
		if !ok {
			t.Fatalf("%s not registered", c.Name)
		}
		a := J1SPArm(c.Arm)
		gb := r.Bin.(GoBinary)
		wantDir := map[string]string{"base": "servers/celeris_j1base", "x": "servers/celeris_j1x", "xw8": "servers/celeris_j1x"}[c.Arm]
		wantPin := map[string]string{"base": j1PinBase, "x": j1PinX, "xw8": j1PinX}[c.Arm]
		if r.FrameworkVersion != wantPin || gb.ModuleDir != wantDir || a.Pin != wantPin || len(gb.BuildTags) != 0 {
			t.Fatalf("%s: version %q bin %+v", c.Name, r.FrameworkVersion, gb)
		}
		if c.Engine != "epoll" || c.Part != "lr" || !strings.HasPrefix(r.Engine, "epoll-") || !strings.HasSuffix(c.Base, "-h1-async") {
			t.Fatalf("%s: engine %s part %s base %s", c.Name, c.Engine, c.Part, c.Base)
		}
		env := r.SUTEnv
		wantW := map[string]string{"xw8": "8"}[c.Arm]
		// unmasked, GOMAXPROCS unset, the interrupt map on; Workers only on xw8
		if env["PROBATORIUM_SUT_CPUS"] != "" || env["GOMAXPROCS"] != "" || env[J1IRQEnv] != "1" || env["PROBATORIUM_CELERIS_WORKERS"] != wantW ||
			env[SFColumnEnv] != c.Name || env[J1DebugStartEnv] != "" || len(env) != 2+min(1, len(wantW)) {
			t.Fatalf("%s: env %v", c.Name, env)
		}
		for k, v := range env {
			if !j1EnvValueRE.MatchString(v) {
				t.Fatalf("%s: env %s=%q outside the SUT env charset", c.Name, k, v)
			}
		}
		if !slices.Equal(c.Cells, []string{"driver-mc-get", "driver-redis-get", "ws-echo"}) {
			t.Fatalf("%s: cells %v", c.Name, c.Cells)
		}
	}
	if !sort.StringsAreSorted(names) || cc != 27 || len(plan) != 9 {
		t.Fatalf("%d cell-columns in %d columns, want 27 in 9 (sorted names: %v)", cc, len(plan), sort.StringsAreSorted(names))
	}
	if J1SPArm("xw8").Dir != J1SPArm("x").Dir || J1SPArm("xw8").Pin != J1SPArm("x").Pin {
		t.Fatal("xw8 is not the x binary")
	}
}

// TestJ1SPRotation: each window holds the three arms once, each position holds three different arms over the windows, each arm leads once.
func TestJ1SPRotation(t *testing.T) {
	var rows [][]string
	for i, c := range J1SPPlan() {
		w := i / 3
		for len(rows) <= w {
			rows = append(rows, nil)
		}
		rows[w] = append(rows[w], c.Arm)
	}
	if len(rows) != 3 {
		t.Fatalf("%d windows", len(rows))
	}
	for w, r := range rows {
		s := slices.Clone(r)
		sort.Strings(s)
		if !slices.Equal(s, []string{"base", "x", "xw8"}) {
			t.Fatalf("window %d holds %v", w+1, r)
		}
	}
	for p := 0; p < 3; p++ {
		if len(map[string]bool{rows[0][p]: true, rows[1][p]: true, rows[2][p]: true}) != 3 {
			t.Fatalf("position %d: %v", p+1, rows)
		}
	}
	// "no arm follows the same arm twice" is impossible beside the Latin property for 3 arms and 3 windows: the best is each ordered pair at
	// most twice (the cyclic square's three pairs twice each, the reverse pairs never); no pair may occur three times
	follows := map[[2]string]int{}
	for _, r := range rows {
		for p := 1; p < 3; p++ {
			follows[[2]string{r[p-1], r[p]}]++
		}
	}
	for pair, n := range follows {
		if n > 2 {
			t.Fatalf("%s follows %s %d times", pair[1], pair[0], n)
		}
	}
}

// TestJ1QueueFilesSplit parses the split queue's TSV (J1SPLIT_QUEUE_DIR; skipped when unset): byte-identical to the plan's line.
func TestJ1QueueFilesSplit(t *testing.T) {
	dir := os.Getenv("J1SPLIT_QUEUE_DIR")
	if dir == "" {
		t.Skip("J1SPLIT_QUEUE_DIR unset")
	}
	b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+J1SPLabel+".tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := j1spCheckLine(string(b)); err != nil {
		t.Fatal(err)
	}
}

// TestJ1QueueFilesSplitNegative: the checker rejects a swapped column, a dropped cell, a missing arm, a changed ref, an extra field.
func TestJ1QueueFilesSplitNegative(t *testing.T) {
	good := J1SPQueueLine()
	if err := j1spCheckLine(good); err != nil {
		t.Fatal(err)
	}
	bads := map[string]string{
		"swapped column": strings.Replace(good, "ws-echo/pj1sp-001-epoll-lr-base", "ws-echo/pj1sp-001-epoll-lr-x", 1),
		"dropped cell":   strings.Replace(good, "driver-redis-get/pj1sp-002-epoll-lr-x,", "", 1),
		"missing arm":    strings.ReplaceAll(good, "celeris_j1base,", ""),
		"changed ref":    strings.Replace(good, J1SPRef, "ab/job1ctl-20261209", 1),
		"extra field":    strings.Replace(good, "-f publish=false", "-f publish=false -f sampler_interval=0.05", 1),
		"xw8 as x":       strings.ReplaceAll(good, "pj1sp-003-epoll-lr-xw8", "pj1sp-003-epoll-lr-x"),
	}
	for name, line := range bads {
		if line == good {
			t.Fatalf("%s: the mutation changed nothing", name)
		}
		if err := j1spCheckLine(line); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
}
