package scenarios

import (
	"bytes"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/goceleris/probatorium/servers"
)

// TestUploadRowIsPost4kWithA64KiBBody pins z-upload-64k (accept_rows.go): post-4k's method, path, keep-alive
// mode, applicability, category, error budget and client load, a 64 KiB body, 256 connections.
func TestUploadRowIsPost4kWithA64KiBBody(t *testing.T) {
	const target = "http://10.0.0.2:8080"
	row := findScenario(t, "z-upload-64k")
	base := findScenario(t, "post-4k")
	if _, ok := row.(*UploadScenario); !ok {
		t.Fatalf("z-upload-64k is %T, want *UploadScenario", row)
	}
	cfg, bcfg := row.Workload(target), base.Workload(target)
	if cfg.Method != "POST" || cfg.URL != target+"/upload" {
		t.Errorf("z-upload-64k = %s %s, want POST %s/upload", cfg.Method, cfg.URL, target)
	}
	if len(cfg.Body) != 64*1024 {
		t.Errorf("z-upload-64k body = %d bytes, want %d", len(cfg.Body), 64*1024)
	}
	if cfg.Connections != 256 || UploadConnections != 256 {
		t.Errorf("z-upload-64k Connections = %d, want 256", cfg.Connections)
	}
	// Everything else is post-4k's: blank the body and the connection count and compare field by field.
	cfg.Body, cfg.Connections = nil, 0
	bcfg.Body, bcfg.Connections = nil, 0
	if !reflect.DeepEqual(cfg, bcfg) {
		t.Errorf("z-upload-64k workload differs from post-4k beyond body and connections:\n got %+v\nwant %+v", cfg, bcfg)
	}
	if cfg.DisableKeepAlive || cfg.HTTP2 || cfg.Rate != 0 || cfg.MaxRPS != 0 {
		t.Errorf("z-upload-64k must be an unpaced keep-alive H1 saturation row: %+v", cfg)
	}
	if row.Category() != base.Category() || ErrorBudgetFor(row) != ErrorBudgetFor(base) {
		t.Errorf("z-upload-64k category/error budget %q/%v, post-4k has %q/%v", row.Category(), ErrorBudgetFor(row), base.Category(), ErrorBudgetFor(base))
	}
	for _, fs := range []servers.FeatureSet{{}, {HTTP1: true}, {HTTP2C: true}, {HTTP1: true, HTTP2C: true, Auto: true}} {
		if row.Applicable(fs) != base.Applicable(fs) {
			t.Errorf("z-upload-64k Applicable(%+v) = %v, post-4k has %v", fs, row.Applicable(fs), base.Applicable(fs))
		}
	}
	if ClientLoadOf("z-upload-64k") != LoadHeavy {
		t.Error("z-upload-64k is a bandwidth row like post-4k: heavy")
	}
	if got := makeRandomBody(64*1024, 0xA11CE_64000); !bytes.Equal(got, row.Workload(target).Body) {
		t.Error("z-upload-64k body is not the deterministic 64 KiB payload")
	}
}

// z-upload-64k sorts after every screen row (ws-echo is the last) and every
// other row of the registry: a column that runs it runs it after the screen cells,
// and after the burst row.
func TestUploadRowSortsAfterTheScreenCells(t *testing.T) {
	names := registryNames()
	i := slices.Index(names, "z-upload-64k")
	if i != len(names)-1 {
		t.Errorf("z-upload-64k is at %d of %d in registry order, want last", i, len(names))
	}
	for _, n := range []string{"ws-echo", "sw-short", "get-simple", "churn-close", "a-burst-512c", "curve-post-4k-64c"} {
		if slices.Index(names, n) >= i {
			t.Errorf("%s does not sort before z-upload-64k", n)
		}
	}
}

// z-upload-64k is named-only: "*/*" and every other wildcard leave it out; a pattern that names it, or starts
// with "z-", selects it.
func TestUploadRowIsNamedOnly(t *testing.T) {
	row := findScenario(t, "z-upload-64k")
	if !IsNamedOnly(row) {
		t.Fatal("z-upload-64k is not named-only")
	}
	if np, ok := row.(NamedPrefixer); !ok || np.NamePrefix() != "z-" {
		t.Errorf("z-upload-64k does not name the z- prefix")
	}
	for _, tc := range []struct {
		include []string
		want    int
	}{
		{[]string{"*/*"}, 0},
		{[]string{"*"}, 0},
		{[]string{"*/celeris-adaptive-h1-async-fx03"}, 0},
		{[]string{"post-4k/*"}, 0},
		{[]string{"post-*/celeris-*"}, 0},
		{[]string{"curve-*/celeris-epoll-h1-async"}, 0},
		{[]string{"z-upload-64k/celeris-adaptive-h1-async-fx03"}, 1},
		{[]string{"z-upload-64k/*"}, 1},
		{[]string{"z-*/celeris-adaptive-h1-async-fx03"}, 1},
		{[]string{"z-upload-*/*"}, 1},
		{[]string{"*/*", "z-*/celeris-*"}, 1},
		{[]string{"post-4k/*", "z-upload-64k/*"}, 1},
	} {
		if got := SelectablePatterns(row, tc.include); len(got) != tc.want {
			t.Errorf("SelectablePatterns(z-upload-64k, %v) = %v, want %d pattern(s)", tc.include, got, tc.want)
		}
	}
	// A "z-" pattern reaches no other named-only row, and the "curve-" prefix does not reach this one.
	for _, n := range append(slices.Clone(CurveScenarioNames), BurstScenarioName, "sw-short") {
		if got := SelectablePatterns(findScenario(t, n), []string{"z-*/celeris-*"}); len(got) != 0 {
			t.Errorf("%s selected by a z- pattern: %v", n, got)
		}
	}
	// Exactly one registered row has the z- prefix.
	var z []string
	for _, n := range registryNames() {
		if strings.HasPrefix(n, AcceptRowPrefix) {
			z = append(z, n)
		}
	}
	if !slices.Equal(z, []string{"z-upload-64k"}) {
		t.Errorf("rows with the z- prefix = %v, want [z-upload-64k]", z)
	}
}
