package scenarios

import (
	"strconv"

	"github.com/goceleris/loadgen"

	"github.com/goceleris/probatorium/servers"
)

// Acceptance cells for the Adaptive engine's idle-window switch-back rule
// (throwaway branch ab/accept-idle-gap-20261230, not for merge).
//
// The runner drives one SUT through the whole scenario list in registry
// order, which is name order. The names below sort before every other row
// ("a-burst-512c" < "b-idle-90s-1" < "b-idle-90s-2" < "b-probe-90s-1" <
// "b-probe-90s-2" < "churn-close" < ...), so a column runs a burst first,
// then a near-idle stretch, then every other cell.
//
// Duration and Warmup are one runner-wide pair (-duration / -warmup) that
// buildCellConfig writes over every Workload, so a scenario cannot carry a
// 90 s window of its own. A "90 s" idle stretch is therefore a run of
// consecutive paced cells: with the screen's 45 s duration, 10 s warmup and
// 5 s cooldown two cells hold the server at or below one request a second
// for 2*(45+10)+5 = 115 s, of which the two measured windows (90 s) are at
// or below 0.1 / 0.2 requests a second.

// BurstScenarioName is the first row of a column: get-simple-512c under a
// name that sorts ahead of every other scenario.
const BurstScenarioName = "a-burst-512c"

// idleCellCount is the number of consecutive cells of each paced kind.
const idleCellCount = 2

// Pacing of the near-idle rows.
const (
	// IdleRate is the measured-window request rate of the b-idle rows:
	// one request every 10 s on one connection.
	IdleRate = 0.1
	// ProbeRate is the measured-window request rate of the b-probe rows: a
	// health-check probe, one GET / every 5 s on one connection.
	ProbeRate = 0.2
	// PacedWarmupMaxRPS caps the warmup of a paced row. loadgen warms up
	// with its saturation worker (Rate is applied to the measured window
	// only), which would send one connection's full speed for the length of
	// the warmup; MaxRPS=1 holds it at one request a second, the lowest rate
	// MaxRPS can express (loadgen bench.go worker(): perWorker is at least 1).
	PacedWarmupMaxRPS = 1
)

// PacedScenario is one connection sending GET / at a fixed low rate. It is a
// concurrency-category row (one connection, plain H1), so the report and the
// runner's status rules treat it like get-simple-1c.
type PacedScenario struct {
	name string

	// Rate is loadgen.Config.Rate for the measured window, requests/s.
	Rate float64

	// Path is the request path.
	Path string
}

// Name implements [Scenario].
func (s *PacedScenario) Name() string { return s.name }

// Category implements [Scenario].
func (s *PacedScenario) Category() string { return CategoryConcurrency }

// Workload implements [Scenario]. One connection (the runner maps
// Connections onto Workers, so one worker), constant-rate scheduling in the
// measured window (Rate) and a one-request-a-second cap in the warmup
// (MaxRPS).
func (s *PacedScenario) Workload(target string) loadgen.Config {
	return loadgen.Config{
		URL:         target + s.Path,
		Method:      "GET",
		Connections: 1,
		Rate:        s.Rate,
		MaxRPS:      PacedWarmupMaxRPS,
	}
}

// Applicable implements [Scenario]: plain H1, as every concurrency row.
func (s *PacedScenario) Applicable(fs servers.FeatureSet) bool { return fs.HTTP1 }

// NamedOnly implements [NamedOnly]: no wildcard selects the acceptance rows, so
// the "*/*" grid, its budget pins and the baseline-twin tests stay as they were;
// a cell glob runs one by naming it ("b-idle-90s-1/celeris-*").
func (s *PacedScenario) NamedOnly() bool { return true }

// BurstScenario is the a-burst-512c row: get-simple-512c under a name that sorts
// first, named-only like the paced rows.
type BurstScenario struct{ ConcurrencyScenario }

// NamedOnly implements [NamedOnly].
func (s *BurstScenario) NamedOnly() bool { return true }

var (
	_ Scenario  = (*PacedScenario)(nil)
	_ NamedOnly = (*PacedScenario)(nil)
	_ Scenario  = (*BurstScenario)(nil)
	_ NamedOnly = (*BurstScenario)(nil)
)

// IdleScenarioNames and ProbeScenarioNames are the paced rows in run order.
var (
	IdleScenarioNames  = pacedNames("b-idle-90s-", idleCellCount)
	ProbeScenarioNames = pacedNames("b-probe-90s-", idleCellCount)
)

func pacedNames(prefix string, n int) []string {
	out := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, prefix+strconv.Itoa(i))
	}
	return out
}

func init() {
	Register(&BurstScenario{ConcurrencyScenario{
		name:        BurstScenarioName,
		profile:     ProfileHi512,
		Method:      "GET",
		Path:        "/",
		Connections: 512,
	}})
	for _, n := range IdleScenarioNames {
		Register(&PacedScenario{name: n, Rate: IdleRate, Path: "/"})
	}
	for _, n := range ProbeScenarioNames {
		Register(&PacedScenario{name: n, Rate: ProbeRate, Path: "/"})
	}
}
