package servers

import (
	"slices"
	"testing"
)

func TestCostC2Columns(t *testing.T) {
	for _, v := range CostC2Variants {
		for _, e := range v.Engines {
			base := Registry["celeris-"+e]
			c, ok := Registry[CostC2Name(e, v.Suffix)]
			if !ok {
				t.Fatalf("column %s not registered", CostC2Name(e, v.Suffix))
			}
			gb, _ := c.Bin.(GoBinary)
			if gb.ModuleDir != v.Module {
				t.Errorf("%s: module %q, want %q", c.Name, gb.ModuleDir, v.Module)
			}
			if c.Framework != base.Framework || c.Engine != base.Engine || c.Category != base.Category || c.Baseline || len(c.SUTEnv) != 0 {
				t.Errorf("%s differs from its base column or carries env %v", c.Name, c.SUTEnv)
			}
		}
	}
	// run order inside an engine block: candidate, the v1.5.11 twin, then the control columns zc2, zc2a, zc2b
	for _, e := range []string{"adaptive-auto+upg-async", "epoll-h1-async", "iouring-h1-async"} {
		want := []string{"celeris-" + e, CostTwinName(e)}
		for _, v := range CostC2Variants {
			if slices.Contains(v.Engines, e) {
				want = append(want, CostC2Name(e, v.Suffix))
			}
		}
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
	if _, has := Registry[CostC2Name("std-h1", "zc2")]; has {
		t.Error("std-h1 has no control column")
	}
	if _, has := Registry[CostC2Name("epoll-h1-async", "zc2b")]; has {
		t.Error("only the adaptive engine has a zc2b column")
	}
}
