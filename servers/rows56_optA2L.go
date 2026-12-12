package servers

import "fmt"

// ROWS56 A2L lane (throwaway branch ab/rows56cost7-20261212, not for merge): the placement control of option A2 of celeris#1690, with options A and A2 beside it on the
// amd64 host. A2L = celeris 1eb70a9eb292b203811b25e19a7e479ac53ea910: option A (94d43dba) plus dead code and dead data, none of it run, placed so that every text symbol common to A2
// and A2L has the address of A2 (nm-proof-output-A2L-20261212.txt). Declaration: CUT/ROWS56-COST-20261211/DECLARATION-ROWS56-ADDENDUM6-A2L-20261212.md.
//
// ONE block only: row6 (engine epoll-h1-sync), cells get-simple (the matched control) and r56-miss (the cost cell), FIVE roles, three windows, one fresh server process per
// column, one host (msa2-server, amd64):
//
//	base = twin = arm r5 (celeris#1689's head); A = arm A (94d43dba); A2 = arm A2 (74788993); A2L = arm A2L (the control of A2's layout).
//
// The r5, A and A2 arms are the ones of the A2R6 queue (rows56_optA2R6.go, unchanged). Column numbers 601 to 615 collide with no other plan (001 to 030, 101 to 112, 201 to 221,
// 301 to 324, 501 to 542). Columns pr56-<seq>-row6-<role>, sorted name = run order.

const (
	// Rows56A2LRef is the lane branch the A2L queue dispatches.
	Rows56A2LRef = "ab/rows56cost7-20261212"
	// Rows56A2LSeqFirst is the sequence number of the first column.
	Rows56A2LSeqFirst = 601
	// Rows56A2LRoles is the number of roles in a window.
	Rows56A2LRoles = 5
	// Rows56A2LLabel is the one queue label (amd64, msa2-server).
	Rows56A2LLabel = "ROWS56A2LCTLamd64-r1"
	// Rows56A2LTarget is the host of the queue.
	Rows56A2LTarget = "msa2-server"
)

// Rows56A2LArm is the arm new in this lane: celeris 1eb70a9eb292b203811b25e19a7e479ac53ea910 (option A plus dead code and data placed as A2's), a child of 94d43dba.
var Rows56A2LArm = Rows56Arm{"servers/celeris_r56A2L", "v1.5.12-0.20261212225412-1eb70a9eb292"}

// Rows56A2LRoleArms: the arm of each role.
var Rows56A2LRoleArms = map[string]string{"base": "r5", "twin": "r5", "A": "A", "A2": "A2", "A2L": "A2L"}

// Rows56A2LArmOrder is the order of deploy_competitors.
var Rows56A2LArmOrder = []string{"r5", "A", "A2", "A2L"}

// Rows56A2LCells are the cells of every column, in the runner's own alphabetical order.
var Rows56A2LCells = []string{"get-simple", "r56-miss"}

// Rows56A2LRoleRows[w] is the role order of window w+1: every role has a different place in each of the three windows, and base is the neighbour of both A and A2 in every
// window (A and A2 on each side of it).
var Rows56A2LRoleRows = [Rows56Windows][Rows56A2LRoles]string{
	{"twin", "A", "base", "A2", "A2L"},
	{"A2", "base", "A", "A2L", "twin"},
	{"A2L", "twin", "A2", "base", "A"},
}

// Rows56A2LArmOf returns the module and pin of an arm of this lane.
func Rows56A2LArmOf(name string) Rows56Arm {
	switch name {
	case "A2L":
		return Rows56A2LArm
	case "A2":
		return Rows56A2Arm
	}
	return Rows56AArm(name)
}

// Rows56A2LCol is one column of the A2L run.
type Rows56A2LCol struct {
	Name   string
	Role   string
	Arm    string
	Window int // 1 to 3
	Seq    int // 601 to 615
}

// Rows56A2LPlan lists the 15 columns in run order.
func Rows56A2LPlan() []Rows56A2LCol {
	var out []Rows56A2LCol
	for w := range Rows56Windows {
		for _, role := range Rows56A2LRoleRows[w] {
			seq := Rows56A2LSeqFirst + len(out)
			out = append(out, Rows56A2LCol{Name: fmt.Sprintf("pr56-%03d-row6-%s", seq, role), Role: role, Arm: Rows56A2LRoleArms[role], Window: w + 1, Seq: seq})
		}
	}
	return out
}

// Rows56A2LQueueLine is the one line of the queue, with its trailing newline, as gen-rows56-A2L.py writes it.
func Rows56A2LQueueLine() string {
	cells := ""
	for _, c := range Rows56A2LPlan() {
		for _, s := range Rows56A2LCells {
			if cells != "" {
				cells += ","
			}
			cells += s + "/" + c.Name
		}
	}
	mods := ""
	for i, a := range Rows56A2LArmOrder {
		if i > 0 {
			mods += ","
		}
		mods += Rows56A2LArmOf(a).Dir[len("servers/"):]
	}
	return Rows56A2LLabel + "\t" + Rows56A2LRef + "\tbenchmark-tier.yml\t-f profile=fast -f target=" + Rows56A2LTarget +
		" -f baseline=false -f competitors=all -f deploy_competitors=" + mods + " -f publish=false -f cells=" + cells + "\n"
}

func init() {
	row6 := Rows56Blocks[0]
	if row6.Name != "row6" || row6.Engine != "epoll-h1-sync" {
		panic("rows56 A2L: block 0 is not row6 on epoll-h1-sync")
	}
	base, ok := Registry["celeris-"+row6.Engine]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("rows56 A2L: celeris-" + row6.Engine + " is not a registered main celeris column")
	}
	for _, c := range Rows56A2LPlan() {
		a := Rows56A2LArmOf(c.Arm)
		if a.Dir == "" {
			panic("rows56 A2L: unknown arm " + c.Arm)
		}
		col := base
		col.Name = c.Name
		col.Framework = "celeris-r56-" + c.Arm
		col.FrameworkVersion = a.Pin
		col.Bin = GoBinary{ModuleDir: a.Dir}
		col.SUTEnv = map[string]string{Rows56ColumnEnv: c.Name}
		if _, dup := Registry[col.Name]; dup {
			panic("rows56 A2L: duplicate column " + col.Name)
		}
		Registry[col.Name] = col
	}
}
