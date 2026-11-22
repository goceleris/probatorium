package servers

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
)

var prof2Tags = []string{"a", "a2", "v", "v2", "ap", "vp", "bp"}

// TestProf2Layout pins the literal layout table of prof2_arms.go: seven columns per engine, the binaries and envs of the kinds, the sorted order = the slot order, and
// the balance claims the doc makes (exact mean slot, exact pair order balance, the slot-count bounds, reverse rows).
func TestProf2Layout(t *testing.T) {
	idx := map[string]int{}
	for i, n := range Names() {
		idx[n] = i
	}
	sumPos := map[string]int{}
	before := map[[2]string]int{}
	cnt := map[string][7]int{}
	for ei, e := range prof2Engines {
		tags := Prof2Layout[ei]
		if len(tags) != 7 {
			t.Fatalf("%s: %d tags, want 7", e, len(tags))
		}
		if ei%2 == 1 {
			rev := slices.Clone(Prof2Layout[ei-1])
			slices.Reverse(rev)
			if !slices.Equal(rev, tags) {
				t.Errorf("%s: row %v is not the reverse of its partner's %v", e, tags, Prof2Layout[ei-1])
			}
		}
		pos := map[string]int{}
		prev := -1
		for si, tag := range tags {
			if _, seen := pos[tag]; seen || !slices.Contains(prof2Tags, tag) {
				t.Errorf("%s: tag %q twice or unknown", e, tag)
			}
			pos[tag] = si + 1
			sumPos[tag] += si + 1
			c := cnt[tag]
			c[si]++
			cnt[tag] = c
			name := Prof2Name(e, si+1, tag)
			a, ok := Registry[name]
			if !ok {
				t.Fatalf("%s missing", name)
			}
			base := Registry["celeris-"+e]
			if a.Baseline || a.Engine != base.Engine || a.Capabilities != base.Capabilities || a.Category != base.Category {
				t.Errorf("%s: engine/capabilities/category/baseline differ from main's %s", name, base.Name)
			}
			gb, _ := a.Bin.(GoBinary)
			switch Prof2Kind(tag) {
			case "a", "ap", "bp":
				if gb.ModuleDir != "servers/celeris" || a.Framework != "celeris" {
					t.Errorf("%s: must run servers/celeris as celeris, got %q %q", name, gb.ModuleDir, a.Framework)
				}
			case "v", "vp":
				if gb.ModuleDir != BaselineModule || a.Framework != "celeris-baseline" || a.FrameworkVersion != BaselineCelerisVersion {
					t.Errorf("%s: must run %s as celeris-baseline %s, got %q %q %q", name, BaselineModule, BaselineCelerisVersion, gb.ModuleDir, a.Framework, a.FrameworkVersion)
				}
			}
			// the env: exactly the counters switch and the column's own name on every column; the profile on ap vp bp; busy poll 50 us on bp only
			want := map[string]string{Prof2CountersEnv: "1", Prof2ColumnEnv: name}
			switch tag {
			case "ap", "vp":
				want[Prof2ProfEnv] = "1"
			case "bp":
				want[Prof2ProfEnv] = "1"
				want[Prof2BusyPollEnv] = "50"
			}
			if len(a.SUTEnv) != len(want) {
				t.Errorf("%s: SUTEnv %v, want exactly %v", name, a.SUTEnv, want)
			}
			for k, v := range want {
				if a.SUTEnv[k] != v {
					t.Errorf("%s: SUTEnv %v, want %s=%s", name, a.SUTEnv, k, v)
				}
			}
			if prev >= 0 && idx[name] != prev+1 {
				t.Errorf("%s: not contiguous after the previous slot in Names() order", name)
			}
			prev = idx[name]
		}
		if len(pos) != 7 {
			t.Errorf("%s: %d distinct tags, want 7", e, len(pos))
		}
		for _, a := range prof2Tags {
			for _, b := range prof2Tags {
				if a != b && pos[a] < pos[b] {
					before[[2]string{a, b}]++
				}
			}
		}
	}
	// exact balance: every column's mean slot is 4.0 over the 8 engines; every pair of columns in each order in exactly 4 engines
	for _, k := range prof2Tags {
		if sumPos[k] != 32 {
			t.Errorf("column %s: slots sum to %d over the 8 engines, want 32 (mean 4.0)", k, sumPos[k])
		}
	}
	for _, a := range prof2Tags {
		for _, b := range prof2Tags {
			if a != b && before[[2]string{a, b}] != 4 {
				t.Errorf("%s before %s in %d engines, want 4", a, b, before[[2]string{a, b}])
			}
		}
	}
	// the slot counts: at most twice per slot, and the only empty cells are the three at slot 4 (v, v2, bp)
	empty := 0
	for _, k := range prof2Tags {
		for s, n := range cnt[k] {
			if n > 2 {
				t.Errorf("column %s is in slot %d in %d engines, want at most 2", k, s+1, n)
			}
			if n == 0 {
				empty++
				if s != 3 || !slices.Contains([]string{"v", "v2", "bp"}, k) {
					t.Errorf("column %s is never in slot %d", k, s+1)
				}
			}
		}
	}
	if empty != 3 {
		t.Errorf("%d empty (column, slot) cells, want 3", empty)
	}
	// the layout columns are the loop engines' (their balance claims are for the 8 engines) plus exactly the three std-h1 columns of the PROF3 delta; no wgomaxprocs arm
	std := map[string]bool{}
	for n := range Registry {
		if !strings.Contains(n, "-zq7s") {
			continue
		}
		if strings.HasSuffix(n, "wgomaxprocs") {
			t.Errorf("%s: a layout column must not be a wgomaxprocs arm", n)
		}
		if strings.Contains(n, "std-h1") {
			std[n] = true
		}
	}
	want := map[string]bool{"celeris-std-h1-zq7s1-a": true, "celeris-std-h1-zq7s2-ap": true, "celeris-std-h1-zq7s3-a2": true}
	if len(std) != 3 {
		t.Errorf("%d std-h1 -zq7s columns, want exactly 3: %v", len(std), std)
	}
	for n := range want {
		if !std[n] {
			t.Errorf("std-h1 column %s missing", n)
		}
	}
}

// TestProf2StdColumns pins the std-h1 delta: three X'-only columns (a, ap, a2) cloned from celeris-std-h1 (same engine, capabilities, category, framework, servers/celeris
// binary), run in the slot order a, ap, a2, with the per-kind env of the loop-engine columns and no v1.5.11 or busy-poll column (the baseline module has no std-h1 column).
func TestProf2StdColumns(t *testing.T) {
	base, ok := Registry["celeris-std-h1"]
	if !ok {
		t.Fatal("celeris-std-h1 is not registered")
	}
	if !slices.Equal(Prof2StdLayout, []string{"a", "ap", "a2"}) {
		t.Fatalf("Prof2StdLayout %v, want [a ap a2]", Prof2StdLayout)
	}
	idx := map[string]int{}
	for i, n := range Names() {
		idx[n] = i
	}
	prev := -1
	for si, tag := range Prof2StdLayout {
		name := Prof2Name(Prof2StdEngine, si+1, tag)
		want := []string{"celeris-std-h1-zq7s1-a", "celeris-std-h1-zq7s2-ap", "celeris-std-h1-zq7s3-a2"}[si]
		if name != want {
			t.Errorf("slot %d: name %q, want %q", si+1, name, want)
		}
		a, ok := Registry[name]
		if !ok {
			t.Fatalf("%s missing", name)
		}
		if a.Baseline || a.Engine != "std-h1" || a.Engine != base.Engine || a.Capabilities != base.Capabilities || a.Category != "celeris" || a.Framework != "celeris" {
			t.Errorf("%s: engine/capabilities/category/framework/baseline differ from %s", name, base.Name)
		}
		if gb, _ := a.Bin.(GoBinary); gb.ModuleDir != "servers/celeris" {
			t.Errorf("%s: must run servers/celeris, got %q", name, gb.ModuleDir)
		}
		if a.FrameworkVersion != base.FrameworkVersion {
			t.Errorf("%s: FrameworkVersion %q, want %q (X' as celeris-std-h1)", name, a.FrameworkVersion, base.FrameworkVersion)
		}
		wantEnv := map[string]string{Prof2CountersEnv: "1", Prof2ColumnEnv: name}
		if tag == "ap" {
			wantEnv[Prof2ProfEnv] = "1"
		}
		if len(a.SUTEnv) != len(wantEnv) {
			t.Errorf("%s: env %v, want %v", name, a.SUTEnv, wantEnv)
		}
		for k, v := range wantEnv {
			if a.SUTEnv[k] != v {
				t.Errorf("%s: env %v, want %s=%s", name, a.SUTEnv, k, v)
			}
		}
		if _, bp := a.SUTEnv[Prof2BusyPollEnv]; bp {
			t.Errorf("%s: busy poll env on a std column", name)
		}
		if idx[name] <= prev {
			t.Errorf("%s: sorted order is not the slot order", name)
		}
		prev = idx[name]
	}
	if len(base.SUTEnv) != 0 {
		t.Errorf("celeris-std-h1 itself must stay untouched (SUTEnv %v)", base.SUTEnv)
	}
}

// TestProf2ProbeFilesAreIdentical: the probe code (the window, the profiler, the counters) is the same bytes in the two adapter modules (X' and v1.5.11), so a
// difference between their profiles or counters is not a difference of the probe; the two route files carry the same one-line hooks.
func TestProf2ProbeFilesAreIdentical(t *testing.T) {
	for _, f := range []string{"cpuprofile.go", "cpuprofile_test.go", "counters.go", "counters_test.go", "counters_linux.go", "counters_other.go"} {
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
	// busy poll: only X' has the Config field and its env switch; v1.5.11 has none of it
	x, _ := os.ReadFile("celeris/server.go")
	v, _ := os.ReadFile("celeris_v1511/server.go")
	if !strings.Contains(string(x), "SocketBusyPoll: busyPoll,") || strings.Contains(string(v), "SocketBusyPoll") {
		t.Error("SocketBusyPoll: X' server.go must set the field from the env, the v1.5.11 server.go must not mention it")
	}
}
