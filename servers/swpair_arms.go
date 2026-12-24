package servers

import "fmt"

// Columns of the StreamWriter pair lane (throwaway branch ab/swpair-*, not for
// merge). Arms: main; twin = main's module again (A/A); chg = the change; pad =
// main plus one unused function (placement control). One column is one arm in
// one window on one engine. The runner runs columns in name order, so the name
// carries the order of the run: sw<kind>-<arch>-<engine>-<seq>-w<window>-<arm>.

// swArmModule maps an arm to its server module. The twin is main's own module.
var swArmModule = map[string]string{
	"main": "servers/celeris_swmain",
	"twin": "servers/celeris_swmain",
	"chg":  "servers/celeris_swchg",
	"pad":  "servers/celeris_swpad",
}

// swArmPin is the celeris version each module's go.mod requires.
var swArmPin = map[string]string{
	"main": "v1.5.12-0.20261224031452-d6494fc3fe26",
	"twin": "v1.5.12-0.20261224031452-d6494fc3fe26",
	"chg":  "v1.5.12-0.20261224064056-fdebd84b3fb3",
	"pad":  "v1.5.12-0.20261224074417-3c34a4205c18",
}

// swRows is the arm order of each window. main and chg are neighbours in every
// window, and every arm takes a different place in each.
var swRows = [3][4]string{
	{"main", "chg", "twin", "pad"},
	{"twin", "pad", "chg", "main"},
	{"chg", "main", "pad", "twin"},
}

// swEngines are the celeris columns the lane copies: Protocol Auto, because the
// HTTP/2 cell needs h2c.
var swEngines = [2][2]string{{"ep", "epoll-auto+upg-async"}, {"iu", "iouring-auto+upg-async"}}

// swKinds are the two column sets: s = the cells that keep their connections,
// e = the SSE cell, which dials a connection per request and so has columns of
// its own.
var swKinds = []string{"s", "e"}

var swArches = []string{"arm64", "amd64"}

func init() {
	for _, kind := range swKinds {
		for _, arch := range swArches {
			for _, e := range swEngines {
				base, ok := Registry["celeris-"+e[1]]
				if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
					panic("swpair arms: celeris-" + e[1] + " is not a registered main celeris column")
				}
				seq := 0
				for w, row := range swRows {
					for _, arm := range row {
						seq++
						col := base
						col.Name = fmt.Sprintf("sw%s-%s-%s-%02d-w%d-%s", kind, arch, e[0], seq, w+1, arm)
						col.Framework = "celeris-sw-" + arm
						col.FrameworkVersion = swArmPin[arm]
						col.Bin = GoBinary{ModuleDir: swArmModule[arm]}
						if _, dup := Registry[col.Name]; dup {
							panic("swpair arms: duplicate column " + col.Name)
						}
						Registry[col.Name] = col
					}
				}
			}
		}
	}
}
