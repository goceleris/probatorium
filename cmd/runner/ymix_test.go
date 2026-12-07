package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/goceleris/probatorium/interleave"
	"github.com/goceleris/probatorium/report"
	"github.com/goceleris/probatorium/scenarios"
	"github.com/goceleris/probatorium/servers"
)

// TestMixedRowsMapConnectionsToWorkers: both halves of a mixed row are built as the reference rows' cells are (Workers =
// Connections = 128, the CPU sampler on, the run's window and warm-up): the companion runs the get-simple / driver-pg-read
// workload exactly, never loadgen's 64-worker default.
func TestMixedRowsMapConnectionsToWorkers(t *testing.T) {
	const base = "http://10.0.0.2:8080"
	cfg := Config{Duration: 2 * time.Second, Warmup: time.Second}
	for name, want := range map[string]struct{ comp, url string }{
		scenarios.MixWSGetSimple: {"get-simple", base + "/"},
		scenarios.MixWSPGRead:    {"driver-pg-read", base + "/db/user/42"},
	} {
		s := scenarioByName(t, name)
		lg := buildCellConfig(interleave.Cell{Scenario: s}, base, cfg)
		if lg.Mode != "ws-echo" || lg.Workers != 128 || lg.URL != base+"/ws" || !lg.CPUMonitor || lg.Duration != cfg.Duration || lg.Warmup != cfg.Warmup {
			t.Errorf("%s primary: %+v", name, lg)
		}
		cs, ok := scenarios.CompanionOf(s)
		if !ok || cs.Name() != want.comp {
			t.Fatalf("%s: companion %v %v", name, cs, ok)
		}
		cc := buildCellConfig(interleave.Cell{Scenario: cs}, base, cfg)
		ref := buildCellConfig(interleave.Cell{Scenario: scenarioByName(t, want.comp)}, base, cfg)
		if cc.Workers != 128 || cc.Connections != 128 || cc.URL != want.url || cc.Mode != "" || !cc.CPUMonitor || cc.Duration != cfg.Duration || cc.Warmup != cfg.Warmup {
			t.Errorf("%s companion: %+v", name, cc)
		}
		if cc.URL != ref.URL || cc.Workers != ref.Workers || cc.Method != ref.Method || cc.Connections != ref.Connections {
			t.Errorf("%s companion differs from the %s row: %+v vs %+v", name, want.comp, cc, ref)
		}
	}
}

// TestRequiredServicesSeeCompanions: the ws-echo+driver-pg-read row asks for Postgres on its own (its category is ws), the
// get-simple row asks for nothing.
func TestRequiredServicesSeeCompanions(t *testing.T) {
	if got := requiredServiceKinds([]scenarios.Scenario{scenarioByName(t, scenarios.MixWSPGRead)}); !slices.Equal(got, []string{"postgres"}) {
		t.Errorf("pg mixed row: %v, want [postgres]", got)
	}
	if got := requiredServiceKinds([]scenarios.Scenario{scenarioByName(t, scenarios.MixWSGetSimple)}); len(got) != 0 {
		t.Errorf("get-simple mixed row: %v, want none", got)
	}
}

// TestExecuteCellRunsTheCompanionBeside: a mixed row (two plain HTTP rows here, so httptest can serve both) runs both
// loadgens at the same time against one server, writes the companion's Result, histogram and worker count into the
// additive fields, keeps the primary's in the headline fields, and runs no rated pass even with -rated on every cell.
func TestExecuteCellRunsTheCompanionBeside(t *testing.T) {
	var a, b, both, inA, inB atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mine, other := &inA, &inB
		cnt := &a
		if r.URL.Path == "/json" {
			mine, other, cnt = &inB, &inA, &b
		}
		mine.Add(1)
		if other.Load() > 0 {
			both.Add(1)
		}
		time.Sleep(200 * time.Microsecond)
		cnt.Add(1)
		mine.Add(-1)
		_, _ = w.Write([]byte(`{"message":"ok"}`))
	}))
	defer srv.Close()
	p := scenarios.NewStaticScenario("t-primary")
	p.Method, p.Path, p.Connections = "GET", "/", 4
	c := scenarios.NewStaticScenario("t-companion")
	c.Method, c.Path, c.Connections = "GET", "/json", 3
	mixed := scenarios.NewMixedScenario("ymix-test", p, c)
	cfg, err := ParseArgs([]string{"-rated", "-rated-duration", "150ms", "-rated-fractions", "0.5", "-rated-cells", "*",
		"-target", srv.URL, "-server-name", "e2e-remote", "-duration", "400ms", "-warmup", "100ms", "-out", t.TempDir()}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	server := &adapterServer{adapter: servers.Adapter{Name: "e2e-remote", Category: "remote"}, features: remoteFeatureSet()}
	oc, err := executeCell(context.Background(), cfg, interleave.Cell{Scenario: mixed, Server: server})
	if err != nil || oc.Status != report.CellOK || len(oc.RatedPasses) != 0 {
		t.Fatalf("executeCell: status %q err %v rated %d", oc.Status, err, len(oc.RatedPasses))
	}
	raw, err := os.ReadFile(filepath.Join(cfg.Out, "run0", "ymix-test", "e2e-remote.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cf cellResultFile
	if err := json.Unmarshal(raw, &cf); err != nil {
		t.Fatal(err)
	}
	if cf.Result == nil || cf.CompanionResult == nil || cf.Result.Requests == 0 || cf.CompanionResult.Requests == 0 {
		t.Fatalf("results: %+v / %+v", cf.Result, cf.CompanionResult)
	}
	if cf.CompanionScenario != "t-companion" || cf.CompanionError != "" || cf.PrimaryWorkers != 4 || cf.CompanionWorkers != 3 {
		t.Errorf("companion fields: scenario %q error %q workers %d/%d", cf.CompanionScenario, cf.CompanionError, cf.PrimaryWorkers, cf.CompanionWorkers)
	}
	if cf.HistogramB64 == "" || cf.CompanionHistogramB64 == "" || cf.HistogramB64 == cf.CompanionHistogramB64 {
		t.Errorf("histograms: primary %d B companion %d B", len(cf.HistogramB64), len(cf.CompanionHistogramB64))
	}
	if len(cf.RatedPasses) != 0 || len(cf.RatedPassesNotKept) != 0 || cf.SaturationModeRPS != 0 {
		t.Errorf("a mixed row ran the rated sweep: %d kept %d not kept", len(cf.RatedPasses), len(cf.RatedPassesNotKept))
	}
	// the server saw both paths, and requests of both in flight at the same time (the two runs overlap)
	if a.Load() == 0 || b.Load() == 0 || both.Load() == 0 {
		t.Errorf("server counts: / %d, /json %d, overlapping %d", a.Load(), b.Load(), both.Load())
	}
	// the primary's Result is the "/" workload: its request count is the server's "/" count within the warm-up share
	if cf.Result.Requests > a.Load() || cf.CompanionResult.Requests > b.Load() {
		t.Errorf("result counts exceed the server's: %d > %d or %d > %d", cf.Result.Requests, a.Load(), cf.CompanionResult.Requests, b.Load())
	}
}

// TestExecuteCellFlagsADeadCompanion: a companion that gets only errors (404 here) leaves the primary's numbers in place
// and marks the cell suspect with the companion's own reason; companion_error says it.
func TestExecuteCellFlagsADeadCompanion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/db/user/42" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"message":"ok"}`))
	}))
	defer srv.Close()
	p := scenarios.NewStaticScenario("t-primary")
	p.Method, p.Path, p.Connections = "GET", "/", 2
	mixed := scenarios.NewMixedScenario("ymix-test-dead", p, scenarios.NewDriverScenario(scenarios.DriverPG, scenarios.DriverPG))
	cfg, err := ParseArgs([]string{"-target", srv.URL, "-server-name", "e2e-remote", "-duration", "300ms", "-warmup", "100ms", "-out", t.TempDir()}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	server := &adapterServer{adapter: servers.Adapter{Name: "e2e-remote", Category: "remote"}, features: remoteFeatureSet()}
	oc, _ := executeCell(context.Background(), cfg, interleave.Cell{Scenario: mixed, Server: server})
	if oc.Status != report.CellSuspect || !strings.Contains(oc.ErrorMsg, "companion driver-pg-read") {
		t.Fatalf("status %q msg %q", oc.Status, oc.ErrorMsg)
	}
	raw, err := os.ReadFile(filepath.Join(cfg.Out, "run0", "ymix-test-dead", "e2e-remote.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cf cellResultFile
	if err := json.Unmarshal(raw, &cf); err != nil {
		t.Fatal(err)
	}
	if cf.CompanionError == "" || cf.Result == nil || cf.Result.Requests == 0 || cf.CompanionScenario != "driver-pg-read" {
		t.Errorf("companion_error %q primary %+v scenario %q", cf.CompanionError, cf.Result, cf.CompanionScenario)
	}
}
