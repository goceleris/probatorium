package servers

import "fmt"

// MCP99 COLUMNS (throwaway lane branch ab/mcp99-*, not for merge): the MaxConns limit-set p99 judged run (declaration CUT/MAXCONNS/MAXCONNS-JUDGED-DECLARATION-20261206.md).
//
// Question: does epoll with Config.MaxConns set far above the load (FAR) have a higher keep-alive p99 than the same server with no limit (PLAIN), against the spread of two identical plain columns
// (PLAIN2)? The server code under test is the XM tree (celeris f95412f9 = #1531 b9bb2a14 on main ffc45ad1, servers/celeris, one binary); the three arms differ ONLY in the column's SUTEnv.
//
// The bench tier needs unique column names and runs the selected columns in sorted-name order, one server process per column that serves all the column's cells one after the other (one
// ansible cell = one column; ansible/bench.yml). There is no repeat field. Three windows per arm in a Latin square therefore are nine columns of the same engine, the slot digit in the name
// ("zmp1".."zmp9") being the run order:
//
//	window 1:  zmp1 plain   zmp2 plain2  zmp3 far
//	window 2:  zmp4 far     zmp5 plain   zmp6 plain2
//	window 3:  zmp7 plain2  zmp8 far     zmp9 plain
//
// (each arm once in each position; a column is a FRESH server process, so each arm gets three fresh processes, and each cell of the dispatch is one window of each of those processes: the cells
// of one column, get-json then get-simple, share the process). Names() sorts, and zmp1..zmp9 sort after the existing -zmcfar/-zmcnear columns; CostLimitFirst (cost_order.go) matches the
// "-zmcfar"/"-zmcnear" suffixes only and leaves these names alone.
//
// Env of every column: PROBATORIUM_CELERIS_LOOPCONNS=1 (the adapter logs the per-loop connection counts of each window, servers/celeris/loopconns.go: the same code path in all arms) and
// PROBATORIUM_CELERIS_MCP_COLUMN=<its own name> (printed in the start line, cross-checked by the reader). FAR adds PROBATORIUM_CELERIS_MAXCONNS=1048576 (the cost run's far value). PLAIN and
// PLAIN2 carry nothing else: PLAIN2 differs from PLAIN in its name (and so in the MCP_COLUMN value) only.
const (
	// MCPLoopConnsEnv is the adapter switch of the per-loop count log.
	MCPLoopConnsEnv = "PROBATORIUM_CELERIS_LOOPCONNS"
	// MCPColumnEnv carries the column's own name.
	MCPColumnEnv = "PROBATORIUM_CELERIS_MCP_COLUMN"
	// MCPEngine is the only engine of the lane.
	MCPEngine = "epoll-h1-async"
)

// MCPRotation is the arm of each slot (1-based slot = index+1): the Latin square of the declaration.
var MCPRotation = [9]string{"plain", "plain2", "far", "far", "plain", "plain2", "plain2", "far", "plain"}

// MCPName is the column name of slot k (1..9).
func MCPName(k int) string {
	return fmt.Sprintf("celeris-%s-zmp%d-%s", MCPEngine, k, MCPRotation[k-1])
}

func init() {
	base, ok := Registry["celeris-"+MCPEngine]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("mcp99 arms: celeris-" + MCPEngine + " is not a registered main celeris engine column")
	}
	for k := 1; k <= len(MCPRotation); k++ {
		c := base
		c.Name = MCPName(k)
		c.SUTEnv = map[string]string{MCPLoopConnsEnv: "1", MCPColumnEnv: c.Name}
		if MCPRotation[k-1] == "far" {
			c.SUTEnv[CostMaxConnsEnv] = CostMaxConnsFar
		}
		if _, dup := Registry[c.Name]; dup {
			panic("mcp99 arms: duplicate column " + c.Name)
		}
		Registry[c.Name] = c
	}
}
