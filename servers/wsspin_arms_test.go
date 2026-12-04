package servers

import (
	"slices"
	"testing"
)

func TestWSSpinColumnsRegistered(t *testing.T) {
	wantEnv := map[string]string{"zsp1-off": "0", "zsp2-on": "50", "zsp3-on": "50", "zsp4-off": "0"}
	for _, e := range WSSpinEngines {
		base := Registry["celeris-"+e]
		var names []string
		for _, s := range WSSpinSlots {
			n := WSSpinName(e, s.Suffix)
			names = append(names, n)
			c, ok := Registry[n]
			if !ok {
				t.Fatalf("column %s not registered", n)
			}
			if c.Framework != base.Framework || c.Engine != base.Engine || c.Category != base.Category || c.Baseline {
				t.Errorf("%s differs from its base column", n)
			}
			if got := c.SUTEnv[WSSpinEnv]; got != wantEnv[s.Suffix] {
				t.Errorf("%s: %s=%q, want %q", n, WSSpinEnv, got, wantEnv[s.Suffix])
			}
			if c.SUTEnv[WSSpinColumnEnv] != n {
				t.Errorf("%s: probe column env %q", n, c.SUTEnv[WSSpinColumnEnv])
			}
			if len(c.SUTEnv) != 2 {
				t.Errorf("%s: env %v, want exactly the spin variable and the column name", n, c.SUTEnv)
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
		var order []string
		for _, s := range WSSpinSlots {
			order = append(order, s.SpinUS)
		}
		if !slices.Equal(order, []string{"0", "50", "50", "0"}) {
			t.Errorf("slot settings %v, want off on on off", order)
		}
	}
}

func TestWSSpinStdTwins(t *testing.T) {
	base := Registry["celeris-"+WSSpinStdEngine]
	if len(WSSpinStdSuffixes) != 2 {
		t.Fatalf("std twins: %v", WSSpinStdSuffixes)
	}
	for _, s := range WSSpinStdSuffixes {
		n := WSSpinName(WSSpinStdEngine, s)
		c, ok := Registry[n]
		if !ok {
			t.Fatalf("std column %s not registered", n)
		}
		if c.Framework != base.Framework || c.Engine != base.Engine {
			t.Errorf("%s differs from its base column", n)
		}
		if _, has := c.SUTEnv[WSSpinEnv]; has {
			t.Errorf("%s must not carry the spin variable", n)
		}
		if len(c.SUTEnv) != 1 || c.SUTEnv[WSSpinColumnEnv] != n {
			t.Errorf("%s: env %v, want only the column name", n, c.SUTEnv)
		}
	}
}
