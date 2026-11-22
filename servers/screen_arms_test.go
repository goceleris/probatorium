package servers

import (
	"sort"
	"strings"
	"testing"
)

// TestScreenArms pins the pre-freeze screen registry (screen_arms.go): per loop engine four columns, A1 A2 the
// main binary, B1 B2 the v1.5.11 module, same Engine and Capabilities, never Baseline (so visible with baseline=false),
// sorted order A1 B1 B2 A2, and no std-h1 arms.
func TestScreenArms(t *testing.T) {
	engines := []string{"epoll-h1-sync", "epoll-h1-async", "epoll-auto+upg-async", "iouring-h1-sync", "iouring-h1-async",
		"iouring-auto+upg-async", "adaptive-h1-async", "adaptive-auto+upg-async"}
	var arms []string
	for n := range Registry {
		if strings.HasSuffix(n, "-v1511-b1") || strings.HasSuffix(n, "-v1511-b2") || strings.HasSuffix(n, "-vmain") {
			arms = append(arms, n)
		}
	}
	if len(arms) != 24 {
		t.Fatalf("screen arms: %d registered, want 24 (8 engines x 3)", len(arms))
	}
	names := Names()
	idx := map[string]int{}
	for i, n := range names {
		idx[n] = i
	}
	for _, e := range engines {
		m := Registry["celeris-"+e]
		order := []string{"celeris-" + e, "celeris-" + e + "-v1511-b1", "celeris-" + e + "-v1511-b2", "celeris-" + e + "-vmain"}
		for i, n := range order {
			a, ok := Registry[n]
			if !ok {
				t.Fatalf("%s missing", n)
			}
			if a.Baseline {
				t.Errorf("%s is Baseline: invisible with baseline=false", n)
			}
			// BP direct test: only A2 (-vmain) carries a column env, SO_BUSY_POLL on at 50 us (the Config field, same binary); A1 B1 B2 none.
			wantEnv := 0
			if i == 3 {
				wantEnv = 1
			}
			if a.Engine != m.Engine || a.Capabilities != m.Capabilities || a.Category != m.Category || len(a.SUTEnv) != wantEnv {
				t.Errorf("%s: engine/capabilities/category differ from main, or SUTEnv %v (want %d entries, only A2 has one)", n, a.SUTEnv, wantEnv)
			}
			if i == 3 && a.SUTEnv["PROBATORIUM_CELERIS_BUSY_POLL_US"] != "50" {
				t.Errorf("%s: A2 must carry PROBATORIUM_CELERIS_BUSY_POLL_US=50, got %v", n, a.SUTEnv)
			}
			wantB := i == 1 || i == 2
			gb, _ := a.Bin.(GoBinary)
			if wantB {
				if gb.ModuleDir != BaselineModule || a.Framework != "celeris-baseline" || a.FrameworkVersion != BaselineCelerisVersion {
					t.Errorf("%s: B arm must run %s as celeris-baseline %s, got %q %q %q", n, BaselineModule, BaselineCelerisVersion, gb.ModuleDir, a.Framework, a.FrameworkVersion)
				}
			} else if gb.ModuleDir != "servers/celeris" || a.Framework != "celeris" {
				t.Errorf("%s: A arm must run servers/celeris as framework celeris, got %q %q", n, gb.ModuleDir, a.Framework)
			}
			if i > 0 && idx[n] != idx[order[0]]+i {
				t.Errorf("%s: not contiguous after %s in Names() order (A1 B1 B2 A2)", n, order[0])
			}
		}
	}
	// the no-reserve arm (celeris#1301): same binary and engine as main, only the SUT environment differs, sorted right after A2
	for _, e := range engines {
		n := "celeris-" + e + "-wgomaxprocs"
		a, ok := Registry[n]
		if !ok {
			t.Fatalf("%s missing", n)
		}
		m := Registry["celeris-"+e]
		gb, _ := a.Bin.(GoBinary)
		if a.Baseline || a.Engine != m.Engine || a.Capabilities != m.Capabilities || a.Framework != "celeris" || gb.ModuleDir != "servers/celeris" ||
			len(a.SUTEnv) != 1 || a.SUTEnv["PROBATORIUM_CELERIS_WORKERS"] != "gomaxprocs" {
			t.Errorf("%s: must be the main binary and engine with only SUTEnv PROBATORIUM_CELERIS_WORKERS=gomaxprocs: %+v", n, a)
		}
		if idx[n] != idx["celeris-"+e+"-vmain"]+1 {
			t.Errorf("%s: not directly after the -vmain arm in Names() order", n)
		}
	}
	for _, n := range []string{"celeris-std-h1-v1511-b1", "celeris-std-h1-vmain"} {
		if _, ok := Registry[n]; ok {
			t.Errorf("%s must not exist (no std-h1 arms)", n)
		}
	}
	sort.Strings(arms)
}
