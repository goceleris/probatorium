package scenarios

import "testing"

// TestHDR1695Scenarios: the lane's row has get-json-h2's shape on another path, and the two standard rows the lane reads are what the declaration says
// they are (get-json-h2 asks /json over HTTP/2; get-simple asks / over HTTP/1.1).
func TestHDR1695Scenarios(t *testing.T) {
	const base = "http://10.0.0.2:8080"
	byName := map[string]Scenario{}
	for _, s := range Registry() {
		byName[s.Name()] = s
	}
	for name, want := range map[string]struct {
		path  string
		conns int
		h2    bool
	}{"get-simple": {"/", 128, false}, "get-json-h2": {"/json", 32, true}, "hdr1695-h2": {"/hdr1695", 32, true}} {
		s := byName[name]
		if s == nil {
			t.Fatalf("%s is not registered", name)
		}
		got := s.Workload(base)
		if got.URL != base+want.path || got.Method != "GET" || got.Connections != want.conns || got.HTTP2 != want.h2 || len(got.Headers) != 0 || got.Body != nil {
			t.Errorf("%s: %+v", name, got)
		}
		if want.h2 && got.HTTP2Options.Connections != want.conns {
			t.Errorf("%s: %d HTTP/2 connections, want %d", name, got.HTTP2Options.Connections, want.conns)
		}
	}
}
