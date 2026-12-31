package servers

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestAcceptColumns pins the idle-gap acceptance columns (accept_columns.go): the counts, that each candidate
// column is the main adapter with only Name changed, that each twin is the screen twin with only Name
// changed, the scenario lists, AcceptColumnNames, and that nothing is Baseline. The fx columns and the
// sync columns are also pinned by literal name in TestAcceptExtraColumnsByName.
func TestAcceptColumns(t *testing.T) {
	engines := []string{"adaptive-h1-async", "adaptive-h1-sync", "adaptive-auto+upg-async"}

	// sameExceptName reports whether two adapters are equal in every field but Name.
	sameExceptName := func(a, b Adapter) bool {
		a.Name, b.Name = "", ""
		return reflect.DeepEqual(a, b)
	}

	var gap, fresh, fx int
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
		switch e {
		case "adaptive-h1-async":
			n = 15
		case "adaptive-h1-sync":
			n = 0 // no frNN columns: its cells are the fx set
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
		// The fx set: one pair per cell of the extra list of the engine.
		nx := map[string]int{"adaptive-h1-async": 4, "adaptive-h1-sync": 2}[e]
		for i := 1; i <= nx; i++ {
			nn := "0" + strconv.Itoa(i)
			check(m+"-fx"+nn, m, false)
			check(m+"-fx"+nn+"-v1511", m, true)
			fx += 2
		}
	}
	if gap != 12 {
		t.Errorf("gap columns checked: %d, want 12 (4 per engine, 3 engines)", gap)
	}
	if fx != 12 {
		t.Errorf("fx columns checked: %d, want 12 (8 for adaptive-h1-async, 4 for adaptive-h1-sync)", fx)
	}
	if fresh != 32 {
		t.Errorf("fresh columns checked: %d, want 32 (15+15 for adaptive-h1-async, 1+1 for adaptive-auto+upg-async)", fresh)
	}
	// The auto+upg engine has exactly one fresh column pair, the h1 engine exactly 15.
	for _, n := range []string{"celeris-adaptive-auto+upg-async-fr02", "celeris-adaptive-auto+upg-async-fr02-v1511", "celeris-adaptive-h1-async-fr16", "celeris-adaptive-h1-async-fr16-v1511",
		"celeris-adaptive-h1-sync-fr01", "celeris-adaptive-h1-sync-fr01-v1511", "celeris-adaptive-h1-async-fx05", "celeris-adaptive-h1-async-fx05-v1511",
		"celeris-adaptive-h1-sync-fx03", "celeris-adaptive-h1-sync-fx03-v1511", "celeris-adaptive-auto+upg-async-fx01", "celeris-adaptive-auto+upg-async-fx01-v1511"} {
		if _, ok := Registry[n]; ok {
			t.Errorf("%s must not exist", n)
		}
	}

	// AcceptColumnNames: sorted, complete, no more.
	got := AcceptColumnNames()
	if !slices.IsSorted(got) {
		t.Errorf("AcceptColumnNames is not sorted: %v", got)
	}
	if len(got) != 56 || len(got) != len(wantAll) {
		t.Errorf("AcceptColumnNames has %d names, want 56 (12 gap + 32 fresh + 12 fx), checked %d", len(got), len(wantAll))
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
		if strings.HasPrefix(n, "celeris-adaptive-") && (strings.Contains(n, "-gap") || strings.Contains(n, "-fr") || strings.Contains(n, "-fx") || strings.HasSuffix(n, "-v1511")) && !wantAll[n] {
			t.Errorf("%s looks like an acceptance column but is not one of the 56", n)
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

	// The extra lists: the cells of the fx columns, in name order, as the brief names them.
	wantAsync := []string{"curve-post-4k-32c", "curve-post-4k-64c", "z-upload-64k", "z-sse-beside-gets"}
	wantSync := []string{"curve-post-4k-32c", "curve-post-4k-64c"}
	// Not name order: fx03 stays z-upload-64k, fx04 was added after it.
	if !slices.Equal(AcceptFreshExtraAsync, wantAsync) {
		t.Errorf("AcceptFreshExtraAsync = %v, want %v", AcceptFreshExtraAsync, wantAsync)
	}
	if !slices.Equal(AcceptFreshExtraSync, wantSync) || !slices.IsSorted(AcceptFreshExtraSync) {
		t.Errorf("AcceptFreshExtraSync = %v, want %v in name order", AcceptFreshExtraSync, wantSync)
	}
	// The screen's list is not extended: the frNN scheme stays 15 columns.
	if slices.Contains(AcceptFreshScenarios, "z-upload-64k") || slices.Contains(AcceptFreshScenarios, "curve-post-4k-32c") {
		t.Errorf("AcceptFreshScenarios must not carry the fx cells: %v", AcceptFreshScenarios)
	}
}

// TestAcceptExtraColumnsByName lists every column the second batch adds by LITERAL name (not from a loop over
// the production lists), so a missing candidate or a missing v1.5.11 twin fails here: each name is registered,
// is not Baseline, the candidate runs servers/celeris and the twin runs servers/celeris_v1511 as
// celeris-baseline, and every "-vNNNN" twin sits directly after its candidate in Names() order. The sync
// family runs the engine adaptive-h1-sync.
func TestAcceptExtraColumnsByName(t *testing.T) {
	type pair struct{ cand, twin string }
	var pairs []pair
	for _, c := range []string{
		"celeris-adaptive-h1-async-fx01", "celeris-adaptive-h1-async-fx02", "celeris-adaptive-h1-async-fx03", "celeris-adaptive-h1-async-fx04",
		"celeris-adaptive-h1-sync-fx01", "celeris-adaptive-h1-sync-fx02",
	} {
		pairs = append(pairs, pair{c, c + "-v1511"})
	}
	names := Names()
	for _, p := range pairs {
		i := slices.Index(names, p.cand)
		if i < 0 || i+1 >= len(names) || names[i+1] != p.twin {
			t.Errorf("%s: its twin %s is not the next column in Names() order", p.cand, p.twin)
		}
		cand, okc := Registry[p.cand]
		twin, okt := Registry[p.twin]
		if !okc || !okt {
			t.Errorf("%s / %s not both registered (candidate %v, twin %v)", p.cand, p.twin, okc, okt)
			continue
		}
		if cand.Baseline || twin.Baseline {
			t.Errorf("%s / %s is Baseline: invisible with baseline=false", p.cand, p.twin)
		}
		if gb, _ := cand.Bin.(GoBinary); gb.ModuleDir != "servers/celeris" || cand.Framework != "celeris" {
			t.Errorf("%s must run servers/celeris as celeris, got %q %q", p.cand, gb.ModuleDir, cand.Framework)
		}
		if gb, _ := twin.Bin.(GoBinary); gb.ModuleDir != BaselineModule || twin.Framework != "celeris-baseline" || twin.FrameworkVersion != BaselineCelerisVersion {
			t.Errorf("%s must run %s as celeris-baseline %s", p.twin, BaselineModule, BaselineCelerisVersion)
		}
		// Candidate and twin share the engine: the twin is the SAME -engine value on the v1.5.11 module.
		if cand.Engine != twin.Engine {
			t.Errorf("%s engine %q, twin %s engine %q", p.cand, cand.Engine, p.twin, twin.Engine)
		}
		wantEngine := "adaptive-h1-async"
		if strings.Contains(p.cand, "-sync-") {
			wantEngine = "adaptive-h1-sync"
		}
		if cand.Engine != wantEngine {
			t.Errorf("%s engine = %q, want %q", p.cand, cand.Engine, wantEngine)
		}
	}
	// The sync family, by literal name: candidate, three screen arms, gap set, fx pairs (checked above).
	for _, n := range []string{
		"celeris-adaptive-h1-sync",
		"celeris-adaptive-h1-sync-vmain", "celeris-adaptive-h1-sync-v1511-b1", "celeris-adaptive-h1-sync-v1511-b2",
		"celeris-adaptive-h1-sync-gap", "celeris-adaptive-h1-sync-gap-v1511-b1", "celeris-adaptive-h1-sync-gap-v1511-b2", "celeris-adaptive-h1-sync-gap-vmain",
		"baseline-celeris-v1511-adaptive-h1-sync",
	} {
		a, ok := Registry[n]
		if !ok {
			t.Errorf("%s is not registered", n)
			continue
		}
		if a.Engine != "adaptive-h1-sync" {
			t.Errorf("%s engine = %q, want adaptive-h1-sync", n, a.Engine)
		}
		twin := strings.Contains(n, "-v1511") || strings.HasPrefix(n, "baseline-")
		if gb, _ := a.Bin.(GoBinary); twin != (gb.ModuleDir == BaselineModule) {
			t.Errorf("%s: module %q: a v1.5.11 twin runs %s and nothing else does", n, gb.ModuleDir, BaselineModule)
		}
	}
	// Names() order of the sync family: candidate, fx pairs, gap block, then the screen arms.
	want := []string{
		"celeris-adaptive-h1-sync",
		"celeris-adaptive-h1-sync-fx01", "celeris-adaptive-h1-sync-fx01-v1511",
		"celeris-adaptive-h1-sync-fx02", "celeris-adaptive-h1-sync-fx02-v1511",
		"celeris-adaptive-h1-sync-gap", "celeris-adaptive-h1-sync-gap-v1511-b1", "celeris-adaptive-h1-sync-gap-v1511-b2", "celeris-adaptive-h1-sync-gap-vmain",
		"celeris-adaptive-h1-sync-v1511-b1", "celeris-adaptive-h1-sync-v1511-b2", "celeris-adaptive-h1-sync-vmain",
	}
	if i := slices.Index(names, want[0]); i < 0 || i+len(want) > len(names) || !slices.Equal(names[i:i+len(want)], want) {
		t.Errorf("the sync family is not contiguous in Names() in the order %v", want)
	}
	// And the async fx block sits after fr15 and before the gap block.
	wantAsync := []string{
		"celeris-adaptive-h1-async-fr15", "celeris-adaptive-h1-async-fr15-v1511",
		"celeris-adaptive-h1-async-fx01", "celeris-adaptive-h1-async-fx01-v1511",
		"celeris-adaptive-h1-async-fx02", "celeris-adaptive-h1-async-fx02-v1511",
		"celeris-adaptive-h1-async-fx03", "celeris-adaptive-h1-async-fx03-v1511",
		"celeris-adaptive-h1-async-fx04", "celeris-adaptive-h1-async-fx04-v1511",
		"celeris-adaptive-h1-async-gap",
	}
	if i := slices.Index(names, wantAsync[0]); i < 0 || i+len(wantAsync) > len(names) || !slices.Equal(names[i:i+len(wantAsync)], wantAsync) {
		t.Errorf("the async fx block is not contiguous in Names() in the order %v", wantAsync)
	}
}

// TestSyncColumnsRunTheSyncBuildInBothModules: the -engine value adaptive-h1-sync has an engineSpecs entry in
// servers/celeris AND servers/celeris_v1511 with Adaptive, HTTP1 and async: false (the existing census test
// only checks that the key exists, so an async twin would pass it), and the async sibling has async: true.
func TestSyncColumnsRunTheSyncBuildInBothModules(t *testing.T) {
	for _, dir := range []string{"celeris", "celeris_v1511"} {
		src := readServerGo(t, dir)
		spec := func(engine string) string {
			m := regexp.MustCompile(`(?m)^\t"` + regexp.QuoteMeta(engine) + `": \{\n((?:\t\t.*\n)+)\t\},`).FindStringSubmatch(src)
			if m == nil {
				t.Fatalf("servers/%s/server.go has no engineSpecs entry %q", dir, engine)
			}
			return m[1]
		}
		sync := spec("adaptive-h1-sync")
		for _, want := range []string{"celeris.Adaptive", "celeris.HTTP1", "async:      false"} {
			if !strings.Contains(sync, want) {
				t.Errorf("servers/%s adaptive-h1-sync spec lacks %q:\n%s", dir, want, sync)
			}
		}
		if strings.Contains(sync, "true") {
			t.Errorf("servers/%s adaptive-h1-sync spec says true somewhere:\n%s", dir, sync)
		}
		async := spec("adaptive-h1-async")
		if !strings.Contains(async, "celeris.Adaptive") || !strings.Contains(async, "async:      true") {
			t.Errorf("servers/%s adaptive-h1-async spec is not Adaptive+async:\n%s", dir, async)
		}
		// server.log shows the mode: the log line prints the spec's async flag.
		if !strings.Contains(src, `log.Printf("celeris: engine=%s type=%s protocol=%v async_handlers=%v"`) {
			t.Errorf("servers/%s/server.go has no engine/async log line", dir)
		}
	}
}

// readServerGo returns servers/<dir>/server.go (the test runs in servers/).
func readServerGo(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "server.go"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
