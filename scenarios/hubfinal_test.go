package scenarios

import "testing"

// TestHubFinalRowsRegistered: the hub rows at 256 and 512 subscribers (the Hub worker threshold of celeris#1532 is 256) exist, differ from the 128 and 1024 rows
// only in the subscriber count, and are in the canonical streaming list.
func TestHubFinalRowsRegistered(t *testing.T) {
	for name, want := range map[string]int{"ws-hub-broadcast-128": 128, "ws-hub-broadcast-256": 256, "ws-hub-broadcast-512": 512, "ws-hub-broadcast-1024": 1024} {
		s, ok := findScenario(t, name).(*StreamScenario)
		if !ok {
			t.Fatalf("%s is not a StreamScenario", name)
		}
		cfg := s.Workload("http://127.0.0.1:8080")
		if s.Mode() != StreamModeWSHub || s.Category() != CategoryWS || s.Connections != want || s.MessageSize != 256 || cfg.URL != "http://127.0.0.1:8080/ws" || cfg.Mode != StreamModeWSHub || cfg.Connections != want {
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
