package scenarios

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/goceleris/probatorium/servers"
)

// wantCycleNames is the 36 cycle rows in run order, written out here and not
// taken from CycleScenarioNames, so a change to the names has to change this test.
func wantCycleNames() []string {
	var out []string
	for _, blk := range []string{"c", "p", "q"} {
		for nn := 1; nn <= 4; nn++ {
			for _, k := range []string{"a-burst", "b-idle1", "b-idle2"} {
				out = append(out, fmt.Sprintf("c-cy%s-%02d-%s", blk, nn, k))
			}
		}
	}
	return out
}

// cycleBase is the existing scenario each cycle row copies, by block and kind.
func cycleBase(name string) string {
	switch {
	case strings.HasSuffix(name, "-b-idle1"), strings.HasSuffix(name, "-b-idle2"):
		return "b-idle-90s-1"
	case strings.HasPrefix(name, "c-cyc-"):
		return "a-burst-512c"
	case strings.HasPrefix(name, "c-cyp-"):
		return "curve-post-4k-64c"
	}
	return "curve-churn-close-128c"
}

func TestCycleRowsExistInRunOrder(t *testing.T) {
	want := wantCycleNames()
	if len(want) != 36 {
		t.Fatalf("test list has %d rows, want 36", len(want))
	}
	if !slices.Equal(CycleScenarioNames, want) {
		t.Fatalf("CycleScenarioNames = %v, want %v", CycleScenarioNames, want)
	}
	// Literal spot checks of the order a column runs them in.
	for i, n := range map[int]string{
		0: "c-cyc-01-a-burst", 1: "c-cyc-01-b-idle1", 2: "c-cyc-01-b-idle2", 3: "c-cyc-02-a-burst",
		11: "c-cyc-04-b-idle2", 12: "c-cyp-01-a-burst", 23: "c-cyp-04-b-idle2",
		24: "c-cyq-01-a-burst", 35: "c-cyq-04-b-idle2",
	} {
		if CycleScenarioNames[i] != n {
			t.Errorf("CycleScenarioNames[%d] = %q, want %q", i, CycleScenarioNames[i], n)
		}
	}
	// The registry holds exactly these 36 under the prefix, in name order, one
	// after the other: the order a column that selects them runs them in.
	names := registryNames()
	var got []string
	first := -1
	for i, n := range names {
		if strings.HasPrefix(n, CyclePrefix) {
			if first < 0 {
				first = i
			}
			got = append(got, n)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("registry rows with prefix %q = %v, want %v", CyclePrefix, got, want)
	}
	if !slices.Equal(names[first:first+len(want)], want) {
		t.Errorf("the cycle rows are not contiguous in the registry")
	}
	if !slices.IsSorted(want) {
		t.Error("the cycle rows are not in name order, so a column would not run them in this order")
	}
}

// Where the rows sort against the others: after every a- and b- row (the idle-gap
// rows), BEFORE churn-close and the curve- rows ('-' sorts before 'h' and 'u'),
// before every z- row. The first five registry rows stay the idle-gap rows.
func TestCycleRowsSortAfterTheIdleGapRowsAndBeforeTheScreenCells(t *testing.T) {
	names := registryNames()
	idx := func(n string) int {
		i := slices.Index(names, n)
		if i < 0 {
			t.Fatalf("%q not in Registry()", n)
		}
		return i
	}
	first, last := idx(CycleScenarioNames[0]), idx(CycleScenarioNames[len(CycleScenarioNames)-1])
	for _, n := range []string{"a-burst-512c", "b-idle-90s-1", "b-idle-90s-2", "b-probe-90s-1", "b-probe-90s-2"} {
		if idx(n) >= first {
			t.Errorf("%s does not sort before the cycle rows", n)
		}
	}
	for _, n := range []string{"churn-close", "curve-churn-close-16c", "curve-post-4k-64c", "driver-mc-get", "get-simple", "get-simple-512c", "post-4k", "sw-short", "ws-echo"} {
		if idx(n) <= last {
			t.Errorf("%s does not sort after the cycle rows", n)
		}
	}
	for _, n := range []string{"z-sse-beside-gets", "z-upload-64k"} {
		if idx(n) <= last {
			t.Errorf("%s does not sort after the cycle rows", n)
		}
	}
	if !slices.Equal(names[:5], []string{"a-burst-512c", "b-idle-90s-1", "b-idle-90s-2", "b-probe-90s-1", "b-probe-90s-2"}) {
		t.Errorf("first registry rows = %v", names[:5])
	}
	if idx("c-cyc-04-b-idle2") >= idx("c-cyp-01-a-burst") || idx("c-cyp-04-b-idle2") >= idx("c-cyq-01-a-burst") {
		t.Error("block order is not c-cyc, c-cyp, c-cyq")
	}
}

// Each cycle row is its base row with a new name and nothing else.
func TestCycleRowsEqualTheirBase(t *testing.T) {
	const target = "http://10.0.0.2:8080"
	fs := []servers.FeatureSet{{}, {HTTP1: true}, {HTTP2C: true}, {HTTP1: true, HTTP2C: true, Auto: true}}
	for _, n := range wantCycleNames() {
		row := findScenario(t, n)
		base := findScenario(t, cycleBase(n))
		if got, want := row.Workload(target), base.Workload(target); !reflect.DeepEqual(got, want) {
			t.Errorf("%s workload differs from %s:\n got %+v\nwant %+v", n, base.Name(), got, want)
		}
		if row.Category() != base.Category() {
			t.Errorf("%s category %q, %s has %q", n, row.Category(), base.Name(), base.Category())
		}
		if ErrorBudgetFor(row) != ErrorBudgetFor(base) {
			t.Errorf("%s error budget %v, %s has %v", n, ErrorBudgetFor(row), base.Name(), ErrorBudgetFor(base))
		}
		for _, f := range fs {
			if row.Applicable(f) != base.Applicable(f) {
				t.Errorf("%s Applicable(%+v) = %v, %s has %v", n, f, row.Applicable(f), base.Name(), base.Applicable(f))
			}
		}
		if ClientLoadOf(n) != ClientLoadOf(base.Name()) {
			t.Errorf("%s client load %s, %s has %s", n, ClientLoadOf(n), base.Name(), ClientLoadOf(base.Name()))
		}
		if cfg := row.Workload(target); cfg.Duration != 0 || cfg.Warmup != 0 {
			t.Errorf("%s sets Duration/Warmup; the runner fills them", n)
		}
	}
}

// The literal shapes of the three burst rows and the idle row, so a wrong base
// is caught by value and not only by comparison with the base it names.
func TestCycleRowShapes(t *testing.T) {
	const target = "http://10.0.0.2:8080"
	for nn := 1; nn <= 4; nn++ {
		g := findScenario(t, fmt.Sprintf("c-cyc-%02d-a-burst", nn)).Workload(target)
		if g.Method != "GET" || g.URL != target+"/" || g.Connections != 512 || g.DisableKeepAlive || len(g.Body) != 0 || g.Rate != 0 || g.MaxRPS != 0 {
			t.Errorf("block G burst %d = %+v, want unpaced keep-alive GET / at 512 connections", nn, g)
		}
		if bs, ok := findScenario(t, fmt.Sprintf("c-cyc-%02d-a-burst", nn)).(*CycleBurstScenario); !ok || bs.Profile() != ProfileHi512 {
			t.Errorf("block G burst %d is not a *CycleBurstScenario of profile %s", nn, ProfileHi512)
		}
		p := findScenario(t, fmt.Sprintf("c-cyp-%02d-a-burst", nn)).Workload(target)
		if p.Method != "POST" || p.URL != target+"/upload" || len(p.Body) != 4*1024 || p.Connections != 64 || p.DisableKeepAlive || p.Rate != 0 || p.MaxRPS != 0 {
			t.Errorf("block P burst %d = %+v, want unpaced keep-alive POST /upload, 4 KiB body, 64 connections", nn, p)
		}
		q := findScenario(t, fmt.Sprintf("c-cyq-%02d-a-burst", nn)).Workload(target)
		if q.Method != "GET" || q.URL != target+"/" || q.Connections != 128 || !q.DisableKeepAlive || len(q.Body) != 0 || q.Rate != 0 || q.MaxRPS != 0 {
			t.Errorf("block Q burst %d = %+v, want unpaced GET / with Connection: close at 128 connections", nn, q)
		}
		for _, blk := range []string{"c", "p", "q"} {
			for _, k := range []string{"b-idle1", "b-idle2"} {
				n := fmt.Sprintf("c-cy%s-%02d-%s", blk, nn, k)
				s := findScenario(t, n)
				cfg := s.Workload(target)
				if cfg.Connections != 1 || cfg.Rate != 0.1 || cfg.MaxRPS != 1 || cfg.Method != "GET" || cfg.URL != target+"/" ||
					cfg.DisableKeepAlive || cfg.HTTP2 || cfg.Mode != "" || len(cfg.Body) != 0 {
					t.Errorf("%s = %+v, want one connection, 0.1 requests/s, 1 request/s in the warmup, plain GET /", n, cfg)
				}
				if s.Category() != CategoryConcurrency || ClientLoadOf(n) != LoadLight {
					t.Errorf("%s category %q client load %s, want %q light", n, s.Category(), ClientLoadOf(n), CategoryConcurrency)
				}
				if _, ok := s.(*CycleIdleScenario); !ok {
					t.Errorf("%s is %T, want *CycleIdleScenario", n, s)
				}
			}
		}
	}
	// The three burst rows' classes: G and P are heavy like their bases, Q is the churn class.
	for n, want := range map[string]ClientLoad{"c-cyc-01-a-burst": LoadHeavy, "c-cyp-01-a-burst": LoadHeavy, "c-cyq-01-a-burst": LoadLight} {
		if ClientLoadOf(n) != want {
			t.Errorf("%s client load = %s, want %s", n, ClientLoadOf(n), want)
		}
	}
}

// The paced rows pass loadgen's validation the way the runner builds the config.
func TestCycleIdleRowsPassLoadgenValidation(t *testing.T) {
	for _, n := range CycleScenarioNames {
		if !strings.HasSuffix(n, "-b-idle1") && !strings.HasSuffix(n, "-b-idle2") {
			continue
		}
		cfg := findScenario(t, n).Workload("http://127.0.0.1:8080")
		cfg.Duration, cfg.Warmup = 45e9, 10e9
		cfg.Workers = cfg.Connections
		if err := cfg.Validate(); err != nil {
			t.Errorf("%s: loadgen rejects the config: %v", n, err)
		}
	}
}

// "*/*" and every other wildcard leave the cycle rows out; a pattern that names a
// row, or starts with "c-cy" and matches its name, selects it.
func TestCycleRowsAreNamedOnlyAndSelectedByCyclePatterns(t *testing.T) {
	const col = "celeris-adaptive-h1-async-cy"
	for _, n := range wantCycleNames() {
		row := findScenario(t, n)
		if !IsNamedOnly(row) {
			t.Errorf("%s is not named-only", n)
		}
		if np, ok := row.(NamedPrefixer); !ok || np.NamePrefix() != "c-cy" {
			t.Errorf("%s does not name the c-cy prefix", n)
		}
		for _, include := range [][]string{
			{"*/*"}, {"*"}, {"*/" + col}, {"*/celeris-*"}, {"c-*/" + col}, {"c-*/*"}, {"churn-close/*"}, {"curve-*/" + col},
			{"a-burst-512c/" + col}, {"b-idle-90s-1/" + col}, {"z-*/" + col},
		} {
			if got := SelectablePatterns(row, include); len(got) != 0 {
				t.Errorf("SelectablePatterns(%s, %v) = %v, want none", n, include, got)
			}
		}
		for _, include := range [][]string{
			{n + "/" + col}, {n + "/*"}, {"c-cy*/" + col}, {"c-cy?-*/" + col}, {n[:len("c-cyc-0")] + "?-*/" + col},
			{"*/*", "c-cy*/celeris-*"}, {"post-4k/*", n + "/*"},
		} {
			if got := SelectablePatterns(row, include); len(got) == 0 {
				t.Errorf("SelectablePatterns(%s, %v) = none, want a pattern", n, include)
			}
		}
	}
	// A block pattern reaches its own block and no other; "c-cy*" reaches all 36.
	for _, tc := range []struct {
		pattern string
		want    []string
	}{
		{"c-cyc-*/" + col, cycleNames(CycleBlockG)},
		{"c-cyp-*/" + col, cycleNames(CycleBlockP)},
		{"c-cyq-*/" + col, cycleNames(CycleBlockQ)},
		{"c-cy*/" + col, wantCycleNames()},
		{"c-cyc-01-*/" + col, cycleNames(CycleBlockG)[:3]},
	} {
		var got []string
		for _, s := range Registry() {
			if len(SelectablePatterns(s, []string{tc.pattern})) > 0 && strings.HasPrefix(s.Name(), "c-cy") {
				got = append(got, s.Name())
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("pattern %q selects %v, want %v", tc.pattern, got, tc.want)
		}
	}
	// No other named-only row is reached by a c-cy pattern, and a row that is
	// not named-only keeps every pattern.
	for _, s := range Registry() {
		if strings.HasPrefix(s.Name(), "c-cy") {
			continue
		}
		if got := SelectablePatterns(s, []string{"c-cy*/" + col}); IsNamedOnly(s) && len(got) != 0 {
			t.Errorf("%s selected by a c-cy pattern: %v", s.Name(), got)
		}
	}
	if got := SelectablePatterns(findScenario(t, "post-4k"), []string{"*/*", "c-cy*/x"}); len(got) != 2 {
		t.Errorf("post-4k lost patterns: %v", got)
	}
}
