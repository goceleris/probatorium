package servers

import "fmt"

// ROWS56 option A lane (throwaway branch ab/rows56cost4-20261212, not for merge): the cost read of option A of celeris#1690 (the unmatched key promotes on one
// run over 10 ms, not 2 ms). Declaration: CUT/ROWS56-COST-20261211/DECLARATION-ROWS56-ADDENDUM4-20261212.md (the rule is section 5 of the declaration, as
// extended by addenda 1 and 2, unchanged).
//
// ONE block only: row6 (engine epoll-h1-sync, sync default), cells get-simple (a matched route: the control) and r56-miss (no route matches: the cost cell),
// seven roles, three windows, one fresh server process per column:
//
//	base   = arm r5 (celeris#1689's head, the base of the row 6 block)        twin = arm r5 again (another process)
//	cand   = arm A     (celeris 94d43dba: r6 + the 10 ms unmatched immediate threshold)
//	ctl    = arm ctl6  (r6 with the new clause never true: the placement control, as in r2; A differs from r6 by one constant and test files)
//	tag    = the v1.5.11 release (servers/celeris_r56tag, as in r2)
//	r6like = arm ctlA  (celeris e02dd357: A with the constant back to 2 ms: behaves as r6, laid out as A). EXTRA role: printed, not judged.
//	diag   = arm diagA (celeris 6359f025: A + the promotion log). EXTRA role: DIAGNOSTIC, printed, never judged (a different binary with log lines in the
//	         promote path; its rates are not a comparison).
//
// The r2 plan (rows56_arms.go) and the diagnostic plan (rows56_diag.go) are not changed: this file adds its own plan, arms and queue lines, and its column
// numbers (201 to 221) cannot collide with r2's (001 to 030) or the diagnostic's (101 to 112). Columns pr56-<seq>-row6-<role>, sorted name = run order.

const (
	// Rows56ARef is the lane branch the A queues dispatch.
	Rows56ARef = "ab/rows56cost4-20261212"
	// Rows56ASeqFirst is the sequence number of the first column.
	Rows56ASeqFirst = 201
	// Rows56ARoles is the number of roles in a window.
	Rows56ARoles = 7
)

// Rows56AArms are the arms new in this lane: A = celeris 94d43dba8137da70702d918da3605b91984d3ec4; ctlA = e02dd357663841405095432a208ade5b0e7cff76 (A with the
// constant back to 2 ms); diagA = 6359f0255c58dc81cca1ea462edf98ff8ac2aa36 (A plus the promotion log, DIAGNOSTIC). The other arms are Rows56Arms' (r5, ctl6, tag).
var Rows56AArms = map[string]Rows56Arm{
	"A":     {"servers/celeris_r56A", "v1.5.12-0.20261212192818-94d43dba8137"},
	"ctlA":  {"servers/celeris_r56ctlA", "v1.5.12-0.20261212192823-e02dd3576638"},
	"diagA": {"servers/celeris_r56diagA", "v1.5.12-0.20261212192922-6359f0255c58"},
}

// Rows56ARoleArms: the arm of each role.
var Rows56ARoleArms = map[string]string{"base": "r5", "twin": "r5", "cand": "A", "ctl": "ctl6", "tag": "tag", "r6like": "ctlA", "diag": "diagA"}

// Rows56AArmOrder is the order of deploy_competitors.
var Rows56AArmOrder = []string{"r5", "A", "ctl6", "tag", "ctlA", "diagA"}

// Rows56ACells are the cells of every column, in the runner's own alphabetical order.
var Rows56ACells = []string{"get-simple", "r56-miss"}

// Rows56ARoleRows[w] is the role order of window w+1. r2's five roles keep r2's order in every window (twin base cand ctl tag; tag ctl cand base twin; base cand
// tag ctl twin) and base and cand stay neighbours; the two extra roles take a different place in each window and never sit between base and cand.
var Rows56ARoleRows = [Rows56Windows][Rows56ARoles]string{
	{"twin", "base", "cand", "ctl", "tag", "r6like", "diag"},
	{"diag", "tag", "ctl", "cand", "base", "twin", "r6like"},
	{"base", "cand", "tag", "ctl", "r6like", "diag", "twin"},
}

// Rows56ATargets maps a queue label to the host it targets.
var Rows56ATargets = map[string]string{"ROWS56Aamd64-r1": "msa2-server", "ROWS56Aarm64-r1": "msr1"}

// Rows56ALabels lists the two queue labels in order.
var Rows56ALabels = []string{"ROWS56Aamd64-r1", "ROWS56Aarm64-r1"}

// Rows56AArm returns the module and pin of an arm of this lane (r5, ctl6 and tag from rows56_arms.go, A, ctlA and diagA from Rows56AArms).
func Rows56AArm(name string) Rows56Arm {
	if a, ok := Rows56AArms[name]; ok {
		return a
	}
	return Rows56Arms[name]
}

// Rows56ACol is one column of the A run.
type Rows56ACol struct {
	Name   string
	Role   string
	Arm    string
	Window int // 1 to 3
	Seq    int // 201 to 221
}

// Rows56APlan lists the 21 columns in run order.
func Rows56APlan() []Rows56ACol {
	var out []Rows56ACol
	for w := range Rows56Windows {
		for _, role := range Rows56ARoleRows[w] {
			seq := Rows56ASeqFirst + len(out)
			out = append(out, Rows56ACol{Name: fmt.Sprintf("pr56-%03d-row6-%s", seq, role), Role: role, Arm: Rows56ARoleArms[role], Window: w + 1, Seq: seq})
		}
	}
	return out
}

// Rows56AQueueLine is the one line of the queue labelled label, with its trailing newline, as gen-rows56-A.py writes it.
func Rows56AQueueLine(label string) string {
	cells := ""
	for _, c := range Rows56APlan() {
		for _, s := range Rows56ACells {
			if cells != "" {
				cells += ","
			}
			cells += s + "/" + c.Name
		}
	}
	mods := ""
	for i, a := range Rows56AArmOrder {
		if i > 0 {
			mods += ","
		}
		mods += Rows56AArm(a).Dir[len("servers/"):]
	}
	return label + "\t" + Rows56ARef + "\tbenchmark-tier.yml\t-f profile=fast -f target=" + Rows56ATargets[label] +
		" -f baseline=false -f competitors=all -f deploy_competitors=" + mods + " -f publish=false -f cells=" + cells + "\n"
}

func init() {
	row6 := Rows56Blocks[0] // block row6: engine epoll-h1-sync
	if row6.Name != "row6" || row6.Engine != "epoll-h1-sync" {
		panic("rows56 A: block 0 is not row6 on epoll-h1-sync")
	}
	base, ok := Registry["celeris-"+row6.Engine]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("rows56 A: celeris-" + row6.Engine + " is not a registered main celeris column")
	}
	for _, c := range Rows56APlan() {
		a := Rows56AArm(c.Arm)
		if a.Dir == "" {
			panic("rows56 A: unknown arm " + c.Arm)
		}
		col := base
		col.Name = c.Name
		col.Framework = "celeris-r56-" + c.Arm
		col.FrameworkVersion = a.Pin
		col.Bin = GoBinary{ModuleDir: a.Dir}
		col.SUTEnv = map[string]string{Rows56ColumnEnv: c.Name}
		if _, dup := Registry[col.Name]; dup {
			panic("rows56 A: duplicate column " + col.Name)
		}
		Registry[col.Name] = col
	}
}
