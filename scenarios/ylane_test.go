package scenarios

import "testing"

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
