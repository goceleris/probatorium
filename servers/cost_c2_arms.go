package servers

// COST LANE C2 COLUMNS (throwaway branch ab/cost-XR2c-*, not for merge): the placement control of the router-only repeat on amd64 (Addendum 6).
//
// For the engines in CostC2Engines one extra column celeris-<E>-zc2 runs a THIRD server build, C2 = celeris main ffc45ad1 plus an unrelated never-called no-op in the root package
// (branch ab/cost-c2-ffc45ad1-*): servers/celeris_yc2, a copy of the adapter pinned at C2. Same adapter code, same handler, no column env: only the celeris pin differs from the A column
// celeris-<E> (and from the X column of the same run, the router-only tree). Names() sorts, so the run order inside an engine block is candidate (X), the v1.5.11 twin, C2: the C2 column
// runs right after the twin and adjacent to the candidate, in the same block, every engine.
const (
	// CostC2Module is the server module of the C2 build.
	CostC2Module = "servers/celeris_yc2"
	// CostC2Suffix is the suffix of the C2 columns (after -v1511-b1 and before -zmcfar in the sorted order).
	CostC2Suffix = "zc2"
)

// CostC2Engines are the engines that get a C2 column.
var CostC2Engines = []string{"adaptive-auto+upg-async", "epoll-h1-async", "iouring-h1-async"}

// CostC2Name is the C2 column name of an engine.
func CostC2Name(engine string) string { return "celeris-" + engine + "-" + CostC2Suffix }

func init() {
	for _, e := range CostC2Engines {
		n := "celeris-" + e
		a, ok := Registry[n]
		if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
			panic("cost c2 arms: " + n + " is not a registered main celeris engine column")
		}
		c := a
		c.Name = CostC2Name(e)
		c.Bin = GoBinary{ModuleDir: CostC2Module}
		if _, dup := Registry[c.Name]; dup {
			panic("cost c2 arms: duplicate column " + c.Name)
		}
		Registry[c.Name] = c
	}
}
