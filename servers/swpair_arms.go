package servers

import "fmt"

// Columns of the run against v1.5.11 (throwaway branch ab/swwide-*, not for
// merge). Arms: v1511 = celeris v1.5.11; main; w12 = main's binary with
// Config.Workers = 12; chg = the change; twin = the v1.5.11 binary again. One
// column is one arm, one engine, one window; the runner runs columns in name
// order: swv-<arch>-<seq>-<ep|iu|ad>-w<window>-<arm>.

var swArmModule = map[string]string{
	"v1511": "servers/celeris_swv1511",
	"main":  "servers/celeris_swmain",
	"w12":   "servers/celeris_swmain",
	"chg":   "servers/celeris_swchg",
	"twin":  "servers/celeris_swv1511",
}

var swArmPin = map[string]string{
	"v1511": "v1.5.11",
	"main":  "v1.5.12-0.20261224031452-d6494fc3fe26",
	"w12":   "v1.5.12-0.20261224031452-d6494fc3fe26",
	"chg":   "v1.5.12-0.20261224160234-ed7d6a7bd618",
	"twin":  "v1.5.11",
}

// swHostArms is the arm order inside each engine block, the same in every window.
var swHostArms = map[string][]string{
	"arm64": {"v1511", "main", "w12", "chg", "twin"},
	"amd64": {"v1511", "main", "chg", "twin"},
}

var swEngines = map[string]string{"ep": "epoll-auto+upg-async", "iu": "iouring-auto+upg-async", "ad": "adaptive-auto+upg-async"}

// swEngineOrder rotates the engine blocks over the three windows.
var swEngineOrder = [3][3]string{{"ep", "iu", "ad"}, {"iu", "ad", "ep"}, {"ad", "ep", "iu"}}

func init() {
	for _, arch := range []string{"arm64", "amd64"} {
		seq := 0
		for w, engines := range swEngineOrder {
			for _, eng := range engines {
				base, ok := Registry["celeris-"+swEngines[eng]]
				if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
					panic("swwide arms: celeris-" + swEngines[eng] + " is not a registered main celeris column")
				}
				for _, arm := range swHostArms[arch] {
					seq++
					col := base
					col.Name = fmt.Sprintf("swv-%s-%02d-%s-w%d-%s", arch, seq, eng, w+1, arm)
					col.Framework = "celeris-sw-" + arm
					col.FrameworkVersion = swArmPin[arm]
					col.Bin = GoBinary{ModuleDir: swArmModule[arm]}
					if arm == "w12" {
						col.Engine = swEngines[eng] + "-w12"
					}
					if _, dup := Registry[col.Name]; dup {
						panic("swwide arms: duplicate column " + col.Name)
					}
					Registry[col.Name] = col
				}
			}
		}
	}
}
