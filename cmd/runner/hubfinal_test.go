package main

import (
	"testing"
	"time"

	"github.com/goceleris/probatorium/interleave"
)

// TestHubFinalRowsMapConnectionsToWorkers: the hub rows the Hub worker threshold sits between (celeris#1532, 256) take their subscriber count
// from the scenario's Connections, which the runner maps onto loadgen Workers (one stream per worker): no loadgen change is involved.
func TestHubFinalRowsMapConnectionsToWorkers(t *testing.T) {
	const base = "http://10.0.0.2:8080"
	cfg := Config{Duration: 2 * time.Second, Warmup: time.Second}
	for name, want := range map[string]int{"ws-hub-broadcast-128": 128, "ws-hub-broadcast-256": 256, "ws-hub-broadcast-512": 512, "ws-hub-broadcast-1024": 1024} {
		lg := buildCellConfig(interleave.Cell{Scenario: scenarioByName(t, name)}, base, cfg)
		if lg.Mode != "ws-hub" || lg.Workers != want || lg.Connections != want || lg.URL != base+"/ws" {
			t.Errorf("%s: Mode %q Workers %d Connections %d URL %q, want ws-hub %d %d %s/ws", name, lg.Mode, lg.Workers, lg.Connections, lg.URL, want, want, base)
		}
	}
}
