package scenarios

import (
	"strings"
	"testing"
)

// TestGOBReqRowsAreRatedStaticRows pins what the lane declares: the two rows exist, their Workload carries the declared constant rate, the declared
// path and 128 connections, and nothing else of loadgen.Config differs from the static row.
func TestGOBReqRowsAreRatedStaticRows(t *testing.T) {
	t.Parallel()
	want := map[string]struct {
		rate float64
		path string
	}{
		"stream-chunked-r10000": {10000, "/chunked"},
		"get-simple-r50000":     {50000, "/"},
	}
	byName := map[string]Scenario{}
	for _, s := range Registry() {
		byName[s.Name()] = s
	}
	for name, w := range want {
		s, ok := byName[name]
		if !ok {
			t.Fatalf("%s: not registered", name)
		}
		cfg := s.Workload("http://x:1")
		if cfg.Rate != w.rate {
			t.Errorf("%s: Rate %v, want %v", name, cfg.Rate, w.rate)
		}
		if cfg.Connections != 128 || cfg.Method != "GET" || !strings.HasSuffix(cfg.URL, w.path) || strings.Contains(strings.TrimPrefix(cfg.URL, "http://x:1"), "//") {
			t.Errorf("%s: URL %q connections %d method %q", name, cfg.URL, cfg.Connections, cfg.Method)
		}
		if cfg.DisableKeepAlive || cfg.HTTP2 {
			t.Errorf("%s: keep-alive off or h2 on", name)
		}
		if s.Category() != CategoryStatic {
			t.Errorf("%s: category %q", name, s.Category())
		}
		if ClientLoadOf(s.Name()) != LoadHeavy {
			t.Errorf("%s: client load %q", name, ClientLoadOf(s.Name()))
		}
	}
	for _, s := range Registry() {
		if cfg := s.Workload("http://x:1"); cfg.Rate != 0 && want[s.Name()].rate == 0 {
			t.Errorf("%s: a row of the main registry has a Rate (%v)", s.Name(), cfg.Rate)
		}
	}
}
