package servers

import (
	"slices"
	"sort"
	"testing"
)

func TestLPCColumns(t *testing.T) {
	var names []string
	seen := map[string]int{}
	for w := 1; w <= 3; w++ {
		for p := 0; p < 5; p++ {
			n := LPCA2Name(w, p)
			names = append(names, n)
			c, ok := Registry[n]
			if !ok {
				t.Fatalf("%s not registered", n)
			}
			scen, _ := LPCA2Cell(w, p)
			seen[scen]++
			wantEngine := "epoll-h1-async"
			if scen == "get-json-h2" {
				wantEngine = "epoll-auto+upg-async"
			}
			gb := c.Bin.(GoBinary)
			if c.Engine != wantEngine || c.Framework != "celeris-lpc-diag" || gb.ModuleDir != "servers/celeris_lpdiag" || !slices.Equal(gb.BuildTags, []string{"lpcause"}) {
				t.Fatalf("%s: engine %s framework %s bin %+v", n, c.Engine, c.Framework, gb)
			}
			if c.SUTEnv[SFColumnEnv] != n || len(c.SUTEnv) != 1 {
				t.Fatalf("%s: env %v", n, c.SUTEnv)
			}
		}
	}
	for _, c := range LPCA2Cells {
		if seen[c[0]] != 3 {
			t.Fatalf("a2 cell %s appears %d times, want 3 (one per window)", c[0], seen[c[0]])
		}
	}
	pos := map[string][]int{}
	for k := 1; k <= 9; k++ {
		n := LPCBName(k)
		names = append(names, n)
		c, ok := Registry[n]
		if !ok {
			t.Fatalf("%s not registered", n)
		}
		arm := LPCBRotation[k-1]
		gb := c.Bin.(GoBinary)
		if c.Engine != "epoll-h1-async" || c.Framework != "celeris-lpc-"+arm || gb.ModuleDir != LPCModules[arm].Dir || len(gb.BuildTags) != 0 {
			t.Fatalf("%s: engine %s framework %s bin %+v", n, c.Engine, c.Framework, gb)
		}
		if c.SUTEnv[SFColumnEnv] != n || len(c.SUTEnv) != 1 {
			t.Fatalf("%s: env %v", n, c.SUTEnv)
		}
		pos[arm] = append(pos[arm], (k-1)%3)
	}
	for arm, p := range pos {
		sort.Ints(p)
		if !slices.Equal(p, []int{0, 1, 2}) {
			t.Fatalf("b arm %s positions %v: not once in each position", arm, p)
		}
	}
	if !sort.StringsAreSorted(names) {
		t.Fatalf("names are not in run order: %v", names)
	}
	// the main arms run d0dca668 and the plan arm 20612b71, untagged; only the diag module is tagged
	for dir, want := range map[string][]string{"celeris_lpbase": nil, "celeris_lp": nil, "celeris_lpdiag": {"lpcause"}} {
		got, err := ModuleBuildTags(dir)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("ModuleBuildTags(%s) = %v, %v; want %v", dir, got, err, want)
		}
	}
}
