package servers

import "sort"

// IDLE-GAP ACCEPTANCE COLUMNS: throwaway branches ab/accept-idle-gap-20261230 and ab/accept-cycle-20261231, not for merge. They exist
// so that a cell can have a FRESH server start: the runner starts ONE server per column and walks the
// scenarios selected for that column, so a column selected for ONE scenario gives that scenario its own
// server start, with no change to the ansible or the runner. Every column here is a COPY of the
// registered main celeris-<E> adapter, as servers/screen_arms.go makes its arms: only Name changes for a
// candidate column (the same binary as celeris-<E>), and Name, Framework, FrameworkVersion and Bin
// change for a v1.5.11 twin (celeris-baseline, BaselineModule), with Engine and Capabilities main's.
// None is a Baseline column, so all are visible with baseline=false.
//
// Engines: adaptive-h1-async, adaptive-h1-sync and adaptive-auto+upg-async. adaptive-h1-sync is the sync
// handler mode of adaptive-h1-async (Config.AsyncHandlers false): registered in servers.go as
// celeris-adaptive-h1-sync, with its screen arms (-vmain, -v1511-b1, -v1511-b2; screen_arms.go) and a
// baseline column (baseline.go) as every loop engine has, and an -engine entry in BOTH servers/celeris and
// servers/celeris_v1511, so its v1.5.11 twins run the v1.5.11 SYNC build (async: false in that module).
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
// FRESH-X set (second scheme, "fx"): extra fresh-start cells beyond the screen's 15, one column per cell, so
// the screen's frNN columns and the AcceptFreshScenarios list stay exactly as they were. Column fxNN runs the
// NN-th scenario of AcceptFreshExtraAsync (adaptive-h1-async) or AcceptFreshExtraSync (adaptive-h1-sync):
//
//	celeris-adaptive-h1-async-fx01 .. fx04 (+ -v1511 twin each)   curve-post-4k-32c, curve-post-4k-64c, z-upload-64k,
//	                                                              z-sse-beside-gets
//	celeris-adaptive-h1-sync-fx01 .. fx02  (+ -v1511 twin each)   curve-post-4k-32c, curve-post-4k-64c
//
// CYCLE set (third scheme, "cy"; branch ab/accept-cycle-20261231, not for merge): the columns of the HARD 9
// check (the controller must not flap at the lower up points: up, 65 s or more idle, down, repeat, bounded
// by the oscillation lock). Engine adaptive-h1-async only (adaptive-h1-sync and adaptive-auto+upg-async have
// none), the same four columns as the GAP set, so the candidate has its v1.5.11 twin next to it:
//
//	celeris-adaptive-h1-async-cy              candidate (the celeris-adaptive-h1-async binary)
//	celeris-adaptive-h1-async-cy-v1511-b1     twin (v1.5.11)
//	celeris-adaptive-h1-async-cy-v1511-b2     the SAME twin binary again
//	celeris-adaptive-h1-async-cy-vmain        the candidate binary AGAIN (the A/A), not any other main build
//
// Each runs the 36 cycle rows (scenarios/cycle.go: c-cyc-NN, c-cyp-NN, c-cyq-NN, NN = 01..04, three rows a
// cycle) selected by "c-cy*/<column>". "-cy" sorts after the bare engine column and before "-fr01", so the
// four columns of the set stay contiguous in Names() order, ahead of the fresh sets.
//
// "-fx" sorts after "-fr" and before "-gap", so a pair stays adjacent and the GAP block stays contiguous.
// fx04 runs z-sse-beside-gets (SSE fan-out together with a GET / load): the runner starts a second loadgen
// beside the scenario's own (scenarios/companion.go, cmd/runner/companion.go).
//
// Names() order inside one engine: <E>, (adaptive-h1-async only: <E>-cy, <E>-cy-v1511-b1, <E>-cy-v1511-b2, <E>-cy-vmain,) <E>-fr01, <E>-fr01-v1511, <E>-fr02, <E>-fr02-v1511, ... <E>-fr15,
// <E>-fr15-v1511, <E>-fx01, <E>-fx01-v1511, ..., <E>-gap, <E>-gap-v1511-b1, <E>-gap-v1511-b2, <E>-gap-vmain, <E>-v1511-b1, <E>-v1511-b2,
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

// AcceptFreshExtraAsync are the extra fresh-start cells of adaptive-h1-async: column fxNN runs element NN-1
// (the sync list's two cells, then the 64 KiB upload, then the SSE fan-out with GETs beside it). The order is
// the order the columns were added in, so fx03 stays z-upload-64k; it is not name order.
var AcceptFreshExtraAsync = []string{
	"curve-post-4k-32c",
	"curve-post-4k-64c",
	"z-upload-64k",
	"z-sse-beside-gets",
}

// AcceptFreshExtraSync are the extra fresh-start cells of adaptive-h1-sync in name order: column fxNN runs
// element NN-1.
var AcceptFreshExtraSync = []string{
	"curve-post-4k-32c",
	"curve-post-4k-64c",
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
	for _, e := range []string{"adaptive-h1-async", "adaptive-h1-sync", "adaptive-auto+upg-async"} {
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
		// CYCLE set: adaptive-h1-async only.
		if e == "adaptive-h1-async" {
			add(n+"-cy", false)
			add(n+"-cy-v1511-b1", true)
			add(n+"-cy-v1511-b2", true)
			add(n+"-cy-vmain", false)
		}
		// FRESH set: 15 columns for adaptive-h1-async, one for adaptive-auto+upg-async, none for
		// adaptive-h1-sync (its cells are the fx set below).
		fresh := 1
		switch e {
		case "adaptive-h1-async":
			fresh = len(AcceptFreshScenarios)
		case "adaptive-h1-sync":
			fresh = 0
		}
		pair := func(scheme string, i int) {
			nn := string(rune('0'+i/10)) + string(rune('0'+i%10))
			add(n+scheme+nn, false)
			add(n+scheme+nn+"-v1511", true)
		}
		for i := 1; i <= fresh; i++ {
			pair("-fr", i)
		}
		// FRESH-X set.
		var extra []string
		switch e {
		case "adaptive-h1-async":
			extra = AcceptFreshExtraAsync
		case "adaptive-h1-sync":
			extra = AcceptFreshExtraSync
		}
		for i := 1; i <= len(extra); i++ {
			pair("-fx", i)
		}
	}
}
