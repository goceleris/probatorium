package servers

import "fmt"

// SSEPACE COLUMNS (throwaway lane branch ab/ssepace-*, not for merge): the pair of #1567 (Broker pacing, part 3) against its base #1566 on the SSE cells (declaration
// CUT/SSEFAN/SSEPACE-DECLARATION-20261206.md). Five arms per loop engine, each a column of the same adapter built against a different celeris pin:
//
//	base   celeris sse-block-waitdrain 21f7adad                          servers/celeris          (the baseline, adjacent to the candidates)
//	x      celeris sse-broker-pace dff085fd, paceDefaultPolicy = true    servers/celeris_ssepx    (the default path under test)
//	cut    the same head with paceDefaultPolicy = false, nothing else    servers/celeris_ssepcut  (decides the flip)
//	c2     base + an unrelated never-called no-op in package sse         servers/celeris_ssepc2   (the placement control)
//	twin   celeris v1.5.11                                               servers/celeris_v1511    (the frozen baseline module; the level of the host in that run)
//
// The bench tier needs unique column names, runs the selected columns in sorted-name order and serves all the cells of a column from ONE fresh server process, so the three windows
// of the watched cell (sse-fanout-1024) are three columns per arm, the slot number in the name being the run order (two digits so that 10..15 sort after 09). The rotation keeps BASE
// and X adjacent in every window and puts no arm in the same position twice:
//
//	window 1 (slots 01-05): base x cut c2 twin
//	window 2 (slots 06-10): twin cut base x c2
//	window 3 (slots 11-15): x base c2 twin cut
//
// The adapter code of the four celeris modules is identical (the module copies keep the go.mod module path, so the build info length is the same); only the celeris pin differs.
// Every column carries PROBATORIUM_CELERIS_SP_COLUMN=<its name> (the identity in the [sut-env] line of server.log).
const (
	// SPColumnEnv carries the column's own name.
	SPColumnEnv = "PROBATORIUM_CELERIS_SP_COLUMN"
)

// SPEngines are the loop engines of the pair.
var SPEngines = []string{"epoll-h1-async", "iouring-h1-async"}

// SPArm is one arm: tag and module ("" = the baseline module, celeris v1.5.11).
type SPArm struct {
	Tag    string
	Module string
}

// SPArms are the five arms.
var SPArms = map[string]SPArm{
	"base": {"base", "servers/celeris"},
	"x":    {"x", "servers/celeris_ssepx"},
	"cut":  {"cut", "servers/celeris_ssepcut"},
	"c2":   {"c2", "servers/celeris_ssepc2"},
	"twin": {"twin", ""},
}

// SPRotation is the arm of each slot (1-based slot = index+1): three windows of five.
var SPRotation = [15]string{
	"base", "x", "cut", "c2", "twin",
	"twin", "cut", "base", "x", "c2",
	"x", "base", "c2", "twin", "cut",
}

// SPName is the column name of slot k (1..15) of an engine.
func SPName(engine string, k int) string {
	return fmt.Sprintf("celeris-%s-zsp%02d-%s", engine, k, SPRotation[k-1])
}

func init() {
	for _, e := range SPEngines {
		base, ok := Registry["celeris-"+e]
		if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
			panic("ssepace arms: celeris-" + e + " is not a registered main celeris engine column")
		}
		for k := 1; k <= len(SPRotation); k++ {
			a := SPArms[SPRotation[k-1]]
			c := base
			c.Name = SPName(e, k)
			if a.Module == "" {
				c.Framework = "celeris-baseline"
				c.FrameworkVersion = BaselineCelerisVersion
				c.Bin = GoBinary{ModuleDir: BaselineModule}
			} else {
				c.Bin = GoBinary{ModuleDir: a.Module}
			}
			c.SUTEnv = map[string]string{SPColumnEnv: c.Name}
			if _, dup := Registry[c.Name]; dup {
				panic("ssepace arms: duplicate column " + c.Name)
			}
			Registry[c.Name] = c
		}
	}
}
