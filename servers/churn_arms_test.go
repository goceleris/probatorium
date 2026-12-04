package servers

import (
	"slices"
	"testing"
)

// TestChurnNoDeferArm pins the CHURN lane's extra column (churn_arms.go): the same main binary, engine, capabilities and framework as celeris-epoll-h1-async, not Baseline (visible with
// baseline=false), the SUT environment exactly PROBATORIUM_CELERIS_DISABLE_DEFER_ACCEPT=1 and nothing else, and its place in Names() after the A1 B1 B2 A2 set and the -wgomaxprocs arm of its engine.
func TestChurnNoDeferArm(t *testing.T) {
	m := Registry["celeris-epoll-h1-async"]
	a, ok := Registry[ChurnNoDeferName]
	if !ok {
		t.Fatalf("%s missing", ChurnNoDeferName)
	}
	if a.Baseline || a.Engine != m.Engine || a.Capabilities != m.Capabilities || a.Category != m.Category || a.Framework != "celeris" || a.FrameworkVersion != m.FrameworkVersion {
		t.Errorf("%s: engine/capabilities/category/framework differ from celeris-epoll-h1-async or it is Baseline", ChurnNoDeferName)
	}
	if gb, _ := a.Bin.(GoBinary); gb.ModuleDir != "servers/celeris" {
		t.Errorf("%s: bin module %q, want servers/celeris", ChurnNoDeferName, gb.ModuleDir)
	}
	if len(a.SUTEnv) != 1 || a.SUTEnv[ChurnNoDeferEnv] != "1" {
		t.Errorf("%s: SUTEnv %v, want exactly %s=1", ChurnNoDeferName, a.SUTEnv, ChurnNoDeferEnv)
	}
	if len(m.SUTEnv) != 0 {
		t.Errorf("celeris-epoll-h1-async must stay env-free, has %v", m.SUTEnv)
	}
	names := Names()
	i, w := slices.Index(names, ChurnNoDeferName), slices.Index(names, "celeris-epoll-h1-async-wgomaxprocs")
	if i < 0 || w < 0 || i <= w {
		t.Errorf("%s at %d must sort after -wgomaxprocs at %d", ChurnNoDeferName, i, w)
	}
	for _, n := range names[w+1 : i] {
		t.Errorf("unexpected column between -wgomaxprocs and %s: %s", ChurnNoDeferName, n)
	}
}
