package servers

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// ctlReadFile reads servers/<path...> (the test runs in servers/); a missing file fails the test.
func ctlReadFile(t *testing.T, path ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(path...))
	if err != nil {
		t.Fatalf("read %s: %v", filepath.Join(path...), err)
	}
	return string(b)
}

// namesWithPrefix is Names() restricted to the column n and its dash-suffixed siblings, in Names() order, with the
// index in Names() of the first and the last.
func namesWithPrefix(n string) (out []string, first, last int) {
	first, last = -1, -1
	for i, name := range Names() {
		if name == n || strings.HasPrefix(name, n+"-") {
			out = append(out, name)
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	return out, first, last
}

// TestCtlBusyPollBlock pins block (A) of ctl_columns.go: per direct engine six columns, in Names() order = run order,
// contiguous, the new -bp-a and -vbp-b ones carrying exactly PROBATORIUM_CELERIS_BUSY_POLL_US=50 on the SAME
// servers/celeris binary, every other column of the block carrying no env, the existing arms as they were.
func TestCtlBusyPollBlock(t *testing.T) {
	for _, e := range []string{"iouring-h1-async", "epoll-h1-async"} {
		n := "celeris-" + e
		want := []string{n, n + "-bp-a", n + "-v1511-b1", n + "-v1511-b2", n + "-vbp-b", n + "-vmain"}
		got, first, last := namesWithPrefix(n)
		if !slices.Equal(got, want) {
			t.Fatalf("%s: Names() restricted to the block = %v, want %v", e, got, want)
		}
		if last-first+1 != len(want) {
			t.Errorf("%s: the block is not contiguous in Names(): %d..%d for %d columns", e, first, last, len(want))
		}
		m := Registry[n]
		for i, name := range want {
			a := Registry[name]
			if a.Baseline {
				t.Errorf("%s is Baseline: invisible with baseline=false", name)
			}
			wantEnv := name == n+"-bp-a" || name == n+"-vbp-b"
			if wantEnv {
				if !reflect.DeepEqual(a.SUTEnv, map[string]string{"PROBATORIUM_CELERIS_BUSY_POLL_US": "50"}) {
					t.Errorf("%s: SUTEnv %v, want exactly PROBATORIUM_CELERIS_BUSY_POLL_US=50", name, a.SUTEnv)
				}
			} else if len(a.SUTEnv) != 0 {
				t.Errorf("%s: SUTEnv %v, want none", name, a.SUTEnv)
			}
			gb, _ := a.Bin.(GoBinary)
			isB := strings.Contains(name, "-v1511-")
			switch {
			case isB:
				if gb.ModuleDir != BaselineModule || a.Framework != "celeris-baseline" || a.FrameworkVersion != BaselineCelerisVersion {
					t.Errorf("%s: %q %q %q, want %s as celeris-baseline %s", name, gb.ModuleDir, a.Framework, a.FrameworkVersion, BaselineModule, BaselineCelerisVersion)
				}
			default:
				if gb.ModuleDir != "servers/celeris" || a.Framework != "celeris" || a.FrameworkVersion != "" {
					t.Errorf("%s: %q %q %q, want servers/celeris as framework celeris with no registry version", name, gb.ModuleDir, a.Framework, a.FrameworkVersion)
				}
			}
			if a.Engine != m.Engine || a.Capabilities != m.Capabilities || a.Category != m.Category || a.Language != m.Language {
				t.Errorf("%s (slot %d): engine/capabilities/category/language differ from main", name, i)
			}
		}
		// The new columns are copies of main with Name and SUTEnv changed, nothing else.
		for _, sfx := range []string{"-bp-a", "-vbp-b"} {
			x, y := Registry[n+sfx], m
			x.Name, y.Name, x.SUTEnv, y.SUTEnv = "", "", nil, nil
			if !reflect.DeepEqual(x, y) {
				t.Errorf("%s differs from %s beyond Name and SUTEnv:\n got %+v\nwant %+v", n+sfx, n, x, y)
			}
		}
	}
	if got, want := CtlBusyPollColumnNames(), []string{
		"celeris-epoll-h1-async-bp-a", "celeris-epoll-h1-async-vbp-b", "celeris-iouring-h1-async-bp-a", "celeris-iouring-h1-async-vbp-b",
	}; !slices.Equal(got, want) {
		t.Errorf("CtlBusyPollColumnNames = %v, want %v", got, want)
	}
}

// TestCtlMixedBlock pins block (B): twelve columns of celeris-adaptive-h1-async, cell groups l and o, six slots each
// in the order 1c 2f 3b1 4b2 5f 6c; c = servers/celeris, f = servers/celeris_fixa (framework celeris, registry version
// CtlFixaVersion), b = servers/celeris_v1511 (celeris-baseline, BaselineCelerisVersion); a copy of main otherwise.
func TestCtlMixedBlock(t *testing.T) {
	m := Registry["celeris-adaptive-h1-async"]
	names := CtlMixedColumnNames()
	if len(names) != 12 {
		t.Fatalf("%d mixed columns, want 12: %v", len(names), names)
	}
	var want []string
	for _, g := range []string{"l", "o"} { // Names() sorts "ctll-" before "ctlo-"
		for _, slot := range []string{"1c", "2f", "3b1", "4b2", "5f", "6c"} {
			want = append(want, "celeris-adaptive-h1-async-ctl"+g+"-"+slot)
		}
	}
	if !slices.Equal(names, want) {
		t.Fatalf("mixed columns = %v, want %v", names, want)
	}
	// In Names() order the twelve are contiguous apart from nothing: no other column sorts between two of them.
	all := Names()
	i0 := slices.Index(all, want[0])
	if !slices.Equal(all[i0:i0+12], want) {
		t.Errorf("the twelve are not contiguous in Names() order: %v", all[i0:i0+12])
	}
	for _, name := range want {
		a := Registry[name]
		slot := name[strings.LastIndex(name, "-")+1:]
		gb, _ := a.Bin.(GoBinary)
		switch slot {
		case "2f", "5f":
			if gb.ModuleDir != "servers/celeris_fixa" || a.Framework != "celeris" || a.FrameworkVersion != CtlFixaVersion {
				t.Errorf("%s: %q %q %q, want servers/celeris_fixa, framework celeris, version %s", name, gb.ModuleDir, a.Framework, a.FrameworkVersion, CtlFixaVersion)
			}
		case "3b1", "4b2":
			if gb.ModuleDir != BaselineModule || a.Framework != "celeris-baseline" || a.FrameworkVersion != BaselineCelerisVersion {
				t.Errorf("%s: %q %q %q, want %s as celeris-baseline %s", name, gb.ModuleDir, a.Framework, a.FrameworkVersion, BaselineModule, BaselineCelerisVersion)
			}
		default:
			if gb.ModuleDir != "servers/celeris" || a.Framework != "celeris" || a.FrameworkVersion != "" {
				t.Errorf("%s: %q %q %q, want servers/celeris, framework celeris, no registry version", name, gb.ModuleDir, a.Framework, a.FrameworkVersion)
			}
		}
		if a.Baseline || len(a.SUTEnv) != 0 || a.Engine != m.Engine || a.Capabilities != m.Capabilities || a.Category != m.Category || a.Language != m.Language {
			t.Errorf("%s: baseline %v, env %v, or engine/capabilities/category differ from celeris-adaptive-h1-async", name, a.Baseline, a.SUTEnv)
		}
	}
	// The existing adaptive arms keep their own names and order: none of them is a CTL column.
	for _, n := range []string{"celeris-adaptive-h1-async", "celeris-adaptive-h1-async-v1511-b1", "celeris-adaptive-h1-async-v1511-b2", "celeris-adaptive-h1-async-vmain"} {
		if slices.Contains(want, n) || len(Registry[n].SUTEnv) != 0 {
			t.Errorf("%s changed or is a CTL column", n)
		}
	}
	if len(CtlColumnNames()) != 16 {
		t.Errorf("CtlColumnNames has %d columns, want 16 (4 busy-poll + 12 mixed)", len(CtlColumnNames()))
	}
}

// TestCtlFixaPinMatchesTheRegistryVersion: CtlFixaVersion is the celeris version in servers/celeris_fixa/go.mod. The
// build-info line of every f column's server.log shows that version, and the runner labels the column with it.
func TestCtlFixaPinMatchesTheRegistryVersion(t *testing.T) {
	mod := ctlReadFile(t, "celeris_fixa", "go.mod")
	if !strings.HasPrefix(mod, "module github.com/goceleris/probatorium/servers/celeris_fixa\n") {
		t.Errorf("servers/celeris_fixa/go.mod: wrong module line:\n%s", mod)
	}
	m := regexp.MustCompile(`(?m)^\s*github\.com/goceleris/celeris (\S+)\s*$`).FindStringSubmatch(mod)
	if m == nil {
		t.Fatalf("servers/celeris_fixa/go.mod has no celeris requirement:\n%s", mod)
	}
	if m[1] != CtlFixaVersion {
		t.Errorf("servers/celeris_fixa/go.mod requires celeris %s, servers.CtlFixaVersion is %s", m[1], CtlFixaVersion)
	}
	if !strings.Contains(mod, "PIN TO BE REPLACED") && m[1] == "v1.5.12-0.20261231143330-cec2fa8ea275" {
		t.Error("servers/celeris_fixa still carries the candidate pin without the PIN TO BE REPLACED comment")
	}
}

// TestCtlFixaIsACopyOfTheCandidateModule: servers/celeris_fixa holds the same files as servers/celeris, byte for byte,
// except go.mod (module line, its pin comment and the celeris requirement) and go.sum. The one difference a CTL read
// may rest on is the celeris version; the adapter sources are the candidate's.
func TestCtlFixaIsACopyOfTheCandidateModule(t *testing.T) {
	list := func(dir string) []string {
		es, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range es {
			out = append(out, e.Name())
		}
		return out
	}
	a, b := list("celeris"), list("celeris_fixa")
	if !slices.Equal(a, b) {
		t.Fatalf("file sets differ:\n servers/celeris      %v\n servers/celeris_fixa %v", a, b)
	}
	for _, f := range a {
		if f == "go.mod" || f == "go.sum" {
			continue
		}
		if ctlReadFile(t, "celeris", f) != ctlReadFile(t, "celeris_fixa", f) {
			t.Errorf("%s differs between servers/celeris and servers/celeris_fixa", f)
		}
	}
	keep := func(s string) []string {
		var out []string
		for _, ln := range strings.Split(s, "\n") {
			tl := strings.TrimSpace(ln)
			if tl == "" || strings.HasPrefix(tl, "//") || strings.HasPrefix(tl, "module ") || strings.HasPrefix(tl, "github.com/goceleris/celeris ") {
				continue
			}
			out = append(out, ln)
		}
		return out
	}
	if !slices.Equal(keep(ctlReadFile(t, "celeris", "go.mod")), keep(ctlReadFile(t, "celeris_fixa", "go.mod"))) {
		t.Error("go.mod differs beyond the module line, comments and the celeris requirement")
	}
}

// TestBusyPollProbeFilesAreIdenticalInEveryCelerisModule: the readback probe (so that every column answers the same
// question from inside the benched binary) is one file set in servers/celeris, servers/celeris_v1511 and
// servers/celeris_fixa.
func TestBusyPollProbeFilesAreIdenticalInEveryCelerisModule(t *testing.T) {
	for _, f := range []string{"busypoll_probe_linux.go", "busypoll_probe_parse.go", "busypoll_probe_test.go"} {
		base := ctlReadFile(t, "celeris", f)
		if base == "" {
			t.Fatalf("servers/celeris/%s is empty or missing", f)
		}
		for _, d := range []string{"celeris_v1511", "celeris_fixa"} {
			if ctlReadFile(t, d, f) != base {
				t.Errorf("servers/%s/%s differs from servers/celeris/%s", d, f, f)
			}
		}
	}
	// The env switch is the candidate's alone: v1.5.11 busy-polls with a hardcoded 50 us and has no such field.
	if _, err := os.Stat(filepath.Join("celeris_v1511", "busypoll_env.go")); err == nil {
		t.Error("servers/celeris_v1511 must not carry busypoll_env.go")
	}
}
