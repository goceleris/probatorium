//go:build mage

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goceleris/loadgen"
	"github.com/goceleris/probatorium/report"
)

func writeTimedPGCell(t *testing.T, cellDir, scenario, server string, completed time.Time) {
	t.Helper()
	dir := filepath.Join(cellDir, "run0", scenario)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{
		"run_idx": 0, "scenario": scenario, "server": server, "status": "ok",
		"started_at": completed.Add(-time.Minute), "completed_at": completed,
		"result": &loadgen.Result{Requests: 1000, Duration: time.Minute, RequestsPerSec: 19000},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, server+".json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cellDir, "results.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeGuard(t *testing.T, cellDir, body string) {
	t.Helper()
	if err := os.MkdirAll(cellDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cellDir, pgGuardFile), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A column whose tmpfs guard tripped reaches the merged payload with its
// driver-pg cells failed and named, and everything else as measured
// (probatorium#589).
func TestAggregateAppliesThePGTmpfsGuard(t *testing.T) {
	resultsDir := t.TempDir()
	benchDir := filepath.Join(resultsDir, "20261211T000000-bench-msr1")
	trip := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	// The last sample under the limit was 20 s before the first one over it
	// (a stall of the sampler).
	over := fmt.Sprintf(`{"tripped":true,"reason":"tmpfs use reached 91.0%% during this column, past the 80%% limit","first_over_limit_unix":%d,"last_under_limit_unix":%d}`,
		trip.Unix(), trip.Add(-20*time.Second).Unix())

	// Tripped mid-column: pg-read had completed before, the others had not.
	a := filepath.Join(benchDir, "00-gin-h1")
	writeTimedPGCell(t, a, "driver-pg-read", "gin-h1", trip.Add(-time.Minute))
	writeTimedPGCell(t, a, "driver-pg-write", "gin-h1", trip.Add(time.Minute))
	// Completed between the two samples: it may have been over the limit.
	writeTimedPGCell(t, a, "driver-pg-read-range", "gin-h1", trip.Add(-10*time.Second))
	writeTimedPGCell(t, a, "driver-pg-update-tx", "gin-h1", trip.Add(3*time.Minute))
	writeTimedPGCell(t, a, "driver-redis-get", "gin-h1", trip.Add(5*time.Minute))
	writeGuard(t, a, over)
	// A clean record.
	b := filepath.Join(benchDir, "00-echo-h1")
	writeTimedPGCell(t, b, "driver-pg-write", "echo-h1", trip)
	writeGuard(t, b, `{"tripped":false,"reason":"","first_over_limit_unix":0}`)
	// No record (no fixtures guard in this run).
	c := filepath.Join(benchDir, "00-chi-h1")
	writeTimedPGCell(t, c, "driver-pg-write", "chi-h1", trip)
	// The bench target stamped its dir one second later than the loadgen host.
	d := filepath.Join(benchDir, "00-iris-h1")
	writeTimedPGCell(t, d, "driver-pg-write", "iris-h1", trip)
	writeGuard(t, filepath.Join(resultsDir, "20261211T000001-bench-msr1", "00-iris-h1"),
		`{"tripped":true,"reason":"bench_writes was not emptied before this column: x","first_over_limit_unix":0}`)
	// A record that cannot be read.
	e := filepath.Join(benchDir, "00-fiber-h1")
	writeTimedPGCell(t, e, "driver-pg-write", "fiber-h1", trip)
	writeGuard(t, e, `{"tripped":fal`)

	// Memory only: under the floor from 20 s before trip until two minutes
	// after it. Every scenario that ran in that time fails, pg or not.
	f := filepath.Join(benchDir, "00-hertz-h1")
	writeTimedPGCell(t, f, "get-json", "hertz-h1", trip.Add(-time.Minute))           // over before it
	writeTimedPGCell(t, f, "driver-redis-get", "hertz-h1", trip.Add(30*time.Second)) // during
	writeTimedPGCell(t, f, "driver-pg-write", "hertz-h1", trip.Add(90*time.Second))  // during
	writeTimedPGCell(t, f, "get-simple", "hertz-h1", trip.Add(6*time.Minute))        // started after it
	writeGuard(t, f, fmt.Sprintf(`{"tripped":false,"reason":"","mem_tripped":true,"mem_reason":"MemAvailable on the Postgres host fell to 6.2 GiB","mem_low_from_unix":%d,"mem_low_to_unix":%d}`,
		trip.Add(-20*time.Second).Unix(), trip.Add(2*time.Minute).Unix()))
	// Both guards, for the whole column.
	g := filepath.Join(benchDir, "00-fasthttp-h1")
	writeTimedPGCell(t, g, "driver-pg-write", "fasthttp-h1", trip)
	writeTimedPGCell(t, g, "get-json", "fasthttp-h1", trip)
	writeGuard(t, g, `{"tripped":true,"reason":"tmpfs use reached 85.0% during this column","mem_tripped":true,"mem_reason":"MemAvailable was never read during this column"}`)

	if err := aggregatePerCellResults(resultsDir, 0); err != nil {
		t.Fatalf("aggregatePerCellResults: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(resultsDir, "raw", "msr1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Cells []cellRecord `json:"cells"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{ // "" = untouched
		"gin-h1/driver-pg-read":       "",
		"gin-h1/driver-pg-write":      "past the 80% limit",
		"gin-h1/driver-pg-update-tx":  "past the 80% limit",
		"gin-h1/driver-pg-read-range": "past the 80% limit",
		"gin-h1/driver-redis-get":     "",
		"echo-h1/driver-pg-write":     "",
		"chi-h1/driver-pg-write":      "",
		"iris-h1/driver-pg-write":     "was not emptied",
		"fiber-h1/driver-pg-write":    "unreadable guard record",
		"hertz-h1/get-json":           "",
		"hertz-h1/driver-redis-get":   "pg-memavail-guard: MemAvailable on the Postgres host fell to 6.2 GiB",
		"hertz-h1/driver-pg-write":    "pg-memavail-guard: MemAvailable on the Postgres host fell to 6.2 GiB",
		"hertz-h1/get-simple":         "",
		"fasthttp-h1/driver-pg-write": "pg-tmpfs-guard: tmpfs use reached 85.0% during this column; pg-memavail-guard: MemAvailable was never read",
		"fasthttp-h1/get-json":        "pg-memavail-guard: MemAvailable was never read",
	}
	if len(payload.Cells) != len(want) {
		t.Fatalf("cells: got %d, want %d", len(payload.Cells), len(want))
	}
	for _, r := range payload.Cells {
		key := r.Competitor + "/" + r.Scenario
		reason, ok := want[key]
		if !ok {
			t.Errorf("unexpected cell %s", key)
			continue
		}
		hasData := len(r.Loadgen) > 0 && string(r.Loadgen) != "null"
		if reason == "" {
			if r.Status != "ok" || r.Error != "" || !hasData {
				t.Errorf("%s: want untouched, got status=%q error=%q data=%v", key, r.Status, r.Error, hasData)
			}
			continue
		}
		// A failed cell is a failed cell, not a run: the merge above returned no
		// error, and the guard's errors are not the dead-SUT ones that make the
		// publish integrity gate refuse a run (mage_publish.go).
		if strings.HasPrefix(r.Error, "server-died") || strings.HasPrefix(r.Error, "server-down:") {
			t.Errorf("%s: a guard failure must not read as a dead SUT: %q", key, r.Error)
		}
		named := strings.HasPrefix(r.Error, "pg-tmpfs-guard: ") || strings.HasPrefix(r.Error, "pg-memavail-guard: ")
		if r.Status != "dnf" || hasData || !named || !strings.Contains(r.Error, reason) {
			t.Errorf("%s: want a named dnf with %q, got status=%q error=%q data=%v", key, reason, r.Status, r.Error, hasData)
		}
	}

	// The published document shows the same cells as dnf, with no rate.
	merged, err := mergeBenchResults(resultsDir, "msr1", benchParams{
		CelerisVer: "v1.6.0", Duration: "70s", Warmup: "10s", Conns: "128", Runs: "1"})
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	data, err = os.ReadFile(merged)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Benchmarks []struct {
			Name         string             `json:"name"`
			CellStatuses map[string]string  `json:"cell_statuses"`
			Saturation   map[string]float64 `json:"saturation_mode_rps"`
		} `json:"benchmarks"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, row := range doc.Benchmarks {
		for key, reason := range want {
			server, scenario, _ := strings.Cut(key, "/")
			if row.Name != server {
				continue
			}
			seen++
			_, rated := row.Saturation[scenario]
			if reason == "" && (row.CellStatuses[scenario] != "" || !rated) {
				t.Errorf("document %s: want a clean number, got status %q, rate present %v", key, row.CellStatuses[scenario], rated)
			}
			if reason != "" && (row.CellStatuses[scenario] != "dnf" || rated) {
				t.Errorf("document %s: want dnf with no rate, got status %q, rate present %v", key, row.CellStatuses[scenario], rated)
			}
		}
	}
	if seen != len(want) {
		t.Errorf("document: %d of %d cells found", seen, len(want))
	}
}

// A SUT that a memory squeeze killed is still a dead SUT to the publish
// integrity gate, whichever guard also failed the cell: the runner's verdict
// stays first in the error, and the gate (and its refusal) still sees it.
func TestGuardKeepsADeadSUTVisibleToThePublishGate(t *testing.T) {
	resultsDir := t.TempDir()
	benchDir := filepath.Join(resultsDir, "20261211T000000-bench-msr1")
	trip := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	col := filepath.Join(benchDir, "00-hertz-h1")
	// Squeezed from 10 s before trip to the end of the column; the SUT died in
	// two cells, a third one only failed.
	writeTimedPGCell(t, col, "get-json", "hertz-h1", trip.Add(time.Minute))
	writeTimedPGCell(t, col, "post-4k", "hertz-h1", trip.Add(2*time.Minute))
	writeTimedPGCell(t, col, "get-simple", "hertz-h1", trip.Add(3*time.Minute))
	// The runner's own verdicts for two of them, as the per-cell JSON holds them.
	for scenario, msg := range map[string]string{
		"get-json": "server-died-mid-cell: post-cell probe: connection refused (requests=312 errors=500)",
		"post-4k":  "server-down: pre-cell probe: connection refused",
	} {
		p := filepath.Join(col, "run0", scenario, "hertz-h1.json")
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var cell map[string]any
		if err := json.Unmarshal(data, &cell); err != nil {
			t.Fatal(err)
		}
		cell["status"], cell["error"] = "dnf", msg
		delete(cell, "result")
		if data, err = json.Marshal(cell); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeGuard(t, col, fmt.Sprintf(`{"tripped":false,"reason":"","mem_tripped":true,"mem_reason":"MemAvailable on the Postgres host fell to 2.1 GiB","mem_low_from_unix":%d,"mem_low_to_unix":0}`,
		trip.Add(-10*time.Second).Unix()))

	if err := aggregatePerCellResults(resultsDir, 0); err != nil {
		t.Fatalf("aggregatePerCellResults: %v", err)
	}
	pi := collectPublishIntegrity(resultsDir, &report.Document{})
	if len(pi.ServerDied) != 2 {
		t.Fatalf("the publish gate counts %d dead-SUT cells, want 2: %v", len(pi.ServerDied), pi.ServerDied)
	}
	if v := strings.Join(pi.violations(), "; "); !strings.Contains(v, "dead SUT") {
		t.Errorf("the gate does not refuse the run: %q", v)
	}
	data, err := os.ReadFile(filepath.Join(resultsDir, "raw", "msr1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Cells []cellRecord `json:"cells"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	for _, r := range payload.Cells {
		switch r.Scenario {
		case "get-json", "post-4k":
			if !isDeadSUTError(r.Error) || !strings.Contains(r.Error, "pg-memavail-guard: ") {
				t.Errorf("%s: the dead-SUT verdict must come first and the guard be named: %q", r.Scenario, r.Error)
			}
		case "get-simple":
			if !strings.HasPrefix(r.Error, "pg-memavail-guard: ") {
				t.Errorf("get-simple: the guard names its own failure: %q", r.Error)
			}
		}
	}
}
