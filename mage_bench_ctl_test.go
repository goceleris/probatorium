//go:build mage

package main

import (
	"testing"

	"github.com/goceleris/probatorium/report"
	"github.com/goceleris/probatorium/servers"
)

// TestCtlColumnsPublishTheirOwnVersion: the merged document stamps the run's celeris pin (servers/celeris) on
// Framework=="celeris" columns that carry no registry version; the f columns of the CTL control set
// (servers/ctl_columns.go, throwaway branch) run servers/celeris_fixa and keep CtlFixaVersion, so the binary
// proof reads the label of the build that ran. The candidate columns and the -bp-a / -vbp-b columns still take the
// run's pin.
func TestCtlColumnsPublishTheirOwnVersion(t *testing.T) {
	const pin = "v1.5.12-0.20261231143330-cec2fa8ea275"
	cells := map[string]*report.CellResult{}
	for _, n := range append(servers.CtlColumnNames(), "celeris-adaptive-h1-async", "celeris-iouring-h1-async") {
		cells[n+"|get-simple"] = &report.CellResult{}
	}
	meta := clusterServerMeta(cells, "run-pin-"+pin, "amd64")
	for _, n := range servers.CtlMixedColumnNames() {
		m := meta[n]
		switch a := servers.Registry[n]; a.FrameworkVersion {
		case servers.CtlFixaVersion:
			if m.Framework != "celeris" || m.FrameworkVersion != servers.CtlFixaVersion {
				t.Errorf("%s: meta %+v, want framework celeris and framework_version %s", n, m, servers.CtlFixaVersion)
			}
		case servers.BaselineCelerisVersion:
			if m.Framework != "celeris-baseline" || m.FrameworkVersion != servers.BaselineCelerisVersion {
				t.Errorf("%s: meta %+v, want the baseline label and version", n, m)
			}
		default:
			if m.Framework != "celeris" || m.FrameworkVersion != "run-pin-"+pin {
				t.Errorf("%s: meta %+v, want framework celeris and the run's pin", n, m)
			}
		}
	}
	for _, n := range servers.CtlBusyPollColumnNames() {
		if m := meta[n]; m.Framework != "celeris" || m.FrameworkVersion != "run-pin-"+pin {
			t.Errorf("%s: meta %+v, want framework celeris and the run's pin", n, m)
		}
	}
}

// TestCtlColumnsReachThePlaybook: every CTL column resolves to the binary directory and env its registry entry
// names: f columns run competitors/celeris_fixa, b columns celeris_v1511, the rest celeris; only -bp-a and -vbp-b
// carry an env, exactly PROBATORIUM_CELERIS_BUSY_POLL_US=50; the engine flag is the main column's.
func TestCtlColumnsReachThePlaybook(t *testing.T) {
	t.Setenv(servers.BaselineEnvVar, "")
	names := servers.CtlColumnNames()
	cols, err := resolveBenchColumns(joinCSV(names))
	if err != nil {
		t.Fatal(err)
	}
	if len(cols) != len(names) {
		t.Fatalf("resolved %d columns, want %d", len(cols), len(names))
	}
	bp := map[string]bool{}
	for _, n := range servers.CtlBusyPollColumnNames() {
		bp[n] = true
	}
	for _, c := range cols {
		a := servers.Registry[c.Slug]
		wantBin := "celeris"
		switch a.FrameworkVersion {
		case servers.CtlFixaVersion:
			wantBin = "celeris_fixa"
		case servers.BaselineCelerisVersion:
			wantBin = "celeris_v1511"
		}
		if c.Bin != wantBin || c.Engine == "" {
			t.Errorf("%s: bin %q engine %q, want bin %s and an engine", c.Slug, c.Bin, c.Engine, wantBin)
		}
		if bp[c.Slug] {
			if len(c.Env) != 1 || c.Env["PROBATORIUM_CELERIS_BUSY_POLL_US"] != "50" {
				t.Errorf("%s: env %v, want exactly PROBATORIUM_CELERIS_BUSY_POLL_US=50", c.Slug, c.Env)
			}
		} else if len(c.Env) != 0 {
			t.Errorf("%s: env %v, want none", c.Slug, c.Env)
		}
	}
}

func joinCSV(names []string) string {
	out := ""
	for i, n := range names {
		if i > 0 {
			out += ","
		}
		out += n
	}
	return out
}
