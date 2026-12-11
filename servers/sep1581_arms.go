package servers

// SEP1581: the separating run for #1581's loss (11 Dec 2026; bot msg_a42a703fdc8a, then msg_d1e476115b88 and msg_8c3c3ffc102b: five
// arms, six windows; addendum CUT/SEP1581-20261211/SEP1581-R2-ADDENDUM-20261211.md); throwaway branch ab/sep1581-20261211 =
// ab/job1split-20261209 plus this file, its test and servers/celeris_j1x/sepplan*.go. Not for merge.
//
// Question: J1CTLSPLIT showed the whole loss is the four extra loops. Is it the loops on the four slow cores (msr1 CPUs 2-5), the free
// Go processors, or the free CPUs (cores no loop holds)? Arms, all as the J1INT loss rows (interrupt map on, no process mask):
//
//	base     (1) celeris f821e8c6 ("main": #1581's tree without #1581), servers/celeris_j1base: GOMAXPROCS 12, 8 loops on 0-1,6-11
//	x        (2) celeris ed45d14e (#1581), servers/celeris_j1x: GOMAXPROCS 12, 12 loops on 0-11
//	xp4      (3) the x binary, GOMAXPROCS 16, Workers 12: 12 loops on 0-11 (the gate's XP4 environment)
//	x8mixg12 (4) the x binary, GOMAXPROCS 12, Workers 8, PROBATORIUM_SEP_PLAN_CPUS=0-5+10-11 (celeris_j1x/sepplan.go: only the thread
//	             that plans the loops is masked): 8 loops on the four slow CPUs 2-5 and the fast CPUs 0,1,10,11
//	x8mixg8  (5) the same as (4) at GOMAXPROCS 8
//
// Cells driver-mc-get, driver-redis-get, ws-echo in ONE column, epoll only, six windows outermost. Columns
// psep2-<seq>-<engine>-lr-<arm>; the sorted name is the run order.

import (
	"fmt"
	"strings"
)

// SepArms are the arm keys in SepRows' index order: the order's arms (1) to (5).
var SepArms = [5]string{"base", "x", "xp4", "x8mixg12", "x8mixg8"}

// SepRows is the arm order of each of the six windows: each arm runs before each other arm in exactly three windows (so all five have
// the same mean slot), no arm runs twice in a row (window boundaries included) and no arm takes a position more than twice
// (TestSepRotation). With that pair balance, five arms cannot all take all five positions: (4) and (5) never run third.
var SepRows = [6][5]int{
	{0, 1, 2, 3, 4},
	{1, 3, 0, 4, 2},
	{4, 0, 2, 3, 1},
	{4, 3, 1, 2, 0},
	{3, 2, 1, 0, 4},
	{2, 4, 0, 1, 3},
}

// SepEngines are the engines run.
var SepEngines = []string{"epoll"}

// SepCells are the cells of every column.
var SepCells = []string{"driver-mc-get", "driver-redis-get", "ws-echo"}

const (
	SepLabel  = "SEP1581arm64-r2"
	SepRef    = "ab/sep1581-20261211"
	SepTarget = "msr1"
	// SepPlanEnvName is celeris_j1x/sepplan.go's switch; SepPlanCPUs the CPUs arms (4) and (5) plan their loops on.
	SepPlanEnvName = "PROBATORIUM_SEP_PLAN_CPUS"
	SepPlanCPUs    = "0-5+10-11"
)

// SepArm maps an arm key to the module and pin it runs: every arm but base is the one x binary.
func SepArm(arm string) J1Arm {
	if arm == "base" {
		return J1Arms["base"]
	}
	return J1Arms["x"]
}

// SepEnv is arm's environment (beside the SF column variable).
func SepEnv(arm string) map[string]string {
	e := map[string]string{J1IRQEnv: "1"}
	switch arm {
	case "xp4":
		e["GOMAXPROCS"] = "16"
		e["PROBATORIUM_CELERIS_WORKERS"] = "12"
	case "x8mixg12", "x8mixg8":
		e["GOMAXPROCS"] = "12"
		if arm == "x8mixg8" {
			e["GOMAXPROCS"] = "8"
		}
		e["PROBATORIUM_CELERIS_WORKERS"] = "8"
		e[SepPlanEnvName] = SepPlanCPUs
	}
	return e
}

// SepPlan is every column of the run in run order.
func SepPlan() []J1Col {
	var plan []J1Col
	for _, row := range SepRows {
		for _, e := range SepEngines {
			for _, ai := range row {
				arm := SepArms[ai]
				plan = append(plan, J1Col{Name: fmt.Sprintf("psep2-%03d-%s-lr-%s", len(plan)+1, e, arm), Queue: "sep", Engine: e, Part: "lr", Arm: arm,
					Base: "celeris-" + e + "-h1-async", Env: SepEnv(arm), Cells: SepCells})
			}
		}
	}
	return plan
}

// SepQueueLine is the queue's one line, as gen-sep1581-queue.py writes it (with the trailing newline).
func SepQueueLine() string {
	var cells []string
	for _, c := range SepPlan() {
		for _, s := range c.Cells {
			cells = append(cells, s+"/"+c.Name)
		}
	}
	return SepLabel + "\t" + SepRef + "\tbenchmark-tier.yml\t-f profile=fast -f target=" + SepTarget +
		" -f baseline=false -f competitors=all -f deploy_competitors=" + strings.Join([]string{"celeris_j1base", "celeris_j1x"}, ",") +
		" -f publish=false -f cells=" + strings.Join(cells, ",") + "\n"
}

func sepRegister(c J1Col) {
	base, ok := Registry[c.Base]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("sep1581 arms: " + c.Base + " is not a registered main celeris column")
	}
	a := SepArm(c.Arm)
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
		panic("sep1581 arms: duplicate column " + c.Name)
	}
	Registry[c.Name] = r
}

func init() {
	for _, c := range SepPlan() {
		sepRegister(c)
	}
}
