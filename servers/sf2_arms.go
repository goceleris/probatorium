package servers

import "fmt"

// SFPAIR2 COLUMNS (throwaway lane branch ab/sf-pair2-*, not for merge): the REPEAT of the arm64 epoll sse-fanout variant pair (declaration CUT/SSEFAN/SSEFAN2-DECLARATION-20261207.md) on the harness of
// ab/sf-pair-263903d7-20261206 (servers/sf_arms.go, the zsf1..6 columns of the first run, stay registered and untouched). Six arms of the epoll-h1-async engine, each in THREE fresh-process windows:
//
//	v1511   celeris v1.5.11 (servers/celeris_v1511, the frozen baseline module)
//	main    celeris main 263903d7 (servers/celeris)
//	main2   the SAME main binary again (the twin that gives the noise band)
//	idle    main with the idle back-off of #1197 undone (servers/celeris_sfidle, celeris ab/sf-zidle-263903d7 0628d128)
//	loop12  main with epoll's loop plan one loop per allowed CPU, 12 on CPUs 0-11 (servers/celeris_sfloop12, ab/sf-zloop12-263903d7 b79b1055)
//	both    main with BOTH changes (servers/celeris_sfboth, ab/sf-zidleloop12-263903d7, the merge of the two)
//
// The bench tier needs unique column names, runs the selected columns in sorted-name order and serves all the cells of a column from ONE fresh server process, so three windows per arm are three
// columns per arm, the slot number in the name being the run order (two digits so that 10..18 sort after 09):
//
//	window 1 (slots 01-06): v1511 main idle loop12 both main2
//	window 2 (slots 07-12): main2 both loop12 idle main v1511     (window 1 reversed)
//	window 3 (slots 13-18): idle loop12 both main2 v1511 main     (window 1 rotated by two)
//
// Every arm sits in three different positions of the six; v1.5.11 and main are adjacent in every window. The adapter code of the celeris modules is identical (the module copies keep the go.mod module path, so
// the build info length is the same); only the celeris pin differs. Every column carries PROBATORIUM_CELERIS_SF_COLUMN=<its name>. The io_uring control is the existing celeris-iouring-h1-async column
// (the main binary), selected by the queue, not registered here.
const SF2Engine = "epoll-h1-async"

// SF2Modules maps an arm to its module ("" = the baseline module).
var SF2Modules = map[string]string{
	"v1511":  "",
	"main":   "servers/celeris",
	"main2":  "servers/celeris",
	"idle":   "servers/celeris_sfidle",
	"loop12": "servers/celeris_sfloop12",
	"both":   "servers/celeris_sfboth",
}

// SF2Rotation is the arm of each slot (1-based slot = index+1): three windows of six.
var SF2Rotation = [18]string{
	"v1511", "main", "idle", "loop12", "both", "main2",
	"main2", "both", "loop12", "idle", "main", "v1511",
	"idle", "loop12", "both", "main2", "v1511", "main",
}

// SF2Name is the column name of slot k (1..18).
func SF2Name(k int) string {
	return fmt.Sprintf("celeris-%s-zsg%02d-%s", SF2Engine, k, SF2Rotation[k-1])
}

func init() {
	base, ok := Registry["celeris-"+SF2Engine]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("sf2 arms: celeris-" + SF2Engine + " is not a registered main celeris engine column")
	}
	for k := 1; k <= len(SF2Rotation); k++ {
		mod := SF2Modules[SF2Rotation[k-1]]
		c := base
		c.Name = SF2Name(k)
		if mod == "" {
			c.Framework = "celeris-baseline"
			c.FrameworkVersion = BaselineCelerisVersion
			c.Bin = GoBinary{ModuleDir: BaselineModule}
		} else {
			c.Bin = GoBinary{ModuleDir: mod}
		}
		c.SUTEnv = map[string]string{SFColumnEnv: c.Name}
		if _, dup := Registry[c.Name]; dup {
			panic("sf2 arms: duplicate column " + c.Name)
		}
		Registry[c.Name] = c
	}
}
