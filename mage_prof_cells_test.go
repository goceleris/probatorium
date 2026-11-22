//go:build mage

package main

import (
	"sort"
	"strings"
	"testing"

	"github.com/goceleris/probatorium/servers"
)

// profCells is the cells expression of the PROF queue (prof-lane.sh writes the same string): the ws-echo scenario on the columns of the zp6 layout only.
const profCells = "ws-echo/celeris-*-zp6s*,!*/celeris-std-h1,!*/celeris-*-wgomaxprocs"

// TestProfCellsSelectExactlyTheLayout is the load-bearing selection check of the PROF lane: the queue's cells expression must make mage schedule exactly the
// 8 x 6 columns of the layout, no base column, no pair-head arm, in the slot order inside each engine, with the right binary and env per kind.
func TestProfCellsSelectExactlyTheLayout(t *testing.T) {
	var want []string
	for ei, e := range []string{"adaptive-auto+upg-async", "adaptive-h1-async", "epoll-auto+upg-async", "epoll-h1-async", "epoll-h1-sync", "iouring-auto+upg-async", "iouring-h1-async", "iouring-h1-sync"} {
		for si, tag := range servers.ProfLayout[ei] {
			want = append(want, servers.ProfName(e, si+1, tag))
		}
	}
	sort.Strings(want)
	got, err := cellsGlobServers(profCells)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("cells select %d columns, want %d\ngot  %v\nwant %v", len(got), len(want), got, want)
	}
	if len(got) != 48 {
		t.Errorf("%d columns, want 48", len(got))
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
		switch servers.ProfKind(tag) {
		case "ap", "vp":
			if len(c.Env) != 2 || c.Env[servers.ProfEnv] != "1" || c.Env[servers.ProfColumnEnv] != c.Slug {
				t.Errorf("%s: env %v", c.Slug, c.Env)
			}
		default:
			if len(c.Env) != 0 {
				t.Errorf("%s: env %v on a plain column", c.Slug, c.Env)
			}
		}
		wantBin := map[string]string{"a": "celeris", "ap": "celeris", "v": "celeris_v1511", "vp": "celeris_v1511"}[servers.ProfKind(tag)]
		if c.Bin != wantBin {
			t.Errorf("%s: bin %q, want %q", c.Slug, c.Bin, wantBin)
		}
	}
}
