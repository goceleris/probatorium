//go:build mage

package main

import (
	"path"
	"sort"
	"strings"
	"testing"

	"github.com/goceleris/probatorium/scenarios"
)

// fan128Cells is the cells expression of the FAN128 queue (PAIRED-queue-FAN128arm64-r1.tsv): the two 128-subscriber fan-out scenarios on the four-column twin sets (A1 = X, B1 = v1.5.11,
// B2 = v1.5.11 again, A2 = X again: <E>, <E>-v1511-b1, <E>-v1511-b2, <E>-vmain) of epoll-h1-async and adaptive-auto+upg-async, plus celeris-std-h1 (X only), gorilla_ws and axum.
// The -wgomaxprocs arm of the paired read is excluded.
const fan128Cells = "sse-fanout-128/celeris-epoll-h1-async*,sse-fanout-128/celeris-adaptive-auto+upg-async*,sse-fanout-128/celeris-std-h1,sse-fanout-128/gorilla_ws,sse-fanout-128/axum," +
	"ws-hub-broadcast-128/celeris-epoll-h1-async*,ws-hub-broadcast-128/celeris-adaptive-auto+upg-async*,ws-hub-broadcast-128/celeris-std-h1,ws-hub-broadcast-128/gorilla_ws,ws-hub-broadcast-128/axum," +
	"!*/celeris-*-wgomaxprocs"

// TestFan128CellsSelectExactly: the FAN128 cells expression selects exactly 11 columns (two 4-column twin sets, std-h1, gorilla_ws, axum), the right binary per arm (X columns the main
// celeris module, B columns the v1.5.11 module), the A1 B1 B2 A2 order inside a set, and only the scenarios sse-fanout-128 and ws-hub-broadcast-128.
func TestFan128CellsSelectExactly(t *testing.T) {
	var want []string
	for _, e := range []string{"celeris-epoll-h1-async", "celeris-adaptive-auto+upg-async"} {
		want = append(want, e, e+"-v1511-b1", e+"-v1511-b2", e+"-vmain")
	}
	want = append(want, "celeris-std-h1", "gorilla_ws", "axum")
	sort.Strings(want)
	got, err := cellsGlobServers(fan128Cells)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 11 || strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("cells select %d columns, want 11\ngot  %v\nwant %v", len(got), got, want)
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
		case c.Slug == "gorilla_ws":
			wantBin = "gorilla_ws"
		case c.Slug == "axum":
			wantBin = "axum"
		}
		if c.Bin != wantBin {
			t.Errorf("%s: bin %q, want %q", c.Slug, c.Bin, wantBin)
		}
		if strings.HasPrefix(c.Slug, "celeris-") && len(c.Env) != 0 {
			t.Errorf("%s: env %v, want none", c.Slug, c.Env)
		}
	}
	for _, e := range []string{"celeris-epoll-h1-async", "celeris-adaptive-auto+upg-async"} {
		if pos[e+"-v1511-b1"] != pos[e]+1 || pos[e+"-v1511-b2"] != pos[e]+2 || pos[e+"-vmain"] != pos[e]+3 {
			t.Errorf("%s: run order is not A1 B1 B2 A2 back to back: %v", e, pos)
		}
	}
	hit := map[string]bool{}
	for _, s := range scenarios.Registry() {
		for _, col := range got {
			for _, g := range strings.Split(fan128Cells, ",") {
				if strings.HasPrefix(g, "!") {
					continue
				}
				if ok, _ := path.Match(g, s.Name()+"/"+col); ok {
					hit[s.Name()] = true
				}
			}
		}
	}
	if len(hit) != 2 || !hit["sse-fanout-128"] || !hit["ws-hub-broadcast-128"] {
		t.Errorf("scenarios selected %v, want exactly sse-fanout-128 and ws-hub-broadcast-128", hit)
	}
}
