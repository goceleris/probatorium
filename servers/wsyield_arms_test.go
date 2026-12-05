package servers

import (
	"slices"
	"testing"
)

func TestWSYieldColumnsRegistered(t *testing.T) {
	wantEnv := map[string]string{"zyl1-off": "0", "zyl2-on": "1", "zyl3-on": "1", "zyl4-off": "0"}
	for _, e := range WSYieldEngines {
		base := Registry["celeris-"+e]
		var names []string
		for _, s := range WSYieldSlots {
			n := WSYieldName(e, s.Suffix)
			names = append(names, n)
			c, ok := Registry[n]
			if !ok {
				t.Fatalf("column %s not registered", n)
			}
			if c.Framework != base.Framework || c.Engine != base.Engine || c.Category != base.Category || c.Baseline {
				t.Errorf("%s differs from its base column", n)
			}
			if got := c.SUTEnv[WSYieldEnv]; got != wantEnv[s.Suffix] {
				t.Errorf("%s: %s=%q, want %q", n, WSYieldEnv, got, wantEnv[s.Suffix])
			}
			if c.SUTEnv[WSYieldColumnEnv] != n {
				t.Errorf("%s: probe column env %q", n, c.SUTEnv[WSYieldColumnEnv])
			}
			if len(c.SUTEnv) != 2 {
				t.Errorf("%s: env %v, want exactly the yield variable and the column name", n, c.SUTEnv)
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
	}
	// off, on, on, off: order-balanced.
	var order []string
	for _, s := range WSYieldSlots {
		order = append(order, s.Yield)
	}
	if !slices.Equal(order, []string{"0", "1", "1", "0"}) {
		t.Errorf("slot settings %v, want off on on off", order)
	}
}

func TestWSYieldStdTwins(t *testing.T) {
	base := Registry["celeris-"+WSYieldStdEngine]
	if len(WSYieldStdSuffixes) != 2 {
		t.Fatalf("std twins: %v", WSYieldStdSuffixes)
	}
	for _, s := range WSYieldStdSuffixes {
		n := WSYieldName(WSYieldStdEngine, s)
		c, ok := Registry[n]
		if !ok {
			t.Fatalf("std column %s not registered", n)
		}
		if c.Framework != base.Framework || c.Engine != base.Engine {
			t.Errorf("%s differs from its base column", n)
		}
		if _, has := c.SUTEnv[WSYieldEnv]; has {
			t.Errorf("%s must not carry the yield variable", n)
		}
		if len(c.SUTEnv) != 1 || c.SUTEnv[WSYieldColumnEnv] != n {
			t.Errorf("%s: env %v, want only the column name", n, c.SUTEnv)
		}
	}
}

func TestWSYieldTraceColumn(t *testing.T) {
	n := WSYieldName(WSYieldTraceEngine, WSYieldTraceSuffix)
	c, ok := Registry[n]
	if !ok {
		t.Fatalf("trace column %s not registered", n)
	}
	base := Registry["celeris-"+WSYieldTraceEngine]
	if c.Framework != base.Framework || c.Engine != base.Engine {
		t.Errorf("%s differs from its base column", n)
	}
	want := map[string]string{WSYieldEnv: "1", TraceEnv: "1", TraceMSEnv: "500", WSYieldColumnEnv: n}
	if len(c.SUTEnv) != len(want) {
		t.Errorf("%s: env %v, want %v", n, c.SUTEnv, want)
	}
	for k, v := range want {
		if c.SUTEnv[k] != v {
			t.Errorf("%s: %s=%q, want %q", n, k, c.SUTEnv[k], v)
		}
	}
	if _, cpu := c.SUTEnv["PROBATORIUM_CELERIS_CPUPROFILE"]; cpu {
		t.Errorf("%s must not carry the CPU profile switch", n)
	}
}
