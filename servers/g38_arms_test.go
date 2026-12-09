package servers

import (
	"slices"
	"testing"
)

func TestGMColumns(t *testing.T) {
	var want []string
	count := map[string]int{}
	pos := map[string]map[int]bool{}
	for k := 1; k <= 18; k++ {
		n := GMName(k)
		want = append(want, n)
		arm := GMRotation[k-1]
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
		if gb.ModuleDir != GMModules[arm] {
			t.Errorf("%s: module %q, want %q", n, gb.ModuleDir, GMModules[arm])
		}
		if c.Framework != "celeris" || c.Baseline {
			t.Errorf("%s: framework %q baseline %v", n, c.Framework, c.Baseline)
		}
		if c.SUTEnv[SFColumnEnv] != n || len(c.SUTEnv) != 1 {
			t.Errorf("%s: env %v", n, c.SUTEnv)
		}
	}
	for _, arm := range []string{"m", "b", "t", "c", "p", "s"} {
		if count[arm] != 3 {
			t.Errorf("arm %s has %d windows", arm, count[arm])
		}
	}
	adj := func(win []string, x, y string) bool {
		a, b := slices.Index(win, x), slices.Index(win, y)
		return a-b == 1 || b-a == 1
	}
	for w := 0; w < 3; w++ {
		win := GMRotation[6*w : 6*w+6]
		seen := map[string]bool{}
		for _, a := range win {
			seen[a] = true
		}
		if len(seen) != 6 {
			t.Errorf("window %d is not one of each arm: %v", w+1, win)
		}
		if !adj(win, "m", "b") || !adj(win, "p", "s") {
			t.Errorf("window %d: m/b or p/s not adjacent: %v", w+1, win)
		}
	}
	r := slices.Clone(GMRotation[0:6])
	slices.Reverse(r)
	if !slices.Equal(r, GMRotation[6:12]) {
		t.Errorf("window 2 %v is not window 1 reversed %v", GMRotation[6:12], r)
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
	a, b := Registry[GMName(1)], Registry[GMName(3)]
	if a.Framework != b.Framework || a.Engine != b.Engine {
		t.Errorf("m and t differ beyond the name")
	}
	// the six module directories exist as distinct dirs (m and t share one)
	if len(GMModules) != 6 {
		t.Errorf("GMModules has %d entries", len(GMModules))
	}
}
