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
		if r.Status != "dnf" || hasData || !strings.HasPrefix(r.Error, "pg-tmpfs-guard: ") || !strings.Contains(r.Error, reason) {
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
