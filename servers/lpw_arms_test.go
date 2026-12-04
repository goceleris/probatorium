package servers

import (
	"sort"
	"testing"
)

func TestLPWColumns(t *testing.T) {
	var names []string
	perArm := map[string][]int{}
	perPos := map[int][]string{}
	for k := 1; k <= 12; k++ {
		arm := LPWRotation[k-1]
		for _, p := range []string{"h1", "h2"} {
			n := LPWName(k, p)
			names = append(names, n)
			c, ok := Registry[n]
			if !ok {
				t.Fatalf("%s not registered", n)
			}
			if c.Framework == "celeris" || c.SUTEnv[SFColumnEnv] != n || len(c.SUTEnv) != 1 {
				t.Fatalf("%s: framework %q env %v", n, c.Framework, c.SUTEnv)
			}
			want := "epoll-h1-async"
			if p == "h2" {
				want = "epoll-auto+upg-async"
			}
			if c.Engine != want {
				t.Fatalf("%s: engine %s", n, c.Engine)
			}
			if c.Bin.(GoBinary).ModuleDir != LPWModules[arm][0] {
				t.Fatalf("%s: module %v", n, c.Bin)
			}
		}
		perArm[arm] = append(perArm[arm], (k-1)%4)
		perPos[(k-1)%4] = append(perPos[(k-1)%4], arm)
	}
	if len(perArm) != 4 {
		t.Fatalf("arms %v", perArm)
	}
	for arm, pos := range perArm {
		sort.Ints(pos)
		if len(pos) != 3 || pos[0] == pos[1] || pos[1] == pos[2] {
			t.Fatalf("arm %s positions %v: not three different positions", arm, pos)
		}
	}
	for pos, arms := range perPos {
		seen := map[string]bool{}
		for _, a := range arms {
			seen[a] = true
		}
		if len(arms) != 3 || len(seen) != 3 {
			t.Fatalf("position %d holds %v: not three different arms", pos, arms)
		}
	}
	for w := 0; w < 3; w++ {
		seen := map[string]bool{}
		for k := 4*w + 1; k <= 4*w+4; k++ {
			seen[LPWRotation[k-1]] = true
		}
		if len(seen) != 4 {
			t.Fatalf("window %d does not hold each arm once", w+1)
		}
	}
	if !sort.StringsAreSorted(names) {
		t.Fatalf("names are not in run order: %v", names)
	}
}
