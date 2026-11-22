package servers

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// TestProfLayout pins the literal layout table of prof_arms.go: six columns per engine, the binaries and envs of the kinds, the sorted order = the slot order,
// and the balance claims the doc makes.
func TestProfLayout(t *testing.T) {
	idx := map[string]int{}
	for i, n := range Names() {
		idx[n] = i
	}
	kinds := []string{"a", "ap", "v", "vp"}
	wantN := map[string]int{"a": 2, "ap": 1, "v": 2, "vp": 1}
	sumPos := map[string]float64{}
	before := map[[2]string]int{}
	for ei, e := range profEngines {
		tags := ProfLayout[ei]
		if len(tags) != 6 {
			t.Fatalf("%s: %d tags, want 6", e, len(tags))
		}
		meanPos, cnt, seen := map[string]float64{}, map[string]int{}, map[string]bool{}
		prev := -1
		for si, tag := range tags {
			if seen[tag] {
				t.Errorf("%s: tag %s twice", e, tag)
			}
			seen[tag] = true
			k := ProfKind(tag)
			meanPos[k] += float64(si + 1)
			cnt[k]++
			name := ProfName(e, si+1, tag)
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
			case "a", "ap":
				if gb.ModuleDir != "servers/celeris" || a.Framework != "celeris" {
					t.Errorf("%s: must run servers/celeris as celeris, got %q %q", name, gb.ModuleDir, a.Framework)
				}
			case "v", "vp":
				if gb.ModuleDir != BaselineModule || a.Framework != "celeris-baseline" || a.FrameworkVersion != BaselineCelerisVersion {
					t.Errorf("%s: must run %s as celeris-baseline %s, got %q %q %q", name, BaselineModule, BaselineCelerisVersion, gb.ModuleDir, a.Framework, a.FrameworkVersion)
				}
			}
			if k == "ap" || k == "vp" {
				if len(a.SUTEnv) != 2 || a.SUTEnv[ProfEnv] != "1" || a.SUTEnv[ProfColumnEnv] != name {
					t.Errorf("%s: SUTEnv %v, want exactly %s=1 and %s=%s", name, a.SUTEnv, ProfEnv, ProfColumnEnv, name)
				}
			} else if len(a.SUTEnv) != 0 {
				t.Errorf("%s: a plain column carries env %v", name, a.SUTEnv)
			}
			if prev >= 0 && idx[name] != prev+1 {
				t.Errorf("%s: not contiguous after the previous slot in Names() order", name)
			}
			prev = idx[name]
		}
		for _, k := range kinds {
			if cnt[k] != wantN[k] {
				t.Errorf("%s: %d columns of kind %s, want %d", e, cnt[k], k, wantN[k])
			}
			meanPos[k] /= float64(cnt[k])
			sumPos[k] += meanPos[k]
		}
		for _, a := range kinds {
			for _, b := range kinds {
				if a != b && meanPos[a] < meanPos[b] {
					before[[2]string{a, b}]++
				}
			}
		}
	}
	for _, k := range kinds {
		if want := 3.5 * 8; sumPos[k] != want {
			t.Errorf("kind %s: summed mean position %v over the engines, want %v (equal for every kind)", k, sumPos[k], want)
		}
	}
	for _, a := range kinds {
		for _, b := range kinds {
			if a != b && before[[2]string{a, b}] != 4 {
				t.Errorf("%s before %s in %d engines, want 4", a, b, before[[2]string{a, b}])
			}
		}
	}
	for n := range Registry {
		if strings.Contains(n, "-zp6s") && (strings.Contains(n, "std-h1") || strings.HasSuffix(n, "wgomaxprocs")) {
			t.Errorf("%s: a layout column must be a loop-engine column", n)
		}
	}
}

// TestCPUProfileFilesAreIdentical: the profiler code is the same bytes in the two adapter modules (X' and v1.5.11), so a difference between their profiles is
// not a difference of the profiler; the two route files carry the same one-line hook.
func TestCPUProfileFilesAreIdentical(t *testing.T) {
	for _, f := range []string{"cpuprofile.go", "cpuprofile_test.go"} {
		a, err := os.ReadFile("celeris/" + f)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile("celeris_v1511/" + f)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("servers/celeris/%s and servers/celeris_v1511/%s differ", f, f)
		}
	}
	for _, d := range []string{"celeris", "celeris_v1511"} {
		s, _ := os.ReadFile(d + "/streaming_handlers.go")
		if strings.Count(string(s), "Handler: profWrap(func(c *celerisws.Conn) {") != 1 {
			t.Errorf("%s/streaming_handlers.go: the /ws Handler is not wrapped by profWrap exactly once", d)
		}
		s, _ = os.ReadFile(d + "/server.go")
		if strings.Count(string(s), "\t\tprofileStop() //") != 1 {
			t.Errorf("%s/server.go: no profileStop() call in the shutdown path", d)
		}
	}
}
