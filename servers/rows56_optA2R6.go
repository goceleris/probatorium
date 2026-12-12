package servers

import "fmt"

// ROWS56 A2R6 lane (throwaway branch ab/rows56cost6-20261212, not for merge): the final cost queues of options A, A2 and r6 of celeris#1690, with the HTTP/2 block and the
// diagnostic arm diagA2. Declarations: CUT/ROWS56-COST-20261211/DECLARATION-ROWS56-ADDENDUM4C-20261212.md and ADDENDUM4D (addenda 4 and 4B stand except for what they change).
//
// Two blocks, three windows, one fresh server process per column:
//
//	row6 (engine epoll-h1-sync; cells get-simple, r56-miss): base = twin = r5, cand = A (94d43dba), cand2 = A2 (74788993), r6 = #1690 as measured (71e92530), ctl = ctl6,
//	     tag = v1.5.11, diag = diagA2 (52e6ffd1: A2 plus a promotion log naming the rule; DIAGNOSTIC, never judged).
//	row5 (engine epoll-auto+upg-async; cell r56-miss-h2, HTTP/2): base = twin = r5, cand = A, cand2 = A2, r6, tag. No ctl, no diag.
//
// Column numbers 501 to 542 collide with no other plan. Columns pr56-<seq>-<block>-<role>, sorted name = run order.

const (
	// Rows56A2R6Ref is the lane branch the A2R6 queues dispatch.
	Rows56A2R6Ref = "ab/rows56cost6-20261212"
	// Rows56A2R6SeqFirst is the sequence number of the first column.
	Rows56A2R6SeqFirst = 501
)

// Rows56DiagA2Arm is the diagnostic arm: celeris 52e6ffd1b6bd811aecb72fa974290935c360451d (A2 plus the promotion log with the rule), DIAGNOSTIC.
var Rows56DiagA2Arm = Rows56Arm{"servers/celeris_r56diagA2", "v1.5.12-0.20261212201947-52e6ffd1b6bd"}

// Rows56A2R6Block is one block of the A2R6 plan: its engine, the cells of each column and the arm of each role.
type Rows56A2R6Block struct {
	Name   string
	Engine string
	Cells  []string
	Roles  map[string]string
}

// Rows56A2R6Blocks are the two blocks.
var Rows56A2R6Blocks = map[string]Rows56A2R6Block{
	"row6": {Name: "row6", Engine: "epoll-h1-sync", Cells: []string{"get-simple", "r56-miss"},
		Roles: map[string]string{"base": "r5", "twin": "r5", "cand": "A", "cand2": "A2", "r6": "r6", "ctl": "ctl6", "tag": "tag", "diag": "diagA2"}},
	"row5": {Name: "row5", Engine: "epoll-auto+upg-async", Cells: []string{"r56-miss-h2"},
		Roles: map[string]string{"base": "r5", "twin": "r5", "cand": "A", "cand2": "A2", "r6": "r6", "tag": "tag"}},
}

// Rows56A2R6ArmOrder is the order of deploy_competitors.
var Rows56A2R6ArmOrder = []string{"r5", "A", "A2", "r6", "ctl6", "tag", "diagA2"}

// Rows56A2R6RoleRows[block][w] is the role order of that block in window w+1: every role has a different place in each window and base has cand on one side and cand2 on the other.
var Rows56A2R6RoleRows = map[string][Rows56Windows][]string{
	"row6": {
		{"twin", "cand", "base", "cand2", "ctl", "tag", "r6", "diag"},
		{"diag", "r6", "tag", "ctl", "cand2", "base", "cand", "twin"},
		{"ctl", "twin", "cand2", "base", "cand", "diag", "tag", "r6"},
	},
	"row5": {
		{"twin", "cand", "base", "cand2", "r6", "tag"},
		{"cand", "base", "cand2", "twin", "tag", "r6"},
		{"tag", "twin", "r6", "cand", "base", "cand2"},
	},
}

// Rows56A2R6BlockRows[w] is the block order of window w+1, as r2's.
var Rows56A2R6BlockRows = [Rows56Windows][2]string{{"row6", "row5"}, {"row5", "row6"}, {"row6", "row5"}}

// Rows56A2R6Targets maps a queue label to the host it targets.
var Rows56A2R6Targets = map[string]string{"ROWS56A2R6amd64-r1": "msa2-server", "ROWS56A2R6arm64-r1": "msr1"}

// Rows56A2R6Labels lists the two queue labels in order.
var Rows56A2R6Labels = []string{"ROWS56A2R6amd64-r1", "ROWS56A2R6arm64-r1"}

// Rows56A2R6ArmOf returns the module and pin of an arm of this lane.
func Rows56A2R6ArmOf(name string) Rows56Arm {
	switch name {
	case "A2":
		return Rows56A2Arm
	case "diagA2":
		return Rows56DiagA2Arm
	}
	return Rows56AArm(name)
}

// Rows56A2R6Col is one column of the A2R6 run.
type Rows56A2R6Col struct {
	Name   string
	Block  string
	Engine string
	Role   string
	Arm    string
	Window int // 1 to 3
	Seq    int // 501 to 542
	Cells  []string
}

// Rows56A2R6Plan lists the 42 columns in run order.
func Rows56A2R6Plan() []Rows56A2R6Col {
	var out []Rows56A2R6Col
	for w := range Rows56Windows {
		for _, bn := range Rows56A2R6BlockRows[w] {
			b := Rows56A2R6Blocks[bn]
			for _, role := range Rows56A2R6RoleRows[bn][w] {
				seq := Rows56A2R6SeqFirst + len(out)
				out = append(out, Rows56A2R6Col{Name: fmt.Sprintf("pr56-%03d-%s-%s", seq, bn, role), Block: bn, Engine: b.Engine, Role: role, Arm: b.Roles[role], Window: w + 1, Seq: seq, Cells: b.Cells})
			}
		}
	}
	return out
}

// Rows56A2R6QueueLine is the one line of the queue labelled label, with its trailing newline, as gen-rows56-A2R6.py writes it.
func Rows56A2R6QueueLine(label string) string {
	cells := ""
	for _, c := range Rows56A2R6Plan() {
		for _, s := range c.Cells {
			if cells != "" {
				cells += ","
			}
			cells += s + "/" + c.Name
		}
	}
	mods := ""
	for i, a := range Rows56A2R6ArmOrder {
		if i > 0 {
			mods += ","
		}
		mods += Rows56A2R6ArmOf(a).Dir[len("servers/"):]
	}
	return label + "\t" + Rows56A2R6Ref + "\tbenchmark-tier.yml\t-f profile=fast -f target=" + Rows56A2R6Targets[label] +
		" -f baseline=false -f competitors=all -f deploy_competitors=" + mods + " -f publish=false -f cells=" + cells + "\n"
}

func init() {
	for _, c := range Rows56A2R6Plan() {
		base, ok := Registry["celeris-"+c.Engine]
		if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
			panic("rows56 A2R6: celeris-" + c.Engine + " is not a registered main celeris column")
		}
		a := Rows56A2R6ArmOf(c.Arm)
		if a.Dir == "" {
			panic("rows56 A2R6: unknown arm " + c.Arm)
		}
		col := base
		col.Name = c.Name
		col.Framework = "celeris-r56-" + c.Arm
		col.FrameworkVersion = a.Pin
		col.Bin = GoBinary{ModuleDir: a.Dir}
		col.SUTEnv = map[string]string{Rows56ColumnEnv: c.Name}
		if _, dup := Registry[col.Name]; dup {
			panic("rows56 A2R6: duplicate column " + col.Name)
		}
		Registry[col.Name] = col
	}
}
