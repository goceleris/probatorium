//go:build mage

package main

import (
	"sort"
	"strings"
	"testing"

	"github.com/goceleris/probatorium/servers"
)

// prof2Cells is the cells expression of the PROF2 queue (prof2-lane.sh writes the same string): the ws-echo scenario on the columns of the zq7 layout only.
const prof2Cells = "ws-echo/celeris-*-zq7s*,!*/celeris-std-h1,!*/celeris-*-wgomaxprocs"

// TestProf2CellsSelectExactlyTheLayout is the load-bearing selection check of the PROF2 lane: the queue's cells expression must make mage schedule exactly the
// 8 x 7 columns of the layout, no base column, no pair-head arm, in the slot order inside each engine, with the right binary and env per kind.
func TestProf2CellsSelectExactlyTheLayout(t *testing.T) {
	var want []string
	for ei, e := range []string{"adaptive-auto+upg-async", "adaptive-h1-async", "epoll-auto+upg-async", "epoll-h1-async", "epoll-h1-sync", "iouring-auto+upg-async", "iouring-h1-async", "iouring-h1-sync"} {
		for si, tag := range servers.Prof2Layout[ei] {
			want = append(want, servers.Prof2Name(e, si+1, tag))
		}
	}
	sort.Strings(want)
	got, err := cellsGlobServers(prof2Cells)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("cells select %d columns, want %d\ngot  %v\nwant %v", len(got), len(want), got, want)
	}
	if len(got) != 56 {
		t.Errorf("%d columns, want 56", len(got))
	}
	cols, err := resolveBenchColumns(strings.Join(got, ","))
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range cols {
		if c.Slug != got[i] {
			t.Errorf("column %d is %s, want %s (sorted order)", i, c.Slug, got[i])
		}
		tag := c.Slug[strings.LastIndex(c.Slug, "-")+1:]
		wantEnv := servers.Prof2Env(tag, c.Slug)
		if len(c.Env) != len(wantEnv) {
			t.Errorf("%s: env %v, want %v", c.Slug, c.Env, wantEnv)
		}
		for k, v := range wantEnv {
			if c.Env[k] != v {
				t.Errorf("%s: env %v, want %s=%s", c.Slug, c.Env, k, v)
			}
		}
		if (tag == "bp") != (c.Env[servers.Prof2BusyPollEnv] == "50") {
			t.Errorf("%s: busy poll env %q (only bp carries it)", c.Slug, c.Env[servers.Prof2BusyPollEnv])
		}
		wantBin := map[string]string{"a": "celeris", "ap": "celeris", "bp": "celeris", "v": "celeris_v1511", "vp": "celeris_v1511"}[servers.Prof2Kind(tag)]
		if c.Bin != wantBin {
			t.Errorf("%s: bin %q, want %q", c.Slug, c.Bin, wantBin)
		}
	}
}
