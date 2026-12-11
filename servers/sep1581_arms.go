package servers

// SEP1581: the separating run for #1581's loss (11 Dec 2026; bot msg_a42a703fdc8a; addendum CUT/SEP1581-20261211/
// SEP1581-ADDENDUM-20261211.md); throwaway branch ab/sep1581-20261211 = ab/job1split-20261209 plus this file, its test and
// servers/celeris_j1x/sepplan*.go. Not for merge.
//
// Question: J1CTLSPLIT showed the whole loss is the four extra loops. Is it that they take the free Go processors, or that they sit on
// the four slow cores (msr1 CPUs 2-5)? Arms, all as the J1INT loss rows (interrupt map on, no process mask):
//
//	base   celeris f821e8c6 ("main": #1581's tree without #1581), servers/celeris_j1base: GOMAXPROCS 12, 8 loops on 0-1,6-11
//	x      celeris ed45d14e (#1581), servers/celeris_j1x: GOMAXPROCS 12, 12 loops on 0-11
//	xp4    the x binary, GOMAXPROCS 16, Workers 12: 12 loops on 0-11, four Ps free (the gate's XP4 environment)
//	x8mix  the x binary, GOMAXPROCS 12, Workers 8, PROBATORIUM_SEP_PLAN_CPUS=0-5+10-11 (celeris_j1x/sepplan.go: only the thread that
//	       plans the loops is masked): 8 loops on the four slow CPUs 2-5 and the fast CPUs 0,1,10,11, four Ps free
//
// Cells driver-mc-get, driver-redis-get, ws-echo in ONE column, epoll only (both engines would be 144 cell-columns), six windows
// outermost. Columns psep-<seq>-<engine>-lr-<arm>; the sorted name is the run order.

import (
	"fmt"
	"strings"
)

// SepArms are the arm keys in SepRows' index order.
var SepArms = [4]string{"base", "x", "xp4", "x8mix"}

// SepRows is the arm order of each of the six windows: three orders and their three reverses, so each arm runs before each other arm in
// exactly three windows and all four have the same mean slot; each arm takes each position once or twice, and no arm runs twice in a
// row, window boundaries included (TestSepRotation).
var SepRows = [6][4]int{
	{0, 1, 2, 3},
	{0, 2, 3, 1},
	{3, 2, 1, 0},
	{2, 1, 0, 3},
	{1, 3, 2, 0},
	{3, 0, 1, 2},
}

// SepEngines are the engines run.
var SepEngines = []string{"epoll"}

// SepCells are the cells of every column.
var SepCells = []string{"driver-mc-get", "driver-redis-get", "ws-echo"}

const (
	SepLabel  = "SEP1581arm64-r1"
	SepRef    = "ab/sep1581-20261211"
	SepTarget = "msr1"
	// SepPlanEnvName is celeris_j1x/sepplan.go's switch; SepPlanCPUs the CPUs x8mix plans its loops on.
	SepPlanEnvName = "PROBATORIUM_SEP_PLAN_CPUS"
	SepPlanCPUs    = "0-5+10-11"
)

// SepArm maps an arm key to the module and pin it runs: x, xp4 and x8mix are one binary.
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
	case "x8mix":
		e["GOMAXPROCS"] = "12"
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
				plan = append(plan, J1Col{Name: fmt.Sprintf("psep-%03d-%s-lr-%s", len(plan)+1, e, arm), Queue: "sep", Engine: e, Part: "lr", Arm: arm,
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
