package servers

import (
	"fmt"
	"maps"
)

// YLANE COLUMNS (throwaway lane branches ab/ylane-*, not for merge): the cluster gates of celeris PR #1563 (the WebSocket yield, final form), as main against the final form in ONE run.
//
// The final form has no off switch, so a pair is two server binaries, two celeris pins. servers/celeris is pinned at the FINAL form, servers/celeris_ymain (a copy of the same adapter) at
// celeris MAIN; the burn gate uses the two diagnostic builds (the same two plus CELERIS_DIAG_BURN): servers/celeris_ymburn (main-burn) and servers/celeris_yfburn (final-burn). The pins are
// parameters of the lane's build script (mk-ylane.sh), not constants here.
//
// Per engine <E> in YLaneEngines and per config, THREE columns of two binaries in one run (an A/B/A order: the second main column is the A/A twin that gives the band of the read):
//
//	celeris-<E>-zw<L>1-<label>-main    the main pin (or main-burn)
//	celeris-<E>-zw<L>2-<label>-final   the final form (or final-burn)
//	celeris-<E>-zw<L>3-<label>-main2   the SAME main binary again (the twin)
//
// Names() sorts, so the slot digit is the run order inside the engine's block (the z puts the block after the pair head's arms, as the cost lane's -zmcfar did).
//
// Configs (letter, label, modules, column env; env goes through Adapter.SUTEnv = ansible cell_col_env):
//
//	a def   plain modules, no env (the engine default GOMAXPROCS: 16 on msa2-server, 12 on msr1)
//	b g4    plain modules, GOMAXPROCS=4                       (msr1 only in the queues)
//	c bg16  burn modules, GOMAXPROCS=16 (the control: the burn build with CELERIS_DIAG_BURN unset)
//	d bg4   burn modules, GOMAXPROCS=4
//	e bg16b8 burn modules, GOMAXPROCS=16 + CELERIS_DIAG_BURN=8 (8 spinning goroutines on 16 Ps)
//
// Every column also carries PROBATORIUM_CELERIS_YLANE_COLUMN=<its name>, which shows in server.log line 1 ([sut-env]); CELERIS_DIAG_BURN is set on the e columns only.
const (
	YLaneMainModule   = "servers/celeris_ymain"
	YLaneFinalModule  = "servers/celeris"
	YLaneMBurnModule  = "servers/celeris_ymburn"
	YLaneFBurnModule  = "servers/celeris_yfburn"
	YLaneColumnEnv    = "PROBATORIUM_CELERIS_YLANE_COLUMN"
	YLaneBurnEnv      = "CELERIS_DIAG_BURN"
	YLanePrefixLetter = "zw"
)

// YLaneEngines are the loop engines of the lane.
var YLaneEngines = []string{"epoll-h1-async", "iouring-h1-async"}

// YLaneConfig is one config of the lane.
type YLaneConfig struct {
	Letter string
	Label  string
	Burn   bool              // the burn modules
	Env    map[string]string // the column env besides YLaneColumnEnv
}

// YLaneConfigs is the lane's configs in letter order.
var YLaneConfigs = []YLaneConfig{
	{"a", "def", false, nil},
	{"b", "g4", false, map[string]string{"GOMAXPROCS": "4"}},
	{"c", "bg16", true, map[string]string{"GOMAXPROCS": "16"}},
	{"d", "bg4", true, map[string]string{"GOMAXPROCS": "4"}},
	{"e", "bg16b8", true, map[string]string{"GOMAXPROCS": "16", YLaneBurnEnv: "8"}},
}

// YLaneRoles are the three slots: role name and whether it runs the main side.
var YLaneRoles = []struct {
	Role string
	Main bool
}{{"main", true}, {"final", false}, {"main2", true}}

// YLaneName is the column name of an engine, config and slot (1..3).
func YLaneName(engine string, c YLaneConfig, slot int) string {
	return fmt.Sprintf("celeris-%s-%s%s%d-%s-%s", engine, YLanePrefixLetter, c.Letter, slot, c.Label, YLaneRoles[slot-1].Role)
}

// YLaneModule is the module directory of a column.
func YLaneModule(c YLaneConfig, main bool) string {
	switch {
	case c.Burn && main:
		return YLaneMBurnModule
	case c.Burn:
		return YLaneFBurnModule
	case main:
		return YLaneMainModule
	}
	return YLaneFinalModule
}

// YLaneEnv is the column env.
func YLaneEnv(c YLaneConfig, name string) map[string]string {
	env := map[string]string{YLaneColumnEnv: name}
	maps.Copy(env, c.Env)
	return env
}

func init() {
	for _, e := range YLaneEngines {
		n := "celeris-" + e
		a, ok := Registry[n]
		if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
			panic("ylane arms: " + n + " is not a registered main celeris engine column")
		}
		for _, c := range YLaneConfigs {
			for si, r := range YLaneRoles {
				col := a
				col.Name = YLaneName(e, c, si+1)
				col.Bin = GoBinary{ModuleDir: YLaneModule(c, r.Main)}
				col.SUTEnv = YLaneEnv(c, col.Name)
				if _, dup := Registry[col.Name]; dup {
					panic("ylane arms: duplicate column " + col.Name)
				}
				Registry[col.Name] = col
			}
		}
	}
}
