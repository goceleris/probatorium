package servers

import "slices"

// COST LANE COLUMNS (throwaway lane branches ab/cost-A-* and ab/cost-X-*, not for merge).
//
// The cost of three celeris changes under review for v1.6.0 (#1529 router, #1530 negative timeouts are start errors, #1531 Config.MaxConns as a
// server-wide limit), measured as ONE combined candidate X against main A in two runs per host that carry the SAME harness; the two branches differ
// only in servers/celeris/go.mod and go.sum (the celeris pin). Per loop engine <E> in CostEngines the run selects
//
//	celeris-<E>              the pinned celeris (A in the A run, X in the X run), MaxConns left at 0
//	celeris-<E>-v1511-b1     the v1.5.11 twin (servers/celeris_v1511; the screen arms' B1 column; the level of the host in that run)
//	celeris-<E>-zmcfar       the same binary as the first with PROBATORIUM_CELERIS_MAXCONNS=1048576 (a limit far above the load; X run only: on A the field
//	                         exists and the engines ignore it, so the column would equal the plain one)
//	celeris-<E>-zmcnear      (epoll-h1-async and iouring-h1-async only) the same with PROBATORIUM_CELERIS_MAXCONNS=8192: a limit no cell reaches, but inside the
//	                         margin where the io_uring engine takes the readiness-poll plus accept4 path (a limit up to workers x 4096) instead of the multishot accept;
//	                         it measures the near-limit path cost, nothing is throttled. X run only, as the far column.
//
// Names() sorts, so the run order is candidate, twin, far, near. The far column is "-zmcfar", not "-mcfar": "-mcfar" sorts between <E> and <E>-v1511-b1 and would break the
// contiguity of the screen arms' A1 B1 B2 A2 block that TestScreenArms pins; the z puts it after -wgomaxprocs (the convention of servers/prof2_arms.go).
// The screen arms (servers/screen_arms.go) carry the v1.5.11 twin of the loop engines; the std engine has none there (TestScreenArms forbids a celeris-std-h1-v1511-b1), so this file registers celeris-std-h1-v1511-c1 the same way (the MAIN celeris-std-h1
// adapter with the baseline module and the baseline framework label, Capabilities and Engine main's; servers/celeris_v1511 has the std-h1 engine spec). The -zmcfar columns are registered for every engine of CostEngines in BOTH branches, so the
// registry (and the registry tests) are identical; the A queues simply do not select them.
const (
	// CostMaxConnsEnv is the adapter switch for celeris.Config.MaxConns (servers/celeris/maxconns_env.go).
	CostMaxConnsEnv = "PROBATORIUM_CELERIS_MAXCONNS"
	// CostMaxConnsFar is the limit of the -zmcfar columns: far above any load of the lane (the largest is a few hundred connections).
	CostMaxConnsFar = "1048576"
	// CostMaxConnsNear is the limit of the -zmcnear columns: no cell opens that many connections, but on io_uring it is inside workers x 4096 from 2 workers up.
	CostMaxConnsNear = "8192"
	// CostNearSuffix is the suffix of the near-limit columns.
	CostNearSuffix = "zmcnear"
	// CostFarSuffix is the suffix of the far-limit columns (the lane's far-limit column, "mcfar" with a z in front).
	CostFarSuffix = "zmcfar"
	// CostTwinSuffix is the suffix of the v1.5.11 twin of a loop engine (the screen arms' B1 column); CostStdTwinSuffix is the one of std-h1.
	CostTwinSuffix    = "v1511-b1"
	CostStdTwinSuffix = "v1511-c1"
)

// CostEngines are the engines of the cost lane (the accept and close paths of epoll, io_uring, the adaptive engine and std).
var CostEngines = []string{"epoll-h1-async", "iouring-h1-async", "adaptive-auto+upg-async", "std-h1"}

// CostNearEngines are the engines that also get a near-limit column (the two loop engines whose accept path depends on the headroom).
var CostNearEngines = []string{"epoll-h1-async", "iouring-h1-async"}

// CostNearName is the column name of the near-limit column of an engine.
func CostNearName(engine string) string { return "celeris-" + engine + "-" + CostNearSuffix }

// CostFarName is the column name of the far-limit column of an engine.
func CostFarName(engine string) string { return "celeris-" + engine + "-" + CostFarSuffix }

// CostTwinName is the column name of the v1.5.11 twin of an engine.
func CostTwinName(engine string) string {
	if engine == "std-h1" {
		return "celeris-" + engine + "-" + CostStdTwinSuffix
	}
	return "celeris-" + engine + "-" + CostTwinSuffix
}

func init() {
	for _, e := range CostEngines {
		n := "celeris-" + e
		a, ok := Registry[n]
		if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
			panic("cost arms: " + n + " is not a registered main celeris engine column")
		}
		f := a
		f.Name = CostFarName(e)
		f.SUTEnv = map[string]string{CostMaxConnsEnv: CostMaxConnsFar}
		if _, dup := Registry[f.Name]; dup {
			panic("cost arms: duplicate column " + f.Name)
		}
		Registry[f.Name] = f
		if slices.Contains(CostNearEngines, e) {
			nr := a
			nr.Name = CostNearName(e)
			nr.SUTEnv = map[string]string{CostMaxConnsEnv: CostMaxConnsNear}
			if _, dup := Registry[nr.Name]; dup {
				panic("cost arms: duplicate column " + nr.Name)
			}
			Registry[nr.Name] = nr
		}
		if _, have := Registry[CostTwinName(e)]; have {
			continue // the screen arms already carry the twin of the loop engines
		}
		b := a
		b.Name = CostTwinName(e)
		b.Framework = "celeris-baseline"
		b.FrameworkVersion = BaselineCelerisVersion
		b.Bin = GoBinary{ModuleDir: BaselineModule}
		Registry[b.Name] = b
	}
}
