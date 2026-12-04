package servers

import (
	"slices"
	"testing"
)

// The XM arm's column order: inside every engine block the limit columns come first, then the plain column and its twin.
func TestCostLimitFirst(t *testing.T) {
	var cols []string
	var want []string
	for _, e := range slices.Sorted(slices.Values(CostEngines)) { // the blocks run in sorted engine order
		cols = append(cols, "celeris-"+e, CostTwinName(e), CostFarName(e))
		block := []string{CostFarName(e)}
		if slices.Contains(CostNearEngines, e) {
			cols = append(cols, CostNearName(e))
			block = append(block, CostNearName(e))
		}
		want = append(want, block...)
		want = append(want, "celeris-"+e, CostTwinName(e))
	}
	var fromRegistry []string
	for _, n := range Names() {
		if slices.Contains(cols, n) {
			fromRegistry = append(fromRegistry, n)
		}
	}
	// The registry's sorted order of the 14 columns is the 5 Dec run order; the XM order of the same set is `want`.
	if len(fromRegistry) != len(cols) || len(cols) != 14 {
		t.Fatalf("registry gave %d of %d cost columns (want 14)", len(fromRegistry), len(cols))
	}
	got := CostLimitFirst(fromRegistry)
	if !slices.Equal(got, want) {
		t.Errorf("XM order\n got %v\nwant %v", got, want)
	}
	// No limit column in the list: unchanged (a copy).
	plain := []string{"celeris-epoll-h1-async", "celeris-epoll-h1-async-v1511-b1", "celeris-std-h1"}
	if g := CostLimitFirst(plain); !slices.Equal(g, plain) {
		t.Errorf("plain list changed: %v", g)
	}
	// A limit column whose plain candidate is absent stays where it is; the input is not modified.
	odd := []string{"celeris-std-h1-zmcfar", "celeris-epoll-h1-async-v1511-b1", "celeris-epoll-h1-async-zmcfar"}
	orig := slices.Clone(odd)
	if g := CostLimitFirst(odd); !slices.Equal(g, orig) || !slices.Equal(odd, orig) {
		t.Errorf("orphan limit columns moved or input modified: %v", g)
	}
}
