package servers

import (
	"sort"
	"strings"
	"testing"
)

func TestDSGColumns(t *testing.T) {
	var names []string
	pos := map[string]map[int]int{}
	win := map[int]map[string]bool{}
	for k := 1; k <= 30; k++ {
		n := DSGName(k)
		names = append(names, n)
		arm := DSGRotation[k-1]
		c, ok := Registry[n]
		if !ok || c.Framework != "celeris-dsp-"+arm || c.Engine != "iouring-h1-async" || c.SUTEnv[SFColumnEnv] != n || len(c.SUTEnv) != 1 {
			t.Fatalf("%s: %v %+v", n, ok, c)
		}
		if c.Bin.(GoBinary).ModuleDir != DSPModules[arm][0] || c.FrameworkVersion != DSPModules[arm][1] {
			t.Fatalf("%s: module %v %s", n, c.Bin, c.FrameworkVersion)
		}
		if pos[arm] == nil {
			pos[arm] = map[int]int{}
		}
		pos[arm][(k-1)%5]++
		if win[(k-1)/5] == nil {
			win[(k-1)/5] = map[string]bool{}
		}
		win[(k-1)/5][arm] = true
	}
	for w, arms := range win {
		if len(arms) != 5 {
			t.Fatalf("window %d holds %d arms, want 5", w+1, len(arms))
		}
	}
	if len(pos) != 5 {
		t.Fatalf("%d arms, want 5", len(pos))
	}
	for arm, p := range pos {
		total, twice := 0, 0
		for _, n := range p {
			total += n
			if n == 2 {
				twice++
			}
		}
		if len(p) != 5 || total != 6 || twice != 1 {
			t.Fatalf("arm %s positions %v, want all five, one of them twice", arm, p)
		}
	}
	if !sort.StringsAreSorted(names) {
		t.Fatal("names not in run order")
	}
	registered := 0
	for n := range Registry {
		if strings.HasPrefix(n, "pdsg-") {
			registered++
		}
	}
	if registered != 30 {
		t.Fatalf("%d pdsg- columns registered, want 30", registered)
	}
}
