package servers

import "fmt"

// Columns of the loop-plan diagnostic run (PAIR1770 allcpu; throwaway branch
// ab/swallcpu-*, not for merge). Arms: v1511 = celeris v1.5.11; main =
// d6494fc3; allcpu = d6494fc3 plus one diagnostic change (epoll places one
// pinned loop on every allowed CPU, the little CPUs included, as v1.5.11 does,
// and weighs nothing); twin = the v1.5.11 binary again. epoll only. One column
// is one arm, one window; the runner runs columns in name order:
// swv-<arch>-<seq>-ep-w<window>-<arm>.

var swArmModule = map[string]string{
	"v1511":  "servers/celeris_swv1511",
	"main":   "servers/celeris_swmain",
	"allcpu": "servers/celeris_swallcpu",
	"twin":   "servers/celeris_swv1511",
}

var swArmPin = map[string]string{
	"v1511":  "v1.5.11",
	"main":   "v1.5.12-0.20261224031452-d6494fc3fe26",
	"allcpu": "v1.5.12-0.20261225003454-2145c15e4976",
	"twin":   "v1.5.11",
}

// swArms is the arm order inside each window.
var swArms = []string{"v1511", "main", "allcpu", "twin"}

const swEngine = "epoll-auto+upg-async"

func init() {
	base, ok := Registry["celeris-"+swEngine]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("swallcpu arms: celeris-" + swEngine + " is not a registered main celeris column")
	}
	seq := 0
	for w := 1; w <= 3; w++ {
		for _, arm := range swArms {
			seq++
			col := base
			col.Name = fmt.Sprintf("swv-arm64-%02d-ep-w%d-%s", seq, w, arm)
			col.Framework = "celeris-sw-" + arm
			col.FrameworkVersion = swArmPin[arm]
			col.Bin = GoBinary{ModuleDir: swArmModule[arm]}
			if _, dup := Registry[col.Name]; dup {
				panic("swallcpu arms: duplicate column " + col.Name)
			}
			Registry[col.Name] = col
		}
	}
}
