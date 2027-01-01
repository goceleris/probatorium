package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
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

func companionRow(t *testing.T) scenarios.Companion {
	t.Helper()
	for _, s := range scenarios.Registry() {
		if s.Name() == "z-sse-beside-gets" {
			return s.(scenarios.Companion)
		}
	}
	t.Fatal("z-sse-beside-gets is not registered")
	return nil
}

// The companion's loadgen config: the scenario's GET workload with the run's
// duration and warmup, one worker per connection, no CPU sampler.
func TestBuildCompanionConfig(t *testing.T) {
	cfg := Config{Duration: 45 * time.Second, Warmup: 10 * time.Second}
	c := buildCompanionConfig(companionRow(t), "http://10.0.0.2:8080", cfg)
	if c.URL != "http://10.0.0.2:8080/" || c.Method != "GET" || c.Mode != "" {
		t.Errorf("companion = %s %s mode %q, want GET / plain HTTP", c.Method, c.URL, c.Mode)
	}
	if c.Connections != 64 || c.Workers != 64 {
		t.Errorf("companion Connections/Workers = %d/%d, want 64/64", c.Connections, c.Workers)
	}
	if c.Duration != cfg.Duration || c.Warmup != cfg.Warmup {
		t.Errorf("companion duration/warmup = %v/%v, want the run's %v/%v", c.Duration, c.Warmup, cfg.Duration, cfg.Warmup)
	}
	if c.CPUMonitor {
		t.Error("the companion must not run a second CPU sampler")
	}
	if err := c.Validate(); err != nil {
		t.Errorf("loadgen rejects the companion config: %v", err)
	}
}

// A companion that failed, or stayed under its floor, fails the cell.
func TestCompanionVerdict(t *testing.T) {
	for _, tc := range []struct {
		name string
		c    companionFile
		want string // substring of the message, "" = the cell stands
	}{
		{"above the floor", companionFile{RequestsPerSec: 250000, MinRPS: 1000}, ""},
		{"exactly the floor", companionFile{RequestsPerSec: 1000, MinRPS: 1000}, ""},
		{"under the floor", companionFile{RequestsPerSec: 999, MinRPS: 1000, Errors: 3}, "below its 1000 requests/s floor"},
		{"no requests", companionFile{MinRPS: 1000}, "below its 1000 requests/s floor"},
		{"run error", companionFile{RequestsPerSec: 250000, MinRPS: 1000, Error: "connect: connection refused"}, "connection refused"},
	} {
		got := companionVerdict(tc.c)
		if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: verdict %q, want it to contain %q", tc.name, got, tc.want)
		}
	}
}

// Only z-sse-beside-gets has a companion, and the row is exactly one cell on
// fx04 and on its v1.5.11 twin; "z-*" on the column reaches both z- rows.
func TestSSEBesideGetsCells(t *testing.T) {
	t.Setenv(servers.BaselineEnvVar, "")
	for _, glob := range []string{"", "*", "*/*", "*/celeris-*", "*/celeris-adaptive-h1-async-fx04", "sse-*/celeris-*"} {
		for _, id := range scheduledCells(t, glob) {
			if strings.HasPrefix(id, "z-sse-beside-gets") {
				t.Errorf("glob %q schedules %s", glob, id)
			}
		}
	}
	for _, col := range []string{"celeris-adaptive-h1-async-fx04", "celeris-adaptive-h1-async-fx04-v1511"} {
		if got, want := scheduledCells(t, "z-sse-beside-gets/"+col), []string{"z-sse-beside-gets/" + col}; !slices.Equal(got, want) {
			t.Errorf("z-sse-beside-gets/%s: %v, want %v", col, got, want)
		}
	}
	got := scheduledCells(t, "z-*/celeris-adaptive-h1-async-fx04")
	if want := []string{"z-sse-beside-gets-256/celeris-adaptive-h1-async-fx04", "z-sse-beside-gets/celeris-adaptive-h1-async-fx04", "z-upload-64k/celeris-adaptive-h1-async-fx04"}; !slices.Equal(got, want) {
		t.Errorf("z-*/fx04: %v, want %v", got, want)
	}
}

// The companion field is part of the per-cell JSON and omitted when absent.
func TestCompanionFileShape(t *testing.T) {
	rt := reflect.TypeOf(cellResultFile{})
	f, ok := rt.FieldByName("Companion")
	if !ok || f.Tag.Get("json") != "companion,omitempty" {
		t.Errorf("cellResultFile.Companion tag = %q, want companion,omitempty", f.Tag.Get("json"))
	}
}

// companionServer counts what the in-process server answered; companionCounts is the copy the test reads.
type companionServer struct{ events, gets atomic.Int64 }
type companionCounts struct{ events, gets int64 }

// runCompanionCell runs z-sse-beside-gets through executeCell, in rated mode with
// every cell in the rated scope, against an in-process server: SSE events on
// /events and GET / answered after getDelay. It returns the outcome and the
// per-cell JSON.
func runCompanionCell(t *testing.T, getDelay time.Duration) (cellOutcome, cellResultFile, companionCounts, error) {
	t.Helper()
	var served companionServer
	mux := http.NewServeMux()
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fl := w.(http.Flusher)
		fl.Flush()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-tick.C:
				if _, err := io.WriteString(w, "data: x\n\n"); err != nil {
					return
				}
				fl.Flush()
				served.events.Add(1)
			}
		}
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if getDelay > 0 {
			select {
			case <-time.After(getDelay):
			case <-r.Context().Done():
				return
			}
		}
		_, _ = io.WriteString(w, "Hello, World!")
		served.gets.Add(1)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	server := &adapterServer{adapter: servers.Adapter{Name: "e2e-remote", Category: "remote"}, features: remoteFeatureSet()}
	cfg, err := ParseArgs([]string{"-rated", "-rated-duration", "150ms", "-rated-fractions", "0.5", "-rated-cells", "*",
		"-target", srv.URL, "-server-name", "e2e-remote", "-duration", "800ms", "-warmup", "200ms", "-out", t.TempDir()}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	cell := interleave.Cell{Scenario: scenarioByName(t, "z-sse-beside-gets"), Server: server}
	oc, xerr := executeCell(context.Background(), cfg, cell)
	raw, rerr := os.ReadFile(filepath.Join(cfg.Out, "run0", "z-sse-beside-gets", "e2e-remote.json"))
	if rerr != nil {
		t.Fatal(rerr)
	}
	var cf cellResultFile
	if err := json.Unmarshal(raw, &cf); err != nil {
		t.Fatal(err)
	}
	return oc, cf, companionCounts{events: served.events.Load(), gets: served.gets.Load()}, xerr
}

// executeCell with a companion, end to end: the cell's result is the SSE events
// alone, the GET load is in "companion" above its floor, no rated pass ran and the
// skip is recorded, and the saturation window ends with the scenario's own run.
func TestExecuteCellRunsTheCompanionBesideTheScenario(t *testing.T) {
	oc, cf, served, err := runCompanionCell(t, 0)
	if err != nil || oc.Status != report.CellOK {
		t.Fatalf("executeCell: status %q err %v (cell error %q)", oc.Status, err, cf.Error)
	}
	if cf.Companion == nil {
		t.Fatal("no companion in the cell JSON")
	}
	if cf.Companion.Connections != 64 || cf.Companion.MinRPS != 1000 {
		t.Errorf("companion = %+v, want 64 connections and a 1000 requests/s floor", *cf.Companion)
	}
	if cf.Companion.RequestsPerSec < 1000 || cf.Companion.Requests == 0 || cf.Companion.Error != "" {
		t.Errorf("companion did not reach its floor: %+v", *cf.Companion)
	}
	// The scenario's own result is the SSE events: 128 subscribers at one event
	// per 10 ms is at most about 12800 events/s, far below what 64 GET workers
	// reach on loopback; the GET rate is not added.
	if cf.Result == nil || cf.Result.Requests == 0 {
		t.Fatalf("no result: %+v", cf.Result)
	}
	if got := cf.Result.RequestsPerSec; got <= 0 || got > 12800*1.2 {
		t.Errorf("result requests_per_sec = %.0f: want the SSE events/s alone (at most about 12800)", got)
	}
	// The result counts the SSE events alone: it cannot exceed the events the server
	// wrote (warmup included), which it would if the GET requests were added to it
	// (timing-free: it does not compare the two loads with each other).
	if cf.Result.Requests > served.events {
		t.Errorf("result requests %d exceed the %d SSE events the server wrote: the GET load (%d answered) was counted in the cell's result", cf.Result.Requests, served.events, served.gets)
	}
	if cf.Companion.Requests > served.gets {
		t.Errorf("companion requests %d exceed the %d GETs the server answered", cf.Companion.Requests, served.gets)
	}
	if cf.SaturationModeRPS != cf.Result.RequestsPerSec {
		t.Errorf("saturation_mode_rps = %v, want the SSE rate %v", cf.SaturationModeRPS, cf.Result.RequestsPerSec)
	}
	// No rated pass ran; every pass of the sweep is recorded as not run.
	if len(cf.RatedPasses) != 0 {
		t.Errorf("rated passes kept: %+v", cf.RatedPasses)
	}
	if len(cf.RatedPassesNotKept) == 0 {
		t.Fatal("the skipped rated sweep is not recorded")
	}
	for _, p := range cf.RatedPassesNotKept {
		if p.Status != report.RatedPassNotRun || p.Reason != report.RatedReasonCompanionCell {
			t.Errorf("rated pass %+v, want not_run/companion_cell", p)
		}
	}
	var sat, rated int
	for _, w := range cf.PassWindows {
		switch w.Kind {
		case report.LoadKindSaturation:
			sat++
		case report.LoadKindRated:
			rated++
		}
	}
	if sat != 1 || rated != 0 {
		t.Errorf("%d saturation and %d rated windows, want 1 and 0", sat, rated)
	}
}

// A companion that stays under its floor fails the cell: with GET / answered
// after 300 ms, 64 connections reach about 200 requests/s.
func TestExecuteCellFailsWhenTheCompanionStaysUnderItsFloor(t *testing.T) {
	oc, cf, _, err := runCompanionCell(t, 300*time.Millisecond)
	if err == nil || oc.Status != report.CellDNF {
		t.Fatalf("executeCell: status %q err %v, want a DNF error", oc.Status, err)
	}
	if !strings.HasPrefix(cf.Error, "companion: ") || !strings.Contains(cf.Error, "floor") {
		t.Errorf("cell error %q, want a companion floor error", cf.Error)
	}
	if cf.Companion == nil || cf.Companion.RequestsPerSec >= 1000 {
		t.Errorf("companion = %+v, want a measured rate under 1000", cf.Companion)
	}
	if cf.Result == nil {
		t.Error("the measurement is kept next to the failure")
	}
}
