package servers

import (
	"sort"
	"testing"
)

func TestYGPColumns(t *testing.T) {
	var names []string
	perArm := map[string][]int{}
	for k := 1; k <= 18; k++ {
		arm := YGPRotation[k-1]
		n := YGPName(k)
		names = append(names, n)
		c, ok := Registry[n]
		if !ok {
			t.Fatalf("%s not registered", n)
		}
		a := YGPArms[arm]
		ga := YGateArms[a.Yield]
		gb := c.Bin.(GoBinary)
		if c.Framework != "celeris-ygate-"+a.Yield || c.Engine != "epoll-h1-async" || gb.ModuleDir != ga.Module || len(gb.BuildTags) != len(ga.Tags) {
			t.Fatalf("%s: framework %q engine %q bin %+v", n, c.Framework, c.Engine, gb)
		}
		if len(c.SUTEnv) != 3 || c.SUTEnv[YGateColumnEnv] != n || c.SUTEnv["GOMAXPROCS"] != a.GOMAXPROCS || c.SUTEnv["PROBATORIUM_CELERIS_WORKERS"] != "16" {
			t.Fatalf("%s: env %v", n, c.SUTEnv)
		}
		perArm[arm] = append(perArm[arm], (k-1)%6)
	}
	if len(perArm) != 6 {
		t.Fatalf("arms %v", perArm)
	}
	for arm, pos := range perArm {
		sort.Ints(pos)
		if len(pos) != 3 || pos[0] == pos[1] || pos[1] == pos[2] {
			t.Fatalf("arm %s positions %v", arm, pos)
		}
	}
	follows := map[[2]string]int{}
	for w := 0; w < 3; w++ {
		seen := map[string]bool{}
		for p := 0; p < 6; p++ {
			seen[YGPRotation[6*w+p]] = true
			if p > 0 {
				follows[[2]string{YGPRotation[6*w+p-1], YGPRotation[6*w+p]}]++
			}
		}
		if len(seen) != 6 {
			t.Fatalf("window %d holds %v", w+1, seen)
		}
	}
	for pair, n := range follows {
		if n > 1 {
			t.Fatalf("%s follows %s %d times", pair[1], pair[0], n)
		}
	}
	if !sort.StringsAreSorted(names) {
		t.Fatalf("names are not in run order: %v", names)
	}
}
