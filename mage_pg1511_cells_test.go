//go:build mage

package main

import (
	"sort"
	"strings"
	"testing"

	"github.com/goceleris/probatorium/servers"
)

// pg1511Cells is the cells expression of the PG1511 queues (pg1511-lane.sh writes the same string): the three Postgres driver scenarios on the columns of
// ONE layout only.
func pg1511Cells(layout string) string {
	g := "celeris-*-z" + layout + "s*"
	return "driver-pg-read/" + g + ",driver-pg-read-range/" + g + ",driver-pgsql-read/" + g + ",!*/celeris-std-h1,!*/celeris-*-wgomaxprocs"
}

// TestPG1511CellsSelectExactlyOneLayout is the load-bearing selection check of the PG1511 lane: for every layout the queue's cells expression must make mage
// schedule exactly the 8 x K columns of that layout, no base column, no pair-head arm, no other layout, and in the slot order inside each engine.
func TestPG1511CellsSelectExactlyOneLayout(t *testing.T) {
	for layout, rows := range servers.PG1511Layouts {
		var want []string
		engines := map[string]bool{}
		for ei, e := range []string{"adaptive-auto+upg-async", "adaptive-h1-async", "epoll-auto+upg-async", "epoll-h1-async", "epoll-h1-sync", "iouring-auto+upg-async", "iouring-h1-async", "iouring-h1-sync"} {
			engines[e] = true
			for si, tag := range rows[ei] {
				want = append(want, servers.PG1511Name(e, layout, si+1, tag))
			}
		}
		sort.Strings(want)
		got, err := cellsGlobServers(pg1511Cells(layout))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%s: cells select %d columns, want %d\ngot  %v\nwant %v", layout, len(got), len(want), got, want)
		}
		if len(got) != 8*len(rows[0]) {
			t.Errorf("%s: %d columns, want %d", layout, len(got), 8*len(rows[0]))
		}
		// the same columns through resolveBenchColumns (competitors=all, the glob set), in sorted = run order
		cols, err := resolveBenchColumns(strings.Join(got, ","))
		if err != nil {
			t.Fatal(err)
		}
		for i, c := range cols {
			if c.Slug != got[i] {
				t.Errorf("%s: column %d is %s, want %s (sorted order)", layout, i, c.Slug, got[i])
			}
			a := servers.Registry[c.Slug]
			tag := c.Slug[strings.LastIndex(c.Slug, "-")+1:]
			switch servers.PG1511Kind(tag) {
			case "hd":
				if c.Env[servers.PG1511DriverEnv] != "50" || len(c.Env) != 1 {
					t.Errorf("%s: hd column env %v", c.Slug, c.Env)
				}
			default:
				if len(c.Env) != 0 {
					t.Errorf("%s: env %v on a %s column", c.Slug, c.Env, tag)
				}
			}
			wantBin := map[string]string{"h": "celeris", "hd": "celeris", "x": "celeris_x", "v": "celeris_v1511"}[servers.PG1511Kind(tag)]
			if c.Bin != wantBin {
				t.Errorf("%s: bin %q, want %q", c.Slug, c.Bin, wantBin)
			}
			_ = a
		}
	}
}
