package servers

import "fmt"

// HDR1695 cost lane (throwaway branch ab/hdr1695cost-20261211, not for merge): the cost read of celeris#1697 (Refs #1695): on the native engines the
// HTTP/2 header encoder scans for connection-specific fields and leaves them out.
// Declaration: CUT/HDR1695-COST-20261211/DECLARATION-HDR1695-20261211.md.
//
// Two blocks of columns, four roles each (base, twin, cand, ctl), three windows. A column is one fresh server process.
//
//	block h2, engine epoll-auto+upg-async: cells get-json-h2 (the pre-encoded block: encodeHeaders is not called) and
//	                                        hdr1695-h2 (ten more headers: every response goes through encodeHeaders).
//	block h1, engine epoll-h1-sync:        cell get-simple (HTTP/1.1, whose code the change does not touch).
//
// Roles, both blocks: base = twin = the merge base, cand = the PR head, ctl = the PR head with the new check compiled in and never called.
// Columns pr95-<seq>-<block>-<role>, sorted name = run order.

const (
	// HDR1695ColumnEnv carries the column's own name to the server process.
	HDR1695ColumnEnv = "PROBATORIUM_HDR1695_COLUMN"
	// HDR1695Ref is the lane branch the queues dispatch.
	HDR1695Ref = "ab/hdr1695cost-20261211"
	// HDR1695Windows is the number of interleaved windows.
	HDR1695Windows = 3
)

// HDR1695Arm is one server module and the celeris pin its go.mod carries.
type HDR1695Arm struct{ Dir, Pin string }

// HDR1695ArmOrder is the order of deploy_competitors.
var HDR1695ArmOrder = []string{"base", "cand", "ctl"}

// HDR1695Arms: base = celeris a7958eea (merge base of #1697); cand = 81ba1bf1 (#1697 head); ctl = 330f43cb (81ba1bf1 with connectionSpecific never called; placed as cand).
var HDR1695Arms = map[string]HDR1695Arm{
	"base": {"servers/celeris_h95base", "v1.5.12-0.20261211145822-a7958eea171a"},
	"cand": {"servers/celeris_h95cand", "v1.5.12-0.20261211163235-81ba1bf153d1"},
	"ctl":  {"servers/celeris_h95ctl", "v1.5.12-0.20261211165308-330f43cb860f"},
}

// HDR1695Block is one server shape: its engine and the cells of each of its columns (in the runner's own alphabetical order).
type HDR1695Block struct {
	Name   string
	Engine string
	Cells  []string
}

// HDR1695Blocks are the two blocks.
var HDR1695Blocks = []HDR1695Block{
	{Name: "h2", Engine: "epoll-auto+upg-async", Cells: []string{"get-json-h2", "hdr1695-h2"}},
	{Name: "h1", Engine: "epoll-h1-sync", Cells: []string{"get-simple"}},
}

// HDR1695RoleArm is the arm of each role: the twin is the baseline's own module.
var HDR1695RoleArm = map[string]string{"base": "base", "twin": "base", "cand": "cand", "ctl": "ctl"}

// HDR1695RoleRows[w] is the role order of both blocks in window w+1: base and cand are neighbours in every window.
var HDR1695RoleRows = [HDR1695Windows][4]string{
	{"twin", "base", "cand", "ctl"},
	{"ctl", "cand", "base", "twin"},
	{"base", "cand", "ctl", "twin"},
}

// HDR1695BlockRows[w] is the block order of window w+1 (indices into HDR1695Blocks).
var HDR1695BlockRows = [HDR1695Windows][2]int{{0, 1}, {1, 0}, {0, 1}}

// HDR1695Col is one column of the run.
type HDR1695Col struct {
	Name   string
	Block  string
	Engine string
	Role   string
	Arm    string
	Window int
	Seq    int
	Cells  []string
}

// HDR1695Plan lists every column in run order.
func HDR1695Plan() []HDR1695Col {
	var out []HDR1695Col
	for w := range HDR1695Windows {
		for _, bi := range HDR1695BlockRows[w] {
			b := HDR1695Blocks[bi]
			for _, role := range HDR1695RoleRows[w] {
				seq := len(out) + 1
				out = append(out, HDR1695Col{Name: fmt.Sprintf("pr95-%03d-%s-%s", seq, b.Name, role), Block: b.Name, Engine: b.Engine, Role: role, Arm: HDR1695RoleArm[role], Window: w + 1, Seq: seq, Cells: b.Cells})
			}
		}
	}
	return out
}

// HDR1695Targets maps a queue label to the host it targets.
var HDR1695Targets = map[string]string{"HDR95amd64-r1": "msa2-server", "HDR95arm64-r1": "msr1"}

// HDR1695QueueLine is the one line of the queue labelled label, with its trailing newline, as gen-hdr1695.py writes it.
func HDR1695QueueLine(label string) string {
	cells := ""
	for _, c := range HDR1695Plan() {
		for _, s := range c.Cells {
			if cells != "" {
				cells += ","
			}
			cells += s + "/" + c.Name
		}
	}
	mods := ""
	for i, a := range HDR1695ArmOrder {
		if i > 0 {
			mods += ","
		}
		mods += HDR1695Arms[a].Dir[len("servers/"):]
	}
	return label + "\t" + HDR1695Ref + "\tbenchmark-tier.yml\t-f profile=fast -f target=" + HDR1695Targets[label] +
		" -f baseline=false -f competitors=all -f deploy_competitors=" + mods + " -f publish=false -f cells=" + cells + "\n"
}

func init() {
	for _, c := range HDR1695Plan() {
		base, ok := Registry["celeris-"+c.Engine]
		if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
			panic("hdr1695 arms: celeris-" + c.Engine + " is not a registered main celeris column")
		}
		a, ok := HDR1695Arms[c.Arm]
		if !ok {
			panic("hdr1695 arms: unknown arm " + c.Arm)
		}
		col := base
		col.Name = c.Name
		col.Framework = "celeris-h95-" + c.Arm
		col.FrameworkVersion = a.Pin
		col.Bin = GoBinary{ModuleDir: a.Dir}
		col.SUTEnv = map[string]string{HDR1695ColumnEnv: c.Name}
		if _, dup := Registry[col.Name]; dup {
			panic("hdr1695 arms: duplicate column " + col.Name)
		}
		Registry[col.Name] = col
	}
}
