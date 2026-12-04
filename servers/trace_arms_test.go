package servers

import "testing"

func TestTraceColumnsRegistered(t *testing.T) {
	for _, e := range TraceEngines {
		c, ok := Registry[TraceName(e)]
		if !ok {
			t.Fatalf("trace column of %s not registered", e)
		}
		base := Registry["celeris-"+e]
		if c.Framework != base.Framework || c.Engine != base.Engine {
			t.Errorf("%s differs from its base column", c.Name)
		}
		if c.SUTEnv[TraceEnv] != "1" || c.SUTEnv[TraceColumnEnv] != c.Name {
			t.Errorf("%s env %v", c.Name, c.SUTEnv)
		}
		if _, cpu := c.SUTEnv["PROBATORIUM_CELERIS_CPUPROFILE"]; cpu {
			t.Errorf("%s must not carry the CPU profile switch", c.Name)
		}
	}
}
