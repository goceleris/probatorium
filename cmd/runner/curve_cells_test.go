package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/goceleris/probatorium/scenarios"
	"github.com/goceleris/probatorium/servers"
)

// The curve rows run only when a cell glob has an include pattern that starts
// with "curve-": the grids the routine tiers and the frozen queues run do not
// select them.
func TestCurveRowsAreNamedOnly(t *testing.T) {
	t.Setenv(servers.BaselineEnvVar, "")
	for _, glob := range []string{"", "*", "*/*", "*/*,!churn-close/lithium", "*/celeris-*", "*/celeris-epoll-h1-async", "sw-*/celeris-*", "post-4k/*,churn-close/*"} {
		for _, id := range scheduledCells(t, glob) {
			if strings.HasPrefix(id, scenarios.CurvePrefix) {
				t.Errorf("glob %q schedules %s", glob, id)
			}
		}
	}
}

// "curve-*/celeris-epoll-h1-async" schedules the 40 rows on that one column.
func TestCurveGlobSelectsTheRowsOfAColumn(t *testing.T) {
	t.Setenv(servers.BaselineEnvVar, "")
	const col = "celeris-epoll-h1-async"
	var want []string
	for _, n := range scenarios.CurveScenarioNames {
		want = append(want, n+"/"+col)
	}
	slices.Sort(want)
	if len(want) != 40 {
		t.Fatalf("%d curve rows, want 40", len(want))
	}
	if got := scheduledCells(t, "curve-*/"+col); !slices.Equal(got, want) {
		t.Errorf("curve-*/%s:\n got %v\nwant %v", col, got, want)
	}
	// With a wildcard beside it the other rows stay out, and the curve rows
	// come in only on the named column.
	got := scheduledCells(t, "curve-*/"+col+",*/"+col)
	for _, id := range want {
		if !slices.Contains(got, id) {
			t.Errorf("missing %s", id)
		}
	}
	var curve int
	for _, id := range got {
		if strings.HasPrefix(id, scenarios.CurvePrefix) {
			curve++
			if !strings.HasSuffix(id, "/"+col) {
				t.Errorf("curve row on another column: %s", id)
			}
		}
	}
	if curve != 40 {
		t.Errorf("%d curve cells, want 40", curve)
	}
	// One shape, and one row.
	if got := scheduledCells(t, "curve-sw-short-*/"+col); len(got) != 8 {
		t.Errorf("curve-sw-short-*: %v, want 8 cells", got)
	}
	if got := scheduledCells(t, "curve-post-4k-96c/"+col); !slices.Equal(got, []string{"curve-post-4k-96c/" + col}) {
		t.Errorf("curve-post-4k-96c: %v", got)
	}
	// The sw-* rows are still not reached by a curve- pattern.
	for _, id := range scheduledCells(t, "curve-*/"+col) {
		if strings.HasPrefix(id, "sw-") {
			t.Errorf("curve- glob schedules %s", id)
		}
	}
}
