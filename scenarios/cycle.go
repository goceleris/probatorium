package scenarios

import (
	"slices"
	"strconv"
)

// The cycle rows, for the HARD 9 check of the idle-gap acceptance run: the
// controller must not flap at the new, lower up points, so a column runs "up,
// 65 s or more idle, down" again and again, bounded by the oscillation lock
// (throwaway branch ab/accept-cycle-20261231, not for merge).
//
// Each cycle is three rows, each a copy of an existing base scenario under a new
// name and nothing else: the method, path, body, keep-alive mode, connection
// count, pacing, applicability and error budget are the base row's, so the
// celeris benchmark server answers them on the routes it already has (GET / and
// POST /upload) and no server changes.
//
//	c-cyc-NN-a-burst   get-simple at 512 connections        (a-burst-512c)
//	c-cyc-NN-b-idle1   one connection, 0.1 requests/s       (b-idle-90s-1)
//	c-cyc-NN-b-idle2   the same again                       (b-idle-90s-1)
//	c-cyp-NN-a-burst   POST /upload, 4 KiB body, 64 conns   (curve-post-4k-64c)
//	c-cyp-NN-b-idle1   as c-cyc-NN-b-idle1                  (b-idle-90s-1)
//	c-cyp-NN-b-idle2   as c-cyc-NN-b-idle1                  (b-idle-90s-1)
//	c-cyq-NN-a-burst   GET /, Connection: close, 128 conns  (curve-churn-close-128c)
//	c-cyq-NN-b-idle1   as c-cyc-NN-b-idle1                  (b-idle-90s-1)
//	c-cyq-NN-b-idle2   as c-cyc-NN-b-idle1                  (b-idle-90s-1)
//
// Block G (generic shape, "c-cyc"), block P (post-4k shape, "c-cyp") and block
// Q (churn shape, "c-cyq"), each with cycles NN = 01..04, so 3 x 4 x 3 = 36
// rows. Block Q's burst is 128 connections of Connection: close, above the churn
// point of 2 per loop on both hosts. The reader of a cycle takes the error count
// of each cell (result.errors: every failed request, resets and dial errors
// included; loadgen has no separate reset counter). Both idle rows of a cycle are
// copies of b-idle-90s-1, not of b-idle-90s-2: the two measured windows of the
// pair are the 90 s stretch (see idlegap.go), and a cycle needs the pair.
//
// Order. A column runs its scenarios in name order and the NN of the name comes
// before the row's own part, so a column selected for the 24 rows runs
// c-cyc-01-a-burst, c-cyc-01-b-idle1, c-cyc-01-b-idle2, c-cyc-02-a-burst, ...,
// c-cyc-04-b-idle2, then the c-cyp rows and then the c-cyq rows in the same pattern. Against the other
// rows of the registry, "c-cy" sorts after every "a-" and "b-" row
// ("b-probe-90s-2" < "c-cyc-01-a-burst": 'b' < 'c') and BEFORE "churn-close" and
// "curve-" ('-' < 'h' and '-' < 'u'): the cycle rows are not after the screen
// cells in a glob that selects both. They sort before every z- row. A column
// that names only the cycle rows runs only them, in the order above.
//
// They are named-only (see [NamedOnly]): "*/*" does not select them, and an
// include pattern that starts with [CyclePrefix] ("c-cy*/celeris-adaptive-h1-
// async-cy", "c-cyc-*/...") does, through [NamedPrefixer].

// CyclePrefix is the name prefix of every cycle row (both blocks), and the
// prefix an include pattern needs to select them.
const CyclePrefix = "c-cy"

// Cycle block prefixes: G is the generic shape, P the post-4k shape, Q the churn
// shape.
const (
	CycleBlockG = CyclePrefix + "c-"
	CycleBlockP = CyclePrefix + "p-"
	CycleBlockQ = CyclePrefix + "q-"
)

// CycleCount is the number of cycles of each block.
const CycleCount = 4

// Row kinds of a cycle, in run order.
const (
	CycleBurst = "a-burst"
	CycleIdle1 = "b-idle1"
	CycleIdle2 = "b-idle2"
)

// CycleKinds are the three rows of a cycle in run order.
var CycleKinds = []string{CycleBurst, CycleIdle1, CycleIdle2}

// CycleName is the name of row kind of cycle nn (1-based) of block (CycleBlockG
// or CycleBlockP): "c-cyc-01-a-burst".
func CycleName(block string, nn int, kind string) string {
	d := strconv.Itoa(nn)
	if nn < 10 {
		d = "0" + d
	}
	return block + d + "-" + kind
}

// cycleNames lists the rows of one block in run (name) order.
func cycleNames(block string) []string {
	out := make([]string, 0, CycleCount*len(CycleKinds))
	for nn := 1; nn <= CycleCount; nn++ {
		for _, k := range CycleKinds {
			out = append(out, CycleName(block, nn, k))
		}
	}
	return out
}

// CycleGScenarioNames, CyclePScenarioNames and CycleQScenarioNames are the rows
// of block G, P and Q in run order; CycleScenarioNames is all 36, G then P then Q.
var (
	CycleGScenarioNames = cycleNames(CycleBlockG)
	CyclePScenarioNames = cycleNames(CycleBlockP)
	CycleQScenarioNames = cycleNames(CycleBlockQ)
	CycleScenarioNames  = slices.Concat(CycleGScenarioNames, CyclePScenarioNames, CycleQScenarioNames)
)

// CycleBurstScenario is the a-burst row of block G: a-burst-512c under a cycle
// name (get-simple at 512 connections), named-only.
type CycleBurstScenario struct{ ConcurrencyScenario }

// NamedOnly implements [NamedOnly].
func (s *CycleBurstScenario) NamedOnly() bool { return true }

// NamePrefix implements [NamedPrefixer].
func (s *CycleBurstScenario) NamePrefix() string { return CyclePrefix }

// CyclePostScenario is the a-burst row of block P: curve-post-4k-64c under a
// cycle name (POST /upload, 4 KiB body, 64 connections), named-only.
type CyclePostScenario struct{ StaticScenario }

// NamedOnly implements [NamedOnly].
func (s *CyclePostScenario) NamedOnly() bool { return true }

// NamePrefix implements [NamedPrefixer].
func (s *CyclePostScenario) NamePrefix() string { return CyclePrefix }

// CycleChurnScenario is the a-burst row of block Q: curve-churn-close-128c under
// a cycle name (GET /, Connection: close, 128 connections), named-only.
type CycleChurnScenario struct{ StaticScenario }

// NamedOnly implements [NamedOnly].
func (s *CycleChurnScenario) NamedOnly() bool { return true }

// NamePrefix implements [NamedPrefixer].
func (s *CycleChurnScenario) NamePrefix() string { return CyclePrefix }

// CycleIdleScenario is an idle row of either block: b-idle-90s-1 under a cycle
// name (one connection, 0.1 requests/s, 1 request/s in the warmup), named-only.
type CycleIdleScenario struct{ PacedScenario }

// NamePrefix implements [NamedPrefixer]; NamedOnly is the paced row's.
func (s *CycleIdleScenario) NamePrefix() string { return CyclePrefix }

var (
	_ Scenario      = (*CycleBurstScenario)(nil)
	_ Scenario      = (*CyclePostScenario)(nil)
	_ Scenario      = (*CycleChurnScenario)(nil)
	_ Scenario      = (*CycleIdleScenario)(nil)
	_ NamedOnly     = (*CycleBurstScenario)(nil)
	_ NamedOnly     = (*CyclePostScenario)(nil)
	_ NamedOnly     = (*CycleChurnScenario)(nil)
	_ NamedOnly     = (*CycleIdleScenario)(nil)
	_ NamedPrefixer = (*CycleBurstScenario)(nil)
	_ NamedPrefixer = (*CyclePostScenario)(nil)
	_ NamedPrefixer = (*CycleChurnScenario)(nil)
	_ NamedPrefixer = (*CycleIdleScenario)(nil)
)

func init() {
	for nn := 1; nn <= CycleCount; nn++ {
		Register(&CycleBurstScenario{ConcurrencyScenario{
			name:        CycleName(CycleBlockG, nn, CycleBurst),
			profile:     ProfileHi512,
			Method:      "GET",
			Path:        "/",
			Connections: 512,
		}})
		Register(&CyclePostScenario{StaticScenario{
			name:        CycleName(CycleBlockP, nn, CycleBurst),
			Method:      "POST",
			Path:        "/upload",
			Body:        post4KBody,
			Connections: 64,
		}})
		Register(&CycleChurnScenario{StaticScenario{
			name:             CycleName(CycleBlockQ, nn, CycleBurst),
			Method:           "GET",
			Path:             "/",
			Connections:      128,
			DisableKeepAlive: true,
		}})
		for _, block := range []string{CycleBlockG, CycleBlockP, CycleBlockQ} {
			for _, k := range []string{CycleIdle1, CycleIdle2} {
				Register(&CycleIdleScenario{PacedScenario{
					name: CycleName(block, nn, k),
					Rate: IdleRate,
					Path: "/",
				}})
			}
		}
	}
}
