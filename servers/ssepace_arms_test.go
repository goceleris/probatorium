package servers

import (
	"slices"
	"testing"
)

func TestSSEPaceColumns(t *testing.T) {
	for _, e := range SPEngines {
		var want []string
		count := map[string]int{}
		pos := map[string]map[int]bool{}
		for k := 1; k <= 15; k++ {
			n := SPName(e, k)
			want = append(want, n)
			arm := SPRotation[k-1]
			count[arm]++
			if pos[arm] == nil {
				pos[arm] = map[int]bool{}
			}
			p := (k - 1) % 5
			if pos[arm][p] {
				t.Errorf("%s: arm %s in position %d twice", e, arm, p+1)
			}
			pos[arm][p] = true
			c, ok := Registry[n]
			if !ok {
				t.Fatalf("column %s not registered", n)
			}
			gb, _ := c.Bin.(GoBinary)
			wantMod := SPArms[arm].Module
			if wantMod == "" {
				wantMod = BaselineModule
			}
			if gb.ModuleDir != wantMod {
				t.Errorf("%s: module %q, want %q", n, gb.ModuleDir, wantMod)
			}
			if (arm == "twin") != (c.Framework == "celeris-baseline") {
				t.Errorf("%s: framework %q", n, c.Framework)
			}
			if c.SUTEnv[SPColumnEnv] != n || len(c.SUTEnv) != 1 {
				t.Errorf("%s: env %v", n, c.SUTEnv)
			}
		}
		for _, arm := range []string{"base", "x", "cut", "c2", "twin"} {
			if count[arm] != 3 {
				t.Errorf("%s: arm %s has %d windows", e, arm, count[arm])
			}
		}
		// base and x are adjacent in every window, base first or second
		for w := 0; w < 3; w++ {
			b, x := slices.Index(SPRotation[5*w:5*w+5], "base"), slices.Index(SPRotation[5*w:5*w+5], "x")
			if b < 0 || x < 0 || b-x != 1 && x-b != 1 {
				t.Errorf("%s window %d: base at %d, x at %d are not adjacent", e, w+1, b, x)
			}
		}
		var got []string
		for _, n := range Names() {
			if slices.Contains(want, n) {
				got = append(got, n)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: sorted order %v, want %v", e, got, want)
		}
	}
}
