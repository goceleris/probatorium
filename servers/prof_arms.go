package servers

import (
	"fmt"
	"strings"
)

// PROF COLUMNS (throwaway lane branch ab/prof-ws-*, not for merge; evidence CUT/PROF-LANE-BUILD-20261201.md).
//
// The CPU-profile lane of ws-echo: per loop engine <E>, six columns of two binaries in ONE run on one host:
//
//	a   A   celeris main X' (f616585154c5, servers/celeris) as it is
//	a2  A2  the SAME binary again (the twin: the A/A noise floor of X')
//	v   V   v1.5.11 (servers/celeris_v1511, the frozen baseline module)
//	v2  V2  the SAME v1.5.11 binary again (the twin)
//	ap  Ap  X' WITH a CPU profile of the measured window (column env PROBATORIUM_CELERIS_CPUPROFILE=1, servers/celeris/cpuprofile.go)
//	vp  Vp  v1.5.11 WITH the same profile (the same file, byte for byte, in servers/celeris_v1511)
//
// The plain columns carry no env at all, so they stay a valid pair; the profiled ones carry the switch and their own column name
// (PROBATORIUM_CELERIS_CPUPROFILE_COLUMN), which the SUT prints in its PROFILE-BEGIN marker.
//
// Column name: celeris-<E>-zp6s<slot>-<tag>, e.g. celeris-epoll-h1-sync-zp6s3-ap. Names() sorts, so the slot digit IS the run order inside the engine's block
// (the z puts the block after the pair head's -v1511-b1 -v1511-b2 -vmain -wgomaxprocs arms, whose contiguity TestScreenArms pins); a queue selects the layout with
// the glob celeris-*-zp6s* (the base columns celeris-<E> and the pair head's arms do not match it and are not run). Only loop-engine columns exist (no std-h1).
//
// Balance (asserted by TestProfLayout), the k6 rows of servers/pg1511_arms.go with h->a, hd->ap, x->vp: the rows are the four rows of a Williams (balanced Latin)
// square over the four BLOCKS (A with its twin, V with its twin, Ap, Vp), rows 3 and 4 are the reverses of rows 1 and 2, each row is used by two engines. Over the
// 8 engines every kind has the same mean position, and for every pair of kinds each order occurs in exactly 4 engines, so the median over the engines is
// order-balanced; NO SINGLE ENGINE's ratio is order-free, and a twin (a2, v2) always follows its original directly, so A2/A and V2/V are not order-free either.
var profEngines = [8]string{
	"adaptive-auto+upg-async", "adaptive-h1-async", "epoll-auto+upg-async", "epoll-h1-async",
	"epoll-h1-sync", "iouring-auto+upg-async", "iouring-h1-async", "iouring-h1-sync",
}

// ProfLayoutName is the layout label inside the column names (celeris-<E>-z<label>s<slot>-<tag>).
const ProfLayoutName = "p6"

// ProfLayout: the slot tags of each engine in profEngines order.
var ProfLayout = [8][]string{
	{"a", "a2", "ap", "v", "v2", "vp"}, {"ap", "vp", "a", "a2", "v", "v2"}, {"vp", "v", "v2", "ap", "a", "a2"}, {"v", "v2", "a", "a2", "vp", "ap"},
	{"a", "a2", "ap", "v", "v2", "vp"}, {"ap", "vp", "a", "a2", "v", "v2"}, {"vp", "v", "v2", "ap", "a", "a2"}, {"v", "v2", "a", "a2", "vp", "ap"},
}

// ProfEnv is the switch the ap and vp columns carry; ProfColumnEnv carries the column's own name (printed by the SUT in its PROFILE-BEGIN marker).
const (
	ProfEnv       = "PROBATORIUM_CELERIS_CPUPROFILE"
	ProfColumnEnv = "PROBATORIUM_CELERIS_CPUPROFILE_COLUMN"
)

// ProfName is the column name of a slot.
func ProfName(engine string, slot int, tag string) string {
	return fmt.Sprintf("celeris-%s-z%ss%d-%s", engine, ProfLayoutName, slot, tag)
}

// ProfKind is the kind of a tag (a, ap, v or vp).
func ProfKind(tag string) string { return strings.TrimSuffix(tag, "2") }

func init() {
	for ei, e := range profEngines {
		n := "celeris-" + e
		a, ok := Registry[n]
		if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
			panic("prof arms: " + n + " is not a registered main celeris engine column")
		}
		for si, tag := range ProfLayout[ei] {
			c := a
			c.Name = ProfName(e, si+1, tag)
			switch ProfKind(tag) {
			case "a":
			case "ap":
				c.SUTEnv = map[string]string{ProfEnv: "1", ProfColumnEnv: c.Name}
			case "v", "vp":
				c.Framework = "celeris-baseline"
				c.FrameworkVersion = BaselineCelerisVersion
				c.Bin = GoBinary{ModuleDir: BaselineModule}
				if ProfKind(tag) == "vp" {
					c.SUTEnv = map[string]string{ProfEnv: "1", ProfColumnEnv: c.Name}
				}
			default:
				panic("prof arms: unknown tag " + tag)
			}
			if _, dup := Registry[c.Name]; dup {
				panic("prof arms: duplicate column " + c.Name)
			}
			Registry[c.Name] = c
		}
	}
}
