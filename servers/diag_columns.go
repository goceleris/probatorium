package servers

import "sort"

// DIAG COLUMNS: throwaway branch ab/diag-adaptive-20261231, not for merge
// (evidence/lanes-20261122/CUT/DIAG-20261231/DIAG-CRITERIA-20261231.md). Two columns are added to the eight
// that already exist, so the post-burst loss against v1.5.11 can be placed before or after the retune of
// celeris 528964e6 (#1758 as merged):
//
//	celeris-adaptive-h1-async-m528-a    M1  celeris 528964e6 (servers/celeris_m528)
//	celeris-adaptive-h1-async-v528-b    M2  the SAME 528964e6 binary again
//
// Each is a COPY of the registered main adapter celeris-adaptive-h1-async: only Name changes, and Framework
// "celeris", FrameworkVersion (DiagM528Version, the exact module version of the pin in
// servers/celeris_m528/go.mod) and Bin (GoBinary servers/celeris_m528) are set. Engine and Capabilities are
// main's. Neither is a Baseline column, so both are visible with baseline=false. FrameworkVersion is not empty
// on purpose: serverMetaFromRegistry (cmd/runner) and clusterServerMeta (mage_bench.go) stamp the run's own
// celeris pin only on a Framework "celeris" column WITHOUT a registry version, so these two keep theirs.
//
// The ten columns of the DIAG run, in Names() order (the other eight exist already: the main adapter and its
// screen arms, servers/screen_arms.go):
//
//	celeris-adaptive-h1-async               C1  the candidate (servers/celeris)
//	celeris-adaptive-h1-async-m528-a        M1  528964e6 (this file)
//	celeris-adaptive-h1-async-v1511-b1      B1  v1.5.11 (servers/celeris_v1511)
//	celeris-adaptive-h1-async-v1511-b2      B2  v1.5.11 again
//	celeris-adaptive-h1-async-v528-b        M2  528964e6 again (this file)
//	celeris-adaptive-h1-async-vmain         C2  the candidate again (the A/A)
//	celeris-iouring-h1-async                I1  the candidate, direct io_uring
//	celeris-iouring-h1-async-v1511-b1       V1  v1.5.11
//	celeris-iouring-h1-async-v1511-b2       V2  v1.5.11 again
//	celeris-iouring-h1-async-vmain          I2  the candidate again
//
// The two columns run only when a queue selects them by name (c-<cell>/<column>, as the accept columns do):
// nothing here adds them to a default selection.

// DiagM528Version is the module version of the celeris pin of servers/celeris_m528: the pseudo-version of
// commit 528964e6c9554b4450a7ce05fe633cc1c659197c (committer date 2026-12-27T09:11:15Z).
const DiagM528Version = "v1.5.12-0.20261227091115-528964e6c955"

// diagNames is every column init registers, in registration order (DiagColumnNames sorts a copy).
var diagNames []string

// DiagColumnNames returns the two columns servers/diag_columns.go registers, sorted.
func DiagColumnNames() []string {
	out := append([]string(nil), diagNames...)
	sort.Strings(out)
	return out
}

func init() {
	const main = "celeris-adaptive-h1-async"
	a, ok := Registry[main]
	if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
		panic("diag columns: " + main + " is not a registered main celeris engine column")
	}
	for _, name := range []string{main + "-m528-a", main + "-v528-b"} {
		if _, dup := Registry[name]; dup {
			panic("diag columns: duplicate column " + name)
		}
		x := a
		x.Name = name
		x.Framework = "celeris"
		x.FrameworkVersion = DiagM528Version
		x.Bin = GoBinary{ModuleDir: "servers/celeris_m528"}
		Registry[name] = x
		diagNames = append(diagNames, name)
	}
}
