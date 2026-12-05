package servers

import "fmt"

// WSYIELD COLUMNS (throwaway lane branch ab/wsyield-X-*, not for merge).
//
// The ws-echo wake-up experiment, second attempt: servers/celeris on this branch requires the celeris branch ab/ws-yield-eeeef6c4-20261205 (main eeeef6c4 plus, in both loop
// engines, one runtime.Gosched() just before the loop waits again after a batch that handed at least one websocket frame to a reader, switched by CELERIS_WS_YIELD, read once when a loop
// or worker is created; 0 or unset is the unchanged path).
// Per loop engine <E> there are four columns of that ONE binary, cloned from celeris-<E> (same handler, same Config):
//
//	celeris-<E>-zyl1-off  CELERIS_WS_YIELD=0
//	celeris-<E>-zyl2-on   CELERIS_WS_YIELD=1
//	celeris-<E>-zyl3-on   CELERIS_WS_YIELD=1
//	celeris-<E>-zyl4-off  CELERIS_WS_YIELD=0
//
// Names() sorts, so the slot digit is the run order inside the engine's block, and off, on, on, off is order-balanced (each setting once early, once late). The std engine is
// the reference: two twin columns celeris-std-h1-zyl1-a and -zyl2-a, the same binary, no yield variable (std has no event loop to yield). One trace column,
// celeris-epoll-h1-async-zyl5-on-tp, is the epoll column with the yield on and the 500 ms runtime/trace of the ws-echo measured window (as the ztr1 trace columns): it shows
// where a message waits with the yield on. It is not a throughput measurement.
// Every column also carries PROBATORIUM_CELERIS_PROBE_COLUMN=<its own name>, as the trace and wsspin columns do. The env reaches the server through the exec environment at
// process start (servers/start.go spawn, and the playbook's task environment on the cluster), which is before the loops are created and read CELERIS_WS_YIELD.
const (
	WSYieldEnv       = "CELERIS_WS_YIELD"
	WSYieldColumnEnv = "PROBATORIUM_CELERIS_PROBE_COLUMN"
)

// WSYieldEngines are the loop engines that get the four-column block.
var WSYieldEngines = []string{"epoll-h1-async", "iouring-h1-async"}

// WSYieldStdEngine is the reference engine, with two twin columns.
const WSYieldStdEngine = "std-h1"

// WSYieldTraceEngine is the engine of the one trace column.
const WSYieldTraceEngine = "epoll-h1-async"

// WSYieldTraceSuffix is the suffix of the trace column.
const WSYieldTraceSuffix = "zyl5-on-tp"

// WSYieldSlot is one slot of a loop engine's block: the column suffix and the yield setting.
type WSYieldSlot struct {
	Suffix string // e.g. "zyl2-on"
	Yield  string // value of CELERIS_WS_YIELD
}

// WSYieldSlots is the run order of a loop engine's block.
var WSYieldSlots = []WSYieldSlot{
	{"zyl1-off", "0"},
	{"zyl2-on", "1"},
	{"zyl3-on", "1"},
	{"zyl4-off", "0"},
}

// WSYieldStdSuffixes are the suffixes of the two std twin columns.
var WSYieldStdSuffixes = []string{"zyl1-a", "zyl2-a"}

// WSYieldName is the column name of an engine and a slot suffix.
func WSYieldName(engine, suffix string) string { return fmt.Sprintf("celeris-%s-%s", engine, suffix) }

func init() {
	clone := func(engine, suffix string, env map[string]string) {
		n := "celeris-" + engine
		a, ok := Registry[n]
		if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
			panic("wsyield arms: " + n + " is not a registered main celeris engine column")
		}
		c := a
		c.Name = WSYieldName(engine, suffix)
		c.SUTEnv = map[string]string{WSYieldColumnEnv: c.Name}
		for k, v := range env {
			c.SUTEnv[k] = v
		}
		if _, dup := Registry[c.Name]; dup {
			panic("wsyield arms: duplicate column " + c.Name)
		}
		Registry[c.Name] = c
	}
	for _, e := range WSYieldEngines {
		for _, s := range WSYieldSlots {
			clone(e, s.Suffix, map[string]string{WSYieldEnv: s.Yield})
		}
	}
	for _, s := range WSYieldStdSuffixes {
		clone(WSYieldStdEngine, s, nil)
	}
	clone(WSYieldTraceEngine, WSYieldTraceSuffix, map[string]string{WSYieldEnv: "1", TraceEnv: "1", TraceMSEnv: "500"})
}
