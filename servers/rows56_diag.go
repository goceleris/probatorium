package servers

import "fmt"

// ROWS56 DIAGNOSTIC lane (throwaway branch ab/rows56cost3-20261212, not for merge): NOT a cost run, never judged. It exists to see whether the promotions of the
// unmatched key by the celeris#1690 learner line up with low windows on the cell r56-miss (the ROWS56 r2 read had celeris#1690 at -15.82 % there). Declaration:
// CUT/ROWS56-COST-20261211/DECLARATION-ROWS56-DIAG-20261212.md.
//
// Two arms, block row6 only (engine epoll-h1-sync), cell r56-miss only, one fresh server process per column:
//
//	cand = the arm "r6" of rows56_arms.go as measured (servers/celeris_r56r6, celeris 71e92530, celeris#1690 stacked on celeris#1689);
//	diag = servers/celeris_r56diag: the same module with ONLY the celeris pin changed to 4a900b02930d = 71e92530 plus one DIAGNOSTIC commit that logs every
//	       promotion and release of an adaptive key (celeris branch ab/rows56diag-20261212, "DIAGNOSTIC (never merged): promotion log for the #1690 mechanism read").
//
// The r2 plan (rows56_arms.go: 30 columns, five roles, the arm order of its queue) is not changed: this file adds its own plan, arm and queue line, and its
// column numbers (101 to 112) cannot collide with r2's (001 to 030). Columns pr56-<seq>-row6-<role>, sorted name = run order.

const (
	// Rows56DiagRef is the lane branch the diagnostic queue dispatches.
	Rows56DiagRef = "ab/rows56cost3-20261212"
	// Rows56DiagLabel is the queue's label (amd64, msa2-server).
	Rows56DiagLabel = "ROWS56DIAGamd64-r1"
	// Rows56DiagTarget is the host the queue targets.
	Rows56DiagTarget = "msa2-server"
	// Rows56DiagCell is the only cell the queue runs.
	Rows56DiagCell = "r56-miss"
)

// Rows56DiagArm is the diagnostic arm: celeris 4a900b02930dcef5112b04fb169b836d7958c2c2 (71e92530 plus the promotion log), DIAGNOSTIC.
var Rows56DiagArm = Rows56Arm{"servers/celeris_r56diag", "v1.5.12-0.20261212183608-4a900b02930d"}

// Rows56DiagArmOrder is the order of deploy_competitors: the candidate's own module (arm r6 of rows56_arms.go), then the diagnostic module.
var Rows56DiagArmOrder = []Rows56Arm{Rows56Arms["r6"], Rows56DiagArm}

// Rows56DiagFirst[w] is the role that runs first in window w+1 of the diagnostic plan (the other follows at once). Windows 1 to 3 are round 1, in the order of
// r2's row6 block (cand and diag adjacent, who is first alternating: cand, diag, cand); windows 4 to 6 are round 2, the whole round-1 sequence reversed (diag,
// cand, diag), so each role is first in three of the six windows.
var Rows56DiagFirst = [6]string{"cand", "diag", "cand", "diag", "cand", "diag"}

// Rows56DiagCol is one column of the diagnostic run.
type Rows56DiagCol struct {
	Name   string
	Role   string // cand or diag
	Window int    // 1 to 6
	Seq    int    // 101 to 112
}

// Rows56DiagPlan lists the twelve columns in run order.
func Rows56DiagPlan() []Rows56DiagCol {
	var out []Rows56DiagCol
	for w, first := range Rows56DiagFirst {
		second := "cand"
		if first == "cand" {
			second = "diag"
		}
		for _, role := range []string{first, second} {
			seq := 101 + len(out)
			out = append(out, Rows56DiagCol{Name: fmt.Sprintf("pr56-%03d-row6-%s", seq, role), Role: role, Window: w + 1, Seq: seq})
		}
	}
	return out
}

// Rows56DiagQueueLine is the one line of the diagnostic queue, with its trailing newline, as gen-rows56-diag.py writes it.
func Rows56DiagQueueLine() string {
	cells, mods := "", ""
	for _, c := range Rows56DiagPlan() {
		if cells != "" {
			cells += ","
		}
		cells += Rows56DiagCell + "/" + c.Name
	}
	for i, a := range Rows56DiagArmOrder {
		if i > 0 {
			mods += ","
		}
		mods += a.Dir[len("servers/"):]
	}
	return Rows56DiagLabel + "\t" + Rows56DiagRef + "\tbenchmark-tier.yml\t-f profile=fast -f target=" + Rows56DiagTarget +
		" -f baseline=false -f competitors=all -f deploy_competitors=" + mods + " -f publish=false -f cells=" + cells + "\n"
}

func init() {
	row6 := Rows56Blocks[0] // block row6: engine epoll-h1-sync, cand = arm r6
	if row6.Name != "row6" || row6.Roles["cand"] != "r6" {
		panic("rows56 diag: block 0 is not row6 with cand = r6")
	}
	base, ok := Registry["celeris-"+row6.Engine]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("rows56 diag: celeris-" + row6.Engine + " is not a registered main celeris column")
	}
	for _, c := range Rows56DiagPlan() {
		arm, name := Rows56Arms["r6"], "r6"
		if c.Role == "diag" {
			arm, name = Rows56DiagArm, "diag"
		}
		col := base
		col.Name = c.Name
		col.Framework = "celeris-r56-" + name
		col.FrameworkVersion = arm.Pin
		col.Bin = GoBinary{ModuleDir: arm.Dir}
		col.SUTEnv = map[string]string{Rows56ColumnEnv: c.Name}
		if _, dup := Registry[col.Name]; dup {
			panic("rows56 diag: duplicate column " + col.Name)
		}
		Registry[col.Name] = col
	}
}
