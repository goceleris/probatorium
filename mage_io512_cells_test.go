//go:build mage

package main

import (
	"sort"
	"strings"
	"testing"
)

// TestIO512CellsSelectExactly: the IO512 lane's cells expressions select exactly the 32 columns of one block (16 reps x main and v1.5.11), in execution order, the right
// binary per arm, and the leader alternates by rep (each arm leads 8 reps and runs last in 8).
func TestIO512CellsSelectExactly(t *testing.T) {
	for _, blk := range []struct{ tag, glob string }{{"i", "get-simple-512c/pio512i-*"}, {"e", "get-simple-512c/pio512e-*"}} {
		got, err := cellsGlobServers(blk.glob)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 32 {
			t.Fatalf("block %s: %d columns, want 32: %v", blk.tag, len(got), got)
		}
		if !sort.StringsAreSorted(got) {
			t.Errorf("block %s: columns are not in sorted order", blk.tag)
		}
		cols, err := resolveBenchColumns(strings.Join(got, ","))
		if err != nil {
			t.Fatal(err)
		}
		lead := map[string]int{}
		for i, c := range cols {
			arm := c.Slug[strings.LastIndex(c.Slug, "-")+1:]
			wantBin := map[string]string{"x": "celeris", "b": "celeris_v1511"}[arm]
			if c.Bin != wantBin {
				t.Errorf("%s: bin %q, want %q", c.Slug, c.Bin, wantBin)
			}
			if len(c.Env) != 0 {
				t.Errorf("%s: env %v, want none", c.Slug, c.Env)
			}
			if i%2 == 0 {
				lead[arm]++
			}
		}
		if lead["x"] != 8 || lead["b"] != 8 {
			t.Errorf("block %s: leaders %v, want 8 and 8", blk.tag, lead)
		}
	}
}
