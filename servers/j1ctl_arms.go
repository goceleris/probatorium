package servers

// Job 1's CONTROL RUN (9 Dec 2026; bot msg_ce0166762fb5 (a) and msg_265ead51498f; addendum CUT/J1CTL/J1CTL-ADDENDUM-20261209.md); throwaway branch
// ab/job1ctl-20261209 = the Job 1 gate lane head (ab/job1gate-r2-ed45d14e-20261208, 31af76f7) plus this file and its test. Not for merge.
//
// #1581 failed Job 1's gate: ws-echo, driver-mc-get and driver-redis-get lose 10 to 16 % against BASE on arm64 msr1 in J1INT and J1INTLR, with no
// twin, no placement control and no v1.5.11 arm on those rows; the three get-simple cells of J1Q1 sit at the band edge on one window; the HTTP/2
// cell had an all-streams stall in one window. This run measures the SIZE of that loss against main (BASE) and against v1.5.11, with the
// controls the gate rows lacked. It is not a new pass or fail: #1581 has failed its gate and this run cannot pass it.
//
// Arms (every module is the gate lane's own; nothing new is built):
//
//	x      celeris ed45d14e (#1581), servers/celeris_j1x                 the CANDIDATE
//	base   celeris f821e8c6, servers/celeris_j1base                       MAIN, the baseline
//	base2  f821e8c6 again, servers/celeris_j1base2                        MAIN's TWIN (the A/A pair, the band's source)
//	c2     f821e8c6 + internal/engine/aa_noop.go, servers/celeris_j1c2    the PLACEMENT CONTROL
//	v1511  v1.5.11, servers/celeris_j1twin                                the release; the gate's own v1.5.11 module (J1INT ran it), so this run's
//	       binary is the gate's twin binary: no new module was needed. Arm key v1511 only to keep "twin" (= base2 in the lead's words) apart.
//
// Parts (each column is ONE arm on ONE engine; a block is the five arms of one (engine, part); a window is all blocks once):
//
//	lr  UNMASKED msr1, the owner's loss rows driver-mc-get, driver-redis-get, ws-echo (J1INT/J1INTLR shape: no mask, databases unpinned,
//	    PROBATORIUM_SUT_IRQMAP=1 on every arm); engines epoll and io_uring
//	l2  UNMASKED, the HTTP/2 cell get-json-h2 on the auto+upg-async sibling (J1INT/J1INTLR's l2 shape); engines epoll and io_uring
//	gs  MASKED msr1 (PROBATORIUM_SUT_CPUS=0-1+6-11, J1Q1's shape: x GOMAXPROCS 8, base/base2/c2 GOMAXPROCS 12 + Workers 8), the cell get-simple
//	    alone in its column, engines epoll, io_uring, adaptive. v1.5.11 cannot hold the mask: it starts GOMAXPROCS loops and pins loop i to CPU
//	    i mod NumCPU, so it gets the mask beside GOMAXPROCS 12 (round 1's twin) and its loops sit on 0-11 (SUTKNOB logs bad > 0 for it).
//
// Windows: three, outermost, so they interleave over the whole run. Block b of window w orders the five arms by J1CTLRows[(w+b)%3]: every
// window holds the five arms, every position holds three different arms over the windows, and no arm follows the same arm twice in a block.
// Column names pj1ct-<seq>-<engine>-<part>-<arm>: the sorted name is the run order. Every column carries PROBATORIUM_CELERIS_SF_COLUMN.

import "fmt"

// J1CTLArms are the arm keys in J1CTLRows' index order.
var J1CTLArms = [5]string{"x", "base", "v1511", "base2", "c2"}

// J1CTLRows are three orderings of J1CTLArms (indices): see the header.
var J1CTLRows = [3][5]int{{0, 1, 2, 3, 4}, {1, 3, 0, 4, 2}, {2, 4, 1, 0, 3}}

// J1CTLLabel, J1CTLRef and J1CTLTarget name the queue.
const (
	J1CTLLabel  = "J1CTLarm64-r1"
	J1CTLRef    = "ab/job1ctl-20261209"
	J1CTLTarget = "msr1"
)

// J1CTLArm maps an arm key to the module, pin and tags it runs (the gate lane's own).
func J1CTLArm(arm string) J1Arm {
	if arm == "v1511" {
		return J1Arms["twin"]
	}
	return J1Arms[arm]
}

// The cells of each part.
var (
	J1CTLLRCells = []string{"driver-mc-get", "driver-redis-get", "ws-echo"}
	J1CTLL2Cells = []string{"get-json-h2"}
	J1CTLGSCells = []string{"get-simple"}
)

// J1CTLBlock is one (engine, part) of a window.
type J1CTLBlock struct {
	Engine string
	Part   string
	Cells  []string
}

// J1CTLBlocks are the blocks of one window, in run order: epoll, then io_uring, then adaptive (get-simple only).
var J1CTLBlocks = []J1CTLBlock{
	{"epoll", "lr", J1CTLLRCells}, {"epoll", "l2", J1CTLL2Cells}, {"epoll", "gs", J1CTLGSCells},
	{"iouring", "lr", J1CTLLRCells}, {"iouring", "l2", J1CTLL2Cells}, {"iouring", "gs", J1CTLGSCells},
	{"adaptive", "gs", J1CTLGSCells},
}

// J1CTLWindows is the number of interleaved windows.
const J1CTLWindows = 3

// J1CTLEnv is arm's environment in a part (beside the SF column variable): lr and l2 are unmasked with the interrupt map on, gs is masked.
func J1CTLEnv(part, arm string) map[string]string {
	if part == "gs" {
		if arm == "v1511" {
			return map[string]string{"PROBATORIUM_SUT_CPUS": j1Mask, "GOMAXPROCS": "12"}
		}
		return j1Env(J1EnvMasked, arm)
	}
	if arm == "v1511" {
		return j1Env(J1EnvUnmasked, "twin")
	}
	if arm == "c2" { // J1EnvUnmasked has no c2: the same shape as base
		return map[string]string{J1IRQEnv: "1"}
	}
	return j1Env(J1EnvUnmasked, arm)
}

// J1CTLPlan is every column of the control run in run order.
func J1CTLPlan() []J1Col {
	var plan []J1Col
	for w := 0; w < J1CTLWindows; w++ {
		for b, blk := range J1CTLBlocks {
			row := J1CTLRows[(w+b)%3]
			for _, ai := range row {
				arm := J1CTLArms[ai]
				base := "celeris-" + blk.Engine + "-h1-async"
				if blk.Part == "l2" {
					base = "celeris-" + blk.Engine + "-auto+upg-async"
				}
				plan = append(plan, J1Col{Name: fmt.Sprintf("pj1ct-%03d-%s-%s-%s", len(plan)+1, blk.Engine, blk.Part, arm), Queue: "ct",
					Engine: blk.Engine, Part: blk.Part, Arm: arm, Base: base, Env: J1CTLEnv(blk.Part, arm), Cells: blk.Cells})
			}
		}
	}
	return plan
}

func j1ctlRegister(c J1Col) {
	base, ok := Registry[c.Base]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("j1ctl arms: " + c.Base + " is not a registered main celeris column")
	}
	a := J1CTLArm(c.Arm)
	if a.Dir == "" {
		panic("j1ctl arms: unknown arm " + c.Arm)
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
		panic("j1ctl arms: duplicate column " + c.Name)
	}
	Registry[c.Name] = r
}

func init() {
	for _, c := range J1CTLPlan() {
		j1ctlRegister(c)
	}
}
