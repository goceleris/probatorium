package servers

import (
	"slices"
	"testing"
)

func TestSF2Columns(t *testing.T) {
	var want []string
	count := map[string]int{}
	pos := map[string]map[int]bool{}
	for k := 1; k <= 18; k++ {
		n := SF2Name(k)
		want = append(want, n)
		arm := SF2Rotation[k-1]
		count[arm]++
		if pos[arm] == nil {
			pos[arm] = map[int]bool{}
		}
		p := (k - 1) % 6
		if pos[arm][p] {
			t.Errorf("arm %s in position %d twice", arm, p+1)
		}
		pos[arm][p] = true
		c, ok := Registry[n]
		if !ok {
			t.Fatalf("column %s not registered", n)
		}
		gb, _ := c.Bin.(GoBinary)
		wantMod := SF2Modules[arm]
		if wantMod == "" {
			wantMod = BaselineModule
		}
		if gb.ModuleDir != wantMod {
			t.Errorf("%s: module %q, want %q", n, gb.ModuleDir, wantMod)
		}
		if (arm == "v1511") != (c.Framework == "celeris-baseline") {
			t.Errorf("%s: framework %q", n, c.Framework)
		}
		if c.SUTEnv[SFColumnEnv] != n || len(c.SUTEnv) != 1 {
			t.Errorf("%s: env %v", n, c.SUTEnv)
		}
	}
	for _, arm := range []string{"v1511", "main", "main2", "idle", "loop12", "both"} {
		if count[arm] != 3 {
			t.Errorf("arm %s has %d windows", arm, count[arm])
		}
	}
	for w := 0; w < 3; w++ {
		win := SF2Rotation[6*w : 6*w+6]
		seen := map[string]bool{}
		for _, a := range win {
			seen[a] = true
		}
		if len(seen) != 6 {
			t.Errorf("window %d is not one of each arm: %v", w+1, win)
		}
		a, b := slices.Index(win, "v1511"), slices.Index(win, "main")
		if a-b != 1 && b-a != 1 {
			t.Errorf("window %d: v1511 at %d and main at %d are not adjacent", w+1, a, b)
		}
	}
	// window 2 is window 1 reversed
	r := slices.Clone(SF2Rotation[0:6])
	slices.Reverse(r)
	if !slices.Equal(r, SF2Rotation[6:12]) {
		t.Errorf("window 2 %v is not window 1 reversed %v", SF2Rotation[6:12], r)
	}
	var got []string
	for _, n := range Names() {
		if slices.Contains(want, n) {
			got = append(got, n)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("sorted order %v, want %v", got, want)
	}
	// main and main2 are the same module with the same env but the name
	a, b := Registry[SF2Name(2)], Registry[SF2Name(6)]
	if a.Framework != b.Framework || a.Engine != b.Engine {
		t.Errorf("main and main2 differ beyond the name")
	}
}
