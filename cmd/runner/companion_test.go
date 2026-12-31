package main

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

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
			if strings.HasPrefix(id, "z-sse-beside-gets/") {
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
	if want := []string{"z-sse-beside-gets/celeris-adaptive-h1-async-fx04", "z-upload-64k/celeris-adaptive-h1-async-fx04"}; !slices.Equal(got, want) {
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
