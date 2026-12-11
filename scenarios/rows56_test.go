package scenarios

import "testing"

// TestRows56MissScenarios: the two rows of the ROWS56 cost lane ask for a path no adapter routes, in get-simple's and get-json-h2's shapes.
func TestRows56MissScenarios(t *testing.T) {
	const base = "http://10.0.0.2:8080"
	byName := map[string]Scenario{}
	for _, s := range Registry() {
		byName[s.Name()] = s
	}
	for name, want := range map[string]struct {
		like  string
		conns int
		h2    bool
	}{"r56-miss": {"get-simple", 128, false}, "r56-miss-h2": {"get-json-h2", 32, true}} {
		s, like := byName[name], byName[want.like]
		if s == nil || like == nil {
			t.Fatalf("%s or %s is not registered", name, want.like)
		}
		got, ref := s.Workload(base), like.Workload(base)
		if got.URL != base+"/r56-missing" || got.Method != "GET" || got.Connections != want.conns || got.HTTP2 != want.h2 {
			t.Errorf("%s: %+v", name, got)
		}
		if got.Connections != ref.Connections || got.HTTP2 != ref.HTTP2 || got.HTTP2Options.Connections != ref.HTTP2Options.Connections {
			t.Errorf("%s does not have the shape of %s", name, want.like)
		}
	}
}
