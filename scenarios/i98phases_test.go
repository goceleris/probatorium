package scenarios

import (
	"sort"
	"strings"
	"testing"
	"time"
)

// Lane ITM98-COST: the phase scenarios, their names and sort order, and the facets the runner reads.

func i98Names() []string {
	out := []string{"get-simple-64c", "get-simple-104c", "get-simple-208c"}
	for _, h := range I98Hosts {
		p := "i98" + h.X
		out = append(out, p+"-ph-1-burst", p+"-ph-2-light-lo", p+"-ph-2-light-band", p+"-ph-2-churn", p+"-hl-1-high", p+"-rs-1-burst", p+"-rs-2-light")
		for i := 1; i <= 16; i++ {
			out = append(out, p+"-cy-"+string(rune('0'+i/10))+string(rune('0'+i%10))+map[bool]string{true: "-hi", false: "-lo"}[i%2 == 1])
		}
	}
	return out
}

func init() { expectedRegistry = append(expectedRegistry, i98Names()...) }

func TestI98PhaseOrderAndFacets(t *testing.T) {
	t.Parallel()
	for _, h := range I98Hosts {
		p := "i98" + h.X
		byName := map[string]Scenario{}
		var names []string
		for _, s := range Registry() {
			if strings.HasPrefix(s.Name(), p+"-") {
				byName[s.Name()] = s
				names = append(names, s.Name())
			}
		}
		if len(names) != 23 || !sort.StringsAreSorted(names) {
			t.Fatalf("%s: %d phase scenarios, sorted=%v", p, len(names), sort.StringsAreSorted(names))
		}
		idx := func(n string) int { return sort.SearchStrings(names, n) }
		for _, pair := range [][2]string{{"-ph-1-burst", "-ph-2-light-lo"}, {"-ph-1-burst", "-ph-2-light-band"}, {"-ph-1-burst", "-ph-2-churn"}, {"-rs-1-burst", "-rs-2-light"}, {"-cy-01-hi", "-cy-02-lo"}, {"-cy-15-hi", "-cy-16-lo"}} {
			if idx(p+pair[0]) >= idx(p+pair[1]) {
				t.Errorf("%s: %s must sort before %s", p, pair[0], pair[1])
			}
		}
		if m := byName[p+"-hl-1-high"].(DurationMultiplier).DurationMult(); m != 2 {
			t.Errorf("hl duration multiplier %d, want 2", m)
		}
		if m := byName[p+"-ph-1-burst"].(DurationMultiplier).DurationMult(); m != 1 {
			t.Errorf("burst duration multiplier %d, want 1", m)
		}
		rs := byName[p+"-rs-1-burst"].(ResidentHost)
		if sp := rs.Residents(); sp == nil || sp.SSE != 8 || sp.H2C != 8 || sp.OpenAfter != 15*time.Second || rs.ClosesResidents() {
			t.Errorf("rs-1-burst residents wrong: %+v", sp)
		}
		rl := byName[p+"-rs-2-light"].(ResidentHost)
		if rl.Residents() != nil || !rl.ClosesResidents() {
			t.Errorf("rs-2-light must close the residents and open none")
		}
		for n, s := range byName {
			if n != p+"-rs-1-burst" && s.(ResidentHost).Residents() != nil {
				t.Errorf("%s opens residents", n)
			}
		}
		ch := byName[p+"-ph-2-churn"].Workload("http://x")
		if !ch.DisableKeepAlive || ch.PoolSize != 1 || ch.Connections != 32 || ch.Rate != ChurnRate || ChurnRate != 4000 {
			t.Errorf("churn workload %+v", ch)
		}
		if w := byName[p+"-ph-1-burst"].Workload("http://x"); w.Connections != h.Burst || w.DisableKeepAlive || w.Rate != 0 {
			t.Errorf("burst workload %+v", w)
		}
		for i := 1; i <= 16; i++ {
			w := byName[names[idx(p+"-cy-01-hi")+i-1]].Workload("http://x")
			want := h.CyLo
			if i%2 == 1 {
				want = h.CyHi
			}
			if w.Connections != want {
				t.Errorf("%s cycle %d connections %d want %d", p, i, w.Connections, want)
			}
		}
	}
	for n, c := range map[string]int{"get-simple-64c": 64, "get-simple-104c": 104, "get-simple-208c": 208} {
		s := findScenario(t, n)
		if w := s.Workload("http://x"); w.Connections != c {
			t.Errorf("%s connections %d", n, w.Connections)
		}
	}
}
