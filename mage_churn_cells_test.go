//go:build mage

package main

import (
	"path"
	"sort"
	"strings"
	"testing"

	"github.com/goceleris/probatorium/scenarios"
)

// churnCols are the 19 columns of the CHURN lane (PAIRED-queue-CHURN{arm64,amd64}-r1.tsv): the scenario churn-close (new connection per request) on three four-column twin sets (A1 = X,
// B1 = v1.5.11, B2 = v1.5.11 again, A2 = X again: <E>, <E>-v1511-b1, <E>-v1511-b2, <E>-vmain) of epoll-h1-async, iouring-h1-async and adaptive-auto+upg-async; celeris-std-h1 (X only,
// no v1.5.11 std-h1 exists); the Go rivals chi-h1, fasthttp-h1, fiber-h1; the DeferAccept-off column of epoll (X only: v1.5.11 has no switch); and the two CPU-profile columns that already
// exist in the PROF2 layout (epoll-h1-async slot 4 ap, std-h1 slot 2 ap), armed by the first GET /. Names are listed one by one: a glob such as celeris-epoll-h1-async* would also pick up
// the seven zq7 columns and the -wgomaxprocs arm.
var churnCols = func() []string {
	var cols []string
	for _, e := range []string{"celeris-epoll-h1-async", "celeris-iouring-h1-async", "celeris-adaptive-auto+upg-async"} {
		cols = append(cols, e, e+"-v1511-b1", e+"-v1511-b2", e+"-vmain")
	}
	return append(cols,
		"celeris-epoll-h1-async-zc1-nodefer", "celeris-epoll-h1-async-zq7s4-ap",
		"celeris-std-h1", "celeris-std-h1-zq7s2-ap",
		"chi-h1", "fasthttp-h1", "fiber-h1")
}()

// churnCells is the cells expression of the queues.
var churnCells = func() string {
	var p []string
	for _, c := range churnCols {
		p = append(p, "churn-close/"+c)
	}
	return strings.Join(p, ",")
}()

// TestChurnCellsSelectExactly: the cells expression selects exactly the 19 columns, in sorted run order with every A1 B1 B2 A2 set back to back, the right binary per column (X columns the
// main celeris module, B columns the v1.5.11 module, the rivals their own), the right SUT environment (none on the plain columns; DISABLE_DEFER_ACCEPT=1 on the no-defer column;
// CPUPROFILE=1 + COUNTERS=1 + the column's own name on the two profile columns), and only the scenario churn-close.
func TestChurnCellsSelectExactly(t *testing.T) {
	want := append([]string(nil), churnCols...)
	sort.Strings(want)
	got, err := cellsGlobServers(churnCells)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 19 || strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("cells select %d columns, want 19\ngot  %v\nwant %v", len(got), got, want)
	}
	cols, err := resolveBenchColumns(strings.Join(got, ","))
	if err != nil {
		t.Fatal(err)
	}
	pos := map[string]int{}
	for i, c := range cols {
		if c.Slug != got[i] {
			t.Errorf("column %d is %s, want %s (sorted order)", i, c.Slug, got[i])
		}
		pos[c.Slug] = i
		wantBin := "celeris"
		switch {
		case strings.Contains(c.Slug, "-v1511-b"):
			wantBin = "celeris_v1511"
		case c.Slug == "chi-h1":
			wantBin = "chi"
		case c.Slug == "fasthttp-h1":
			wantBin = "fasthttp"
		case c.Slug == "fiber-h1":
			wantBin = "fiber"
		}
		if c.Bin != wantBin {
			t.Errorf("%s: bin %q, want %q", c.Slug, c.Bin, wantBin)
		}
		wantEnv := map[string]string{}
		switch c.Slug {
		case "celeris-epoll-h1-async-zc1-nodefer":
			wantEnv["PROBATORIUM_CELERIS_DISABLE_DEFER_ACCEPT"] = "1"
		case "celeris-epoll-h1-async-zq7s4-ap", "celeris-std-h1-zq7s2-ap":
			wantEnv = map[string]string{"PROBATORIUM_CELERIS_CPUPROFILE": "1", "PROBATORIUM_CELERIS_COUNTERS": "1", "PROBATORIUM_CELERIS_PROBE_COLUMN": c.Slug}
		}
		if len(c.Env) != len(wantEnv) {
			t.Errorf("%s: env %v, want %v", c.Slug, c.Env, wantEnv)
		}
		for k, v := range wantEnv {
			if c.Env[k] != v {
				t.Errorf("%s: env %s=%q, want %q (env %v)", c.Slug, k, c.Env[k], v, c.Env)
			}
		}
	}
	for _, e := range []string{"celeris-epoll-h1-async", "celeris-iouring-h1-async", "celeris-adaptive-auto+upg-async"} {
		if pos[e+"-v1511-b1"] != pos[e]+1 || pos[e+"-v1511-b2"] != pos[e]+2 || pos[e+"-vmain"] != pos[e]+3 {
			t.Errorf("%s: run order is not A1 B1 B2 A2 back to back: %v", e, pos)
		}
	}
	hit := map[string]int{}
	for _, s := range scenarios.Registry() {
		for _, col := range got {
			for _, g := range strings.Split(churnCells, ",") {
				if ok, _ := path.Match(g, s.Name()+"/"+col); ok {
					hit[s.Name()]++
				}
			}
		}
	}
	if len(hit) != 1 || hit["churn-close"] != 19 {
		t.Errorf("scenarios selected %v, want exactly churn-close x 19 columns", hit)
	}
}
