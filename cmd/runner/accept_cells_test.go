package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/goceleris/probatorium/interleave"
	"github.com/goceleris/probatorium/scenarios"
	"github.com/goceleris/probatorium/servers"
)

// z-upload-64k (the extra acceptance row, scenarios/accept_rows.go) runs only
// when a cell glob names it, or starts with "z-": the grids the routine tiers
// and the frozen queues run do not select it.
func TestUploadRowIsNamedOnly(t *testing.T) {
	t.Setenv(servers.BaselineEnvVar, "")
	for _, glob := range []string{"", "*", "*/*", "*/*,!churn-close/lithium", "*/celeris-*", "*/celeris-adaptive-h1-async-fx03", "post-4k/*,churn-close/*", "post-*/celeris-*"} {
		for _, id := range scheduledCells(t, glob) {
			if strings.HasPrefix(id, scenarios.AcceptRowPrefix) {
				t.Errorf("glob %q schedules %s", glob, id)
			}
		}
	}
}

// "z-*/<column>" selects the z- rows (both of them) on that one column; the name globs select exactly one.
func TestUploadGlobSelectsTheRowOfAColumn(t *testing.T) {
	t.Setenv(servers.BaselineEnvVar, "")
	const col = "celeris-adaptive-h1-async-fx03"
	for _, glob := range []string{"z-upload-64k/" + col, "z-upload-*/" + col} {
		if got := scheduledCells(t, glob); !slices.Equal(got, []string{"z-upload-64k/" + col}) {
			t.Errorf("%s: %v", glob, got)
		}
	}
	if got := scheduledCells(t, "z-*/"+col); !slices.Equal(got, []string{"z-sse-beside-gets/" + col, "z-upload-64k/" + col}) {
		t.Errorf("z-*/%s: %v", col, got)
	}
	// With a wildcard beside it the other rows stay out and the z- rows come in only on the named column.
	var z int
	for _, id := range scheduledCells(t, "z-*/"+col+",*/"+col) {
		if strings.HasPrefix(id, "z-") {
			z++
			if !strings.HasSuffix(id, "/"+col) {
				t.Errorf("z- row on another column: %s", id)
			}
		}
	}
	if z != 2 {
		t.Errorf("%d z- cells, want 2", z)
	}
}

// Each fresh-start cell of the fx scheme (accept_columns.go) is exactly one cell
// on its column and exactly one on its v1.5.11 twin column: the row named by the
// exact glob on the exact column. Column and cell names are literals.
func TestFxColumnsScheduleExactlyOneCell(t *testing.T) {
	t.Setenv(servers.BaselineEnvVar, "")
	for _, c := range []struct{ row, col string }{
		{"curve-post-4k-32c", "celeris-adaptive-h1-async-fx01"},
		{"curve-post-4k-64c", "celeris-adaptive-h1-async-fx02"},
		{"z-upload-64k", "celeris-adaptive-h1-async-fx03"},
		{"z-sse-beside-gets", "celeris-adaptive-h1-async-fx04"},
		{"curve-post-4k-32c", "celeris-adaptive-h1-sync-fx01"},
		{"curve-post-4k-64c", "celeris-adaptive-h1-sync-fx02"},
	} {
		for _, col := range []string{c.col, c.col + "-v1511"} {
			if got, want := scheduledCells(t, c.row+"/"+col), []string{c.row + "/" + col}; !slices.Equal(got, want) {
				t.Errorf("%s/%s: %v, want exactly %v", c.row, col, got, want)
			}
		}
		// The curve- prefix glob reaches the curve cells of both columns of a pair.
		if strings.HasPrefix(c.row, scenarios.CurvePrefix) {
			got := scheduledCells(t, "curve-*/"+c.col+",curve-*/"+c.col+"-v1511")
			if len(got) != 40*2 {
				t.Errorf("curve-*/%s (+ twin): %d cells, want 80", c.col, len(got))
			}
		}
	}
}

// The cycle rows (scenarios/cycle.go) run only when a cell glob names them or starts with "c-cy": no routine
// grid selects one. On each of the four cycle columns (servers/accept_columns.go) "c-cy*/<column>" schedules
// exactly the 36 rows, in name order, and nothing else; the block globs schedule their 12 rows each. Column
// names are literals.
func TestCycleColumnsScheduleTheCycleRows(t *testing.T) {
	t.Setenv(servers.BaselineEnvVar, "")
	for _, glob := range []string{"", "*", "*/*", "*/*,!churn-close/lithium", "*/celeris-*", "*/celeris-adaptive-h1-async-cy", "c-*/celeris-*", "post-4k/*,churn-close/*"} {
		for _, id := range scheduledCells(t, glob) {
			if strings.HasPrefix(id, scenarios.CyclePrefix) {
				t.Errorf("glob %q schedules %s", glob, id)
			}
		}
	}
	for _, col := range []string{
		"celeris-adaptive-h1-async-cy", "celeris-adaptive-h1-async-cy-v1511-b1",
		"celeris-adaptive-h1-async-cy-v1511-b2", "celeris-adaptive-h1-async-cy-vmain",
	} {
		scs, advs, err := filterCells(scenarios.Registry(), servers.AdaptersSorted(), "c-cy*/"+col)
		if err != nil {
			t.Fatal(err)
		}
		if len(advs) != 1 || advs[0].Name != col {
			t.Errorf("c-cy*/%s selects the columns %v", col, advs)
		}
		var got []string
		for _, s := range scs {
			got = append(got, s.Name())
		}
		if !slices.Equal(got, scenarios.CycleScenarioNames) || len(got) != 36 {
			t.Errorf("c-cy*/%s selects %v, want the 36 cycle rows in run order", col, got)
		}
		if got, want := len(scheduledCells(t, "c-cy*/"+col)), 36; got != want {
			t.Errorf("c-cy*/%s schedules %d cells, want %d", col, got, want)
		}
		for _, blk := range []string{"c-cyc-*", "c-cyp-*", "c-cyq-*"} {
			if got := scheduledCells(t, blk+"/"+col); len(got) != 12 {
				t.Errorf("%s/%s schedules %d cells, want 12", blk, col, len(got))
			}
		}
		if got := scheduledCells(t, "c-cyq-01-a-burst/"+col); !slices.Equal(got, []string{"c-cyq-01-a-burst/" + col}) {
			t.Errorf("c-cyq-01-a-burst/%s: %v", col, got)
		}
	}
}

// The order a column RUNS the cycle rows in: interleave.Schedule (unsorted, as run() walks it, with the default
// forward -cell-order) gives, for the glob of one column, the 36 cells one after the other in name order
// (burst, idle1, idle2, next cycle's burst, ...), with no regrouping by client-load class. One runner
// invocation selects one column (the ansible runs the runner once per column); with several columns in one
// glob Schedule is scenario-major (each row on every selected column before the next row), and
// -cell-order reverse walks a run last to first, so neither fits the cycle.
func TestCycleColumnRunsTheRowsInCycleOrder(t *testing.T) {
	t.Setenv(servers.BaselineEnvVar, "")
	for _, col := range []string{
		"celeris-adaptive-h1-async-cy", "celeris-adaptive-h1-async-cy-v1511-b1",
		"celeris-adaptive-h1-async-cy-v1511-b2", "celeris-adaptive-h1-async-cy-vmain",
	} {
		scs, advs, err := filterCells(scenarios.Registry(), servers.AdaptersSorted(), "c-cy*/"+col)
		if err != nil {
			t.Fatal(err)
		}
		srvs := make([]servers.Server, 0, len(advs))
		for _, a := range advs {
			srvs = append(srvs, &adapterServer{adapter: a, features: featureSetFor(a, false)})
		}
		sched, err := orderSchedule(interleave.Schedule(1, scs, srvs), "forward")
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, c := range sched {
			if c.Server.Name() != col {
				t.Errorf("cell %s on column %s, want %s", c.Scenario.Name(), c.Server.Name(), col)
			}
			got = append(got, c.Scenario.Name())
		}
		if !slices.Equal(got, scenarios.CycleScenarioNames) || got[0] != "c-cyc-01-a-burst" || got[1] != "c-cyc-01-b-idle1" ||
			got[2] != "c-cyc-01-b-idle2" || got[3] != "c-cyc-02-a-burst" || got[35] != "c-cyq-04-b-idle2" {
			t.Errorf("%s runs %v, want the 36 cycle rows in cycle order", col, got)
		}
	}
}
