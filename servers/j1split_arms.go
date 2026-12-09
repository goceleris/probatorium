package servers

// Job 1's SPLIT run (9 Dec 2026; bot msg_9d9abc08c4ee; addendum CUT/J1CTLSPLIT/J1CTLSPLIT-ADDENDUM-20261209.md); throwaway branch
// ab/job1split-20261209 = ab/job1ctl-20261209 plus this file and its test. Not for merge.
//
// Question (the bot's): is #1581's loss on the owner's loss rows the four loops on the little CPUs, or the code? Arms, all unmasked as the J1INT loss rows:
//
//	base  celeris f821e8c6, servers/celeris_j1base: 12 Ps, default loops (8 on the big CPUs)
//	x     celeris ed45d14e (#1581), servers/celeris_j1x: 12 Ps, default loops (12, on CPUs 0-11)
//	xw8   the SAME BINARY as x (servers/celeris_j1x), PROBATORIUM_CELERIS_WORKERS=8 (servers/celeris_j1x/workers_env.go: Config.Workers = 8),
//	      GOMAXPROCS unset (12), so eight loops that by x's fastest-first order sit on the fast CPUs, where base's sit
//
// Cells driver-mc-get, driver-redis-get, ws-echo in ONE column (as J1INT's lr part), epoll only (the length rule: both engines would be over
// 50 minutes), three windows outermost. Every column carries PROBATORIUM_SUT_IRQMAP=1, no mask, no GOMAXPROCS. Columns
// pj1sp-<seq>-<engine>-<part>-<arm>; the sorted name is the run order.

import (
	"fmt"
	"strings"
)

// J1SPArms are the arm keys in J1SPRows' index order.
var J1SPArms = [3]string{"base", "x", "xw8"}

// J1SPRows: the cyclic Latin square of three orderings: every window holds the three arms, every position three different arms over the
// windows. With three arms and three windows "no arm follows the same arm twice" cannot hold beside that (each of the three ordered pairs
// base>x, x>xw8, xw8>base occurs twice and the reverse pairs never; checked in TestJ1SPRotation).
var J1SPRows = [3][3]int{{0, 1, 2}, {1, 2, 0}, {2, 0, 1}}

// J1SPEngines are the engines run (epoll only: 3 arms x 3 windows x 3 cells x 2 engines would be 54 cell-columns, over 50 minutes).
var J1SPEngines = []string{"epoll"}

// J1SPCells are the cells of every column.
var J1SPCells = []string{"driver-mc-get", "driver-redis-get", "ws-echo"}

const (
	J1SPLabel  = "J1CTLSPLITarm64-r1"
	J1SPRef    = "ab/job1split-20261209"
	J1SPTarget = "msr1"
	// J1SPWindows is the number of interleaved windows.
	J1SPWindows = 3
)

// J1SPArm maps an arm key to the module, pin and tags it runs: xw8 is the x binary.
func J1SPArm(arm string) J1Arm {
	if arm == "xw8" {
		return J1Arms["x"]
	}
	return J1Arms[arm]
}

// J1SPEnv is arm's environment (beside the SF column variable): the J1INT shape (interrupt map on), xw8 with eight workers.
func J1SPEnv(arm string) map[string]string {
	e := map[string]string{J1IRQEnv: "1"}
	if arm == "xw8" {
		e["PROBATORIUM_CELERIS_WORKERS"] = "8"
	}
	return e
}

// J1SPPlan is every column of the split run in run order.
func J1SPPlan() []J1Col {
	var plan []J1Col
	for w := 0; w < J1SPWindows; w++ {
		for _, e := range J1SPEngines {
			for _, ai := range J1SPRows[w] {
				arm := J1SPArms[ai]
				plan = append(plan, J1Col{Name: fmt.Sprintf("pj1sp-%03d-%s-lr-%s", len(plan)+1, e, arm), Queue: "sp", Engine: e, Part: "lr", Arm: arm,
					Base: "celeris-" + e + "-h1-async", Env: J1SPEnv(arm), Cells: J1SPCells})
			}
		}
	}
	return plan
}

// J1SPQueueLine is the queue's one line, as gen-j1split-queue.py writes it (with the trailing newline).
func J1SPQueueLine() string {
	var cells []string
	mods := map[string]bool{}
	for _, c := range J1SPPlan() {
		for _, s := range c.Cells {
			cells = append(cells, s+"/"+c.Name)
		}
		mods["celeris_"+strings.TrimPrefix(J1SPArm(c.Arm).Dir, "servers/celeris_")] = true
	}
	var m []string
	for _, k := range []string{"celeris_j1base", "celeris_j1x"} {
		if mods[k] {
			m = append(m, k)
		}
	}
	return J1SPLabel + "\t" + J1SPRef + "\tbenchmark-tier.yml\t-f profile=fast -f target=" + J1SPTarget +
		" -f baseline=false -f competitors=all -f deploy_competitors=" + strings.Join(m, ",") + " -f publish=false -f cells=" + strings.Join(cells, ",") + "\n"
}

func j1spRegister(c J1Col) {
	base, ok := Registry[c.Base]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("j1split arms: " + c.Base + " is not a registered main celeris column")
	}
	a := J1SPArm(c.Arm)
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
		panic("j1split arms: duplicate column " + c.Name)
	}
	Registry[c.Name] = r
}

func init() {
	for _, c := range J1SPPlan() {
		j1spRegister(c)
	}
}
