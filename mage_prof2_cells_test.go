//go:build mage

package main

import (
	"sort"
	"strings"
	"testing"

	"github.com/goceleris/probatorium/servers"
)

// prof2Cells is the cells expression of the PROF2 queue (prof2-lane.sh writes the same string): the ws-echo scenario on the columns of the zq7 layout only. With the PROF3
// std-h1 delta the glob also selects the three std-h1 columns (celeris-std-h1-zq7s1-a, -zq7s2-ap, -zq7s3-a2); the exact-name exclusion of celeris-std-h1 no longer excludes
// anything the glob matches (the base column celeris-std-h1 has no -zq7s in its name), so it is gone.
const prof2Cells = "ws-echo/celeris-*-zq7s*,!*/celeris-*-wgomaxprocs"

// prof3Cells is the queue of the PROF3 std-h1 variant (PROF3-X-r1-std.tsv): three loop engines and the std engine, 3 x 7 + 3 = 24 columns.
const prof3Cells = "ws-echo/celeris-epoll-h1-async-zq7s*,ws-echo/celeris-epoll-h1-sync-zq7s*,ws-echo/celeris-iouring-h1-async-zq7s*,ws-echo/celeris-std-h1-zq7s*"

// TestProf2CellsSelectExactlyTheLayout is the load-bearing selection check of the PROF2 lane: the queue's cells expression must make mage schedule exactly the
// 8 x 7 columns of the layout plus the 3 std-h1 columns, no base column, no pair-head arm, in the slot order inside each engine, with the right binary and env per kind.
func TestProf2CellsSelectExactlyTheLayout(t *testing.T) {
	var want []string
	for ei, e := range []string{"adaptive-auto+upg-async", "adaptive-h1-async", "epoll-auto+upg-async", "epoll-h1-async", "epoll-h1-sync", "iouring-auto+upg-async", "iouring-h1-async", "iouring-h1-sync"} {
		for si, tag := range servers.Prof2Layout[ei] {
			want = append(want, servers.Prof2Name(e, si+1, tag))
		}
	}
	for si, tag := range servers.Prof2StdLayout {
		want = append(want, servers.Prof2Name(servers.Prof2StdEngine, si+1, tag))
	}
	sort.Strings(want)
	got, err := cellsGlobServers(prof2Cells)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("cells select %d columns, want %d\ngot  %v\nwant %v", len(got), len(want), got, want)
	}
	if len(got) != 59 {
		t.Errorf("%d columns, want 59 (8 x 7 + 3 std-h1)", len(got))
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

// TestProf2CellsSelectExactlyTheLayoutStdQueue24 (named so the lane script's -run TestProf2CellsSelectExactlyTheLayout runs it): the PROF3 std-h1 queue (PROF3-X-r1-std.tsv) selects exactly 3 loop engines x 7 columns + the 3 std-h1 columns = 24, in slot order.
func TestProf2CellsSelectExactlyTheLayoutStdQueue24(t *testing.T) {
	var want []string
	for _, e := range []string{"epoll-h1-async", "epoll-h1-sync", "iouring-h1-async"} {
		for ei, pe := range []string{"adaptive-auto+upg-async", "adaptive-h1-async", "epoll-auto+upg-async", "epoll-h1-async", "epoll-h1-sync", "iouring-auto+upg-async", "iouring-h1-async", "iouring-h1-sync"} {
			if pe != e {
				continue
			}
			for si, tag := range servers.Prof2Layout[ei] {
				want = append(want, servers.Prof2Name(e, si+1, tag))
			}
		}
	}
	for si, tag := range servers.Prof2StdLayout {
		want = append(want, servers.Prof2Name(servers.Prof2StdEngine, si+1, tag))
	}
	sort.Strings(want)
	got, err := cellsGlobServers(prof3Cells)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 24 || strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("cells select %d columns, want 24\ngot  %v\nwant %v", len(got), got, want)
	}
}
