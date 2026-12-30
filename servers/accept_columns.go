package servers

import "sort"

// IDLE-GAP ACCEPTANCE COLUMNS: throwaway branch ab/accept-idle-gap-20261230, not for merge. They exist
// so that a cell can have a FRESH server start: the runner starts ONE server per column and walks the
// scenarios selected for that column, so a column selected for ONE scenario gives that scenario its own
// server start, with no change to the ansible or the runner. Every column here is a COPY of the
// registered main celeris-<E> adapter, as servers/screen_arms.go makes its arms: only Name changes for a
// candidate column (the same binary as celeris-<E>), and Name, Framework, FrameworkVersion and Bin
// change for a v1.5.11 twin (celeris-baseline, BaselineModule), with Engine and Capabilities main's.
// None is a Baseline column, so all are visible with baseline=false.
//
// Engines: adaptive-h1-async and adaptive-auto+upg-async.
//
// GAP set, per engine, four columns of one run (Names() sorts them in this order):
//
//	celeris-<E>-gap              candidate (the celeris-<E> binary)
//	celeris-<E>-gap-v1511-b1     twin (v1.5.11)
//	celeris-<E>-gap-v1511-b2     the SAME twin binary again
//	celeris-<E>-gap-vmain        candidate again (the SAME binary as celeris-<E>)
//
// FRESH set: one column per screen scenario, so each cell has a fresh server start. Column frNN of
// adaptive-h1-async runs the NN-th scenario of AcceptFreshScenarios (fr01 = churn-close ... fr15 = ws-echo).
//
//	celeris-adaptive-h1-async-frNN              candidate, NN = 01..15
//	celeris-adaptive-h1-async-frNN-v1511        twin, NN = 01..15 (sorts right after its candidate frNN)
//	celeris-adaptive-auto+upg-async-fr01        candidate, ONE column: its cell is get-json-h2 (only the
//	celeris-adaptive-auto+upg-async-fr01-v1511  auto+upg columns serve it), NOT churn-close; and its twin
//
// Names() order inside one engine: <E>, <E>-fr01, <E>-fr01-v1511, <E>-fr02, <E>-fr02-v1511, ... <E>-fr15,
// <E>-fr15-v1511, <E>-gap, <E>-gap-v1511-b1, <E>-gap-v1511-b2, <E>-gap-vmain, <E>-v1511-b1, <E>-v1511-b2,
// <E>-vmain. So a fresh cell and its twin run one after the other (adjacent in time), cell by cell.

// AcceptFreshScenarios are the 15 screen scenarios in name order: column frNN of adaptive-h1-async (and of
// its twin set) runs element NN-1. It does NOT describe celeris-adaptive-auto+upg-async-fr01 and its twin,
// whose one cell is get-json-h2.
var AcceptFreshScenarios = []string{
	"churn-close",
	"driver-mc-get",
	"driver-mc-multiget",
	"driver-pg-read",
	"driver-pg-read-range",
	"driver-pgsql-read",
	"driver-redis-pipeline",
	"get-json-1k",
	"get-simple",
	"get-simple-512c",
	"post-4k",
	"sse-fanout-128",
	"sw-mw4-echo",
	"sw-short",
	"ws-echo",
}

// acceptNames is every column init registers, in registration order (AcceptColumnNames sorts a copy).
var acceptNames []string

// AcceptColumnNames returns every column servers/accept_columns.go registers, sorted.
func AcceptColumnNames() []string {
	out := append([]string(nil), acceptNames...)
	sort.Strings(out)
	return out
}

func init() {
	for _, e := range []string{"adaptive-h1-async", "adaptive-auto+upg-async"} {
		n := "celeris-" + e
		a, ok := Registry[n]
		if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
			panic("accept columns: " + n + " is not a registered main celeris engine column")
		}
		add := func(name string, twin bool) {
			if _, dup := Registry[name]; dup {
				panic("accept columns: duplicate column " + name)
			}
			x := a
			x.Name = name
			if twin {
				x.Framework = "celeris-baseline"
				x.FrameworkVersion = BaselineCelerisVersion
				x.Bin = GoBinary{ModuleDir: BaselineModule}
			}
			Registry[name] = x
			acceptNames = append(acceptNames, name)
		}
		// GAP set.
		add(n+"-gap", false)
		add(n+"-gap-v1511-b1", true)
		add(n+"-gap-v1511-b2", true)
		add(n+"-gap-vmain", false)
		// FRESH set: 15 columns for adaptive-h1-async, one for adaptive-auto+upg-async.
		fresh := 1
		if e == "adaptive-h1-async" {
			fresh = len(AcceptFreshScenarios)
		}
		for i := 1; i <= fresh; i++ {
			nn := string(rune('0'+i/10)) + string(rune('0'+i%10))
			add(n+"-fr"+nn, false)
			add(n+"-fr"+nn+"-v1511", true)
		}
	}
}
