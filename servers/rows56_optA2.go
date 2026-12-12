package servers

import "fmt"

// ROWS56 option A2 lane (throwaway branch ab/rows56cost5-20261212, not for merge): the cost queues of option A (rows56_optA.go) with option A2 added as a judged
// role. A2 = celeris 74788993230d6d15010a778b27dc32146a38e38a: A' (A plus a test-only commit) plus a per-loop slow-time budget for the unmatched key. Declaration:
// CUT/ROWS56-COST-20261211/DECLARATION-ROWS56-ADDENDUM4B-20261212.md (addendum 4 stands except for what 4B changes).
//
// ONE block only: row6 (engine epoll-h1-sync), cells get-simple and r56-miss, EIGHT roles, three windows, one fresh server process per column:
//
//	base = twin = arm r5; cand = arm A (94d43dba); cand2 = arm A2 (74788993); ctl = arm ctl6 (the control of the r2 read: it is NOT laid out as A2, see the
//	declaration); tag = v1.5.11; r6like = arm ctlA (printed, not judged); diag = arm diagA (DIAGNOSTIC, printed, never judged).
//
// Column numbers 301 to 324 cannot collide with r2's (001 to 030), the diagnostic's (101 to 112) or option A's (201 to 221). Columns pr56-<seq>-row6-<role>.

const (
	// Rows56A2Ref is the lane branch the A2 queues dispatch.
	Rows56A2Ref = "ab/rows56cost5-20261212"
	// Rows56A2SeqFirst is the sequence number of the first column.
	Rows56A2SeqFirst = 301
	// Rows56A2Roles is the number of roles in a window.
	Rows56A2Roles = 8
)

// Rows56A2Arm is the arm new in this lane: celeris 74788993230d6d15010a778b27dc32146a38e38a.
var Rows56A2Arm = Rows56Arm{"servers/celeris_r56A2", "v1.5.12-0.20261212195432-74788993230d"}

// Rows56A2RoleArms: the arm of each role.
var Rows56A2RoleArms = map[string]string{"base": "r5", "twin": "r5", "cand": "A", "cand2": "A2", "ctl": "ctl6", "tag": "tag", "r6like": "ctlA", "diag": "diagA"}

// Rows56A2ArmOrder is the order of deploy_competitors.
var Rows56A2ArmOrder = []string{"r5", "A", "A2", "ctl6", "tag", "ctlA", "diagA"}

// Rows56A2Cells are the cells of every column, in the runner's own alphabetical order.
var Rows56A2Cells = []string{"get-simple", "r56-miss"}

// Rows56A2RoleRows[w] is the role order of window w+1: every role has a different place in each of the three windows, and base is the neighbour of both cand and
// cand2 in every window (cand and cand2 on each side of it).
var Rows56A2RoleRows = [Rows56Windows][Rows56A2Roles]string{
	{"twin", "cand", "base", "cand2", "ctl", "tag", "r6like", "diag"},
	{"diag", "r6like", "tag", "ctl", "cand2", "base", "cand", "twin"},
	{"ctl", "twin", "cand2", "base", "cand", "diag", "tag", "r6like"},
}

// Rows56A2Targets maps a queue label to the host it targets.
var Rows56A2Targets = map[string]string{"ROWS56A2amd64-r1": "msa2-server", "ROWS56A2arm64-r1": "msr1"}

// Rows56A2Labels lists the two queue labels in order.
var Rows56A2Labels = []string{"ROWS56A2amd64-r1", "ROWS56A2arm64-r1"}

// Rows56A2ArmOf returns the module and pin of an arm of this lane.
func Rows56A2ArmOf(name string) Rows56Arm {
	if name == "A2" {
		return Rows56A2Arm
	}
	return Rows56AArm(name)
}

// Rows56A2Col is one column of the A2 run.
type Rows56A2Col struct {
	Name   string
	Role   string
	Arm    string
	Window int // 1 to 3
	Seq    int // 301 to 324
}

// Rows56A2Plan lists the 24 columns in run order.
func Rows56A2Plan() []Rows56A2Col {
	var out []Rows56A2Col
	for w := range Rows56Windows {
		for _, role := range Rows56A2RoleRows[w] {
			seq := Rows56A2SeqFirst + len(out)
			out = append(out, Rows56A2Col{Name: fmt.Sprintf("pr56-%03d-row6-%s", seq, role), Role: role, Arm: Rows56A2RoleArms[role], Window: w + 1, Seq: seq})
		}
	}
	return out
}

// Rows56A2QueueLine is the one line of the queue labelled label, with its trailing newline, as gen-rows56-A2.py writes it.
func Rows56A2QueueLine(label string) string {
	cells := ""
	for _, c := range Rows56A2Plan() {
		for _, s := range Rows56A2Cells {
			if cells != "" {
				cells += ","
			}
			cells += s + "/" + c.Name
		}
	}
	mods := ""
	for i, a := range Rows56A2ArmOrder {
		if i > 0 {
			mods += ","
		}
		mods += Rows56A2ArmOf(a).Dir[len("servers/"):]
	}
	return label + "\t" + Rows56A2Ref + "\tbenchmark-tier.yml\t-f profile=fast -f target=" + Rows56A2Targets[label] +
		" -f baseline=false -f competitors=all -f deploy_competitors=" + mods + " -f publish=false -f cells=" + cells + "\n"
}

func init() {
	row6 := Rows56Blocks[0]
	if row6.Name != "row6" || row6.Engine != "epoll-h1-sync" {
		panic("rows56 A2: block 0 is not row6 on epoll-h1-sync")
	}
	base, ok := Registry["celeris-"+row6.Engine]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("rows56 A2: celeris-" + row6.Engine + " is not a registered main celeris column")
	}
	for _, c := range Rows56A2Plan() {
		a := Rows56A2ArmOf(c.Arm)
		if a.Dir == "" {
			panic("rows56 A2: unknown arm " + c.Arm)
		}
		col := base
		col.Name = c.Name
		col.Framework = "celeris-r56-" + c.Arm
		col.FrameworkVersion = a.Pin
		col.Bin = GoBinary{ModuleDir: a.Dir}
		col.SUTEnv = map[string]string{Rows56ColumnEnv: c.Name}
		if _, dup := Registry[col.Name]; dup {
			panic("rows56 A2: duplicate column " + col.Name)
		}
		Registry[col.Name] = col
	}
}
