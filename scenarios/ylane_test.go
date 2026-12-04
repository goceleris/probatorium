package scenarios

import (
	"testing"
	"time"

	"github.com/goceleris/loadgen"
)

// ylaneValidate runs loadgen's own validation on a scenario's workload (a duration is added: the runner sets it).
func ylaneValidate(c loadgen.Config) error {
	c.Duration = time.Second
	c.Workers = c.Connections
	return c.Validate()
}

// ylaneStream returns the registered stream scenario called name.
func ylaneStream(t *testing.T, name string) *StreamScenario {
	t.Helper()
	for _, s := range Registry() {
		if s.Name() == name {
			ss, ok := s.(*StreamScenario)
			if !ok {
				t.Fatalf("%s is not a stream scenario", name)
			}
			return ss
		}
	}
	t.Fatalf("scenario %s not registered", name)
	return nil
}

// YLANE lane: ws-echo-32 is the ws-echo row with 32 connections (same mode, route and frame size).
func TestYLaneWSEcho32(t *testing.T) {
	sa, sb := ylaneStream(t, "ws-echo"), ylaneStream(t, "ws-echo-32")
	if sb.Mode() != sa.Mode() || sb.Category() != sa.Category() || sb.MessageSize != sa.MessageSize || sb.path != sa.path {
		t.Errorf("ws-echo-32 differs from ws-echo besides the connection count: %+v vs %+v", sb, sa)
	}
	if sa.Connections != 128 || sb.Connections != 32 {
		t.Errorf("connections: ws-echo %d (want 128), ws-echo-32 %d (want 32)", sa.Connections, sb.Connections)
	}
	if got := sb.Workload("http://x").Workers; got != 0 {
		// Workers is set by the runner from Connections; the scenario leaves it zero
		t.Errorf("Workload sets Workers %d", got)
	}
}

// YLANE ladder rows ask loadgen for their payload size; the rows of the base branch do not (zero keeps loadgen's own payload).
func TestYLaneSizedRows(t *testing.T) {
	want := map[string][2]int{ // name: connections, payload bytes
		"ws-echo-1k": {64, 1024}, "ws-echo-4087": {64, 4087}, "ws-echo-4088": {64, 4088}, "ws-echo-16k": {64, 16384}, "ws-echo-64k": {64, 65536}, "ws-echo-1m": {32, 1 << 20},
	}
	for name, w := range want {
		s := ylaneStream(t, name)
		cfg := s.Workload("http://x")
		if s.Mode() != StreamModeWSLargeEcho || s.path != "/ws" || cfg.Mode != StreamModeWSLargeEcho {
			t.Errorf("%s: mode %q path %q", name, s.Mode(), s.path)
		}
		if cfg.Connections != w[0] || cfg.MessageSize != w[1] || s.MessageSize != w[1] {
			t.Errorf("%s: connections %d (want %d), loadgen MessageSize %d (want %d)", name, cfg.Connections, w[0], cfg.MessageSize, w[1])
		}
		if err := ylaneValidate(cfg); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, name := range []string{"ws-echo", "ws-echo-32", "ws-large-echo", "ws-hub-broadcast-128", "sse-fanout-128"} {
		if got := ylaneStream(t, name).Workload("http://x").MessageSize; got != 0 {
			t.Errorf("%s: MessageSize %d, want 0 (loadgen's own payload)", name, got)
		}
	}
}
