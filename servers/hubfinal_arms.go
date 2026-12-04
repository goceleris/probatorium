package servers

// HUBFINAL LANE COLUMNS (throwaway lane branches ab/hubfinal-A-* and ab/hubfinal-X-*, not for merge).
//
// The final form of the Hub change (celeris PR #1532: Hub.Broadcast writes hubs of 256 or more connections with per-broadcast workers on a shared cursor, no switch)
// measured as candidate X (main + the PR) against main A in two runs per host that carry the SAME harness; the two branches differ only in servers/celeris/go.mod and
// go.sum (the celeris pin). Per engine <E> in HubFinalEngines the run selects, in this order (Names() sorts)
//
//	celeris-<E>              the pinned celeris (A in the A run, X in the X run), candidate column 1
//	celeris-<E>-v1511-b1     the v1.5.11 twin (the screen arms' B1 column; std-h1: -v1511-c1 below), the ruler
//	celeris-<E>-zhubc2       the SAME binary and arguments as the first, candidate column 2 (the order candidate, twin, candidate shows an order effect)
//
// The screen arms' -v1511-b2 and -vmain columns are NOT selected (they would put a second twin between the two candidate columns). "-zhubc2" sorts after "-v1511-*"
// and after "-vmain" and "-wgomaxprocs" (the z convention of servers/cost_arms.go and servers/prof2_arms.go). std-h1 has no v1.5.11 twin in the screen arms
// (TestScreenArms forbids celeris-std-h1-v1511-b1 and -vmain), so this file registers celeris-std-h1-v1511-c1 the same way servers/cost_arms.go does
// (the MAIN celeris-std-h1 adapter with the baseline module and the baseline framework label; the v1.5.11 module has a std-h1 engine spec); a lane that carries both files skips the duplicate.
const (
	// HubFinalSecondSuffix is the suffix of candidate column 2.
	HubFinalSecondSuffix = "zhubc2"
	// HubFinalTwinSuffix is the suffix of the v1.5.11 twin of a loop engine (the screen arms' B1 column); HubFinalStdTwinSuffix is the one of std-h1.
	HubFinalTwinSuffix    = "v1511-b1"
	HubFinalStdTwinSuffix = "v1511-c1"
)

// HubFinalEngines are the engines of the hubfinal lane (the Hub is engine-independent; the write path is not).
var HubFinalEngines = []string{"epoll-h1-async", "iouring-h1-async", "std-h1"}

// HubFinalSecondName is the column name of the second candidate column of an engine.
func HubFinalSecondName(engine string) string {
	return "celeris-" + engine + "-" + HubFinalSecondSuffix
}

// HubFinalTwinName is the column name of the v1.5.11 twin of an engine.
func HubFinalTwinName(engine string) string {
	if engine == "std-h1" {
		return "celeris-" + engine + "-" + HubFinalStdTwinSuffix
	}
	return "celeris-" + engine + "-" + HubFinalTwinSuffix
}

func init() {
	for _, e := range HubFinalEngines {
		n := "celeris-" + e
		a, ok := Registry[n]
		if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
			panic("hubfinal arms: " + n + " is not a registered main celeris engine column")
		}
		c := a
		c.Name = HubFinalSecondName(e)
		if _, dup := Registry[c.Name]; dup {
			panic("hubfinal arms: duplicate column " + c.Name)
		}
		Registry[c.Name] = c
		if _, have := Registry[HubFinalTwinName(e)]; have {
			continue // the screen arms already carry the twin of the loop engines (and servers/cost_arms.go the std one when it is in the tree)
		}
		b := a
		b.Name = HubFinalTwinName(e)
		b.Framework = "celeris-baseline"
		b.FrameworkVersion = BaselineCelerisVersion
		b.Bin = GoBinary{ModuleDir: BaselineModule}
		Registry[b.Name] = b
	}
}
