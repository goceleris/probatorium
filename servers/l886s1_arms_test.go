package servers

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// TestL886Columns recomputes the declared order from its RULES and compares it with the registered table.
func TestL886Columns(t *testing.T) {
	engines := []string{"epoll", "iouring", "adaptive"}
	cells := []string{"128c", "256c", "512c"}
	order := map[int][]int{1: {0, 1, 2}, 2: {1, 2, 0}, 3: {2, 0, 1}} // block order of the cells and position order of the engines, by window
	var want []string
	mainLeads := 0
	for w := 1; w <= 3; w++ {
		nn := 0
		for _, ci := range order[w] {
			for _, ei := range order[w] {
				lead, second := "main", "main2"
				if (w+ci+ei)%2 != 0 {
					lead, second = "main2", "main"
				} else {
					mainLeads++
				}
				for _, arm := range []string{lead, second} {
					nn++
					want = append(want, fmt.Sprintf("pl886-w%d-%02d-%s-%s-%s", w, nn, engines[ei], cells[ci], arm))
				}
			}
		}
	}
	if mainLeads != 13 {
		t.Fatalf("main leads %d pairs, the declaration says 13 of 27", mainLeads)
	}
	if len(L886Columns) != 54 || len(want) != 54 {
		t.Fatalf("columns %d, rule-built %d, want 54", len(L886Columns), len(want))
	}
	if !sort.StringsAreSorted(want) {
		t.Fatalf("the rule-built names are not in run order")
	}
	for i, c := range L886Columns {
		if c.Name != want[i] {
			t.Fatalf("column %d is %s, the rules give %s", i, c.Name, want[i])
		}
		a, ok := Registry[c.Name]
		if !ok {
			t.Fatalf("%s is not registered", c.Name)
		}
		if a.Framework == "celeris" || a.Framework != "celeris-l886-"+c.Arm || a.Baseline || a.SUTEnv != nil {
			t.Fatalf("%s: framework %q baseline %v env %v", c.Name, a.Framework, a.Baseline, a.SUTEnv)
		}
		if a.Engine != c.Engine+"-auto+upg-async" || !strings.HasSuffix(a.Name, "-"+c.Arm) {
			t.Fatalf("%s: engine %s", c.Name, a.Engine)
		}
		gb, ok := a.Bin.(GoBinary)
		if !ok || gb.ModuleDir != L886Module || len(gb.BuildTags) != 0 {
			t.Fatalf("%s: bin %+v", c.Name, a.Bin)
		}
		base := Registry["celeris-"+c.Engine+"-auto+upg-async"]
		if a.Capabilities != base.Capabilities || a.Category != "celeris" || a.Language != "go" {
			t.Fatalf("%s: capabilities or category differ from the base column", c.Name)
		}
		if a.FrameworkVersion != L886Version || !strings.HasSuffix(L886Version, "-"+"69d8f0678945") {
			t.Fatalf("%s: version %s", c.Name, a.FrameworkVersion)
		}
	}
	// the module that the columns run from is the pinned copy
	if Registry["celeris-adaptive-auto+upg-async"].Bin.(GoBinary).ModuleDir != "servers/celeris" {
		t.Fatalf("the base column no longer runs from servers/celeris")
	}
}
