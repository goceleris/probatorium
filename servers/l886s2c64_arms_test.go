package servers

import (
	"fmt"
	"sort"
	"testing"
)

// TestL886C64Columns recomputes the declared order from its RULES and compares it with the registered table.
func TestL886C64Columns(t *testing.T) {
	type slot struct{ typ, arm string }
	order := map[int][]slot{
		1: {{"epoll", "main"}, {"epoll", "main2"}, {"iouring", "main"}, {"iouring", "main2"}}, // main first, epoll first
		2: {{"iouring", "main2"}, {"iouring", "main"}, {"epoll", "main2"}, {"epoll", "main"}}, // main2 first, io_uring first
		3: {{"epoll", "main"}, {"epoll", "main2"}, {"iouring", "main"}, {"iouring", "main2"}}, // main first, epoll first
	}
	var want []string
	for w := 1; w <= 3; w++ {
		for i, s := range order[w] {
			want = append(want, fmt.Sprintf("pl886c-w%d-%02d-%s-64c-%s", w, i+1, s.typ, s.arm))
		}
	}
	if len(L886C64Columns) != 12 || len(want) != 12 || !sort.StringsAreSorted(want) {
		t.Fatalf("columns %d, rule-built %d, sorted %v", len(L886C64Columns), len(want), sort.StringsAreSorted(want))
	}
	for i, c := range L886C64Columns {
		if c.Name != want[i] {
			t.Fatalf("column %d is %s, the rules give %s", i, c.Name, want[i])
		}
		a, ok := Registry[c.Name]
		if !ok {
			t.Fatalf("%s is not registered", c.Name)
		}
		gb, ok := a.Bin.(GoBinary)
		if !ok || gb.ModuleDir != "servers/celeris_l886" || a.Framework != "celeris-l886c-"+c.Type+"-"+c.Arm || a.Framework == "celeris" ||
			a.Engine != c.Type+"-auto+upg-async" || a.FrameworkVersion != L886C64Version || a.SUTEnv != nil || a.Baseline {
			t.Fatalf("%s: %+v", c.Name, a)
		}
		if a.Capabilities != Registry["celeris-"+c.Type+"-auto+upg-async"].Capabilities {
			t.Fatalf("%s: capabilities differ from the base column", c.Name)
		}
	}
	if L886C64Version != L886MainVersion {
		t.Fatalf("the lane pin %s is not Stage 2's main pin %s", L886C64Version, L886MainVersion)
	}
}
