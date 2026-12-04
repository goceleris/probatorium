package servers

import (
	"slices"
	"testing"
)

func TestCostC2Columns(t *testing.T) {
	for _, e := range CostC2Engines {
		base := Registry["celeris-"+e]
		c, ok := Registry[CostC2Name(e)]
		if !ok {
			t.Fatalf("column %s not registered", CostC2Name(e))
		}
		gb, _ := c.Bin.(GoBinary)
		if gb.ModuleDir != CostC2Module {
			t.Errorf("%s: module %q, want %q", c.Name, gb.ModuleDir, CostC2Module)
		}
		if c.Framework != base.Framework || c.Engine != base.Engine || c.Category != base.Category || c.Baseline || len(c.SUTEnv) != 0 {
			t.Errorf("%s differs from its base column or carries env %v", c.Name, c.SUTEnv)
		}
		// run order inside the engine block: candidate, the v1.5.11 twin, C2
		want := []string{"celeris-" + e, CostTwinName(e), CostC2Name(e)}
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
	if _, has := Registry[CostC2Name("std-h1")]; has {
		t.Error("std-h1 has no C2 column")
	}
}
