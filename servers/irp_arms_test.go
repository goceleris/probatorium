package servers

import (
	"sort"
	"testing"
)

func TestIRPColumns(t *testing.T) {
	for _, e := range IRPEngines {
		var names []string
		pos := map[string]map[int]bool{}
		for k := 1; k <= 12; k++ {
			n := IRPName(e, k)
			names = append(names, n)
			c, ok := Registry[n]
			if !ok || c.Framework == "celeris" || c.Engine != e+"-h1-async" || c.SUTEnv[SFColumnEnv] != n || len(c.SUTEnv) != 1 {
				t.Fatalf("%s: %v %+v", n, ok, c)
			}
			arm := IRPRotation[k-1]
			if c.Bin.(GoBinary).ModuleDir != IRPModules[arm][0] {
				t.Fatalf("%s: module %v", n, c.Bin)
			}
			if pos[arm] == nil {
				pos[arm] = map[int]bool{}
			}
			pos[arm][(k-1)%4] = true
		}
		for arm, p := range pos {
			if len(p) != 3 {
				t.Fatalf("%s arm %s sits in %d distinct positions, want 3", e, arm, len(p))
			}
		}
		if !sort.StringsAreSorted(names) {
			t.Fatalf("%s names not in run order", e)
		}
	}
}
