package servers

import (
	"fmt"
	"strings"
)

// PROF2 COLUMNS (throwaway lane branch ab/prof2-ws-*, not for merge; evidence CUT/PROF2-LANE-BUILD-20261202.md).
//
// The counters + CPU-profile lane of ws-echo: per loop engine <E>, seven columns of two binaries in ONE run on one host:
//
//	a   A   celeris main X' (f616585154c5, servers/celeris) as it is: Config.SocketBusyPoll 0 (off, the library default)
//	a2  A2  the SAME binary again (the twin: the A/A noise floor of X')
//	v   V   v1.5.11 (servers/celeris_v1511, the frozen baseline module): SO_BUSY_POLL 50 us hardcoded in its engines (no Config field)
//	v2  V2  the SAME v1.5.11 binary again (the twin)
//	ap  Ap  X' WITH a CPU profile of the measured window (column env PROBATORIUM_CELERIS_CPUPROFILE=1, servers/celeris/cpuprofile.go)
//	vp  Vp  v1.5.11 WITH the same profile (the same file, byte for byte, in servers/celeris_v1511)
//	bp  Bp  X' with Config.SocketBusyPoll 50 us (column env PROBATORIUM_CELERIS_BUSY_POLL_US=50, servers/celeris/busypoll_env.go) WITH the same profile
//
// Env per column (nothing else, no GC/Workers variable anywhere): EVERY column carries PROBATORIUM_CELERIS_COUNTERS=1 (the window counters, counters.go: two /proc/self/io,
// getrusage and runtime/metrics snapshots over the profile's window) and PROBATORIUM_CELERIS_PROBE_COLUMN=<its own name> (printed in the probe lines, cross-checked by the
// reader). The plain columns (a a2 v v2) carry exactly those two and so stay a valid pair: four identical envs, identical code. ap vp bp add PROBATORIUM_CELERIS_CPUPROFILE=1;
// bp adds PROBATORIUM_CELERIS_BUSY_POLL_US=50.
//
// Column name: celeris-<E>-zq7s<slot>-<tag>, e.g. celeris-epoll-h1-async-zq7s3-ap. Names() sorts, so the slot digit IS the run order inside the engine's block
// (the z puts the block after the pair head's -v1511-b1 -v1511-b2 -vmain -wgomaxprocs arms, whose contiguity TestScreenArms pins); a queue selects the layout with
// the glob celeris-*-zq7s* (the base columns celeris-<E> and the pair head's arms do not match it and are not run). The 8 x 7 layout is loop-engine columns only; the std engine
// is added OUTSIDE it as three X'-only columns (the std-h1 delta of PROF3, Prof2StdEngine / Prof2StdLayout below).
//
// Layout and its balance (asserted by TestProf2Layout). Seven columns x 8 engines cannot give every column every slot equally often (8 engines, 7 slots), so the table is
// built as four rows and their exact reverses: engines 2k and 2k+1 (in profEngines order) run row R and reverse(R). That gives, EXACTLY:
//   - every column has mean slot 4.0 over the 8 engines (a slot p in a row is slot 8-p in its reverse);
//   - every pair of the seven columns runs in each order in exactly 4 of the 8 engines (21 pairs), the twins included: a before a2 in 4 engines, v before v2 in 4, so A2/A
//     and V2/V are order-balanced too (the PROF lane's twins were always adjacent and in the same order);
//
// and as evenly as that structure allows the slots: no column is in the same slot more than twice, and the only empty cells are three at slot 4 (v, v2, bp never in the
// middle slot; the middle slot is its own mirror image, so it is used twice by each of four columns). Within one engine NO ratio is order-free; over the 8 engines it is
// order-balanced. Median over the engine families is balanced only as far as the rows fall in the families (adaptive: R1 and its reverse; epoll: R2, rev R2, R3; io_uring:
// rev R3, R4, rev R4).
var prof2Engines = [8]string{
	"adaptive-auto+upg-async", "adaptive-h1-async", "epoll-auto+upg-async", "epoll-h1-async",
	"epoll-h1-sync", "iouring-auto+upg-async", "iouring-h1-async", "iouring-h1-sync",
}

// Prof2LayoutName is the layout label inside the column names (celeris-<E>-z<label>s<slot>-<tag>).
const Prof2LayoutName = "q7"

// Prof2Layout: the slot tags of each engine in prof2Engines order (rows 2k+1 are the reverses of rows 2k).
var Prof2Layout = [8][]string{
	{"a2", "v2", "bp", "a", "ap", "vp", "v"}, {"v", "vp", "ap", "a", "bp", "v2", "a2"},
	{"v2", "a2", "a", "ap", "vp", "v", "bp"}, {"bp", "v", "vp", "ap", "a", "a2", "v2"},
	{"a", "bp", "v2", "a2", "v", "ap", "vp"}, {"vp", "ap", "v", "a2", "v2", "bp", "a"},
	{"ap", "bp", "a2", "vp", "v", "a", "v2"}, {"v2", "a", "v", "vp", "a2", "bp", "ap"},
}

// Prof2StdEngine is the std (net/http) engine of the PROF3 std-h1 delta: three X'-only columns celeris-std-h1-zq7s1-a, -zq7s2-ap, -zq7s3-a2 (the same binary and handler as the
// loop engines; no v1.5.11 column: the baseline module has no std-h1 column, servers/baseline_test.go; no bp: busy poll does nothing on the std engine). They are not part of
// Prof2Layout (its balance claims are for the 8 loop engines); the slot order is a, ap, a2.
const Prof2StdEngine = "std-h1"

// Prof2StdLayout is the slot tags of the std columns.
var Prof2StdLayout = []string{"a", "ap", "a2"}

// The column env: Prof2ProfEnv switches the CPU profile (ap vp bp), Prof2CountersEnv the window counters (every column), Prof2ColumnEnv carries the column's own name
// (every column), Prof2BusyPollEnv sets Config.SocketBusyPoll in microseconds (bp only).
const (
	Prof2ProfEnv     = "PROBATORIUM_CELERIS_CPUPROFILE"
	Prof2CountersEnv = "PROBATORIUM_CELERIS_COUNTERS"
	Prof2ColumnEnv   = "PROBATORIUM_CELERIS_PROBE_COLUMN"
	Prof2BusyPollEnv = "PROBATORIUM_CELERIS_BUSY_POLL_US"
)

// Prof2Name is the column name of a slot.
func Prof2Name(engine string, slot int, tag string) string {
	return fmt.Sprintf("celeris-%s-z%ss%d-%s", engine, Prof2LayoutName, slot, tag)
}

// Prof2Kind is the kind of a tag (a, v, ap, vp or bp): the twins a2 and v2 are of kind a and v.
func Prof2Kind(tag string) string { return strings.TrimSuffix(tag, "2") }

// Prof2Env is the column env of a tag in the column called name.
func Prof2Env(tag, name string) map[string]string {
	env := map[string]string{Prof2CountersEnv: "1", Prof2ColumnEnv: name}
	switch tag {
	case "ap", "vp":
		env[Prof2ProfEnv] = "1"
	case "bp":
		env[Prof2ProfEnv] = "1"
		env[Prof2BusyPollEnv] = "50"
	}
	return env
}

func init() {
	for ei, e := range prof2Engines {
		n := "celeris-" + e
		a, ok := Registry[n]
		if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
			panic("prof2 arms: " + n + " is not a registered main celeris engine column")
		}
		for si, tag := range Prof2Layout[ei] {
			c := a
			c.Name = Prof2Name(e, si+1, tag)
			switch Prof2Kind(tag) {
			case "a", "ap", "bp":
			case "v", "vp":
				c.Framework = "celeris-baseline"
				c.FrameworkVersion = BaselineCelerisVersion
				c.Bin = GoBinary{ModuleDir: BaselineModule}
			default:
				panic("prof2 arms: unknown tag " + tag)
			}
			c.SUTEnv = Prof2Env(tag, c.Name)
			if _, dup := Registry[c.Name]; dup {
				panic("prof2 arms: duplicate column " + c.Name)
			}
			Registry[c.Name] = c
		}
	}
	// the std-h1 delta: three X'-only columns cloned from celeris-std-h1, outside the 8-engine layout
	n := "celeris-" + Prof2StdEngine
	a, ok := Registry[n]
	if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
		panic("prof2 arms: " + n + " is not a registered main celeris engine column")
	}
	for si, tag := range Prof2StdLayout {
		c := a
		c.Name = Prof2Name(Prof2StdEngine, si+1, tag)
		switch Prof2Kind(tag) {
		case "a", "ap":
		default:
			panic("prof2 arms: std column tag " + tag + " is not an X' tag")
		}
		c.SUTEnv = Prof2Env(tag, c.Name)
		if _, dup := Registry[c.Name]; dup {
			panic("prof2 arms: duplicate column " + c.Name)
		}
		Registry[c.Name] = c
	}
}
