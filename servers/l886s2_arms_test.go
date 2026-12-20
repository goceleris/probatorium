package servers

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// TestL886BColumns recomputes the declared order from its RULES and compares it with the registered table.
func TestL886BColumns(t *testing.T) {
	types := []string{"epoll", "iouring", "adaptive", "cand"}
	cells := []string{"64c", "104c", "128c", "256c", "512c"}
	shc := map[int]int{1: 0, 2: 2, 3: 4}
	sht := map[int]int{1: 0, 2: 1, 3: 2}
	var want []string
	mainLeads := 0
	for w := 1; w <= 3; w++ {
		nn := 0
		for i := 0; i < 5; i++ {
			ci := (i + shc[w]) % 5
			for j := 0; j < 4; j++ {
				ti := (j + sht[w]) % 4
				lead, second := "main", "main2"
				if (w+ci+ti)%2 != 0 {
					lead, second = "main2", "main"
				} else {
					mainLeads++
				}
				for _, arm := range []string{lead, second} {
					nn++
					want = append(want, fmt.Sprintf("pl886b-w%d-%02d-%s-%s-%s", w, nn, types[ti], cells[ci], arm))
				}
			}
		}
	}
	if len(L886BColumns) != 120 || len(want) != 120 {
		t.Fatalf("columns %d, rule-built %d, want 120", len(L886BColumns), len(want))
	}
	if !sort.StringsAreSorted(want) {
		t.Fatalf("the rule-built names are not in run order")
	}
	if mainLeads != 30 {
		t.Fatalf("main leads %d of 60 pairs, the rule gives 30", mainLeads)
	}
	for i, c := range L886BColumns {
		if c.Name != want[i] {
			t.Fatalf("column %d is %s, the rules give %s", i, c.Name, want[i])
		}
		a, ok := Registry[c.Name]
		if !ok {
			t.Fatalf("%s is not registered", c.Name)
		}
		engine, module, version := c.Type, L886MainModule, L886MainVersion
		if c.Type == "cand" {
			engine, module, version = "adaptive", L886CandModule, L886CandVersion
		}
		if a.Framework == "celeris" || a.Framework != "celeris-l886b-"+c.Type+"-"+c.Arm || a.Baseline || a.SUTEnv != nil {
			t.Fatalf("%s: framework %q baseline %v env %v", c.Name, a.Framework, a.Baseline, a.SUTEnv)
		}
		if a.Engine != engine+"-auto+upg-async" || !strings.HasSuffix(a.Name, "-"+c.Arm) {
			t.Fatalf("%s: engine %s", c.Name, a.Engine)
		}
		gb, ok := a.Bin.(GoBinary)
		if !ok || gb.ModuleDir != module || len(gb.BuildTags) != 0 {
			t.Fatalf("%s: bin %+v", c.Name, a.Bin)
		}
		if a.FrameworkVersion != version || a.Category != "celeris" || a.Language != "go" || a.Capabilities != Registry["celeris-"+engine+"-auto+upg-async"].Capabilities {
			t.Fatalf("%s: version %s or capabilities differ", c.Name, a.FrameworkVersion)
		}
	}
	if !strings.HasSuffix(L886CandVersion, "-58a837defd92") || !strings.HasSuffix(L886MainVersion, "-69d8f0678945") {
		t.Fatalf("pins: %s %s", L886MainVersion, L886CandVersion)
	}
}
