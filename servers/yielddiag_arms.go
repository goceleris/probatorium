package servers

import (
	"fmt"
	"strconv"
)

// YIELDDIAG COLUMNS (throwaway lane branch ab/yielddiag-X-*, not for merge).
//
// The yield diagnostic: is the saturated-host loss of CELERIS_WS_YIELD (celeris ab/ws-yield-eeeef6c4-20261205 bd8b488, 1 = one runtime.Gosched after a batch that delivered a
// websocket frame, 0 = off) real on clean cluster hardware? servers/celeris on this branch requires the celeris branch ab/ws-yield-burn-bd8b4885-20261205 (bd8b488 plus CELERIS_DIAG_BURN=N:
// a harness-side diagnostic that starts N CPU-spinning goroutines at server start, so they compete with the loops and readers inside the Go scheduler; it is not a celeris feature).
//
// Per loop engine <E> and per config <C> there are SIX columns of that ONE binary, cloned from celeris-<E>, in interleaved off/on pairs:
//
//	celeris-<E>-zyd<C>1-<L>-off  (yield 0)   celeris-<E>-zyd<C>2-<L>-on  (yield 1)   ...-zyd<C>3-<L>-off  ...-zyd<C>4-<L>-on  ...-zyd<C>5-<L>-off  ...-zyd<C>6-<L>-on
//
// Names() sorts, so the slot digit is the run order inside the config's block ("off" sorts before "on" only by luck of the alphabet; the digit makes the order explicit and the
// registry test pins it): off, on, off, on, off, on. The configs are set by the Go runtime's own GOMAXPROCS in the column's SUTEnv (the loops follow GOMAXPROCS: one loop per P,
// Config.Workers unset) and by CELERIS_DIAG_BURN:
//
//	a  g16     GOMAXPROCS=16                      CONTROL: the amd64 host's default (16 CPUs); must repeat the earlier +24 to +31 % of ws-echo
//	b  g4      GOMAXPROCS=4                       a small server the load generator outruns
//	c  g2      GOMAXPROCS=2                       the same, smaller
//	d  g16b8   GOMAXPROCS=16 CELERIS_DIAG_BURN=8  handlers that use CPU
//	e  g16b16  GOMAXPROCS=16 CELERIS_DIAG_BURN=16
//
// The per-column SUTEnv (servers.Adapter.SUTEnv, ansible cell_col_env) wins over BENCH_SUT_ENV, which is one value per dispatch and so cannot vary between interleaved columns.
// Every column also carries PROBATORIUM_CELERIS_PROBE_COLUMN=<its own name>, as the wsyield columns do.
const (
	YieldDiagYieldEnv  = "CELERIS_WS_YIELD"
	YieldDiagBurnEnv   = "CELERIS_DIAG_BURN"
	YieldDiagColumnEnv = "PROBATORIUM_CELERIS_PROBE_COLUMN"
)

// YieldDiagEngines are the loop engines of the lane.
var YieldDiagEngines = []string{"epoll-h1-async", "iouring-h1-async"}

// YieldDiagConfig is one config of the lane.
type YieldDiagConfig struct {
	Letter     string // "a" .. "e"
	Label      string // e.g. "g16b8"
	GOMAXPROCS int
	Burn       int // CELERIS_DIAG_BURN, 0 = not set
}

// YieldDiagConfigs is the config table in run order.
var YieldDiagConfigs = []YieldDiagConfig{
	{"a", "g16", 16, 0},
	{"b", "g4", 4, 0},
	{"c", "g2", 2, 0},
	{"d", "g16b8", 16, 8},
	{"e", "g16b16", 16, 16},
}

// YieldDiagSlots is the number of columns per config and engine; odd slots are off, even slots on.
const YieldDiagSlots = 6

// YieldDiagName is the column name of an engine, config and slot (1..YieldDiagSlots).
func YieldDiagName(engine string, c YieldDiagConfig, slot int) string {
	onoff := "off"
	if slot%2 == 0 {
		onoff = "on"
	}
	return fmt.Sprintf("celeris-%s-zyd%s%d-%s-%s", engine, c.Letter, slot, c.Label, onoff)
}

func init() {
	for _, e := range YieldDiagEngines {
		n := "celeris-" + e
		a, ok := Registry[n]
		if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
			panic("yielddiag arms: " + n + " is not a registered main celeris engine column")
		}
		for _, c := range YieldDiagConfigs {
			for slot := 1; slot <= YieldDiagSlots; slot++ {
				col := a
				col.Name = YieldDiagName(e, c, slot)
				yield := "0"
				if slot%2 == 0 {
					yield = "1"
				}
				col.SUTEnv = map[string]string{
					YieldDiagColumnEnv: col.Name,
					YieldDiagYieldEnv:  yield,
					"GOMAXPROCS":       strconv.Itoa(c.GOMAXPROCS),
				}
				if c.Burn > 0 {
					col.SUTEnv[YieldDiagBurnEnv] = strconv.Itoa(c.Burn)
				}
				if _, dup := Registry[col.Name]; dup {
					panic("yielddiag arms: duplicate column " + col.Name)
				}
				Registry[col.Name] = col
			}
		}
	}
}
