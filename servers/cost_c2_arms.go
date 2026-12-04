package servers

// COST LANE C2 COLUMNS (throwaway branch ab/cost-XR2c-*, not for merge): the placement controls of the router-only repeat on amd64 (Addenda 6 and 7).
//
// Per engine in the variants' Engines, extra columns run a server build of the SAME adapter code and handler pinned at a control build of celeris (A = main ffc45ad1 plus an unrelated change that
// moves the layout, executing what main executes); there is no column env. Names() sorts, so the run order inside an engine block is candidate (X), the v1.5.11 twin, then zc2, zc2a, zc2b:
//
//	zc2   generic: a never-called no-op in the root package before router.go (every later function shifts by 2400 bytes: 32 mod 64)                          module servers/celeris_yc2
//	zc2a  CODE-ONLY copy of the router tree's layout pattern: a guarded dead call in (*Context).fileFromDir (+96 bytes after it) and a no-op between router.go and router_tree.go (+2400): the
//	      router adapter's HandleStream and recoverAndRelease and find flip 64-byte phase, later packages shift by 2496 (a multiple of 64); no data change                  module servers/celeris_yc2a
//	zc2b  DATA-ONLY copy of the router tree's data shift: .data grows by 32 bytes (two more elements of an existing static array), so .bss and .noptrbss shift by 32 (half-line flips of every
//	      global: runtime.mheap_, runtime.sched ...); no instruction changes, no text moves                                                                          module servers/celeris_yc2b
type CostC2Variant struct {
	Suffix  string
	Module  string
	Engines []string
}

// CostC2Variants are the control columns of the lane.
var CostC2Variants = []CostC2Variant{
	{"zc2", "servers/celeris_yc2", []string{"adaptive-auto+upg-async", "epoll-h1-async", "iouring-h1-async"}},
	{"zc2a", "servers/celeris_yc2a", []string{"adaptive-auto+upg-async", "epoll-h1-async", "iouring-h1-async"}},
	{"zc2b", "servers/celeris_yc2b", []string{"adaptive-auto+upg-async"}},
}

// CostC2Name is the column name of an engine and a control suffix.
func CostC2Name(engine, suffix string) string { return "celeris-" + engine + "-" + suffix }

func init() {
	for _, v := range CostC2Variants {
		for _, e := range v.Engines {
			n := "celeris-" + e
			a, ok := Registry[n]
			if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
				panic("cost c2 arms: " + n + " is not a registered main celeris engine column")
			}
			c := a
			c.Name = CostC2Name(e, v.Suffix)
			c.Bin = GoBinary{ModuleDir: v.Module}
			if _, dup := Registry[c.Name]; dup {
				panic("cost c2 arms: duplicate column " + c.Name)
			}
			Registry[c.Name] = c
		}
	}
}
