package servers

import "fmt"

// SSEFAN COLUMNS (throwaway lane branch ab/sf-pair-*, not for merge): the arm64 epoll sse-fanout pair (scratchpad/ssefanout-REPORT.md): main about 4.7 % below v1.5.11 on sse-fanout-1024, and three variants of main
// that each undo one candidate cause, in ONE run on msr1. Six columns of the epoll-h1-async engine, run in this order (Names() sorts, the slot digit is the run order):
//
//	celeris-epoll-h1-async-zsf1-v1511   celeris v1.5.11 (servers/celeris_v1511, the frozen baseline module)
//	celeris-epoll-h1-async-zsf2-main    celeris main (servers/celeris, pinned at the head recorded in the pin record)
//	celeris-epoll-h1-async-zsf3-idle    main with the idle back-off of #1197 undone: a sweep-timer-only batch resets the back-off as in v1.5.11 (servers/celeris_sfidle)
//	celeris-epoll-h1-async-zsf4-loop12  main with epoll's loop plan back to one loop per allowed CPU, 12 on CPUs 0-11 (servers/celeris_sfloop12); io_uring and adaptive untouched
//	celeris-epoll-h1-async-zsf5-bp50    the MAIN binary with PROBATORIUM_CELERIS_BUSY_POLL_US=50 (Config.SocketBusyPoll 50 us, servers/celeris/busypoll_env.go): no build of its own
//	celeris-epoll-h1-async-zsf6-main2   the SAME main binary again, the twin that gives the noise band of the pair
//
// The adapter code of the three celeris modules is identical (the module copies keep the go.mod module path, so the build info length is the same); only the celeris pin differs. Every column carries
// PROBATORIUM_CELERIS_SF_COLUMN=<its name> (the identity in server.log line 1); the bp50 column adds the busy-poll variable.
const (
	SFColumnEnv   = "PROBATORIUM_CELERIS_SF_COLUMN"
	SFBusyPollEnv = "PROBATORIUM_CELERIS_BUSY_POLL_US"
	SFEngine      = "epoll-h1-async"
)

// SFSlot is one column of the pair.
type SFSlot struct {
	Slot   int
	Tag    string
	Module string // "" = the baseline module (celeris v1.5.11)
	BusyUS string // "" = unset
}

// SFSlots are the six columns in run order.
var SFSlots = []SFSlot{
	{1, "v1511", "", ""},
	{2, "main", "servers/celeris", ""},
	{3, "idle", "servers/celeris_sfidle", ""},
	{4, "loop12", "servers/celeris_sfloop12", ""},
	{5, "bp50", "servers/celeris", "50"},
	{6, "main2", "servers/celeris", ""},
}

// SFName is the column name of a slot.
func SFName(s SFSlot) string { return fmt.Sprintf("celeris-%s-zsf%d-%s", SFEngine, s.Slot, s.Tag) }

func init() {
	base, ok := Registry["celeris-"+SFEngine]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("sf arms: celeris-" + SFEngine + " is not a registered main celeris engine column")
	}
	for _, s := range SFSlots {
		c := base
		c.Name = SFName(s)
		if s.Module == "" {
			c.Framework = "celeris-baseline"
			c.FrameworkVersion = BaselineCelerisVersion
			c.Bin = GoBinary{ModuleDir: BaselineModule}
		} else {
			c.Bin = GoBinary{ModuleDir: s.Module}
		}
		c.SUTEnv = map[string]string{SFColumnEnv: c.Name}
		if s.BusyUS != "" {
			c.SUTEnv[SFBusyPollEnv] = s.BusyUS
		}
		if _, dup := Registry[c.Name]; dup {
			panic("sf arms: duplicate column " + c.Name)
		}
		Registry[c.Name] = c
	}
}
