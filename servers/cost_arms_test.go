package servers

import (
	"reflect"
	"slices"
	"testing"
)

func TestCostColumnsRegistered(t *testing.T) {
	for _, e := range CostEngines {
		base := Registry["celeris-"+e]
		far, ok := Registry[CostFarName(e)]
		if !ok {
			t.Fatalf("column %s not registered", CostFarName(e))
		}
		if far.Framework != base.Framework || far.Engine != base.Engine || far.Category != base.Category || far.Baseline || !reflect.DeepEqual(far.Bin, base.Bin) {
			t.Errorf("%s differs from its base column", far.Name)
		}
		if len(far.SUTEnv) != 1 || far.SUTEnv[CostMaxConnsEnv] != "1048576" {
			t.Errorf("%s: env %v, want only %s=1048576", far.Name, far.SUTEnv, CostMaxConnsEnv)
		}
		if len(base.SUTEnv) != 0 {
			t.Errorf("celeris-%s carries env %v: the plain column must leave MaxConns unset", e, base.SUTEnv)
		}
		tw, ok := Registry[CostTwinName(e)]
		if !ok {
			t.Fatalf("twin %s not registered", CostTwinName(e))
		}
		if tw.Framework != "celeris-baseline" || tw.FrameworkVersion != BaselineCelerisVersion || tw.Engine != base.Engine || tw.Baseline {
			t.Errorf("%s is not the baseline-labelled twin of its main column: %+v", tw.Name, tw)
		}
		if gb, ok := tw.Bin.(GoBinary); !ok || gb.ModuleDir != BaselineModule {
			t.Errorf("%s must run from %s, got %v", tw.Name, BaselineModule, tw.Bin)
		}
		if len(tw.SUTEnv) != 0 {
			t.Errorf("%s carries env %v: the twin must run with no switch", tw.Name, tw.SUTEnv)
		}
		// Run order inside the engine block: candidate, twin, far, near (loop engines).
		want := []string{"celeris-" + e, CostTwinName(e), CostFarName(e)}
		if slices.Contains(CostNearEngines, e) {
			want = append(want, CostNearName(e))
			nr, ok := Registry[CostNearName(e)]
			if !ok {
				t.Fatalf("column %s not registered", CostNearName(e))
			}
			if nr.Framework != base.Framework || nr.Engine != base.Engine || nr.Category != base.Category || nr.Baseline || !reflect.DeepEqual(nr.Bin, base.Bin) {
				t.Errorf("%s differs from its base column", nr.Name)
			}
			if len(nr.SUTEnv) != 1 || nr.SUTEnv[CostMaxConnsEnv] != "8192" {
				t.Errorf("%s: env %v, want only %s=8192", nr.Name, nr.SUTEnv, CostMaxConnsEnv)
			}
		} else if _, has := Registry[CostNearName(e)]; has {
			t.Errorf("%s must not exist: only the epoll and io_uring engines get a near column", CostNearName(e))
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
}
