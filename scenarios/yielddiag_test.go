package scenarios

import "testing"

// TestYieldDiagRowRegistered: ws-echo-32 exists and differs from ws-echo only in the connection count; it is in the canonical streaming list.
func TestYieldDiagRowRegistered(t *testing.T) {
	for name, want := range map[string]int{"ws-echo": 128, "ws-echo-32": 32} {
		s, ok := findScenario(t, name).(*StreamScenario)
		if !ok {
			t.Fatalf("%s is not a StreamScenario", name)
		}
		cfg := s.Workload("http://127.0.0.1:8080")
		if s.Mode() != StreamModeWSEcho || s.Category() != CategoryWS || s.Connections != want || s.MessageSize != 256 || cfg.URL != "http://127.0.0.1:8080/ws" || cfg.Mode != StreamModeWSEcho || cfg.Connections != want {
			t.Errorf("%s: unexpected definition %+v / %+v", name, s, cfg)
		}
		found := false
		for _, n := range StreamScenarioNames {
			found = found || n == name
		}
		if !found {
			t.Errorf("%s missing from StreamScenarioNames", name)
		}
	}
}
