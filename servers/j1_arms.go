package servers

// Job 1's gate lane, ROUND 2 (8 Dec 2026; declaration CUT/JOB1GATE/JOB1GATE-DECLARATION-DRAFT-20261208.md, sha256 8437a2c2..., and its
// addendum 1, JOB1GATE-DECLARATION-ADDENDUM1-20261208.md, the bot's rulings of msg_a3b9e8dc74bb); throwaway branch ab/job1gate-*, not for
// merge. Question: does #1581 (the capacity-weighted loop plan, ed45d14e) cost anything on any measured cell against the same tree without
// #1581's commits (f821e8c6)?
//
// Arms (modules are copies of servers/celeris_j2base with the JOB 2 SUT knob, the interrupt map (sutirq.go) and the start-time debug switch
// (debugstart.go), except celeris_j1twin, a copy of servers/celeris_v1511 plus the knob files; servers/celeris_v1511 itself is untouched):
//
//	x      celeris ed45d14e (#1581, servers/celeris_j1x)
//	xp4    x with GOMAXPROCS = its loop count + 4 and the loop count held at its default (PROBATORIUM_CELERIS_WORKERS)
//	base   celeris f821e8c6 = ed45d14e without #1581's commits (servers/celeris_j1base)
//	base2  f821e8c6 again from its own module copy (servers/celeris_j1base2): the A/A twin, the band's source
//	c2     f821e8c6 + internal/engine/aa_noop.go (branch ab/j1gate-c2-f821e8c6-20261208, servers/celeris_j1c2): a placement control
//	twin   v1.5.11 (servers/celeris_j1twin): read alongside, never for the band; only in J1CONF and J1INT (dropped from the masked queues)
//	dx     x + the LPCAUSE diag (branch ab/j1gate-diag-ed45d14e-20261208, -tags lpcause, servers/celeris_j1dx): per-loop connections and
//	       requests for (D) only, never read for a rate
//	dbase  base + the LPCAUSE diag (branch ab/j1gate-diag-f821e8c6-20261208, -tags lpcause, servers/celeris_j1dbase): likewise
//
// MASKED msr1 queues (J1Q1, J1Q1B, J1Q2): every column masked to CPUs 0-1,6-11 (PROBATORIUM_SUT_CPUS, written 0-1+6-11: the SUT env charset
// has no comma) with GOMAXPROCS set, as the knob requires:
//
//	x, dx  GOMAXPROCS 8: one loop per allowed CPU, no P free (the declaration's X)
//	xp4    GOMAXPROCS 12, Workers 8: the same 8 loops, four Ps free
//	base, base2, c2, dbase   GOMAXPROCS 12, Workers 8 (JOB 2's mainmask): 8 loops, one per allowed CPU, four Ps free
//
// UNMASKED msr1 queue J1INT (the shape a user of that host gets): no mask, Workers unset, GOMAXPROCS unset (12), except
// xp4 GOMAXPROCS 16, Workers 12; every column carries PROBATORIUM_SUT_IRQMAP=1 (the interrupt map at start, after start and at shutdown).
//
// msa2-server (amd64, J1CONF): no mask, no GOMAXPROCS; the first x column and the first base column carry PROBATORIUM_CELERIS_DEBUG_START=1.
//
// Column names are pj1<queue>-<seq>-<engine>-<part>-<arm> with seq the run order, so the sorted name is the run order. Queues q1, qb, q2, cf
// and in (J1INT), il (J1INTLR). Parts: t1 (the table's h1 cells), t2 (its HTTP/2 cell, on the auto+upg-async sibling), xp (XP4's cells), db ((B)), dg
// ((D), the diag pair), cf (the confirmation), ir (the interrupt cell, ONE cell per column), lr (the owner's loss rows, unmasked), l2 (their
// HTTP/2 cell). Framework is never "celeris". Every column carries PROBATORIUM_CELERIS_SF_COLUMN=<its name> beside its arm's environment.

import "fmt"

// J1Arm is one arm's module, celeris pin and build tags.
type J1Arm struct {
	Dir  string
	Pin  string
	Tags []string
}

const (
	j1PinX     = "v1.5.12-0.20261208060219-ed45d14e7d44"
	j1PinBase  = "v1.5.12-0.20261208024131-f821e8c66ec3"
	j1PinC2    = "v1.5.12-0.20261208143717-630fb4c2bba6"
	j1PinTwin  = "v1.5.11"
	j1PinDX    = "v1.5.12-0.20261208143653-7bf5415405bd"
	j1PinDBase = "v1.5.12-0.20261208143656-491ce1ad6b08"
	j1Mask     = "0-1+6-11"
)

// J1Arms maps an arm to its module, pin and tags.
var J1Arms = map[string]J1Arm{
	"x":     {Dir: "servers/celeris_j1x", Pin: j1PinX},
	"xp4":   {Dir: "servers/celeris_j1x", Pin: j1PinX},
	"base":  {Dir: "servers/celeris_j1base", Pin: j1PinBase},
	"base2": {Dir: "servers/celeris_j1base2", Pin: j1PinBase},
	"c2":    {Dir: "servers/celeris_j1c2", Pin: j1PinC2},
	"twin":  {Dir: "servers/celeris_j1twin", Pin: j1PinTwin},
	"dx":    {Dir: "servers/celeris_j1dx", Pin: j1PinDX, Tags: []string{"lpcause"}},
	"dbase": {Dir: "servers/celeris_j1dbase", Pin: j1PinDBase, Tags: []string{"lpcause"}},
}

// J1EnvMasked is each arm's environment in the masked msr1 queues (beside the SF column variable).
var J1EnvMasked = map[string]map[string]string{
	"x":     {"PROBATORIUM_SUT_CPUS": j1Mask, "GOMAXPROCS": "8"},
	"dx":    {"PROBATORIUM_SUT_CPUS": j1Mask, "GOMAXPROCS": "8"},
	"xp4":   {"PROBATORIUM_SUT_CPUS": j1Mask, "GOMAXPROCS": "12", "PROBATORIUM_CELERIS_WORKERS": "8"},
	"base":  {"PROBATORIUM_SUT_CPUS": j1Mask, "GOMAXPROCS": "12", "PROBATORIUM_CELERIS_WORKERS": "8"},
	"base2": {"PROBATORIUM_SUT_CPUS": j1Mask, "GOMAXPROCS": "12", "PROBATORIUM_CELERIS_WORKERS": "8"},
	"c2":    {"PROBATORIUM_SUT_CPUS": j1Mask, "GOMAXPROCS": "12", "PROBATORIUM_CELERIS_WORKERS": "8"},
	"dbase": {"PROBATORIUM_SUT_CPUS": j1Mask, "GOMAXPROCS": "12", "PROBATORIUM_CELERIS_WORKERS": "8"},
}

// J1EnvUnmasked is each arm's environment in J1INT: the host's own shape, plus the interrupt map.
var J1EnvUnmasked = map[string]map[string]string{
	"x":     {J1IRQEnv: "1"},
	"xp4":   {J1IRQEnv: "1", "GOMAXPROCS": "16", "PROBATORIUM_CELERIS_WORKERS": "12"},
	"base":  {J1IRQEnv: "1"},
	"base2": {J1IRQEnv: "1"},
	"twin":  {J1IRQEnv: "1"},
}

const (
	// J1DebugStartEnv is the msa2 plan-logging switch (servers/celeris_j1*/debugstart.go).
	J1DebugStartEnv = "PROBATORIUM_CELERIS_DEBUG_START"
	// J1IRQEnv is the interrupt-map switch (servers/celeris_j1*/sutirq.go).
	J1IRQEnv = "PROBATORIUM_SUT_IRQMAP"
)

// J1Col is one column of the lane with the cells its queue runs on it.
type J1Col struct {
	Name   string
	Queue  string // q1, qb, q2, cf, in
	Engine string // epoll, iouring, adaptive
	Part   string // t1, t2, xp, db, dg, cf, ir, lr, l2
	Arm    string
	Base   string // the registered main celeris column it copies
	Env    map[string]string
	Cells  []string // scenarios
}

// The cells of each part.
var (
	J1Q1Table   = []string{"get-simple", "get-json"} // round 3: the masked Q1 rows that J1INT and J1INTLR do not carry
	J1Q2Table   = []string{"driver-pg-read", "get-simple-512c", "get-simple-1024c", "sse-fanout-128", "sse-fanout-1024", "ws-hub-broadcast-128", "ws-hub-broadcast-1024"}
	J1Q2XP4     = []string{"driver-pg-read", "ws-hub-broadcast-128", "ws-hub-broadcast-1024"}
	J1DBCells   = []string{"driver-pg-read", "driver-redis-get", "driver-mc-get"}
	J1DGCells   = []string{"get-simple-1024c"}
	J1CONFCells = []string{"get-simple", "ws-echo", "driver-redis-get", "sse-fanout-1024", "get-simple-1024c"}
	J1IRCells   = []string{"get-simple-512c", "get-simple-1024c"}
	J1LRCells   = []string{"driver-mc-get", "driver-redis-get", "ws-echo"} // + get-json-h2 on the l2 sibling
)

// J1Engines are the table's engines in run order.
var J1Engines = []string{"epoll", "iouring", "adaptive"}

// J1TableRows are the masked table's arm orders per engine (round 2: twin left out of the masked queues, c2 not on adaptive). Hand-built so
// that on epoll and io_uring every arm sits in a different position and over the three engines no arm follows the same arm twice
// (TestJ1Rotation).
var J1TableRows = [3][]string{
	{"x", "base", "xp4", "base2", "c2"},
	{"c2", "base2", "x", "xp4", "base"},
	{"base", "base2", "xp4", "x"},
}

// J1Q1Rows are J1Q1's arm orders per engine (round 3: no xp4; c2 not on adaptive): on epoll and io_uring every arm in a different
// position, and over the three engines no arm follows the same arm twice (TestJ1Rotation).
var J1Q1Rows = [3][]string{
	{"x", "base", "base2", "c2"},
	{"base", "c2", "x", "base2"},
	{"base2", "base", "x"},
}

// J1TableOrder is the arm order of the masked table block of engine index ei.
func J1TableOrder(ei int) []string { return J1TableRows[ei] }

// J1DBOrder is (B)'s arm order.
var J1DBOrder = []string{"x", "base", "c2", "base2"}

// J1DGOrder is (D)'s diag pair over four windows (each arm leads twice).
var J1DGOrder = []string{"dx", "dbase", "dbase", "dx", "dx", "dbase", "dbase", "dx"}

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

// J1INTArms are the interrupt cell's arms (window w, position p runs J1INTArms[(p+w)%5]); J1LRArms the loss rows' (window w, position p
// runs J1LRArms[(p+w)%3]).
var (
	J1INTArms = [5]string{"x", "base", "xp4", "base2", "twin"}
	J1LRArms  = [3]string{"x", "base", "xp4"}
)

func j1Env(src map[string]map[string]string, arm string) map[string]string {
	e := map[string]string{}
	for k, v := range src[arm] {
		e[k] = v
	}
	return e
}

// J1Plan is every column of the lane, per queue in run order.
func J1Plan() map[string][]J1Col {
	plan := map[string][]J1Col{}
	add := func(q, e, part, arm string, env map[string]string, cells []string) {
		base := "celeris-" + e + "-h1-async"
		if part == "t2" || part == "l2" {
			base = "celeris-" + e + "-auto+upg-async"
		}
		plan[q] = append(plan[q], J1Col{Name: fmt.Sprintf("pj1%s-%03d-%s-%s-%s", q, len(plan[q])+1, e, part, arm), Queue: q, Engine: e,
			Part: part, Arm: arm, Base: base, Env: env, Cells: cells})
	}
	masked := func(arm string) map[string]string { return j1Env(J1EnvMasked, arm) }
	// ROUND 3: J1Q1 keeps only get-simple and get-json (masked). Its masked mc, redis, ws-echo and get-json-h2 columns and its XP4 columns
	// came out: they only repeated the owner's loss rows, which J1INT (epoll) and J1INTLR (io_uring, adaptive) carry unmasked with X, BASE, XP4.
	for ei, e := range J1Engines {
		for _, arm := range J1Q1Rows[ei] {
			add("q1", e, "t1", arm, masked(arm), J1Q1Table)
		}
	}
	for _, arm := range J1DBOrder {
		add("qb", "epoll", "db", arm, masked(arm), J1DBCells)
	}
	for ei, e := range J1Engines {
		for _, arm := range J1TableOrder(ei) {
			if arm == "xp4" {
				add("q2", e, "xp", arm, masked(arm), J1Q2XP4)
				continue
			}
			add("q2", e, "t1", arm, masked(arm), J1Q2Table)
		}
	}
	for _, arm := range J1DGOrder {
		add("q2", "epoll", "dg", arm, masked(arm), J1DGCells)
	}
	debugged := map[string]bool{}
	for ei, e := range []string{"epoll", "iouring"} {
		for _, arm := range J1CONFOrder(ei) {
			env := map[string]string{}
			if (arm == "x" || arm == "base") && !debugged[arm] {
				debugged[arm] = true
				env[J1DebugStartEnv] = "1"
			}
			add("cf", e, "cf", arm, env, J1CONFCells)
		}
	}
	unmasked := func(arm string) map[string]string { return j1Env(J1EnvUnmasked, arm) }
	for w := 0; w < 3; w++ {
		for p := 0; p < 3; p++ {
			arm := J1LRArms[(p+w)%3]
			add("in", "epoll", "lr", arm, unmasked(arm), J1LRCells)
			add("in", "epoll", "l2", arm, unmasked(arm), []string{"get-json-h2"})
		}
		for _, e := range []string{"epoll", "iouring"} {
			for _, cell := range J1IRCells {
				for p := 0; p < 5; p++ {
					arm := J1INTArms[(p+w)%5]
					add("in", e, "ir", arm, unmasked(arm), []string{cell})
				}
			}
		}
	}
	// J1INTLR: the owner's first table's loss rows on io_uring and adaptive, unmasked as LPMATRIX measured them (the epoll rows are in J1INT)
	for w := 0; w < 3; w++ {
		for _, e := range []string{"iouring", "adaptive"} {
			for p := 0; p < 3; p++ {
				arm := J1LRArms[(p+w)%3]
				add("il", e, "lr", arm, unmasked(arm), J1LRCells)
				add("il", e, "l2", arm, unmasked(arm), []string{"get-json-h2"})
			}
		}
	}
	return plan
}

// J1Queues are the queues in J1Plan, in a fixed order.
var J1Queues = []string{"q1", "qb", "q2", "cf", "in", "il"}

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
	r.Bin = GoBinary{ModuleDir: a.Dir, BuildTags: a.Tags}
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
	plan := J1Plan()
	for _, q := range J1Queues {
		for _, c := range plan[q] {
			j1Register(c)
		}
	}
}
