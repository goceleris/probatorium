package servers

// Job 1's HTTP/2 STALL CAPTURE run (J1CTLH2CAP; 9 Dec 2026; bot msg_9d9abc08c4ee (2); addendum CUT/J1CTLH2CAP/J1CTLH2CAP-ADDENDUM-20261209.md);
// throwaway branch ab/job1cap-20261209 = ab/job1split-20261209 (= ab/job1ctl-20261209 plus the split lane's file) plus this file, its test and the
// module servers/celeris_j1xcap. Not for merge.
//
// Question (the bot's): in the Job 1 gate the HTTP/2 cell (get-json-h2: 32 connections x 4 streams = 128 requests) had four windows in which every
// stream stopped together, with the process burning exactly two CPUs (one little CPU in a system-call spin, one big CPU in a user-mode spin) and every
// other CPU idle. "A stall of seconds with two CPUs spinning is a defect until shown otherwise, and it may not belong to #1581 at all." This run
// captures such a stall from INSIDE the process when it happens: a watchdog in the bench server (servers/celeris_j1xcap/stallwatch.go) writes, once per
// event and at most three times per process, a full goroutine dump and the per-thread state, and one line to server.log. No sizing, no ratio, no baseline.
//
// One arm, xcap: celeris ed45d14e (#1581, the SAME pin as arm x), module servers/celeris_j1xcap = servers/celeris_j1x plus the watchdog (every other
// file byte-identical; TestJ1CAPModule). Cell get-json-h2 on the auto+upg-async sibling, UNMASKED, interrupt map on, as J1CTL's l2 part, epoll and
// io_uring, alternating column by column. Each column is a fresh server process running the cell once, so a "window" of the watchdog is one column.
// Columns pj1cp-<seq>-<engine>-l2-xcap; the sorted name is the run order.

import "fmt"

// J1CapArms is the arm table of this lane: one arm.
var J1CapArms = map[string]J1Arm{
	"xcap": {Dir: "servers/celeris_j1xcap", Pin: j1PinX},
}

const (
	J1CapLabel  = "J1CTLH2CAParm64-r1"
	J1CapRef    = "ab/job1cap-20261209"
	J1CapTarget = "msr1"
	// J1CapColumns is the number of columns: (60 min - 13 min run overhead incl. deploy) / 1.156 min per cell-column = 40.7; 40, 20 per engine.
	J1CapColumns = 40
	// J1CapSampler is the host sampler's cadence (workflow input sampler_interval; the dispatcher accepts the word since 22:29Z).
	J1CapSampler = "0.05"
)

// J1CapEngines alternate, column by column.
var J1CapEngines = [2]string{"epoll", "iouring"}

// J1CapCells is the one cell of every column.
var J1CapCells = []string{"get-json-h2"}

// J1CapPlan is every column in run order.
func J1CapPlan() []J1Col {
	var plan []J1Col
	for i := 0; i < J1CapColumns; i++ {
		e := J1CapEngines[i%2]
		plan = append(plan, J1Col{Name: fmt.Sprintf("pj1cp-%03d-%s-l2-xcap", i+1, e), Queue: "cp", Engine: e, Part: "l2", Arm: "xcap",
			Base: "celeris-" + e + "-auto+upg-async", Env: map[string]string{J1IRQEnv: "1"}, Cells: J1CapCells})
	}
	return plan
}

// J1CapQueueLine is the queue's one line, as gen-j1cap-queue.py writes it (with the trailing newline).
func J1CapQueueLine() string {
	var cells string
	for i, c := range J1CapPlan() {
		if i > 0 {
			cells += ","
		}
		cells += c.Cells[0] + "/" + c.Name
	}
	return J1CapLabel + "\t" + J1CapRef + "\tbenchmark-tier.yml\t-f profile=fast -f target=" + J1CapTarget +
		" -f baseline=false -f competitors=all -f deploy_competitors=celeris_j1xcap -f publish=false -f sampler_interval=" + J1CapSampler + " -f cells=" + cells + "\n"
}

func j1capRegister(c J1Col) {
	base, ok := Registry[c.Base]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("j1cap arms: " + c.Base + " is not a registered main celeris column")
	}
	a, ok := J1CapArms[c.Arm]
	if !ok {
		panic("j1cap arms: unknown arm " + c.Arm)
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
		panic("j1cap arms: duplicate column " + c.Name)
	}
	Registry[c.Name] = r
}

func init() {
	for _, c := range J1CapPlan() {
		j1capRegister(c)
	}
}
