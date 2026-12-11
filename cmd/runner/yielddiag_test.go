package main

import (
	"testing"
	"time"

	"github.com/goceleris/probatorium/interleave"
)

// TestYieldDiagRowsMapConnectionsToWorkers: ws-echo (128) and ws-echo-32 (32) take their connection count from the scenario's Connections, which the runner maps onto loadgen Workers
// (one stream per worker): no loadgen change is involved.
func TestYieldDiagRowsMapConnectionsToWorkers(t *testing.T) {
	const base = "http://10.0.0.2:8080"
	cfg := Config{Duration: 2 * time.Second, Warmup: time.Second}
	for name, want := range map[string]int{"ws-echo": 128, "ws-echo-32": 32} {
		lg := buildCellConfig(interleave.Cell{Scenario: scenarioByName(t, name)}, base, cfg)
		if lg.Mode != "ws-echo" || lg.Workers != want || lg.Connections != want || lg.URL != base+"/ws" {
			t.Errorf("%s: Mode %q Workers %d Connections %d URL %q, want ws-echo %d %d %s/ws", name, lg.Mode, lg.Workers, lg.Connections, lg.URL, want, want, base)
		}
	}
}
