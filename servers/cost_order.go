package servers

import "strings"

// COST LANE, XM ARM ONLY (throwaway branch ab/cost-XM-*, not for merge; the A and XR branches do not carry this file).
//
// On 5 Dec the combined cost run ran every engine block as candidate, v1.5.11 twin, -zmcfar, -zmcnear (the registry is sorted by name and
// mage Bench runs the columns in that order). The far and near columns therefore always ran AFTER the plain column of their engine, and the
// read could not separate a position effect from a cost of the limit. The apart-run of MaxConns (COST-DECLARATION-ADDENDUM3-20261206.md,
// clause 1, XM) reverses it: inside each engine block the limit columns run first, then the plain column and its v1.5.11 twin:
//
//	celeris-<E>-zmcfar, celeris-<E>-zmcnear (loop engines only), celeris-<E>, celeris-<E>-v1511-b1 (std-h1: -v1511-c1)
//
// The blocks stay in sorted engine order and nothing else moves. Names() stays sorted (TestScreenArms, TestCostColumnsRegistered pin
// that); the reorder is applied by mage Bench's resolveBenchColumns, after InterleaveBaseline, to the column list only. With no limit
// column in the list it returns the list unchanged.

// CostLimitFirst returns names with each engine's limit columns (CostFarName, CostNearName) moved in front of that engine's plain
// candidate column, keeping their relative order (far, then near) and every other column where it was. A limit column whose plain candidate
// is not in the list stays where it is. names is not modified.
func CostLimitFirst(names []string) []string {
	limits := map[string][]string{} // plain candidate column -> its limit columns in list order
	isLimit := map[string]bool{}
	present := map[string]bool{}
	for _, n := range names {
		present[n] = true
	}
	for _, n := range names {
		for _, suf := range []string{"-" + CostFarSuffix, "-" + CostNearSuffix} {
			if !strings.HasSuffix(n, suf) {
				continue
			}
			plain := strings.TrimSuffix(n, suf)
			if present[plain] {
				limits[plain] = append(limits[plain], n)
				isLimit[n] = true
			}
		}
	}
	if len(isLimit) == 0 {
		return append([]string(nil), names...)
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		if isLimit[n] {
			continue // placed in front of its plain column
		}
		out = append(out, limits[n]...)
		out = append(out, n)
	}
	return out
}
