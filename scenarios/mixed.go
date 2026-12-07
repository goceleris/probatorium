package scenarios

import (
	"github.com/goceleris/loadgen"

	"github.com/goceleris/probatorium/servers"
)

// YMIX lane (the yield mixed cell, throwaway branch ab/ymix-*, not for merge): a row that runs TWO
// workloads against the same server at the same time. The runner starts the primary Workload and the
// companion's Workload together (same warm-up, same window), joins both and writes the companion's
// Result into an additive field of the per-cell JSON (cmd/runner executeCell). The question it answers:
// does the WebSocket yield change the HTTP requests that share the loop with WebSocket traffic, and the
// WebSocket rate with HTTP beside it.

// Companion is an optional [Scenario] facet: a second, registered row whose Workload runs beside the
// scenario's own Workload in the same cell. Resolved via [CompanionOf].
type Companion interface {
	// CompanionScenario returns the registered row whose Workload is the cell's second loadgen.Config.
	CompanionScenario() Scenario
}

// CompanionOf returns s's companion row, if s has one.
func CompanionOf(s Scenario) (Scenario, bool) {
	c, ok := s.(Companion)
	if !ok {
		return nil, false
	}
	cs := c.CompanionScenario()
	return cs, cs != nil
}

// CompanionWorkload returns the second loadgen.Config of s against target (the companion row's own
// Workload, unchanged), its row name, and true; false when s has no companion.
func CompanionWorkload(s Scenario, target string) (string, loadgen.Config, bool) {
	cs, ok := CompanionOf(s)
	if !ok {
		return "", loadgen.Config{}, false
	}
	return cs.Name(), cs.Workload(target), true
}

// MixedScenario is a primary row plus a companion row run together. Its own Workload is the primary's,
// unchanged; its category is the primary's (the WebSocket row, category ws).
type MixedScenario struct {
	name      string
	primary   Scenario
	companion Scenario
}

// NewMixedScenario constructs a [MixedScenario] from two scenarios (normally registered rows, so the
// mixed row's two workloads are byte for byte the reference rows' workloads).
func NewMixedScenario(name string, primary, companion Scenario) *MixedScenario {
	if primary == nil || companion == nil {
		panic("probatorium/scenarios: NewMixedScenario needs a primary and a companion")
	}
	return &MixedScenario{name: name, primary: primary, companion: companion}
}

// Name implements [Scenario].
func (s *MixedScenario) Name() string { return s.name }

// Category implements [Scenario]: the primary's category.
func (s *MixedScenario) Category() string { return s.primary.Category() }

// Workload implements [Scenario]: the primary's workload.
func (s *MixedScenario) Workload(target string) loadgen.Config { return s.primary.Workload(target) }

// Applicable implements [Scenario]: both rows must be runnable against the server.
func (s *MixedScenario) Applicable(fs servers.FeatureSet) bool {
	return s.primary.Applicable(fs) && s.companion.Applicable(fs)
}

// Primary returns the primary row.
func (s *MixedScenario) Primary() Scenario { return s.primary }

// CompanionScenario implements [Companion].
func (s *MixedScenario) CompanionScenario() Scenario { return s.companion }

var (
	_ Scenario  = (*MixedScenario)(nil)
	_ Companion = (*MixedScenario)(nil)
)

// The two YMIX rows. Names start with "ymix-" so no existing glob (ws-echo*, get-simple*, driver-*)
// matches them; inside a column they run after the three reference rows (registry name order:
// driver-pg-read, get-simple, ws-echo, ymix-ws-echo+driver-pg-read, ymix-ws-echo+get-simple).
const (
	MixWSGetSimple = "ymix-ws-echo+get-simple"     // ws-echo (128 streams) beside get-simple (128 connections)
	MixWSPGRead    = "ymix-ws-echo+driver-pg-read" // ws-echo (128 streams) beside driver-pg-read (128 connections, 1 SELECT each)
)

// MixedScenarioNames is the canonical ordered list of the mixed rows.
var MixedScenarioNames = []string{MixWSGetSimple, MixWSPGRead}

func init() {
	// The same constructors and arguments as the registered reference rows (streaming.go, static.go,
	// driver.go), so each half of a mixed row is exactly its reference row's workload.
	wsEcho := NewStreamScenario("ws-echo", CategoryWS, StreamModeWSEcho, "/ws", 128, 256)
	getSimple := &StaticScenario{name: "get-simple", Method: "GET", Path: "/", Connections: 128}
	pgRead := NewDriverScenario(DriverPG, DriverPG)
	Register(NewMixedScenario(MixWSGetSimple, wsEcho, getSimple))
	Register(NewMixedScenario(MixWSPGRead, wsEcho, pgRead))
}
