package scenarios

import (
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/goceleris/probatorium/servers"
)

func registryNames() []string {
	var out []string
	for _, s := range Registry() {
		out = append(out, s.Name())
	}
	return out
}

func TestIdleGapNamesExistAndSortFirst(t *testing.T) {
	names := registryNames()
	idx := func(n string) int {
		i := slices.Index(names, n)
		if i < 0 {
			t.Fatalf("scenario %q not in Registry()", n)
		}
		return i
	}
	if !sort.StringsAreSorted(names) {
		t.Fatal("Registry() is not sorted by name")
	}
	// The five rows are the first five of the registry: burst, idle x2,
	// probe x2, then everything else.
	want := []string{"a-burst-512c", "b-idle-90s-1", "b-idle-90s-2", "b-probe-90s-1", "b-probe-90s-2"}
	if !slices.Equal(names[:len(want)], want) {
		t.Fatalf("first registry rows = %v, want %v", names[:len(want)], want)
	}
	for i := 1; i < len(want); i++ {
		if idx(want[i-1]) >= idx(want[i]) {
			t.Errorf("%s does not sort before %s", want[i-1], want[i])
		}
	}
	// Before churn-close (the first of the old list) and before every
	// get-simple row (the last).
	for _, later := range []string{"churn-close", "get-json", "get-simple", "get-simple-1c", "get-simple-512c", "sw-short"} {
		if idx("b-probe-90s-2") >= idx(later) {
			t.Errorf("b-probe-90s-2 does not sort before %s", later)
		}
	}
	if idx("churn-close") >= idx("get-simple-512c") {
		t.Error("churn-close does not sort before get-simple-512c")
	}
}

func TestBurstIsGetSimple512c(t *testing.T) {
	const target = "http://10.0.0.2:8080"
	burst := findScenario(t, BurstScenarioName)
	ref := findScenario(t, "get-simple-512c")
	cfg := burst.Workload(target)
	if cfg.Connections != 512 {
		t.Errorf("a-burst-512c Connections = %d, want 512", cfg.Connections)
	}
	if cfg.Method != "GET" || cfg.URL != target+"/" {
		t.Errorf("a-burst-512c = %s %s, want GET %s/", cfg.Method, cfg.URL, target)
	}
	if cfg.Rate != 0 || cfg.MaxRPS != 0 {
		t.Errorf("a-burst-512c Rate=%v MaxRPS=%d, want an unpaced saturation cell", cfg.Rate, cfg.MaxRPS)
	}
	// Same workload as get-simple-512c, field for field.
	rc := ref.Workload(target)
	if cfg.URL != rc.URL || cfg.Method != rc.Method || cfg.Connections != rc.Connections ||
		cfg.Rate != rc.Rate || cfg.MaxRPS != rc.MaxRPS || cfg.DisableKeepAlive != rc.DisableKeepAlive ||
		cfg.HTTP2 != rc.HTTP2 || string(cfg.Body) != string(rc.Body) {
		t.Errorf("a-burst-512c workload %+v differs from get-simple-512c %+v", cfg, rc)
	}
	if burst.Category() != ref.Category() {
		t.Errorf("a-burst-512c category %q, get-simple-512c %q", burst.Category(), ref.Category())
	}
	if bs, ok := burst.(*ConcurrencyScenario); !ok || bs.Profile() != ProfileHi512 {
		t.Errorf("a-burst-512c is %T, want *ConcurrencyScenario with profile %s", burst, ProfileHi512)
	}
	if ClientLoadOf(BurstScenarioName) != LoadHeavy {
		t.Error("a-burst-512c must take the heavy client lock like get-simple-512c")
	}
	fs := servers.FeatureSet{HTTP1: true}
	if !burst.Applicable(fs) || burst.Applicable(servers.FeatureSet{}) {
		t.Error("a-burst-512c must apply exactly to HTTP/1.1 servers")
	}
}

func TestPacedRowsAreOneConnectionAtALowRate(t *testing.T) {
	const target = "http://10.0.0.2:8080"
	cases := []struct {
		names []string
		rate  float64
	}{
		{IdleScenarioNames, 0.1},
		{ProbeScenarioNames, 0.2},
	}
	for _, tc := range cases {
		if len(tc.names) != 2 {
			t.Fatalf("%v: %d cells, want 2 (two measured windows make the 90 s stretch)", tc.names, len(tc.names))
		}
		for _, n := range tc.names {
			s := findScenario(t, n)
			cfg := s.Workload(target)
			if cfg.Connections != 1 {
				t.Errorf("%s Connections = %d, want 1", n, cfg.Connections)
			}
			if cfg.Rate != tc.rate {
				t.Errorf("%s Rate = %v, want %v", n, cfg.Rate, tc.rate)
			}
			// One request every 5 s at the fastest: 0.2 per second.
			if cfg.Rate <= 0 || cfg.Rate > 0.2 {
				t.Errorf("%s Rate = %v, want in (0, 0.2]", n, cfg.Rate)
			}
			// The warmup runs loadgen's saturation worker; MaxRPS must hold
			// it at one request a second.
			if cfg.MaxRPS != 1 {
				t.Errorf("%s MaxRPS = %d, want 1 (warmup cap)", n, cfg.MaxRPS)
			}
			if cfg.Method != "GET" || cfg.URL != target+"/" {
				t.Errorf("%s = %s %s, want GET %s/", n, cfg.Method, cfg.URL, target)
			}
			if cfg.DisableKeepAlive || cfg.HTTP2 || cfg.Mode != "" || len(cfg.Body) != 0 {
				t.Errorf("%s must be a plain keep-alive H1 GET: %+v", n, cfg)
			}
			if cfg.Duration != 0 || cfg.Warmup != 0 {
				t.Errorf("%s sets Duration/Warmup (%v/%v); the runner fills them", n, cfg.Duration, cfg.Warmup)
			}
			if s.Category() != CategoryConcurrency {
				t.Errorf("%s category = %q, want %q", n, s.Category(), CategoryConcurrency)
			}
			if ClientLoadOf(n) != LoadLight {
				t.Errorf("%s must be a light client-load row", n)
			}
			if ErrorBudgetFor(s) != DefaultErrorBudget {
				t.Errorf("%s error budget = %v, want the default", n, ErrorBudgetFor(s))
			}
			if IsNamedOnly(s) {
				t.Errorf("%s is named-only; it must run under a plain */* glob", n)
			}
		}
	}
}

// TestPacedRowsPassLoadgenValidation builds the loadgen config the way the
// runner does (a duration and a warmup written over the workload, Workers
// from Connections) and has loadgen validate it.
func TestPacedRowsPassLoadgenValidation(t *testing.T) {
	for _, n := range append(slices.Clone(IdleScenarioNames), ProbeScenarioNames...) {
		cfg := findScenario(t, n).Workload("http://127.0.0.1:8080")
		cfg.Duration = 45 * time.Second
		cfg.Warmup = 10 * time.Second
		cfg.Workers = cfg.Connections
		if err := cfg.Validate(); err != nil {
			t.Errorf("%s: loadgen rejects the config: %v", n, err)
		}
		// Offered load of the measured window, requests/s: at most the one
		// request per 5 s of the probe.
		if got := cfg.Rate * float64(cfg.Workers); got > 0.2 {
			t.Errorf("%s offers %v requests/s, want at most 0.2", n, got)
		}
	}
}
