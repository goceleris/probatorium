package servers

import (
	"reflect"
	"slices"
	"testing"
)

func TestHubFinalColumnsRegistered(t *testing.T) {
	for _, e := range HubFinalEngines {
		base := Registry["celeris-"+e]
		c2, ok := Registry[HubFinalSecondName(e)]
		if !ok {
			t.Fatalf("column %s not registered", HubFinalSecondName(e))
		}
		if c2.Framework != base.Framework || c2.Engine != base.Engine || c2.Category != base.Category || c2.Baseline || !reflect.DeepEqual(c2.Bin, base.Bin) || !reflect.DeepEqual(c2.SUTEnv, base.SUTEnv) || !reflect.DeepEqual(c2.Capabilities, base.Capabilities) {
			t.Errorf("%s differs from its base column", c2.Name)
		}
		tw, ok := Registry[HubFinalTwinName(e)]
		if !ok {
			t.Fatalf("twin %s not registered", HubFinalTwinName(e))
		}
		if tw.Framework != "celeris-baseline" || tw.FrameworkVersion != BaselineCelerisVersion || tw.Engine != base.Engine || tw.Baseline {
			t.Errorf("%s is not the baseline-labelled twin of its main column: %+v", tw.Name, tw)
		}
		if gb, ok := tw.Bin.(GoBinary); !ok || gb.ModuleDir != BaselineModule {
			t.Errorf("%s must run from %s, got %v", tw.Name, BaselineModule, tw.Bin)
		}
		if !reflect.DeepEqual(tw.Capabilities, base.Capabilities) || !tw.Capabilities.WS || !tw.Capabilities.SSE {
			t.Errorf("%s must carry the main column's capabilities with WS and SSE (the hub cells are capability-gated)", tw.Name)
		}
		// Run order inside the engine block: candidate, twin, candidate 2; no second twin between them.
		want := []string{"celeris-" + e, HubFinalTwinName(e), HubFinalSecondName(e)}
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
