package servers

import "fmt"

// WSSPIN COLUMNS (throwaway lane branch ab/wsspin-X-771ab508-*, not for merge).
//
// The ws-echo wake-up experiment: servers/celeris on this branch requires the celeris branch ab/ws-spin-771ab508-20261204 (X = 771ab508 plus a bounded, adaptive spin in the
// websocket engine reader, middleware/websocket/engineread.go, switched by CELERIS_WS_SPIN_US, read once at the server's start; 0 or unset is the unchanged X path).
// Per loop engine <E> there are four columns of that ONE binary, cloned from celeris-<E> (same handler, same Config):
//
//	celeris-<E>-zsp1-off  CELERIS_WS_SPIN_US=0
//	celeris-<E>-zsp2-on   CELERIS_WS_SPIN_US=50
//	celeris-<E>-zsp3-on   CELERIS_WS_SPIN_US=50
//	celeris-<E>-zsp4-off  CELERIS_WS_SPIN_US=0
//
// Names() sorts, so the slot digit is the run order inside the engine's block, and off, on, on, off is order-balanced (each setting once early, once late). The std engine is
// the reference: two twin columns celeris-std-h1-zsp1-a and -zsp2-a, the same binary, no spin variable (std never reads the engine reader path).
// Every column also carries PROBATORIUM_CELERIS_PROBE_COLUMN=<its own name>, as the trace columns do. The env reaches the server through the exec environment at process
// start (servers/start.go spawn, and the playbook's task environment on the cluster), which is before the package init that reads CELERIS_WS_SPIN_US.
const (
	WSSpinEnv       = "CELERIS_WS_SPIN_US"
	WSSpinColumnEnv = "PROBATORIUM_CELERIS_PROBE_COLUMN"
	// WSSpinOnUS is the spin bound of the on columns, in microseconds.
	WSSpinOnUS = "50"
)

// WSSpinEngines are the loop engines that get the four-column block.
var WSSpinEngines = []string{"epoll-h1-async", "iouring-h1-async"}

// WSSpinStdEngine is the reference engine, with two twin columns.
const WSSpinStdEngine = "std-h1"

// WSSpinSlot is one slot of a loop engine's block: the column suffix and the spin setting.
type WSSpinSlot struct {
	Suffix string // e.g. "zsp2-on"
	SpinUS string // value of CELERIS_WS_SPIN_US
}

// WSSpinSlots is the run order of a loop engine's block.
var WSSpinSlots = []WSSpinSlot{
	{"zsp1-off", "0"},
	{"zsp2-on", WSSpinOnUS},
	{"zsp3-on", WSSpinOnUS},
	{"zsp4-off", "0"},
}

// WSSpinStdSuffixes are the suffixes of the two std twin columns.
var WSSpinStdSuffixes = []string{"zsp1-a", "zsp2-a"}

// WSSpinName is the column name of an engine and a slot suffix.
func WSSpinName(engine, suffix string) string { return fmt.Sprintf("celeris-%s-%s", engine, suffix) }

func init() {
	clone := func(engine, suffix string, env map[string]string) {
		n := "celeris-" + engine
		a, ok := Registry[n]
		if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
			panic("wsspin arms: " + n + " is not a registered main celeris engine column")
		}
		c := a
		c.Name = WSSpinName(engine, suffix)
		c.SUTEnv = map[string]string{WSSpinColumnEnv: c.Name}
		for k, v := range env {
			c.SUTEnv[k] = v
		}
		if _, dup := Registry[c.Name]; dup {
			panic("wsspin arms: duplicate column " + c.Name)
		}
		Registry[c.Name] = c
	}
	for _, e := range WSSpinEngines {
		for _, s := range WSSpinSlots {
			clone(e, s.Suffix, map[string]string{WSSpinEnv: s.SpinUS})
		}
	}
	for _, s := range WSSpinStdSuffixes {
		clone(WSSpinStdEngine, s, nil)
	}
}
