package scenarios

import (
	"strconv"
	"time"

	"github.com/goceleris/loadgen"

	"github.com/goceleris/probatorium/servers"
)

// Lane ITM98-COST (21 Dec 2026; declaration CUT/BUILD-ITEM98-20261221/T5-COSTGATE/DECLARATION-ITM98COST-v2-20261221.md): phase scenarios of the cost gate of item 98.
// Throwaway lane branch, not for main. A phased column runs several of these back to back against ONE server (the runner is invoked once per column) with -cooldown 0s,
// in scenario-name order; the names below are explicit and sortable on purpose: i98<X>-ph-1-burst < i98<X>-ph-2-*, i98<X>-rs-1-burst < i98<X>-rs-2-light, i98<X>-cy-01-hi < ... < i98<X>-cy-16-lo.

// ChurnRate is the cap, in new connections per second, of every churn phase on both hosts and every arm. Uncapped churn-close was suspect at saturation in the 0829 run and
// its dial volume would fill msa2's conntrack table (4000 x 120 s TIME_WAIT = 480,000 entries at most, against nf_conntrack_max 1,000,000).
const ChurnRate = 4000

// ResidentSpec asks the runner to open long-lived connections (SSE over HTTP/1.1 and SSE plus a periodic GET over h2c, all on GET /events of the bench server) OpenAfter
// into the cell that carries it, and to keep them until a scenario that ClosesResidents ends.
type ResidentSpec struct {
	SSE, H2C  int
	OpenAfter time.Duration
}

// ResidentHost is the optional facet of a scenario that opens or closes the residents.
type ResidentHost interface {
	Residents() *ResidentSpec // non-nil: open after Residents().OpenAfter, measured from the start of this cell
	ClosesResidents() bool    // true: close the residents (and write residents.json) when this cell ends
}

// DurationMultiplier is the optional facet of a scenario whose measured window is a multiple of the run's -duration.
type DurationMultiplier interface{ DurationMult() int }

type phaseScenario struct {
	name     string
	category string
	conns    int
	churn    bool
	mult     int
	res      *ResidentSpec
	closeRes bool
}

func (s *phaseScenario) Name() string     { return s.name }
func (s *phaseScenario) Category() string { return s.category }
func (s *phaseScenario) Workload(target string) loadgen.Config {
	cfg := loadgen.Config{URL: target + "/", Method: "GET", Connections: s.conns}
	if s.churn {
		cfg.DisableKeepAlive = true
		cfg.PoolSize = 1
		cfg.Rate = ChurnRate
	}
	return cfg
}
func (s *phaseScenario) Applicable(fs servers.FeatureSet) bool { return fs.HTTP1 }
func (s *phaseScenario) DurationMult() int {
	if s.mult < 1 {
		return 1
	}
	return s.mult
}
func (s *phaseScenario) Residents() *ResidentSpec { return s.res }
func (s *phaseScenario) ClosesResidents() bool    { return s.closeRes }

var (
	_ Scenario           = (*phaseScenario)(nil)
	_ ResidentHost       = (*phaseScenario)(nil)
	_ DurationMultiplier = (*phaseScenario)(nil)
)

// I98Host holds the connection counts of one host of the lane (loops: msr1 8, msa2 16).
type I98Host struct {
	X                                       string
	Burst, Lo, Band, HL, CyHi, CyLo, ResLit int
}

// I98Hosts are the two hosts of the lane.
var I98Hosts = []I98Host{
	{X: "r", Burst: 512, Lo: 64, Band: 104, HL: 256, CyHi: 256, CyLo: 64, ResLit: 64},
	{X: "a", Burst: 1024, Lo: 128, Band: 208, HL: 512, CyHi: 512, CyLo: 128, ResLit: 128},
}

// I98ResidentOpenAfter: 15 s into the burst cell (5 s into its measured window), after the up switch (bound 7 s from the start of the cell).
const I98ResidentOpenAfter = 15 * time.Second

func init() {
	for _, h := range I98Hosts {
		p := "i98" + h.X
		Register(&phaseScenario{name: p + "-ph-1-burst", category: CategoryConcurrency, conns: h.Burst})
		Register(&phaseScenario{name: p + "-ph-2-light-lo", category: CategoryConcurrency, conns: h.Lo})
		Register(&phaseScenario{name: p + "-ph-2-light-band", category: CategoryConcurrency, conns: h.Band})
		Register(&phaseScenario{name: p + "-ph-2-churn", category: CategoryStatic, conns: 32, churn: true})
		Register(&phaseScenario{name: p + "-hl-1-high", category: CategoryConcurrency, conns: h.HL, mult: 2})
		Register(&phaseScenario{name: p + "-rs-1-burst", category: CategoryConcurrency, conns: h.Burst, res: &ResidentSpec{SSE: 8, H2C: 8, OpenAfter: I98ResidentOpenAfter}})
		Register(&phaseScenario{name: p + "-rs-2-light", category: CategoryConcurrency, conns: h.ResLit, closeRes: true})
		for i := 1; i <= 16; i++ {
			n, c := "hi", h.CyHi
			if i%2 == 0 {
				n, c = "lo", h.CyLo
			}
			num := strconv.Itoa(i)
			if i < 10 {
				num = "0" + num
			}
			Register(&phaseScenario{name: p + "-cy-" + num + "-" + n, category: CategoryConcurrency, conns: c})
		}
	}
}
