package servers

import "fmt"

// GM COLUMNS (throwaway lane branch ab/cost1538-macro-*, not for merge): the macro run of the cost gate (B) of celeris#1538 (declaration CUT/COST1538/MACRO1538-DECLARATION-20261209.md), on the
// harness of ab/sf-pair2-263903d7-20261207 (servers/sf_arms.go, sf2_arms.go and their columns stay registered and untouched; the build-info line of the adapter is the SSEFAN lane's). Six arms of the
// epoll-h1-async engine, no replay store configured anywhere (the fan-out handler is main's), each in THREE fresh-process windows:
//
//	m   celeris main at dispatch (servers/celeris)
//	b   main plus #1538 MERGED, the tree that ships (servers/celeris_g38b; celeris ab/gob1538-merge-<main8>-<head8>, made by the GitHub merge API from the same main commit as m)
//	t   the SAME main binary again (the A/A twin of m: the noise band)
//	c   the PLACEMENT CONTROL: main plus dead code and data of about the size #1538 adds to the binary (servers/celeris_g38c; celeris ab/gob1538-ctl-<main8>)
//	p   the PARENT of #1566's squash commit on main (servers/celeris_g66p)
//	s   #1566's squash commit itself (servers/celeris_g66s)
//
// The bench tier needs unique column names, runs the selected columns in sorted-name order and serves all the cells of a column from ONE fresh server process, so three windows per arm are three columns
// per arm, the slot number in the name being the run order (two digits so that 10..18 sort after 09):
//
//	window 1 (slots 01-06): m b t c p s
//	window 2 (slots 07-12): s p c t b m     (window 1 reversed)
//	window 3 (slots 13-18): t c p s m b     (window 1 rotated by two)
//
// Every arm sits in three different positions of the six; m and b are adjacent, and p and s are adjacent, in every window. The adapter code of the celeris modules is identical (the module copies keep the
// go.mod module path, so the build info length is the same); only the celeris pin differs. Every column carries PROBATORIUM_CELERIS_SF_COLUMN=<its name>. The io_uring control is the existing
// celeris-iouring-h1-async column (servers/celeris, the main binary), selected by the queue, not registered here.
const GMEngine = "epoll-h1-async"

// GMModules maps an arm to its module.
var GMModules = map[string]string{
	"m": "servers/celeris",
	"t": "servers/celeris",
	"b": "servers/celeris_g38b",
	"c": "servers/celeris_g38c",
	"p": "servers/celeris_g66p",
	"s": "servers/celeris_g66s",
}

// GMRotation is the arm of each slot (1-based slot = index+1): three windows of six.
var GMRotation = [18]string{
	"m", "b", "t", "c", "p", "s",
	"s", "p", "c", "t", "b", "m",
	"t", "c", "p", "s", "m", "b",
}

// GMName is the column name of slot k (1..18).
func GMName(k int) string {
	return fmt.Sprintf("celeris-%s-zgm%02d-%s", GMEngine, k, GMRotation[k-1])
}

func init() {
	base, ok := Registry["celeris-"+GMEngine]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("gm arms: celeris-" + GMEngine + " is not a registered main celeris engine column")
	}
	for k := 1; k <= len(GMRotation); k++ {
		c := base
		c.Name = GMName(k)
		c.Bin = GoBinary{ModuleDir: GMModules[GMRotation[k-1]]}
		c.SUTEnv = map[string]string{SFColumnEnv: c.Name}
		if _, dup := Registry[c.Name]; dup {
			panic("gm arms: duplicate column " + c.Name)
		}
		Registry[c.Name] = c
	}
}
