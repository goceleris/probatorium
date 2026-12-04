//go:build mage

package main

import (
	"path"
	"sort"
	"strings"
	"testing"

	"github.com/goceleris/probatorium/scenarios"
	"github.com/goceleris/probatorium/servers"
)

// hubprofCells is the cells expression of the HUBPROF queue (PAIRED-queue-HUBPROFarm64-r1.tsv): the ws-hub-broadcast-1024 scenario on the zq7 columns of epoll-h1-async (7: a a2 v v2 ap vp bp,
// in the layout's slot order) and the three X'-only std-h1 columns (a ap a2). Nothing else.
const hubprofCells = "ws-hub-broadcast-1024/celeris-epoll-h1-async-zq7s*,ws-hub-broadcast-1024/celeris-std-h1-zq7s*"

// TestHubprofCellsSelectExactly: the HUBPROF cells expression selects exactly 7 + 3 = 10 columns in slot order, the right binary and env per kind, and only the scenario
// ws-hub-broadcast-1024 (no other scenario matches any glob of the expression).
func TestHubprofCellsSelectExactly(t *testing.T) {
	var want []string
	for ei, e := range []string{"adaptive-auto+upg-async", "adaptive-h1-async", "epoll-auto+upg-async", "epoll-h1-async", "epoll-h1-sync", "iouring-auto+upg-async", "iouring-h1-async", "iouring-h1-sync"} {
		if e != "epoll-h1-async" {
			continue
		}
		for si, tag := range servers.Prof2Layout[ei] {
			want = append(want, servers.Prof2Name(e, si+1, tag))
		}
	}
	for si, tag := range servers.Prof2StdLayout {
		want = append(want, servers.Prof2Name(servers.Prof2StdEngine, si+1, tag))
	}
	sort.Strings(want)
	got, err := cellsGlobServers(hubprofCells)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 10 || strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("cells select %d columns, want 10\ngot  %v\nwant %v", len(got), got, want)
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
		wantBin := map[string]string{"a": "celeris", "ap": "celeris", "bp": "celeris", "v": "celeris_v1511", "vp": "celeris_v1511"}[servers.Prof2Kind(tag)]
		if c.Bin != wantBin {
			t.Errorf("%s: bin %q, want %q", c.Slug, c.Bin, wantBin)
		}
		if strings.Contains(c.Slug, "std-h1") && c.Bin != "celeris" {
			t.Errorf("%s: std-h1 must be X'-only (bin %q)", c.Slug, c.Bin)
		}
	}
	// scenario side: only ws-hub-broadcast-1024 matches any glob.
	hit := map[string]bool{}
	for _, s := range scenarios.Registry() {
		for _, col := range got {
			for _, g := range strings.Split(hubprofCells, ",") {
				if ok, _ := path.Match(g, s.Name()+"/"+col); ok {
					hit[s.Name()] = true
				}
			}
		}
	}
	if len(hit) != 1 || !hit["ws-hub-broadcast-1024"] {
		t.Errorf("scenarios selected %v, want only ws-hub-broadcast-1024", hit)
	}
}
