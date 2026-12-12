package servers

import "fmt"

// ROWS56 cost lane (throwaway branch ab/rows56cost-20261211, not for merge): the cost read of celeris#1689 ("row 5": the HTTP/2 window wait is left out of
// the adaptive learner's timed run) and celeris#1690 ("row 6": the unmatched chain is adaptive under the sync default when a route is async).
// Declaration: CUT/ROWS56-COST-20261211/DECLARATION-ROWS56-20261211.md; r2 (this branch, ab/rows56cost2-20261212): DECLARATION-ROWS56-ADDENDUM2-20261212.md.
//
// Two blocks of columns, five roles each (base, twin, cand, ctl, tag), three windows. A column is one fresh server process.
//
//	block row6, engine epoll-h1-sync:        base = twin = #1689 head, cand = #1690 stacked on #1689, ctl = cand with the new clause never true.
//	                                          cells get-simple (a matched route) and r56-miss (no route matches).
//	block row5, engine epoll-auto+upg-async: base = twin = main, cand = #1689 head, ctl = cand with the change switched off.
//	                                          cell r56-miss-h2 (no route matches, HTTP/2).
//	role tag (r2, both blocks):              the v1.5.11 release, from servers/celeris_r56tag (the r56 server copy with the gc-option blocks stripped, as
//	                                          servers/celeris_v1511 has them; x/net and x/sys as on every other arm).
//
// Columns pr56-<seq>-<block>-<role>, sorted name = run order.

const (
	// Rows56ColumnEnv carries the column's own name to the server process (echoed in server.log).
	Rows56ColumnEnv = "PROBATORIUM_ROWS56_COLUMN"
	// Rows56Ref is the lane branch the queues dispatch.
	Rows56Ref = "ab/rows56cost2-20261212"
	// Rows56Windows is the number of interleaved windows.
	Rows56Windows = 3
)

// Rows56Arm is one server module and the celeris pin its go.mod carries.
type Rows56Arm struct{ Dir, Pin string }

// Rows56ArmOrder is the order of deploy_competitors.
var Rows56ArmOrder = []string{"base", "r5", "r6", "ctl5", "ctl6", "tag"}

// Rows56Arms: base = celeris 7eb32ab9 (main under both PRs); r5 = 4ce1bd53 (#1689 head); r6 = 71e92530 (453fc505, the #1690 head, merged on 4ce1bd53);
// ctl5 = c184f147 (r5, the timed-run adjustment returned before its comparison); ctl6 = 22659c2c (r6, the new clause never true);
// tag = the v1.5.11 release (1ff8feb4).
var Rows56Arms = map[string]Rows56Arm{
	"base": {"servers/celeris_r56base", "v1.5.12-0.20261211124135-7eb32ab934e8"},
	"r5":   {"servers/celeris_r56r5", "v1.5.12-0.20261211133046-4ce1bd53f51f"},
	"r6":   {"servers/celeris_r56r6", "v1.5.12-0.20261211143037-71e925309d9e"},
	"ctl5": {"servers/celeris_r56ctl5", "v1.5.12-0.20261211143717-c184f14709fa"},
	"ctl6": {"servers/celeris_r56ctl6", "v1.5.12-0.20261211143722-22659c2c9d86"},
	"tag":  {"servers/celeris_r56tag", "v1.5.11"},
}

// Rows56Block is one server shape: its engine, the cells of each of its columns (in the runner's own alphabetical order) and the arm of each role.
type Rows56Block struct {
	Name   string
	Engine string
	Cells  []string
	Roles  map[string]string
}

// Rows56Blocks are the two blocks.
var Rows56Blocks = []Rows56Block{
	{Name: "row6", Engine: "epoll-h1-sync", Cells: []string{"get-simple", "r56-miss"}, Roles: map[string]string{"base": "r5", "twin": "r5", "cand": "r6", "ctl": "ctl6", "tag": "tag"}},
	{Name: "row5", Engine: "epoll-auto+upg-async", Cells: []string{"r56-miss-h2"}, Roles: map[string]string{"base": "base", "twin": "base", "cand": "r5", "ctl": "ctl5", "tag": "tag"}},
}

// Rows56Roles is the number of roles of a block.
const Rows56Roles = 5

// Rows56RoleRows[w] is the role order of both blocks in window w+1: base and cand are neighbours in every window. It is r1's order with the tag added: last in
// window 1, first in window 2, third in window 3 (r1's four roles keep their relative order).
var Rows56RoleRows = [Rows56Windows][Rows56Roles]string{
	{"twin", "base", "cand", "ctl", "tag"},
	{"tag", "ctl", "cand", "base", "twin"},
	{"base", "cand", "tag", "ctl", "twin"},
}

// Rows56BlockRows[w] is the block order of window w+1 (indices into Rows56Blocks).
var Rows56BlockRows = [Rows56Windows][2]int{{0, 1}, {1, 0}, {0, 1}}

// Rows56Col is one column of the run.
type Rows56Col struct {
	Name   string
	Block  string
	Engine string
	Role   string
	Arm    string
	Window int
	Seq    int
	Cells  []string
}

// Rows56Plan lists every column in run order.
func Rows56Plan() []Rows56Col {
	var out []Rows56Col
	for w := range Rows56Windows {
		for _, bi := range Rows56BlockRows[w] {
			b := Rows56Blocks[bi]
			for _, role := range Rows56RoleRows[w] {
				seq := len(out) + 1
				out = append(out, Rows56Col{Name: fmt.Sprintf("pr56-%03d-%s-%s", seq, b.Name, role), Block: b.Name, Engine: b.Engine, Role: role, Arm: b.Roles[role], Window: w + 1, Seq: seq, Cells: b.Cells})
			}
		}
	}
	return out
}

// Rows56Targets maps a queue label to the host it targets.
var Rows56Targets = map[string]string{"ROWS56amd64-r2": "msa2-server", "ROWS56arm64-r2": "msr1"}

// Rows56QueueLine is the one line of the queue labelled label, with its trailing newline, as gen-rows56-r2.py writes it.
func Rows56QueueLine(label string) string {
	cells := ""
	for _, c := range Rows56Plan() {
		for _, s := range c.Cells {
			if cells != "" {
				cells += ","
			}
			cells += s + "/" + c.Name
		}
	}
	mods := ""
	for i, a := range Rows56ArmOrder {
		if i > 0 {
			mods += ","
		}
		mods += Rows56Arms[a].Dir[len("servers/"):]
	}
	return label + "\t" + Rows56Ref + "\tbenchmark-tier.yml\t-f profile=fast -f target=" + Rows56Targets[label] +
		" -f baseline=false -f competitors=all -f deploy_competitors=" + mods + " -f publish=false -f cells=" + cells + "\n"
}

func init() {
	for _, c := range Rows56Plan() {
		base, ok := Registry["celeris-"+c.Engine]
		if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
			panic("rows56 arms: celeris-" + c.Engine + " is not a registered main celeris column")
		}
		a, ok := Rows56Arms[c.Arm]
		if !ok {
			panic("rows56 arms: unknown arm " + c.Arm)
		}
		col := base
		col.Name = c.Name
		col.Framework = "celeris-r56-" + c.Arm
		col.FrameworkVersion = a.Pin
		col.Bin = GoBinary{ModuleDir: a.Dir}
		col.SUTEnv = map[string]string{Rows56ColumnEnv: c.Name}
		if _, dup := Registry[col.Name]; dup {
			panic("rows56 arms: duplicate column " + col.Name)
		}
		Registry[col.Name] = col
	}
}
