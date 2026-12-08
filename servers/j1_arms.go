package servers

// Job 1's gate lane (8 Dec 2026; declaration CUT/JOB1GATE/JOB1GATE-DECLARATION-DRAFT-20261208.md, sha256 8437a2c2...); throwaway branch
// ab/job1gate-*, not for merge. Question: does #1581 (the capacity-weighted loop plan, ed45d14e) cost anything on any measured cell against
// its merge base a8e8de0f?
//
// Arms (modules are copies of servers/celeris_j2base with the JOB 2 SUT knob, except celeris_j1twin, a copy of servers/celeris_v1511 plus
// the knob files and its three calls; servers/celeris_v1511 itself is untouched):
//
//	x      celeris ed45d14e (#1581, servers/celeris_j1x)
//	xp4    x with GOMAXPROCS = its loop count + 4 and the loop count held at its default (PROBATORIUM_CELERIS_WORKERS)
//	base   celeris a8e8de0f, the merge base (servers/celeris_j1base)
//	base2  a8e8de0f again from its own module copy (servers/celeris_j1base2): the A/A twin, the band's source
//	c2     a8e8de0f + internal/engine/aa_noop.go (branch ab/j1gate-c2-a8e8de0f-20261208, servers/celeris_j1c2): a placement control
//	twin   v1.5.11 (servers/celeris_j1twin): read alongside, never for the band
//
// msr1 (arm64): every column runs masked to CPUs 0-1,6-11 (PROBATORIUM_SUT_CPUS, written 0-1+6-11: the SUT env charset has no comma) with
// GOMAXPROCS set, as the knob requires:
//
//	x      GOMAXPROCS 8: one loop per allowed CPU, no P free (the declaration's X)
//	xp4    GOMAXPROCS 12, Workers 8: the same 8 loops, four Ps free
//	base, base2, c2   GOMAXPROCS 12, Workers 8 (JOB 2's mainmask): 8 loops, one per allowed CPU, four Ps free, as main leaves on msr1
//	twin   GOMAXPROCS 12: v1.5.11 starts GOMAXPROCS loops and pins loop i to CPU i mod runtime.NumCPU() (12, read before the knob runs), so
//	       its loops sit on CPUs 0-11 whatever the mask: the knob's checks log bad > 0 for it
//
// msa2-server (amd64): no mask, no GOMAXPROCS; the first x column and the first base column carry PROBATORIUM_CELERIS_DEBUG_START=1
// (debugstart.go: Debug for the first 5 s, so the plan and capacity lines are logged).
//
// Queues (the TSVs are written by CUT/JOB1GATE/gen-j1-queues.py from the same plan; TestJ1QueueFiles checks them when J1_QUEUE_DIR is set):
//
//	J1Q1arm64-r1   columns pj1q1-*: (A) the owner's loss rows, one window per arm and engine; XP4 on ws-echo, mc and redis; (C) the interrupt
//	               cell, get-simple-512c and -1024c on epoll and io_uring, x base base2, three windows, ONE cell per column (so a process's
//	               start and end bracket one window)
//	J1Q1Barm64-r1  columns pj1qb-*: (B) the three driver cells with the databases on CPUs 2-5 (a separate dispatch: the db cpuset is set per run)
//	J1Q2arm64-r1   columns pj1q2-*: (A) the level and gaining rows; XP4 on pg-read and the two hub cells; (D) is get-simple-1024c on epoll
//	J1CONFamd64-r1 columns pj1cf-*: the confirmation on msa2-server
//
// Column names are pj1<queue>-<seq>-<engine>-<part>-<arm> with seq the run order, so the sorted name is the run order. Parts: t1 (the
// table's h1 cells), t2 (its HTTP/2 cell, on the auto+upg-async sibling), xp (XP4's cells), ir (the interrupt cell), db (B), cf (the
// confirmation). Framework is never "celeris". Every column carries PROBATORIUM_CELERIS_SF_COLUMN=<its name> beside its arm's environment.

import "fmt"

// J1Arm is one arm's module and celeris pin.
type J1Arm struct {
	Dir string
	Pin string
}

const (
	j1PinX    = "v1.5.12-0.20261208060219-ed45d14e7d44"
	j1PinBase = "v1.5.12-0.20261208010707-a8e8de0f494e"
	j1PinC2   = "v1.5.12-0.20261208142024-d5168bfaea57"
	j1PinTwin = "v1.5.11"
	j1Mask    = "0-1+6-11"
)

// J1Arms maps an arm to its module and pin.
var J1Arms = map[string]J1Arm{
	"x":     {"servers/celeris_j1x", j1PinX},
	"xp4":   {"servers/celeris_j1x", j1PinX},
	"base":  {"servers/celeris_j1base", j1PinBase},
	"base2": {"servers/celeris_j1base2", j1PinBase},
	"c2":    {"servers/celeris_j1c2", j1PinC2},
	"twin":  {"servers/celeris_j1twin", j1PinTwin},
}

// J1EnvMsr1 is each arm's environment on msr1 (beside the SF column variable).
var J1EnvMsr1 = map[string]map[string]string{
	"x":     {"PROBATORIUM_SUT_CPUS": j1Mask, "GOMAXPROCS": "8"},
	"xp4":   {"PROBATORIUM_SUT_CPUS": j1Mask, "GOMAXPROCS": "12", "PROBATORIUM_CELERIS_WORKERS": "8"},
	"base":  {"PROBATORIUM_SUT_CPUS": j1Mask, "GOMAXPROCS": "12", "PROBATORIUM_CELERIS_WORKERS": "8"},
	"base2": {"PROBATORIUM_SUT_CPUS": j1Mask, "GOMAXPROCS": "12", "PROBATORIUM_CELERIS_WORKERS": "8"},
	"c2":    {"PROBATORIUM_SUT_CPUS": j1Mask, "GOMAXPROCS": "12", "PROBATORIUM_CELERIS_WORKERS": "8"},
	"twin":  {"PROBATORIUM_SUT_CPUS": j1Mask, "GOMAXPROCS": "12"},
}

// J1DebugStartEnv is the msa2 plan-logging switch (servers/celeris_j1*/debugstart.go).
const J1DebugStartEnv = "PROBATORIUM_CELERIS_DEBUG_START"

// J1Col is one column of the lane with the cells its queue runs on it.
type J1Col struct {
	Name   string
	Queue  string // q1, qb, q2, cf
	Engine string // epoll, iouring, adaptive
	Part   string // t1, t2, xp, ir, db, cf
	Arm    string
	Base   string // the registered main celeris column it copies
	Env    map[string]string
	Cells  []string // scenarios
}

// The cells of each part (the declaration's lists).
var (
	J1Q1Table   = []string{"driver-mc-get", "driver-redis-get", "ws-echo", "get-simple", "get-json"} // + get-json-h2 on the t2 sibling
	J1Q1XP4     = []string{"ws-echo", "driver-mc-get", "driver-redis-get"}
	J1Q2Table   = []string{"driver-pg-read", "get-simple-512c", "get-simple-1024c", "sse-fanout-128", "sse-fanout-1024", "ws-hub-broadcast-128", "ws-hub-broadcast-1024"}
	J1Q2XP4     = []string{"driver-pg-read", "ws-hub-broadcast-128", "ws-hub-broadcast-1024"}
	J1IRCells   = []string{"get-simple-512c", "get-simple-1024c"}
	J1DBCells   = []string{"driver-pg-read", "driver-redis-get", "driver-mc-get"}
	J1CONFCells = []string{"get-simple", "ws-echo", "driver-redis-get", "sse-fanout-1024", "get-simple-1024c"}
)

// J1Engines are the table's engines in run order.
var J1Engines = []string{"epoll", "iouring", "adaptive"}

// J1Arms6 is the arm order the table's 6x6 Williams square indexes; engine i (epoll 0, iouring 1, adaptive 2) runs row i, and adaptive
// leaves c2 out (the declaration: C2 on epoll and io_uring only).
var J1Arms6 = [6]string{"x", "base", "xp4", "base2", "c2", "twin"}

var j1Williams6 = [6]int{0, 1, 5, 2, 4, 3}

// J1TableOrder is the arm order of the table block of engine index ei.
func J1TableOrder(ei int) []string {
	var o []string
	for p := 0; p < 6; p++ {
		a := J1Arms6[(j1Williams6[p]+ei)%6]
		if a == "c2" && J1Engines[ei] == "adaptive" {
			continue
		}
		o = append(o, a)
	}
	return o
}

// J1IRArms are the interrupt cell's arms; window w, position p runs J1IRArms[(p+w)%3] (a 3x3 Latin square per engine and cell).
var J1IRArms = [3]string{"x", "base", "base2"}

// J1DBOrder is (B)'s arm order (row 1 of the 5x5 Williams square 0 1 4 2 3 over x base base2 c2 twin).
var J1DBOrder = []string{"x", "base", "twin", "base2", "c2"}

// J1CONFOrder is the confirmation's arm order per engine (rows 1 and 2 of the 4x4 Williams square 0 1 3 2 over x base base2 twin).
func J1CONFOrder(ei int) []string {
	arms := [4]string{"x", "base", "base2", "twin"}
	row0 := [4]int{0, 1, 3, 2}
	o := make([]string, 4)
	for p := range 4 {
		o[p] = arms[(row0[p]+ei)%4]
	}
	return o
}

func j1Env(arm string, msr1 bool) map[string]string {
	e := map[string]string{}
	if msr1 {
		for k, v := range J1EnvMsr1[arm] {
			e[k] = v
		}
	}
	return e
}

// J1Plan is every column of the lane, per queue in run order.
func J1Plan() map[string][]J1Col {
	plan := map[string][]J1Col{}
	add := func(q, e, part, arm string, msr1 bool, cells []string) *J1Col {
		seq := len(plan[q]) + 1
		base := "celeris-" + e + "-h1-async"
		if part == "t2" {
			base = "celeris-" + e + "-auto+upg-async"
		}
		c := J1Col{Name: fmt.Sprintf("pj1%s-%03d-%s-%s-%s", q, seq, e, part, arm), Queue: q, Engine: e, Part: part, Arm: arm, Base: base,
			Env: j1Env(arm, msr1), Cells: cells}
		plan[q] = append(plan[q], c)
		return &plan[q][len(plan[q])-1]
	}
	for ei, e := range J1Engines {
		for _, arm := range J1TableOrder(ei) {
			if arm == "xp4" {
				add("q1", e, "xp", arm, true, J1Q1XP4)
				continue
			}
			add("q1", e, "t1", arm, true, J1Q1Table)
			add("q1", e, "t2", arm, true, []string{"get-json-h2"})
		}
	}
	for _, e := range []string{"epoll", "iouring"} {
		for w := 0; w < 3; w++ {
			for _, cell := range J1IRCells {
				for p := 0; p < 3; p++ {
					add("q1", e, "ir", J1IRArms[(p+w)%3], true, []string{cell})
				}
			}
		}
	}
	for _, arm := range J1DBOrder {
		add("qb", "epoll", "db", arm, true, J1DBCells)
	}
	for ei, e := range J1Engines {
		for _, arm := range J1TableOrder(ei) {
			if arm == "xp4" {
				add("q2", e, "xp", arm, true, J1Q2XP4)
				continue
			}
			add("q2", e, "t1", arm, true, J1Q2Table)
		}
	}
	firstDebug := map[string]bool{}
	for ei, e := range []string{"epoll", "iouring"} {
		for _, arm := range J1CONFOrder(ei) {
			c := add("cf", e, "cf", arm, false, J1CONFCells)
			if (arm == "x" || arm == "base") && !firstDebug[arm] {
				firstDebug[arm] = true
				c.Env[J1DebugStartEnv] = "1"
			}
		}
	}
	return plan
}

func j1Register(c J1Col) {
	base, ok := Registry[c.Base]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("j1 arms: " + c.Base + " is not a registered main celeris column")
	}
	a, ok := J1Arms[c.Arm]
	if !ok {
		panic("j1 arms: unknown arm " + c.Arm)
	}
	r := base
	r.Name = c.Name
	r.Framework = "celeris-j1-" + c.Arm
	r.FrameworkVersion = a.Pin
	r.Bin = GoBinary{ModuleDir: a.Dir}
	env := map[string]string{SFColumnEnv: c.Name}
	for k, v := range c.Env {
		env[k] = v
	}
	r.SUTEnv = env
	if _, dup := Registry[c.Name]; dup {
		panic("j1 arms: duplicate column " + c.Name)
	}
	Registry[c.Name] = r
}

func init() {
	for _, q := range []string{"q1", "qb", "q2", "cf"} {
		for _, c := range J1Plan()[q] {
			j1Register(c)
		}
	}
}
