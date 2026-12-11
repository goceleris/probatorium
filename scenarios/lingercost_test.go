package scenarios

import "testing"

// TestLingerCostScenarios: the lane's row is a keep-alive client against /srvclose1698 on 32 connections, and the standard rows the lane reads are what the
// declaration says: get-simple asks / on 128 keep-alive connections; churn-close asks / on 32 connections and sends Connection: close (DisableKeepAlive).
func TestLingerCostScenarios(t *testing.T) {
	const base = "http://10.0.0.2:8080"
	byName := map[string]Scenario{}
	for _, s := range Registry() {
		byName[s.Name()] = s
	}
	for name, want := range map[string]struct {
		path    string
		conns   int
		noAlive bool
	}{"get-simple": {"/", 128, false}, "churn-close": {"/", 32, true}, "srvclose-1698": {"/srvclose1698", 32, false}} {
		s := byName[name]
		if s == nil {
			t.Fatalf("%s is not registered", name)
		}
		got := s.Workload(base)
		if got.URL != base+want.path || got.Method != "GET" || got.Connections != want.conns || got.DisableKeepAlive != want.noAlive || got.HTTP2 || len(got.Headers) != 0 || got.Body != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if ErrorBudgetFor(byName["srvclose-1698"]) != DefaultErrorBudget {
		t.Errorf("srvclose-1698 has its own error budget")
	}
}
