package main

import (
	"slices"
	"testing"

	"github.com/goceleris/probatorium/interleave"
	"github.com/goceleris/probatorium/scenarios"
	"github.com/goceleris/probatorium/servers"
)

// scheduledCells is the "<scenario>/<server>" set a -cells glob schedules, by
// the same filterCells and featureSetFor gating the run walks.
func scheduledCells(t *testing.T, glob string) []string {
	t.Helper()
	scs, advs, err := filterCells(scenarios.Registry(), servers.AdaptersSorted(), glob)
	if err != nil {
		t.Fatal(err)
	}
	srvs := make([]servers.Server, 0, len(advs))
	for _, a := range advs {
		srvs = append(srvs, &adapterServer{adapter: a, features: featureSetFor(a, false)})
	}
	var out []string
	for _, c := range interleave.Schedule(1, scs, srvs) {
		out = append(out, c.Scenario.Name()+"/"+c.Server.Name())
	}
	slices.Sort(out)
	return out
}

// The StreamWriter rows run only when a cell glob names them: the grids the
// routine tiers and the frozen queues run ("", "*", "*/*", "*/<columns>") do
// not select them.
func TestStreamWriterRowsAreNamedOnly(t *testing.T) {
	for _, glob := range []string{"", "*", "*/*", "*/*,!churn-close/lithium", "*/celeris-*", "sw-*/celeris-*"} {
		for _, id := range scheduledCells(t, glob) {
			for _, sw := range scenarios.StreamWriterScenarioNames {
				if len(id) > len(sw) && id[:len(sw)+1] == sw+"/" {
					t.Errorf("glob %q schedules %s", glob, id)
				}
			}
		}
	}
}

// Named, they run on every celeris loop-engine column, and on each one's
// v1.5.11 baseline when the baseline switch is on: on no std column and on no
// other framework.
func TestStreamWriterRowsRunOnTheLoopEngineColumns(t *testing.T) {
	engines := []string{
		"adaptive-auto+upg-async", "adaptive-h1-async",
		"epoll-auto+upg-async", "epoll-h1-async", "epoll-h1-sync",
		"iouring-auto+upg-async", "iouring-h1-async", "iouring-h1-sync",
	}
	const glob = "sw-short/*,sw-mw4-echo/*"
	want := func(prefixes ...string) []string {
		var out []string
		for _, sw := range scenarios.StreamWriterScenarioNames {
			for _, p := range prefixes {
				for _, e := range engines {
					out = append(out, sw+"/"+p+e)
				}
			}
		}
		slices.Sort(out)
		return out
	}

	t.Setenv(servers.BaselineEnvVar, "")
	if got, w := scheduledCells(t, glob), want("celeris-"); !slices.Equal(got, w) {
		t.Errorf("baseline off:\n got %v\nwant %v", got, w)
	}
	t.Setenv(servers.BaselineEnvVar, "1")
	if got, w := scheduledCells(t, glob), want("celeris-", servers.BaselinePrefix); !slices.Equal(got, w) {
		t.Errorf("baseline on:\n got %v\nwant %v", got, w)
	}
}
