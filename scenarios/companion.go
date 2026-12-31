package scenarios

import (
	"github.com/goceleris/loadgen"
)

// A companion population: a second client load that runs in the same cell, at
// the same time, beside the scenario's own (throwaway branch
// ab/accept-idle-gap-20261230, not for merge).
//
// loadgen builds ONE client per [loadgen.Config] (Config.Mode picks the SSE or
// WebSocket client and excludes every other protocol), so a cell with two
// populations has two loadgen.Benchmarker runs: cmd/runner executeCell starts the
// companion's with the same warmup, duration and context as the scenario's own
// and waits for both. The cell's throughput is the scenario's own result alone
// (loadgen Result.RequestsPerSec; for z-sse-beside-gets that is SSE events a
// second). The companion's rate and errors are reported separately in the cell
// JSON ("companion") and are never added to it. A companion that fails, or
// stays under [Companion.CompanionMinRPS], fails the cell. A cell with a
// companion has no rated sweep (a rated pass would run without the companion).

// Companion is implemented by a scenario whose cell also drives a second client
// population.
type Companion interface {
	// CompanionWorkload is the second population's loadgen.Config for target.
	// Duration, Warmup and Workers are filled by the runner as for any cell.
	CompanionWorkload(target string) loadgen.Config
	// CompanionMinRPS is the floor of the companion's measured requests per
	// second; a cell whose companion measures less fails.
	CompanionMinRPS() float64
}

// The z-sse-beside-gets row: sse-fanout-128 (128 SSE subscribers on /events)
// with a GET / load of the get-simple client at 64 connections beside it.
//
// Name: "z-" like z-upload-64k, so it sorts after the screen cells; named-only
// (see [NamedOnly]).
const (
	// SSEBesideGetsName is the row's name.
	SSEBesideGetsName = AcceptRowPrefix + "sse-beside-gets"
	// SSEBesideGetsConnections is the connection count of the GET companion.
	SSEBesideGetsConnections = 64
	// SSEBesideGetsMinRPS is the floor of the GET companion, requests/s.
	SSEBesideGetsMinRPS = 1000
)

// SSEBesideGetsScenario is sse-fanout-128 under its own name, with a GET /
// companion.
type SSEBesideGetsScenario struct{ StreamScenario }

// NamedOnly implements [NamedOnly].
func (s *SSEBesideGetsScenario) NamedOnly() bool { return true }

// NamePrefix implements [NamedPrefixer].
func (s *SSEBesideGetsScenario) NamePrefix() string { return AcceptRowPrefix }

// CompanionWorkload implements [Companion]: the get-simple row's workload (GET /,
// keep-alive, unpaced) at 64 connections.
func (s *SSEBesideGetsScenario) CompanionWorkload(target string) loadgen.Config {
	return (&StaticScenario{Method: "GET", Path: "/", Connections: SSEBesideGetsConnections}).Workload(target)
}

// CompanionMinRPS implements [Companion].
func (s *SSEBesideGetsScenario) CompanionMinRPS() float64 { return SSEBesideGetsMinRPS }

var (
	_ Scenario      = (*SSEBesideGetsScenario)(nil)
	_ NamedOnly     = (*SSEBesideGetsScenario)(nil)
	_ NamedPrefixer = (*SSEBesideGetsScenario)(nil)
	_ Companion     = (*SSEBesideGetsScenario)(nil)
)

func init() {
	Register(&SSEBesideGetsScenario{*NewStreamScenario(SSEBesideGetsName, CategorySSE, StreamModeSSEFanout, "/events", 128, 256)})
}
