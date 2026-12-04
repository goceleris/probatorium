package servers

import (
	"sort"
	"testing"
)

func TestLPMColumns(t *testing.T) {
	for _, e := range LPMEngines {
		var names []string
		perArm := map[string][]int{}
		for k := 1; k <= 9; k++ {
			for _, p := range []string{"h1", "h2"} {
				n := LPMName(e, k, p)
				names = append(names, n)
				c, ok := Registry[n]
				if !ok {
					t.Fatalf("%s not registered", n)
				}
				if c.Framework == "celeris" || c.SUTEnv[SFColumnEnv] != n || len(c.SUTEnv) != 1 {
					t.Fatalf("%s: framework %q env %v", n, c.Framework, c.SUTEnv)
				}
				want := "-h1-async"
				if p == "h2" {
					want = "-auto+upg-async"
				}
				if c.Engine != e+want {
					t.Fatalf("%s: engine %s", n, c.Engine)
				}
				if c.Bin.(GoBinary).ModuleDir != LPMModules[LPMRotation[k-1]][0] {
					t.Fatalf("%s: module %v", n, c.Bin)
				}
			}
			perArm[LPMRotation[k-1]] = append(perArm[LPMRotation[k-1]], (k-1)%3)
		}
		for arm, pos := range perArm {
			sort.Ints(pos)
			if len(pos) != 3 || pos[0] != 0 || pos[1] != 1 || pos[2] != 2 {
				t.Fatalf("%s arm %s positions %v: not once in each position", e, arm, pos)
			}
		}
		if !sort.StringsAreSorted(names) {
			t.Fatalf("%s matrix names are not in run order: %v", e, names)
		}
	}
	for _, e := range LPSStallEngines {
		var sn []string
		cnt := map[string]int{}
		for seq := 1; seq <= 32; seq++ {
			n := LPSName(e, seq)
			sn = append(sn, n)
			c, ok := Registry[n]
			if !ok || c.Engine != e+"-h1-async" || c.Framework == "celeris" {
				t.Fatalf("stall column %s: %v %+v", n, ok, c)
			}
			_, arm := LPSArm(seq)
			cnt[arm]++
		}
		if cnt["x"] != 16 || cnt["l"] != 16 || !sort.StringsAreSorted(sn) {
			t.Fatalf("stall %s: counts %v sorted %v", e, cnt, sort.StringsAreSorted(sn))
		}
	}
}
