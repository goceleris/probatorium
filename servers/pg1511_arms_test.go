package servers

import (
	"sort"
	"strings"
	"testing"
)

// TestPG1511Layouts pins the literal layout tables of pg1511_arms.go: columns per engine, the kinds' binaries and envs, the sorted order = the slot order,
// and the balance claims the doc makes (aggregate for k4 k5 k6, per engine for k8).
func TestPG1511Layouts(t *testing.T) {
	wantCols := map[string]int{"k4": 4, "k5": 5, "k6": 6, "k8": 8}
	idx := map[string]int{}
	for i, n := range Names() {
		idx[n] = i
	}
	kinds := []string{"h", "hd", "x", "v"}
	for layout, rows := range PG1511Layouts {
		if len(rows[0]) != wantCols[layout] {
			t.Errorf("%s: %d columns per engine, want %d", layout, len(rows[0]), wantCols[layout])
		}
		sumPos := map[string]float64{} // sum over engines of the mean position of a kind
		before := map[[2]string]int{}  // engines where a's mean position is before b's
		for ei, e := range pg1511Engines {
			tags := rows[ei]
			if len(tags) != wantCols[layout] {
				t.Fatalf("%s %s: %d tags", layout, e, len(tags))
			}
			meanPos := map[string]float64{}
			cnt := map[string]int{}
			seenTag := map[string]bool{}
			prev := -1
			for si, tag := range tags {
				if seenTag[tag] {
					t.Errorf("%s %s: tag %s twice", layout, e, tag)
				}
				seenTag[tag] = true
				k := PG1511Kind(tag)
				meanPos[k] += float64(si + 1)
				cnt[k]++
				name := PG1511Name(e, layout, si+1, tag)
				a, ok := Registry[name]
				if !ok {
					t.Fatalf("%s missing", name)
				}
				base := Registry["celeris-"+e]
				if a.Baseline || a.Engine != base.Engine || a.Capabilities != base.Capabilities || a.Category != base.Category {
					t.Errorf("%s: engine/capabilities/category/baseline differ from main's %s", name, base.Name)
				}
				gb, _ := a.Bin.(GoBinary)
				switch k {
				case "h", "hd":
					if gb.ModuleDir != "servers/celeris" || a.Framework != "celeris" {
						t.Errorf("%s: must run servers/celeris as celeris, got %q %q", name, gb.ModuleDir, a.Framework)
					}
				case "x":
					if gb.ModuleDir != PG1511XModule || a.Framework != "celeris" {
						t.Errorf("%s: must run %s as celeris, got %q %q", name, PG1511XModule, gb.ModuleDir, a.Framework)
					}
				case "v":
					if gb.ModuleDir != BaselineModule || a.Framework != "celeris-baseline" || a.FrameworkVersion != BaselineCelerisVersion {
						t.Errorf("%s: must run %s as celeris-baseline %s, got %q %q %q", name, BaselineModule, BaselineCelerisVersion, gb.ModuleDir, a.Framework, a.FrameworkVersion)
					}
				}
				wantEnv := 0
				if k == "hd" {
					wantEnv = 1
				}
				if len(a.SUTEnv) != wantEnv || (k == "hd" && a.SUTEnv[PG1511DriverEnv] != "50") {
					t.Errorf("%s: SUTEnv %v, want %d entry (only hd has one: %s=50)", name, a.SUTEnv, wantEnv, PG1511DriverEnv)
				}
				if prev >= 0 && idx[name] != prev+1 {
					t.Errorf("%s: not contiguous after the previous slot in Names() order", name)
				}
				prev = idx[name]
			}
			for _, k := range kinds {
				wantN := map[string]int{"k4": 1, "k5": 1, "k6": 1, "k8": 2}[layout]
				if k == "v" && (layout == "k5" || layout == "k6") {
					wantN = 2
				}
				if k == "h" && layout == "k6" {
					wantN = 2
				}
				if cnt[k] != wantN {
					t.Errorf("%s %s: %d columns of kind %s, want %d", layout, e, cnt[k], k, wantN)
				}
				meanPos[k] /= float64(cnt[k])
				sumPos[k] += meanPos[k]
			}
			if layout == "k8" {
				for _, k := range kinds {
					if meanPos[k] != 4.5 {
						t.Errorf("k8 %s: kind %s mean position %v, want 4.5 in every engine", e, k, meanPos[k])
					}
				}
			}
			for _, a := range kinds {
				for _, b := range kinds {
					if a != b && meanPos[a] < meanPos[b] {
						before[[2]string{a, b}]++
					}
				}
			}
		}
		if layout != "k8" {
			want := float64(wantCols[layout]+1) / 2 * 8
			for _, k := range kinds {
				if sumPos[k] != want {
					t.Errorf("%s: kind %s summed mean position %v over the engines, want %v (equal for every kind)", layout, k, sumPos[k], want)
				}
			}
			for _, a := range kinds {
				for _, b := range kinds {
					if a != b && before[[2]string{a, b}] != 4 {
						t.Errorf("%s: %s before %s in %d engines, want 4", layout, a, b, before[[2]string{a, b}])
					}
				}
			}
		}
	}
	// no layout column is a std-h1 column and none ends in -wgomaxprocs; the pair head's arms are untouched
	for n := range Registry {
		if strings.Contains(n, "-zk4s") || strings.Contains(n, "-zk5s") || strings.Contains(n, "-zk6s") || strings.Contains(n, "-zk8s") {
			if strings.Contains(n, "std-h1") || strings.HasSuffix(n, "wgomaxprocs") {
				t.Errorf("%s: a layout column must be a loop-engine column", n)
			}
		}
	}
	var names []string
	for _, n := range Names() {
		names = append(names, n)
	}
	if !sort.StringsAreSorted(names) {
		t.Error("Names() not sorted")
	}
}
