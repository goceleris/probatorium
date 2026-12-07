package servers

// LPCAUSE lane (7 Dec 2026; declaration CUT/LPCAUSE-DECLARATION-20261207.md): the cause of the loop plan's epoll losses on msr1.
// Throwaway branch ab/lpcause-*, not for merge. Base: ab/lpmatrix-20612b71-20261207 (its modules celeris_lpbase = celeris d0dca668527c and
// celeris_lp = celeris 20612b7132e0 are untouched) + the GoBinary.BuildTags Deploy hook of the YIELDGATE lane (servers/buildtags.go,
// mage_cluster.go) + servers/celeris_lpdiag (celeris diag 0e31f6a5f6d4 = 20612b71 + per-loop counters under -tags lpcause).
//
// Part a2 (first, columns 01..15): ONE cell per column, because the diag's per-loop lines are written once, at the server's shutdown, and
// a column is one server process: five cells (ws-echo, driver-mc-get, driver-redis-get, get-json-h2 and the contrast get-simple-512c)
// x three windows, the cell order rotated by one per window; every a2 column runs celeris_lpdiag built -tags lpcause (the plan's twelve
// loops); get-json-h2 runs on a copy of celeris-epoll-auto+upg-async (HTTP2C), the others on copies of celeris-epoll-h1-async.
// Part b (columns 16..24): driver-pg-read, driver-redis-get and driver-mc-get, arms main (celeris_lpbase), plan (celeris_lp) and main2
// (celeris_lpbase again, the twin), nine slots in the matrix's rotation (main plan main2 | plan main2 main | main2 main plan), copies
// of celeris-epoll-h1-async. The driver pools are the bench server's, unchanged: postgres MaxOpen 16, redis PoolSize 16, memcached
// MaxOpen 128 in every arm (servers/celeris*/driver_handlers.go); see the declaration.
// Names plpc-<seq>-<a|b>-..., so that the sorted name is the run order. Framework is never "celeris". Every column carries
// PROBATORIUM_CELERIS_SF_COLUMN=<its name>; no other environment.

import "fmt"

// LPCA2Cells is part a2's cell list (scenario, short key) in window 1's order.
var LPCA2Cells = [5][2]string{
	{"ws-echo", "wsecho"},
	{"driver-mc-get", "mc"},
	{"driver-redis-get", "redis"},
	{"get-json-h2", "h2json"},
	{"get-simple-512c", "gs512"},
}

// LPCBRotation is the arm of part b's slot k (1..9) at index k-1.
var LPCBRotation = [9]string{"main", "plan", "main2", "plan", "main2", "main", "main2", "main", "plan"}

// LPCBCells are part b's cells.
var LPCBCells = []string{"driver-pg-read", "driver-redis-get", "driver-mc-get"}

// LPCModules maps an arm to its module, its celeris pin and its build tags.
var LPCModules = map[string]struct {
	Dir, Pin string
	Tags     []string
}{
	"main":  {"servers/celeris_lpbase", "v1.5.12-0.20261207084440-d0dca668527c", nil},
	"main2": {"servers/celeris_lpbase", "v1.5.12-0.20261207084440-d0dca668527c", nil},
	"plan":  {"servers/celeris_lp", "v1.5.12-0.20261207102928-20612b7132e0", nil},
	"diag":  {"servers/celeris_lpdiag", "v1.5.12-0.20261207142946-0e31f6a5f6d4", []string{"lpcause"}},
}

// LPCA2Cell is the cell (scenario, key) of part a2's window w (1..3), position p (0..4): window w starts at cell w-1.
func LPCA2Cell(w, p int) (string, string) {
	c := LPCA2Cells[(w-1+p)%len(LPCA2Cells)]
	return c[0], c[1]
}

// LPCA2Name is part a2's column of window w (1..3), position p (0..4).
func LPCA2Name(w, p int) string {
	_, key := LPCA2Cell(w, p)
	return fmt.Sprintf("plpc-%02d-a-w%d-%s", (w-1)*5+p+1, w, key)
}

// LPCBName is part b's column of slot k (1..9).
func LPCBName(k int) string {
	return fmt.Sprintf("plpc-%02d-b-s%d-%s", 15+k, k, LPCBRotation[k-1])
}

func lpcRegister(baseName, name, arm string) {
	base, ok := Registry[baseName]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("lpc arms: " + baseName + " is not a registered main celeris column")
	}
	m, ok := LPCModules[arm]
	if !ok {
		panic("lpc arms: unknown arm " + arm)
	}
	c := base
	c.Name = name
	c.Framework = "celeris-lpc-" + arm
	c.FrameworkVersion = m.Pin
	c.Bin = GoBinary{ModuleDir: m.Dir, BuildTags: m.Tags}
	c.SUTEnv = map[string]string{SFColumnEnv: name}
	if _, dup := Registry[name]; dup {
		panic("lpc arms: duplicate column " + name)
	}
	Registry[name] = c
}

func init() {
	for w := 1; w <= 3; w++ {
		for p := range len(LPCA2Cells) {
			scen, _ := LPCA2Cell(w, p)
			base := "celeris-epoll-h1-async"
			if scen == "get-json-h2" {
				base = "celeris-epoll-auto+upg-async"
			}
			lpcRegister(base, LPCA2Name(w, p), "diag")
		}
	}
	for k := 1; k <= len(LPCBRotation); k++ {
		lpcRegister("celeris-epoll-h1-async", LPCBName(k), LPCBRotation[k-1])
	}
}
