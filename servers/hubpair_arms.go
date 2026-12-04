package servers

import "fmt"

// HUBPAIR COLUMNS (throwaway lane branch ab/hubpair-X-7364a580-*, not for merge).
//
// The Hub per-broadcast workers experiment: servers/celeris on this branch requires the celeris branch ab/hub-workers-eeeef6c4-20261204 (head 7364a58050c8 = main eeeef6c4 plus a
// per-broadcast worker dispatch in middleware/websocket/hub.go, switched by CELERIS_WS_HUB_WORKERS, read once per Hub in NewHub; unset, or anything but "1", is the unchanged
// goroutine-per-Conn path). Declaration: evidence CUT/HUB-FIX-DECLARATION-20261204.md.
// Per engine <E> there are four columns of that ONE binary, cloned from celeris-<E> (same handler, same Config):
//
//	celeris-<E>-zhw1-off  CELERIS_WS_HUB_WORKERS unset
//	celeris-<E>-zhw2-on   CELERIS_WS_HUB_WORKERS=1
//	celeris-<E>-zhw3-on   CELERIS_WS_HUB_WORKERS=1
//	celeris-<E>-zhw4-off  CELERIS_WS_HUB_WORKERS unset
//
// Names() sorts, so the slot digit is the run order inside the engine's block, and off, on, on, off is order-balanced (each setting once early, once late). Every column also carries
// PROBATORIUM_CELERIS_PROBE_COLUMN=<its own name>, as the wsspin and trace columns do. The env reaches the server through the exec environment at process start (servers/start.go
// spawn, and the playbook's task environment on the cluster), which is before the Hub is built.
const (
	HubPairEnv       = "CELERIS_WS_HUB_WORKERS"
	HubPairColumnEnv = "PROBATORIUM_CELERIS_PROBE_COLUMN"
	// HubPairOnValue is the value of the switch on the on columns.
	HubPairOnValue = "1"
)

// HubPairEngines are the engines that get the four-column block (the two loop engines and std).
var HubPairEngines = []string{"epoll-h1-async", "iouring-h1-async", "std-h1"}

// HubPairSlot is one slot of an engine's block: the column suffix and whether the switch is set.
type HubPairSlot struct {
	Suffix string // e.g. "zhw2-on"
	On     bool   // CELERIS_WS_HUB_WORKERS=1 when true, unset when false
}

// HubPairSlots is the run order of an engine's block.
var HubPairSlots = []HubPairSlot{
	{"zhw1-off", false},
	{"zhw2-on", true},
	{"zhw3-on", true},
	{"zhw4-off", false},
}

// HubPairName is the column name of an engine and a slot suffix.
func HubPairName(engine, suffix string) string { return fmt.Sprintf("celeris-%s-%s", engine, suffix) }

func init() {
	for _, e := range HubPairEngines {
		n := "celeris-" + e
		a, ok := Registry[n]
		if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
			panic("hubpair arms: " + n + " is not a registered main celeris engine column")
		}
		for _, s := range HubPairSlots {
			c := a
			c.Name = HubPairName(e, s.Suffix)
			c.SUTEnv = map[string]string{HubPairColumnEnv: c.Name}
			if s.On {
				c.SUTEnv[HubPairEnv] = HubPairOnValue
			}
			if _, dup := Registry[c.Name]; dup {
				panic("hubpair arms: duplicate column " + c.Name)
			}
			Registry[c.Name] = c
		}
	}
}
