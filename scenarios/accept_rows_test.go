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
	// The registered rows with the z- prefix: the acceptance rows and the CTL copy of the SSE row, in name order.
	var z []string
	for _, n := range registryNames() {
		if strings.HasPrefix(n, AcceptRowPrefix) {
			z = append(z, n)
		}
	}
	if !slices.Equal(z, []string{"z-sse-beside-gets", "z-sse-beside-gets-256", "z-upload-64k"}) {
		t.Errorf("rows with the z- prefix = %v, want [z-sse-beside-gets z-sse-beside-gets-256 z-upload-64k]", z)
	}
}

// z-sse-beside-gets is sse-fanout-128 (128 subscribers on /events) under its own
// name with a GET / companion of the get-simple client at 64 connections and a
// floor of 1000 requests/s; named-only like z-upload-64k.
func TestSSEBesideGetsIsSSEFanout128WithAGetCompanion(t *testing.T) {
	const target = "http://10.0.0.2:8080"
	row := findScenario(t, "z-sse-beside-gets")
	base := findScenario(t, "sse-fanout-128")
	cfg, bcfg := row.Workload(target), base.Workload(target)
	if !reflect.DeepEqual(cfg, bcfg) {
		t.Errorf("z-sse-beside-gets workload differs from sse-fanout-128:\n got %+v\nwant %+v", cfg, bcfg)
	}
	if cfg.Mode != StreamModeSSEFanout || cfg.Connections != 128 || cfg.URL != target+"/events" {
		t.Errorf("z-sse-beside-gets own load = %+v, want 128 sse-fanout subscribers on /events", cfg)
	}
	if row.Category() != base.Category() || ErrorBudgetFor(row) != ErrorBudgetFor(base) {
		t.Errorf("category/error budget %q/%v, sse-fanout-128 has %q/%v", row.Category(), ErrorBudgetFor(row), base.Category(), ErrorBudgetFor(base))
	}
	for _, fs := range []servers.FeatureSet{{}, {HTTP1: true}, {HTTP1: true, SSE: true}, {HTTP1: true, WS: true}, {SSE: true}} {
		if row.Applicable(fs) != base.Applicable(fs) {
			t.Errorf("Applicable(%+v) = %v, sse-fanout-128 has %v", fs, row.Applicable(fs), base.Applicable(fs))
		}
	}
	if ClientLoadOf("z-sse-beside-gets") != LoadHeavy {
		t.Error("z-sse-beside-gets drives a GET saturation load beside the SSE: heavy")
	}
	// The companion: get-simple's client (GET /, keep-alive, unpaced) at 64 connections, floor 1000/s.
	cs, ok := row.(Companion)
	if !ok {
		t.Fatalf("z-sse-beside-gets is %T, want a Companion", row)
	}
	cc, gs := cs.CompanionWorkload(target), findScenario(t, "get-simple").Workload(target)
	if cc.Connections != 64 {
		t.Errorf("companion Connections = %d, want 64", cc.Connections)
	}
	cc.Connections, gs.Connections = 0, 0
	if !reflect.DeepEqual(cc, gs) {
		t.Errorf("companion differs from get-simple beyond the connection count:\n got %+v\nwant %+v", cc, gs)
	}
	if cc.Mode != "" || cc.Rate != 0 || cc.MaxRPS != 0 || cc.HTTP2 || cc.DisableKeepAlive {
		t.Errorf("companion must be an unpaced keep-alive H1 GET: %+v", cc)
	}
	if cs.CompanionMinRPS() != 1000 {
		t.Errorf("companion floor = %v, want 1000 requests/s", cs.CompanionMinRPS())
	}
	// Only this row has a companion.
	for _, s := range Registry() {
		if _, ok := s.(Companion); ok && s.Name() != "z-sse-beside-gets" && s.Name() != "z-sse-beside-gets-256" {
			t.Errorf("%s has a companion", s.Name())
		}
	}
	// Named-only, z- prefix, sorts before z-sse-beside-gets-256 and z-upload-64k and after every screen row.
	if !IsNamedOnly(row) {
		t.Error("z-sse-beside-gets is not named-only")
	}
	for _, tc := range []struct {
		include []string
		want    int
	}{
		{[]string{"*/*"}, 0},
		{[]string{"sse-*/*"}, 0},
		{[]string{"*/celeris-adaptive-h1-async-fx04"}, 0},
		{[]string{"z-sse-beside-gets/celeris-adaptive-h1-async-fx04"}, 1},
		{[]string{"z-*/celeris-adaptive-h1-async-fx04"}, 1},
		{[]string{"z-sse-*/*"}, 1},
	} {
		if got := SelectablePatterns(row, tc.include); len(got) != tc.want {
			t.Errorf("SelectablePatterns(z-sse-beside-gets, %v) = %v, want %d pattern(s)", tc.include, got, tc.want)
		}
	}
	names := registryNames()
	if i, k, j := slices.Index(names, "z-sse-beside-gets"), slices.Index(names, "z-sse-beside-gets-256"), slices.Index(names, "z-upload-64k"); i < 0 || i+1 != k || k+1 != j || slices.Index(names, "ws-echo") >= i {
		t.Errorf("z-sse-beside-gets at %d, z-sse-beside-gets-256 at %d, z-upload-64k at %d, ws-echo at %d: want it right before its -256 copy, then z-upload-64k, and after ws-echo", i, k, j, slices.Index(names, "ws-echo"))
	}
}

// z-sse-beside-gets-256 (CTL control set, companion.go) is z-sse-beside-gets with the GET companion at 256
// connections: the same own load (128 SSE subscribers on /events, sse-fanout-128's), the same companion client
// (get-simple's GET /, keep-alive, unpaced), the same floor, named-only, heavy; the original stays at 64.
func TestSSEBesideGets256IsTheOriginalWithA256ConnectionCompanion(t *testing.T) {
	const target = "http://10.0.0.2:8080"
	row, orig := findScenario(t, "z-sse-beside-gets-256"), findScenario(t, "z-sse-beside-gets")
	if SSEBesideGets256Name != "z-sse-beside-gets-256" || SSEBesideGets256Connections != 256 || SSEBesideGetsConnections != 64 {
		t.Errorf("constants: %q %d %d", SSEBesideGets256Name, SSEBesideGets256Connections, SSEBesideGetsConnections)
	}
	cfg, ocfg := row.Workload(target), orig.Workload(target)
	if !reflect.DeepEqual(cfg, ocfg) || cfg.Mode != StreamModeSSEFanout || cfg.Connections != 128 || cfg.URL != target+"/events" {
		t.Errorf("own load differs from the original's:\n got %+v\nwant %+v", cfg, ocfg)
	}
	if row.Category() != orig.Category() || ErrorBudgetFor(row) != ErrorBudgetFor(orig) {
		t.Errorf("category/error budget %q/%v, the original has %q/%v", row.Category(), ErrorBudgetFor(row), orig.Category(), ErrorBudgetFor(orig))
	}
	for _, fs := range []servers.FeatureSet{{}, {HTTP1: true}, {HTTP1: true, SSE: true}, {HTTP1: true, WS: true}, {SSE: true}} {
		if row.Applicable(fs) != orig.Applicable(fs) {
			t.Errorf("Applicable(%+v) = %v, the original has %v", fs, row.Applicable(fs), orig.Applicable(fs))
		}
	}
	if ClientLoadOf("z-sse-beside-gets-256") != LoadHeavy || ClientLoadOf("z-sse-beside-gets") != LoadHeavy {
		t.Error("both rows drive a GET saturation load beside the SSE: heavy")
	}
	cs, ok := row.(Companion)
	if !ok {
		t.Fatalf("z-sse-beside-gets-256 is %T, want a Companion", row)
	}
	ocs, _ := orig.(Companion)
	cc, oc, gs := cs.CompanionWorkload(target), ocs.CompanionWorkload(target), findScenario(t, "get-simple").Workload(target)
	if cc.Connections != 256 || oc.Connections != 64 {
		t.Errorf("companion Connections = %d (256 row) and %d (original), want 256 and 64", cc.Connections, oc.Connections)
	}
	cc.Connections, oc.Connections, gs.Connections = 0, 0, 0
	if !reflect.DeepEqual(cc, gs) || !reflect.DeepEqual(oc, gs) {
		t.Errorf("a companion differs from get-simple beyond the connection count:\n 256 row %+v\n original %+v\n get-simple %+v", cc, oc, gs)
	}
	if cs.CompanionMinRPS() != 1000 || ocs.CompanionMinRPS() != 1000 {
		t.Errorf("companion floors = %v, %v, want 1000 requests/s", cs.CompanionMinRPS(), ocs.CompanionMinRPS())
	}
	if !IsNamedOnly(row) {
		t.Error("z-sse-beside-gets-256 is not named-only")
	}
	// An exact name glob selects exactly its own row; the z- and z-sse- prefixes select both SSE rows.
	for _, tc := range []struct {
		include         []string
		wantRow, wantOr int
	}{
		{[]string{"*/*"}, 0, 0},
		{[]string{"sse-*/*"}, 0, 0},
		{[]string{"z-sse-beside-gets/col"}, 0, 1},
		{[]string{"z-sse-beside-gets-256/col"}, 1, 0},
		{[]string{"z-sse-*/col"}, 1, 1},
		{[]string{"z-*/col"}, 1, 1},
	} {
		if got := SelectablePatterns(row, tc.include); len(got) != tc.wantRow {
			t.Errorf("SelectablePatterns(z-sse-beside-gets-256, %v) = %v, want %d", tc.include, got, tc.wantRow)
		}
		if got := SelectablePatterns(orig, tc.include); len(got) != tc.wantOr {
			t.Errorf("SelectablePatterns(z-sse-beside-gets, %v) = %v, want %d", tc.include, got, tc.wantOr)
		}
	}
}
