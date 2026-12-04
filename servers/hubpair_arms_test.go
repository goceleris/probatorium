package servers

import (
	"slices"
	"testing"
)

func TestHubPairColumnsRegistered(t *testing.T) {
	wantOn := map[string]bool{"zhw1-off": false, "zhw2-on": true, "zhw3-on": true, "zhw4-off": false}
	if !slices.Equal(HubPairEngines, []string{"epoll-h1-async", "iouring-h1-async", "std-h1"}) {
		t.Fatalf("engines %v", HubPairEngines)
	}
	for _, e := range HubPairEngines {
		base, ok := Registry["celeris-"+e]
		if !ok {
			t.Fatalf("base column celeris-%s not registered", e)
		}
		var names []string
		for _, s := range HubPairSlots {
			n := HubPairName(e, s.Suffix)
			names = append(names, n)
			c, ok := Registry[n]
			if !ok {
				t.Fatalf("column %s not registered", n)
			}
			if c.Framework != base.Framework || c.Engine != base.Engine || c.Category != base.Category || c.Baseline {
				t.Errorf("%s differs from its base column", n)
			}
			v, has := c.SUTEnv[HubPairEnv]
			if wantOn[s.Suffix] {
				if !has || v != "1" {
					t.Errorf("%s: %s=%q (set=%v), want 1", n, HubPairEnv, v, has)
				}
			} else if has {
				t.Errorf("%s: %s must be unset on an off column, got %q", n, HubPairEnv, v)
			}
			if c.SUTEnv[HubPairColumnEnv] != n {
				t.Errorf("%s: probe column env %q", n, c.SUTEnv[HubPairColumnEnv])
			}
			wantLen := 1
			if wantOn[s.Suffix] {
				wantLen = 2
			}
			if len(c.SUTEnv) != wantLen {
				t.Errorf("%s: env %v, want only the column name (and the switch on an on column)", n, c.SUTEnv)
			}
		}
		// The slot digit is the run order: the registry's sorted names keep the block in slot order.
		var got []string
		for _, n := range Names() {
			if slices.Contains(names, n) {
				got = append(got, n)
			}
		}
		if !slices.Equal(got, names) {
			t.Errorf("%s: sorted order %v, want slot order %v", e, got, names)
		}
		// off, on, on, off: order-balanced.
		var order []bool
		for _, s := range HubPairSlots {
			order = append(order, s.On)
		}
		if !slices.Equal(order, []bool{false, true, true, false}) {
			t.Errorf("slot settings %v, want off on on off", order)
		}
	}
}
