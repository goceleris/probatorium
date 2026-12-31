package main

import (
	"testing"

	"github.com/goceleris/probatorium/servers"
)

// TestDiagColumnsKeepTheirOwnFrameworkVersion: the per-column server meta of the runner (serverMetaFromRegistry)
// stamps the runner's pinned celeris version only on a Framework "celeris" column WITHOUT a registry version.
// The two DIAG columns (servers/diag_columns.go, throwaway branch) run another celeris commit and keep theirs;
// the candidate columns still take the runner's pin (empty here: the root module does not require celeris).
func TestDiagColumnsKeepTheirOwnFrameworkVersion(t *testing.T) {
	meta := serverMetaFromRegistry("amd64")
	for _, n := range servers.DiagColumnNames() {
		m, ok := meta[n]
		if !ok || m.Framework != "celeris" || m.FrameworkVersion != servers.DiagM528Version {
			t.Errorf("%s: meta %+v, want framework celeris and framework_version %s", n, m, servers.DiagM528Version)
		}
	}
	want := modRequireVersion("github.com/goceleris/celeris")
	for _, n := range []string{"celeris-adaptive-h1-async", "celeris-adaptive-h1-async-vmain", "celeris-iouring-h1-async", "celeris-iouring-h1-async-vmain"} {
		if m := meta[n]; m.Framework != "celeris" || m.FrameworkVersion != want {
			t.Errorf("%s: meta %+v, want framework celeris and the runner's pin %q", n, m, want)
		}
	}
}
