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
		"iouring-auto+upg-async", "adaptive-h1-async", "adaptive-h1-sync", "adaptive-auto+upg-async"}
	// The screen arms are counted by exact name: the acceptance columns (accept_columns.go) carry the same
	// suffixes ("-gap-v1511-b1", "-gap-vmain") and are not screen arms.
	accept := map[string]bool{}
	for _, n := range AcceptColumnNames() {
		accept[n] = true
	}
	// The CTL columns (ctl_columns.go, throwaway) sit between two arms of celeris-iouring-h1-async, celeris-epoll-h1-async
	// and celeris-adaptive-h1-async: "-bp-a" between "<E>" and "-v1511-b1", "-vbp-b" between "-v1511-b2" and "-vmain",
	// "-ctll-*" and "-ctlo-*" between "<E>" and "-v1511-b1" of the adaptive column. None ends in a screen-arm suffix.
	ctl := map[string]bool{}
	for _, n := range CtlColumnNames() {
		ctl[n] = true
	}
	var arms []string
	for n := range Registry {
		if accept[n] {
			continue
		}
		if strings.HasSuffix(n, "-v1511-b1") || strings.HasSuffix(n, "-v1511-b2") || strings.HasSuffix(n, "-vmain") {
			arms = append(arms, n)
		}
	}
	if len(arms) != 27 {
		t.Fatalf("screen arms: %d registered, want 27 (9 engines x 3)", len(arms))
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
			if a.Engine != m.Engine || a.Capabilities != m.Capabilities || a.Category != m.Category || len(a.SUTEnv) != 0 {
				t.Errorf("%s: engine/capabilities/category/env differ from main", n)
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
			// A1 B1 B2 A2 in Names() order; only acceptance columns (accept_columns.go) may sit between two
			// arms: "-frNN", "-frNN-v1511", "-fxNN", "-fxNN-v1511" and "-gap*" sort between "<E>" and "<E>-v1511-b1".
			if i > 0 {
				if idx[n] <= idx[order[i-1]] {
					t.Errorf("%s: not after %s in Names() order (A1 B1 B2 A2)", n, order[i-1])
				}
				for _, between := range names[idx[order[i-1]]+1 : max(idx[n], idx[order[i-1]]+1)] {
					if !accept[between] && !ctl[between] {
						t.Errorf("%s: %s sits between %s and %s in Names() order", n, between, order[i-1], n)
					}
				}
			}
		}
	}
	for _, n := range []string{"celeris-std-h1-v1511-b1", "celeris-std-h1-vmain"} {
		if _, ok := Registry[n]; ok {
			t.Errorf("%s must not exist (no std-h1 arms)", n)
		}
	}
	sort.Strings(arms)
}
