package servers

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestAcceptColumns pins the idle-gap acceptance columns (accept_columns.go): the counts, that each candidate
// column is the main adapter with only Name changed, that each twin is the screen twin with only Name
// changed, the scenario list, AcceptColumnNames, and that nothing is Baseline.
func TestAcceptColumns(t *testing.T) {
	engines := []string{"adaptive-h1-async", "adaptive-auto+upg-async"}

	// sameExceptName reports whether two adapters are equal in every field but Name.
	sameExceptName := func(a, b Adapter) bool {
		a.Name, b.Name = "", ""
		return reflect.DeepEqual(a, b)
	}

	var gap, fresh int
	wantAll := map[string]bool{}
	check := func(name, main string, twin bool) {
		t.Helper()
		wantAll[name] = true
		a, ok := Registry[name]
		if !ok {
			t.Errorf("%s is not registered", name)
			return
		}
		if a.Name != name {
			t.Errorf("%s: Name field is %q", name, a.Name)
		}
		if a.Baseline {
			t.Errorf("%s is Baseline: invisible with baseline=false", name)
		}
		if !slices.Contains(Names(), name) {
			t.Errorf("%s is not in Names()", name)
		}
		if twin {
			ref := Registry[main+"-v1511-b1"] // the screen twin
			if !sameExceptName(a, ref) {
				t.Errorf("%s differs from the screen twin %s-v1511-b1 in a field other than Name", name, main)
			}
			if gb, _ := a.Bin.(GoBinary); gb.ModuleDir != BaselineModule || a.Framework != "celeris-baseline" || a.FrameworkVersion != BaselineCelerisVersion {
				t.Errorf("%s: twin must run %s as celeris-baseline %s", name, BaselineModule, BaselineCelerisVersion)
			}
		} else if !sameExceptName(a, Registry[main]) {
			t.Errorf("%s differs from %s in a field other than Name", name, main)
		}
	}

	for _, e := range engines {
		m := "celeris-" + e
		for _, s := range []string{"-gap", "-gap-vmain"} {
			check(m+s, m, false)
			gap++
		}
		for _, s := range []string{"-gap-v1511-b1", "-gap-v1511-b2"} {
			check(m+s, m, true)
			gap++
		}
		// The four GAP columns run back to back in Names() order.
		names := Names()
		i := slices.Index(names, m+"-gap")
		if i < 0 || i+4 > len(names) || !slices.Equal(names[i:i+4], []string{m + "-gap", m + "-gap-v1511-b1", m + "-gap-v1511-b2", m + "-gap-vmain"}) {
			t.Errorf("%s: the GAP columns are not contiguous in Names() order gap, b1, b2, vmain", m)
		}
		n := 1
		if e == "adaptive-h1-async" {
			n = 15
		}
		for i := 1; i <= n; i++ {
			nn := strconv.Itoa(i)
			if i < 10 {
				nn = "0" + nn
			}
			check(m+"-fr"+nn, m, false)
			check(m+"-fr"+nn+"-v1511", m, true)
			fresh += 2
		}
	}
	if gap != 8 {
		t.Errorf("gap columns checked: %d, want 8", gap)
	}
	if fresh != 32 {
		t.Errorf("fresh columns checked: %d, want 32 (15+15 for adaptive-h1-async, 1+1 for adaptive-auto+upg-async)", fresh)
	}
	// The auto+upg engine has exactly one fresh column pair, the h1 engine exactly 15.
	for _, n := range []string{"celeris-adaptive-auto+upg-async-fr02", "celeris-adaptive-auto+upg-async-fr02-v1511", "celeris-adaptive-h1-async-fr16", "celeris-adaptive-h1-async-fr16-v1511"} {
		if _, ok := Registry[n]; ok {
			t.Errorf("%s must not exist", n)
		}
	}

	// AcceptColumnNames: sorted, complete, no more.
	got := AcceptColumnNames()
	if !slices.IsSorted(got) {
		t.Errorf("AcceptColumnNames is not sorted: %v", got)
	}
	if len(got) != 40 || len(got) != len(wantAll) {
		t.Errorf("AcceptColumnNames has %d names, want 40 (8 gap + 32 fresh), checked %d", len(got), len(wantAll))
	}
	for _, n := range got {
		if !wantAll[n] {
			t.Errorf("AcceptColumnNames lists %s, which the test did not expect", n)
		}
	}
	// It returns a copy: mutating it does not change the next answer.
	got[0] = "zzz"
	if AcceptColumnNames()[0] == "zzz" {
		t.Errorf("AcceptColumnNames returns its internal slice")
	}
	// Every registered column of this shape is in the list (no stray registration).
	for n := range Registry {
		if strings.HasPrefix(n, "celeris-adaptive-") && (strings.Contains(n, "-gap") || strings.Contains(n, "-fr") || strings.HasSuffix(n, "-v1511")) && !wantAll[n] {
			t.Errorf("%s looks like an acceptance column but is not one of the 40", n)
		}
	}

	// The scenario list: the screen's 15, in name order, one per frNN column.
	screen := []string{"churn-close", "driver-mc-get", "driver-mc-multiget", "driver-pg-read", "driver-pg-read-range",
		"driver-pgsql-read", "driver-redis-pipeline", "get-json-1k", "get-simple", "get-simple-512c", "post-4k",
		"sse-fanout-128", "sw-mw4-echo", "sw-short", "ws-echo"}
	if len(AcceptFreshScenarios) != 15 || !slices.IsSorted(AcceptFreshScenarios) || !slices.Equal(AcceptFreshScenarios, screen) {
		t.Errorf("AcceptFreshScenarios = %v, want the screen's 15 in name order %v", AcceptFreshScenarios, screen)
	}
	if AcceptFreshScenarios[0] != "churn-close" || AcceptFreshScenarios[14] != "ws-echo" {
		t.Errorf("fr01 must run churn-close and fr15 ws-echo")
	}
}
