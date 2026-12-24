package servers

import "fmt"

// Columns of the StreamWriter pair lane (throwaway branch ab/swpair-*, not for
// merge). Arms: main; twin = main's module again (A/A); chg = the change; pad =
// main plus one unused function (placement control); v1511 = the
// release v1.5.11; p1789 = #1789 alone; pre2 = #1770 before its ruling (ii). One column is one arm in
// one window on one engine. The runner runs columns in name order, so the name
// carries the order of the run: sw<kind>-<arch>-<engine>-<seq>-w<window>-<arm>.

// swArmModule maps an arm to its server module. The twin is main's own module.
var swArmModule = map[string]string{
	"main":  "servers/celeris_swmain",
	"twin":  "servers/celeris_swmain",
	"chg":   "servers/celeris_swchg",
	"pad":   "servers/celeris_swpad",
	"v1511": "servers/celeris_swv1511",
	"p1789": "servers/celeris_swp1789",
	"pre2":  "servers/celeris_swpre2",
}

// swArmPin is the celeris version each module's go.mod requires.
var swArmPin = map[string]string{
	"main":  "v1.5.12-0.20261224031452-d6494fc3fe26",
	"twin":  "v1.5.12-0.20261224031452-d6494fc3fe26",
	"chg":   "v1.5.12-0.20261224160234-ed7d6a7bd618",
	"pad":   "v1.5.12-0.20261224074417-3c34a4205c18",
	"v1511": "v1.5.11",
	"p1789": "v1.5.12-0.20261224040121-9095b43129d4",
	"pre2":  "v1.5.12-0.20261224141655-89043e852867",
}

// swRows is the arm order of each window. chg sits between main and v1511 in
// every window, and every arm takes a different place in each.
var swRows = [3][7]string{
	{"v1511", "chg", "main", "twin", "p1789", "pad", "pre2"},
	{"p1789", "pad", "twin", "pre2", "main", "chg", "v1511"},
	{"pre2", "v1511", "chg", "main", "pad", "twin", "p1789"},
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
