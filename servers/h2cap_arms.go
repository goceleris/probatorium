package servers

// H2CAP: the HTTP/2 all-streams stall capture of celeris#1688 (11 Dec 2026); throwaway branch ab/h2cap-20261211 = ab/job1cap-20261209
// (2ccb1b96) plus the module servers/celeris_j1xpc, this file, its test and the harness changes. Not for merge.
// Design: CUT/H2-STALL-CAPTURE-20261211/DESIGN.md. The declared reading: READING-H2CAP-20261211.md in the same folder.
//
// Module servers/celeris_j1xpc = servers/celeris_j1x (celeris ed45d14e, #1581) plus the stallcap files; server.go changed only in
// lines that name stallcap. Cell get-json-h2 on the epoll auto+upg-async sibling, unmasked, interrupt map on (J1CTLH2CAP's shape),
// one cell per column, so a window is one fresh server process.
//
//	xpc  C  capture: shared page, stamp, flight recorder, and the root helper with perf record and perf stat
//	xpt  T  twin: the same binary, no capture
//	xpa  P  asynchronous preemption off, no capture
//
// All three run GODEBUG=gctrace=1. Order of the full run: C 20, T 14, P 10, interleaved: T never twice in a row, P never twice in a
// row, C at most twice in a row. The smoke is C, T, C. The first two capture columns of each run also take the control trace dump.

import (
	"fmt"
	"strings"
)

const (
	H2CapLabel      = "H2CAParm64-r1"
	H2CapSmokeLabel = "H2CAPsmoke"
	H2CapRef        = "ab/h2cap-20261211"
	H2CapTarget     = "msr1"
	H2CapSampler    = "0.05"
	H2CapModule     = "celeris_j1xpc"
	H2CapCell       = "get-json-h2"
	H2CapBase       = "celeris-epoll-auto+upg-async"
	// H2CapFRMB is the flight recorder's MaxBytes in MiB. The design says to set it from the smoke's control dump so that the window
	// holds at least 15 s: a one-line change here (the head moves; the queue files do not change).
	H2CapFRMB = "64"

	H2CapEnv         = "PROBATORIUM_STALLCAP"
	H2CapFRMBEnv     = "PROBATORIUM_STALLCAP_FR_MB"
	H2CapCtlTraceEnv = "PROBATORIUM_STALLCAP_CONTROL_TRACE"

	H2CapC = "xpc"
	H2CapT = "xpt"
	H2CapP = "xpa"

	// H2CapOrder is the full run's order, written out: C = xpc, T = xpt, P = xpa.
	H2CapOrder      = "CTPCTCPCTCTPCTCPCTCPTCCTPCTCPCTCTPCTCPCTCPTC"
	H2CapSmokeOrder = "CTC"
)

// H2CapCol is one column.
type H2CapCol struct {
	Name, Arm string
	Env       map[string]string
}

func h2capPlan(prefix, order string) []H2CapCol {
	var plan []H2CapCol
	captures := 0
	for i, r := range order {
		arm := map[rune]string{'C': H2CapC, 'T': H2CapT, 'P': H2CapP}[r]
		if arm == "" {
			panic("h2cap arms: bad order letter " + string(r))
		}
		env := map[string]string{J1IRQEnv: "1", "GODEBUG": "gctrace=1"}
		switch arm {
		case H2CapC:
			captures++
			env[H2CapEnv] = "1"
			env[H2CapFRMBEnv] = H2CapFRMB
			if captures <= 2 {
				env[H2CapCtlTraceEnv] = "1"
			}
		case H2CapP:
			env["GODEBUG"] = "asyncpreemptoff=1,gctrace=1"
		}
		plan = append(plan, H2CapCol{Name: fmt.Sprintf("%s-%03d-epoll-l2-%s", prefix, i+1, arm), Arm: arm, Env: env})
	}
	return plan
}

// H2CapPlan is the full run's columns in run order; the sorted name is the run order.
func H2CapPlan() []H2CapCol { return h2capPlan("ph2c", H2CapOrder) }

// H2CapSmokePlan is the smoke: capture, twin, capture.
func H2CapSmokePlan() []H2CapCol { return h2capPlan("ph2cs", H2CapSmokeOrder) }

func h2capLine(label string, plan []H2CapCol) string {
	cells := make([]string, len(plan))
	for i, c := range plan {
		cells[i] = H2CapCell + "/" + c.Name
	}
	return label + "\t" + H2CapRef + "\tbenchmark-tier.yml\t-f profile=fast -f target=" + H2CapTarget +
		" -f baseline=false -f competitors=all -f deploy_competitors=" + H2CapModule + " -f publish=false -f sampler_interval=" + H2CapSampler +
		" -f cells=" + strings.Join(cells, ",") + "\n"
}

// H2CapQueueLine is the full queue's one line, with the trailing newline.
func H2CapQueueLine() string { return h2capLine(H2CapLabel, H2CapPlan()) }

// H2CapSmokeQueueLine is the smoke queue's one line.
func H2CapSmokeQueueLine() string { return h2capLine(H2CapSmokeLabel, H2CapSmokePlan()) }

func h2capRegister(c H2CapCol) {
	base, ok := Registry[H2CapBase]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("h2cap arms: " + H2CapBase + " is not a registered main celeris column")
	}
	r := base
	r.Name = c.Name
	r.Framework = "celeris-h2cap-" + c.Arm
	r.FrameworkVersion = j1PinX
	r.Bin = GoBinary{ModuleDir: "servers/" + H2CapModule}
	env := map[string]string{SFColumnEnv: c.Name}
	for k, v := range c.Env {
		env[k] = v
	}
	r.SUTEnv = env
	if _, dup := Registry[c.Name]; dup {
		panic("h2cap arms: duplicate column " + c.Name)
	}
	Registry[c.Name] = r
}

func init() {
	for _, c := range append(H2CapPlan(), H2CapSmokePlan()...) {
		h2capRegister(c)
	}
}
