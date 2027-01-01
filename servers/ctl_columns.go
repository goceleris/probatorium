package servers

import "sort"

// CTL CONTROL-SET COLUMNS: throwaway branch ab/ctl-20261231, not for merge. Two blocks, both built from what
// exists: every column is a COPY of the registered main celeris adapter (celeris-<E>), so Engine, Capabilities
// and Category are main's and none is a Baseline column, so all are visible with baseline=false. They ARE in a
// wildcard selection (a "*/*" or "*/celeris-*" grid runs them); only the queues of the CTL set, which name their cells
// explicitly, keep a run to this set: this branch must never be dispatched with a wildcard cells field. Only the
// row z-sse-beside-gets-256 is named-only.
//
// (A) BUSY-POLL BLOCK, the direct engines iouring-h1-async and epoll-h1-async. Per engine E six columns, in
// Names() order = run order (two of them are new, the other four exist: servers/screen_arms.go):
//
//	celeris-<E>               the candidate (servers/celeris, no env): busy poll OFF, the library default      [exists]
//	celeris-<E>-bp-a          the SAME binary, SUTEnv PROBATORIUM_CELERIS_BUSY_POLL_US=50                      [this file]
//	celeris-<E>-v1511-b1      v1.5.11 (servers/celeris_v1511; hardcodes busy poll 50 us)                       [exists]
//	celeris-<E>-v1511-b2      the SAME v1.5.11 binary again                                                    [exists]
//	celeris-<E>-vbp-b         the SAME servers/celeris binary again, env 50                                    [this file]
//	celeris-<E>-vmain         the candidate again, no env: the A/A of the default                              [exists]
//
// One binary serves -bp-a and -vbp-b and the default: the busy-poll value comes from the column's own SUTEnv
// (servers/celeris/busypoll_env.go), unset = Config.SocketBusyPoll 0 = the library default (off). Each server.log
// starts with the [sut-env] line of the harness, the adapter logs "celeris: Config.SocketBusyPoll=...", and the
// readback probe (servers/celeris/busypoll_probe_linux.go, also in servers/celeris_v1511) logs the SO_BUSY_POLL
// of the accepted socket: nobody has to believe the flag.
//
// (B) MIXED-STATE BLOCK, celeris-adaptive-h1-async, a FRESH server start per cell: the runner starts ONE server per
// column and walks the scenarios selected for that column, so a column selected for one cell gives it its own
// start. Twelve columns, cell group o ("original", row z-sse-beside-gets with 64 GETs) and cell group l
// (row z-sse-beside-gets-256 with 256 GETs), six columns each:
//
//	celeris-adaptive-h1-async-ctl<g>-1c   candidate (servers/celeris)
//	celeris-adaptive-h1-async-ctl<g>-2f   FIXED HEAD (servers/celeris_fixa), Framework "celeris", FrameworkVersion CtlFixaVersion
//	celeris-adaptive-h1-async-ctl<g>-3b1  v1.5.11 (servers/celeris_v1511), the existing B arms' labels
//	celeris-adaptive-h1-async-ctl<g>-4b2  v1.5.11 again
//	celeris-adaptive-h1-async-ctl<g>-5f   the fixed head again
//	celeris-adaptive-h1-async-ctl<g>-6c   the candidate again
//
// Names() sorts "ctll-" (group l) before "ctlo-" (group o), so the l columns run first; inside a group the
// order is 1c 2f 3b1 4b2 5f 6c. The direct epoll reference columns of cell group l are existing columns
// (celeris-epoll-h1-async and its -vmain, -v1511-b1, -v1511-b2).
//
// The f columns carry FrameworkVersion CtlFixaVersion on purpose: serverMetaFromRegistry (cmd/runner) and
// clusterServerMeta (mage_bench.go) stamp the run's own celeris pin only on a Framework "celeris" column WITHOUT
// a registry version, so an f column keeps its own.

// CtlFixaVersion is the celeris module version servers/celeris_fixa is built against: it must equal the celeris
// require line of servers/celeris_fixa/go.mod (TestCtlFixaPinMatchesTheRegistryVersion).
//
// It is the pseudo-version of the fixed head of celeris PR 1879 (commit 7822121c72b7404a6a15247b43175721673cedc8, which
// counts only the connections a switch would move when it decides to switch up), pinned 1 Jan 2027.
const CtlFixaVersion = "v1.5.12-0.20270101061924-7822121c72b7"

// CtlFixaModule is the module directory of the fixed head.
const CtlFixaModule = "servers/celeris_fixa"

// CtlBusyPollEnv is the column env that turns on Config.SocketBusyPoll in servers/celeris (microseconds).
const CtlBusyPollEnv = "PROBATORIUM_CELERIS_BUSY_POLL_US"

// CtlBusyPollUS is the busy-poll value of -bp-a and -vbp-b, the hardcoded value of v1.5.11.
const CtlBusyPollUS = "50"

// CtlBusyPollEngines are the engines of the busy-poll block.
var CtlBusyPollEngines = []string{"iouring-h1-async", "epoll-h1-async"}

// CtlMixedEngine is the engine of the mixed-state block.
const CtlMixedEngine = "adaptive-h1-async"

// CtlMixedGroups are the cell groups of the mixed-state block ("o" original 64 GETs, "l" 256 GETs).
var CtlMixedGroups = []string{"o", "l"}

// CtlMixedSlots are the six slots of a cell group in run order.
var CtlMixedSlots = []string{"1c", "2f", "3b1", "4b2", "5f", "6c"}

// ctlSlotKind is what a slot runs: c the candidate (servers/celeris), f the fixed head (servers/celeris_fixa), b
// v1.5.11 (servers/celeris_v1511).
var ctlSlotKind = map[string]byte{"1c": 'c', "2f": 'f', "3b1": 'b', "4b2": 'b', "5f": 'f', "6c": 'c'}

// ctlBusyPollNames and ctlMixedNames are the columns init registers, in registration order.
var ctlBusyPollNames, ctlMixedNames []string

// CtlBusyPollColumnNames returns the new columns of the busy-poll block (the -bp-a and -vbp-b ones), sorted.
func CtlBusyPollColumnNames() []string {
	out := append([]string(nil), ctlBusyPollNames...)
	sort.Strings(out)
	return out
}

// CtlMixedColumnNames returns the twelve columns of the mixed-state block, sorted.
func CtlMixedColumnNames() []string {
	out := append([]string(nil), ctlMixedNames...)
	sort.Strings(out)
	return out
}

// CtlColumnNames returns every column servers/ctl_columns.go registers, sorted.
func CtlColumnNames() []string {
	out := append(CtlBusyPollColumnNames(), CtlMixedColumnNames()...)
	sort.Strings(out)
	return out
}

func init() {
	main := func(e string) Adapter {
		n := "celeris-" + e
		a, ok := Registry[n]
		if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
			panic("ctl columns: " + n + " is not a registered main celeris engine column")
		}
		return a
	}
	register := func(x Adapter, into *[]string) {
		if _, dup := Registry[x.Name]; dup {
			panic("ctl columns: duplicate column " + x.Name)
		}
		Registry[x.Name] = x
		*into = append(*into, x.Name)
	}
	// (A) busy-poll block: -bp-a and -vbp-b, the same binary with the env.
	for _, e := range CtlBusyPollEngines {
		a := main(e)
		for _, sfx := range []string{"-bp-a", "-vbp-b"} {
			x := a
			x.Name = a.Name + sfx
			x.SUTEnv = map[string]string{CtlBusyPollEnv: CtlBusyPollUS}
			register(x, &ctlBusyPollNames)
		}
	}
	// (B) mixed-state block.
	a := main(CtlMixedEngine)
	for _, g := range CtlMixedGroups {
		for _, slot := range CtlMixedSlots {
			x := a
			x.Name = a.Name + "-ctl" + g + "-" + slot
			switch ctlSlotKind[slot] {
			case 'f':
				x.Framework = "celeris"
				x.FrameworkVersion = CtlFixaVersion
				x.Bin = GoBinary{ModuleDir: CtlFixaModule}
			case 'b':
				// As the existing B arms (screen_arms.go).
				x.Framework = "celeris-baseline"
				x.FrameworkVersion = BaselineCelerisVersion
				x.Bin = GoBinary{ModuleDir: BaselineModule}
			}
			register(x, &ctlMixedNames)
		}
	}
}
