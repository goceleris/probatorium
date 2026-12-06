package servers

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestMCP99Columns(t *testing.T) {
	var want []string
	count := map[string]int{}
	for k := 1; k <= 9; k++ {
		n := MCPName(k)
		want = append(want, n)
		count[MCPRotation[k-1]]++
		c, ok := Registry[n]
		if !ok {
			t.Fatalf("column %s not registered", n)
		}
		gb, _ := c.Bin.(GoBinary)
		if gb.ModuleDir != "servers/celeris" || c.Framework != "celeris" || c.Baseline {
			t.Errorf("%s: module %q framework %q baseline %v: want the main celeris module", n, gb.ModuleDir, c.Framework, c.Baseline)
		}
		if c.SUTEnv[MCPLoopConnsEnv] != "1" || c.SUTEnv[MCPColumnEnv] != n {
			t.Errorf("%s: env %v", n, c.SUTEnv)
		}
		far := strings.HasSuffix(n, "-far")
		if _, has := c.SUTEnv[CostMaxConnsEnv]; has != far || (far && c.SUTEnv[CostMaxConnsEnv] != CostMaxConnsFar) {
			t.Errorf("%s: MaxConns env %v (far=%v)", n, c.SUTEnv, far)
		}
		if len(c.SUTEnv) != 2+map[bool]int{true: 1}[far] {
			t.Errorf("%s: unexpected env %v", n, c.SUTEnv)
		}
	}
	// each arm three times, each arm once in each position of a window, windows are consecutive triples
	if count["plain"] != 3 || count["plain2"] != 3 || count["far"] != 3 {
		t.Errorf("arm counts %v", count)
	}
	for pos := 0; pos < 3; pos++ {
		seen := map[string]bool{}
		for w := 0; w < 3; w++ {
			seen[MCPRotation[3*w+pos]] = true
		}
		if len(seen) != 3 {
			t.Errorf("position %d holds %v: each arm must occupy each position once", pos+1, seen)
		}
	}
	for w := 0; w < 3; w++ {
		seen := map[string]bool{}
		for pos := 0; pos < 3; pos++ {
			seen[MCPRotation[3*w+pos]] = true
		}
		if len(seen) != 3 {
			t.Errorf("window %d is not one of each arm: %v", w+1, seen)
		}
	}
	// the sorted run order is the slot order, and the plain epoll column is not in it
	var got []string
	for _, n := range Names() {
		if slices.Contains(want, n) {
			got = append(got, n)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("sorted order %v, want %v", got, want)
	}
	// CostLimitFirst (XM column order) leaves these columns where they are
	if !slices.Equal(CostLimitFirst(want), want) {
		t.Errorf("CostLimitFirst moved the lane's columns: %v", CostLimitFirst(want))
	}
	// plain and plain2 differ in the name only
	a, b := Registry[MCPName(1)], Registry[MCPName(2)]
	a.Name, b.Name = "", ""
	a.SUTEnv = map[string]string{MCPLoopConnsEnv: "1"}
	b.SUTEnv = map[string]string{MCPLoopConnsEnv: "1"}
	if !reflect.DeepEqual(a.Bin, b.Bin) || a.Engine != b.Engine || a.Framework != b.Framework {
		t.Errorf("plain and plain2 differ beyond the name: %+v vs %+v", a, b)
	}
}
