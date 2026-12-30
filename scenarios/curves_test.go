package scenarios

import (
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/goceleris/probatorium/servers"
)

// curveBase is the existing scenario each curve shape copies. get-simple is
// the 128-connection concurrency row (GET /, plain H1); the static get-simple
// row is the same workload and is compared as well.
var curveBase = map[string]string{
	"get-simple":  "get-simple-128c",
	"post-4k":     "post-4k",
	"churn-close": "churn-close",
	"sw-short":    "sw-short",
	"sw-mw4-echo": "sw-mw4-echo",
}

// The ladder, written out here and not taken from CurveConnections, so a
// change to the ladder has to change this test.
var wantLadder = []int{16, 32, 64, 96, 128, 192, 256, 384}

const curveTarget = "http://10.0.0.2:8080"

func TestCurveRowsExistAndAreNamedOnly(t *testing.T) {
	var want []string
	for _, shape := range []string{"get-simple", "post-4k", "churn-close", "sw-short", "sw-mw4-echo"} {
		for _, n := range wantLadder {
			want = append(want, "curve-"+shape+"-"+itoa(n)+"c")
		}
	}
	if len(want) != 40 {
		t.Fatalf("test premise: %d names, want 40", len(want))
	}
	got := slices.Clone(CurveScenarioNames)
	sort.Strings(got)
	sort.Strings(want)
	if !slices.Equal(got, want) {
		t.Fatalf("CurveScenarioNames = %v, want %v", got, want)
	}
	var inRegistry int
	for _, s := range Registry() {
		if !strings.HasPrefix(s.Name(), "curve-") {
			continue
		}
		inRegistry++
		if !slices.Contains(want, s.Name()) {
			t.Errorf("registered row %q is not a curve row of the ladder", s.Name())
		}
		if !IsNamedOnly(s) {
			t.Errorf("%s is not named-only", s.Name())
		}
		np, ok := s.(NamedPrefixer)
		if !ok || np.NamePrefix() != "curve-" {
			t.Errorf("%s does not name the curve- prefix", s.Name())
		}
	}
	if inRegistry != 40 {
		t.Errorf("%d curve rows in the registry, want 40", inRegistry)
	}
	for _, n := range want {
		findScenario(t, n)
	}
}

func TestCurveLadderIsCompletePerShape(t *testing.T) {
	for shape := range curveBase {
		var conns []int
		for _, s := range Registry() {
			if !strings.HasPrefix(s.Name(), "curve-"+shape+"-") {
				continue
			}
			// Every name is curve-<shape>-<N>c with N all digits.
			rest := strings.TrimSuffix(strings.TrimPrefix(s.Name(), "curve-"+shape+"-"), "c")
			if rest == "" || strings.Trim(rest, "0123456789") != "" {
				continue
			}
			cfg := s.Workload(curveTarget)
			if s.Name() != "curve-"+shape+"-"+itoa(cfg.Connections)+"c" {
				t.Errorf("%s: name does not carry its connection count %d", s.Name(), cfg.Connections)
			}
			conns = append(conns, cfg.Connections)
		}
		sort.Ints(conns)
		if !slices.Equal(conns, wantLadder) {
			t.Errorf("%s ladder = %v, want %v", shape, conns, wantLadder)
		}
	}
}

// Each curve row equals its base row in every field but the name and the
// connection count.
func TestCurveRowsEqualTheirBase(t *testing.T) {
	featureSets := []servers.FeatureSet{
		{},
		{HTTP1: true},
		{HTTP2C: true},
		{StreamWriter: true},
		{HTTP1: true, StreamWriter: true},
		{HTTP1: true, HTTP2C: true},
		{HTTP1: true, HTTP2C: true, H2CUpgrade: true, Auto: true, WS: true, SSE: true, StreamWriter: true},
	}
	for shape, baseName := range curveBase {
		base := findScenario(t, baseName)
		baseCfg := base.Workload(curveTarget)
		for _, n := range wantLadder {
			name := "curve-" + shape + "-" + itoa(n) + "c"
			row := findScenario(t, name)

			cfg := row.Workload(curveTarget)
			if cfg.Connections != n {
				t.Errorf("%s Connections = %d, want %d", name, cfg.Connections, n)
			}
			// Same loadgen.Config but for the connection count (method, URL,
			// body, keep-alive mode, pool size, H2, pacing, ...).
			cfg.Connections = baseCfg.Connections
			if !reflect.DeepEqual(cfg, baseCfg) {
				t.Errorf("%s workload differs from %s:\n got %+v\nwant %+v", name, baseName, cfg, baseCfg)
			}
			if row.Category() != base.Category() {
				t.Errorf("%s category %q, %s has %q", name, row.Category(), baseName, base.Category())
			}
			if ErrorBudgetFor(row) != ErrorBudgetFor(base) {
				t.Errorf("%s error budget %v, %s has %v", name, ErrorBudgetFor(row), baseName, ErrorBudgetFor(base))
			}
			for _, fs := range featureSets {
				if row.Applicable(fs) != base.Applicable(fs) {
					t.Errorf("%s Applicable(%+v) = %v, %s has %v", name, fs, row.Applicable(fs), baseName, base.Applicable(fs))
				}
			}
			if ClientLoadOf(name) != ClientLoadOf(baseName) {
				t.Errorf("%s client load %q, %s has %q", name, ClientLoadOf(name), baseName, ClientLoadOf(baseName))
			}
			if got := ClientLoadOf(shape); got != ClientLoadOf(name) {
				t.Errorf("%s client load %q, shape row %s has %q", name, ClientLoadOf(name), shape, got)
			}

			// Struct level: the embedded base type with name and connections
			// blanked is the base's, field for field.
			switch r := row.(type) {
			case *CurveStaticScenario:
				b, ok := base.(*StaticScenario)
				if !ok {
					t.Fatalf("%s is %T, want *StaticScenario", baseName, base)
				}
				got, want := r.StaticScenario, *b
				got.name, got.Connections, want.name, want.Connections = "", 0, "", 0
				if !reflect.DeepEqual(got, want) {
					t.Errorf("%s fields differ from %s:\n got %+v\nwant %+v", name, baseName, got, want)
				}
			case *CurveStreamWriterScenario:
				b, ok := base.(*StreamWriterScenario)
				if !ok {
					t.Fatalf("%s is %T, want *StreamWriterScenario", baseName, base)
				}
				got, want := r.StaticScenario, b.StaticScenario
				got.name, got.Connections, want.name, want.Connections = "", 0, "", 0
				if !reflect.DeepEqual(got, want) {
					t.Errorf("%s fields differ from %s:\n got %+v\nwant %+v", name, baseName, got, want)
				}
			case *CurveConcurrencyScenario:
				b, ok := base.(*ConcurrencyScenario)
				if !ok {
					t.Fatalf("%s is %T, want *ConcurrencyScenario", baseName, base)
				}
				got, want := r.ConcurrencyScenario, *b
				got.name, got.Connections, got.profile = "", 0, ""
				want.name, want.Connections, want.profile = "", 0, ""
				if !reflect.DeepEqual(got, want) {
					t.Errorf("%s fields differ from %s:\n got %+v\nwant %+v", name, baseName, got, want)
				}
			default:
				t.Errorf("%s is %T, want a curve scenario type", name, row)
			}
		}
	}
}

// The workloads the server side has to answer, by shape: the routes of
// servers/celeris and servers/celeris_v1511.
func TestCurveRowsHitTheBaseRoutes(t *testing.T) {
	cases := []struct {
		shape, method, path string
		body                int
		close               bool
	}{
		{"get-simple", "GET", "/", 0, false},
		{"post-4k", "POST", "/upload", 4096, false},
		{"churn-close", "GET", "/", 0, true},
		{"sw-short", "GET", "/sw-short", 0, false},
		{"sw-mw4-echo", "GET", "/sw-mw4-echo", 0, false},
	}
	for _, c := range cases {
		for _, n := range wantLadder {
			name := "curve-" + c.shape + "-" + itoa(n) + "c"
			cfg := findScenario(t, name).Workload(curveTarget)
			if cfg.Method != c.method || cfg.URL != curveTarget+c.path {
				t.Errorf("%s = %s %s, want %s %s%s", name, cfg.Method, cfg.URL, c.method, curveTarget, c.path)
			}
			if len(cfg.Body) != c.body {
				t.Errorf("%s body = %d bytes, want %d", name, len(cfg.Body), c.body)
			}
			if cfg.DisableKeepAlive != c.close {
				t.Errorf("%s DisableKeepAlive = %v, want %v", name, cfg.DisableKeepAlive, c.close)
			}
			if c.close && cfg.PoolSize != 1 {
				t.Errorf("%s PoolSize = %d, want 1", name, cfg.PoolSize)
			}
			if cfg.HTTP2 || cfg.Rate != 0 || cfg.MaxRPS != 0 || cfg.Duration != 0 || cfg.Warmup != 0 {
				t.Errorf("%s must be an unpaced H1 saturation row: %+v", name, cfg)
			}
		}
	}
}

func TestCurveRowsSortBetweenChurnCloseAndDriver(t *testing.T) {
	names := registryNames()
	idx := func(n string) int {
		i := slices.Index(names, n)
		if i < 0 {
			t.Fatalf("%q not in Registry()", n)
		}
		return i
	}
	first, last := idx(CurveScenarioNames[0]), idx(CurveScenarioNames[0])
	for _, n := range CurveScenarioNames {
		first, last = min(first, idx(n)), max(last, idx(n))
	}
	if last-first+1 != len(CurveScenarioNames) {
		t.Errorf("curve rows are not contiguous in the registry: %d..%d for %d rows", first, last, len(CurveScenarioNames))
	}
	if idx("churn-close") >= first {
		t.Error("churn-close does not sort before the curve rows")
	}
	for _, n := range names {
		if strings.HasPrefix(n, "driver-") && idx(n) < last {
			t.Errorf("%s sorts before a curve row", n)
		}
	}
}

// A glob selects the curve rows only through an include pattern that starts
// with "curve-"; no other pattern, "*/*" included, does, and the sw-* rows are
// not reached by it.
func TestCurveRowsAreSelectedOnlyByCurvePatterns(t *testing.T) {
	row := findScenario(t, "curve-sw-short-64c")
	for _, tc := range []struct {
		include []string
		want    int
	}{
		{[]string{"*/*"}, 0},
		{[]string{"*"}, 0},
		{[]string{"*/celeris-epoll-h1-async"}, 0},
		{[]string{"sw-*/celeris-*"}, 0},
		{[]string{"sw-short/*"}, 0},
		{[]string{"curve-*/celeris-epoll-h1-async"}, 1},
		{[]string{"curve-sw-*/celeris-epoll-h1-async"}, 1},
		{[]string{"curve-sw-short-64c/*"}, 1},
		{[]string{"curve-get-simple-16c/*", "*/*"}, 0}, // names another row
		{[]string{"curve-post-4k-*/celeris-epoll-h1-async"}, 0},
		{[]string{"curve-get-simple-16c/*", "curve-sw-short-6?c/*"}, 1},
		{[]string{"*/*", "curve-*/celeris-*"}, 1},
	} {
		if got := SelectablePatterns(row, tc.include); len(got) != tc.want {
			t.Errorf("SelectablePatterns(%s, %v) = %v, want %d pattern(s)", row.Name(), tc.include, got, tc.want)
		}
	}
	// The existing named-only rows are not selected by a curve- pattern, and
	// a row that is not named-only keeps every pattern.
	for _, n := range StreamWriterScenarioNames {
		if got := SelectablePatterns(findScenario(t, n), []string{"curve-*/celeris-epoll-h1-async"}); len(got) != 0 {
			t.Errorf("%s selected by a curve- pattern: %v", n, got)
		}
	}
	if got := SelectablePatterns(findScenario(t, "post-4k"), []string{"*/*", "curve-*/x"}); len(got) != 2 {
		t.Errorf("post-4k lost patterns: %v", got)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
