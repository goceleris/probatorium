package servers

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	diagCandidate = "celeris-adaptive-h1-async"
	diagM1        = diagCandidate + "-m528-a"
	diagM2        = diagCandidate + "-v528-b"
)

// diagTen is the ten columns of the DIAG run in the order Names() runs them (DIAG-CRITERIA-20261231.md, section 1).
var diagTen = []string{
	"celeris-adaptive-h1-async",
	"celeris-adaptive-h1-async-m528-a",
	"celeris-adaptive-h1-async-v1511-b1",
	"celeris-adaptive-h1-async-v1511-b2",
	"celeris-adaptive-h1-async-v528-b",
	"celeris-adaptive-h1-async-vmain",
	"celeris-iouring-h1-async",
	"celeris-iouring-h1-async-v1511-b1",
	"celeris-iouring-h1-async-v1511-b2",
	"celeris-iouring-h1-async-vmain",
}

// TestDiagColumnsOrder: the ten columns, restricted out of Names(), run in exactly the DIAG order, all are
// registered and visible with baseline=false, and the two new columns are the only ones diag_columns.go adds.
func TestDiagColumnsOrder(t *testing.T) {
	want := map[string]bool{}
	for _, n := range diagTen {
		want[n] = true
		a, ok := Registry[n]
		if !ok {
			t.Errorf("%s is not registered", n)
			continue
		}
		if a.Name != n {
			t.Errorf("%s: Name field is %q", n, a.Name)
		}
		if a.Baseline {
			t.Errorf("%s is Baseline: invisible with baseline=false", n)
		}
	}
	var got []string
	for _, n := range Names() {
		if want[n] {
			got = append(got, n)
		}
	}
	if !slices.Equal(got, diagTen) {
		t.Errorf("the ten DIAG columns in Names() order:\n got %v\nwant %v", got, diagTen)
	}
	if d := DiagColumnNames(); !slices.Equal(d, []string{diagM1, diagM2}) {
		t.Errorf("DiagColumnNames = %v, want the two m528 columns", d)
	}
	// It returns a copy.
	d := DiagColumnNames()
	d[0] = "zzz"
	if DiagColumnNames()[0] == "zzz" {
		t.Errorf("DiagColumnNames returns its internal slice")
	}
	// No other registered column carries the m528 / v528 suffixes.
	for n := range Registry {
		if (strings.Contains(n, "m528") || strings.Contains(n, "v528")) && n != diagM1 && n != diagM2 {
			t.Errorf("%s looks like a DIAG column but is not one of the two", n)
		}
	}
}

// TestDiagColumnsAreCopiesOfMain: the m528 columns are the main adapter with Name, Framework (still "celeris"),
// FrameworkVersion and Bin changed; Engine, Capabilities and everything else are main's. The candidate
// columns keep servers/celeris and carry no FrameworkVersion.
func TestDiagColumnsAreCopiesOfMain(t *testing.T) {
	main := Registry[diagCandidate]
	for _, n := range []string{diagM1, diagM2} {
		a := Registry[n]
		if a.Framework != "celeris" {
			t.Errorf("%s: Framework %q, want celeris", n, a.Framework)
		}
		if a.FrameworkVersion != DiagM528Version || a.FrameworkVersion == main.FrameworkVersion {
			t.Errorf("%s: FrameworkVersion %q, want %q (and not the candidate's %q)", n, a.FrameworkVersion, DiagM528Version, main.FrameworkVersion)
		}
		gb, ok := a.Bin.(GoBinary)
		if !ok || gb.ModuleDir != "servers/celeris_m528" || len(gb.BuildTags) != 0 {
			t.Errorf("%s: Bin %+v, want GoBinary{servers/celeris_m528}", n, a.Bin)
		}
		if mb, _ := main.Bin.(GoBinary); mb.ModuleDir == gb.ModuleDir {
			t.Errorf("%s: runs the candidate's module %s", n, mb.ModuleDir)
		}
		if a.Engine != main.Engine || a.Capabilities != main.Capabilities || a.Category != main.Category || a.Language != main.Language || len(a.SUTEnv) != len(main.SUTEnv) {
			t.Errorf("%s: Engine/Capabilities/Category/Language/SUTEnv differ from %s", n, diagCandidate)
		}
		if !sameAdapterBesides(a, main) {
			t.Errorf("%s differs from %s in a field other than Name, FrameworkVersion and Bin", n, diagCandidate)
		}
	}
	// The two m528 columns are the same module and label as each other.
	if !sameAdapterBesides(Registry[diagM1], Registry[diagM2]) || Registry[diagM1].FrameworkVersion != Registry[diagM2].FrameworkVersion {
		t.Errorf("the two m528 columns differ in more than Name")
	}
	// The candidate columns (C1, C2, I1, I2): servers/celeris, framework celeris, NO FrameworkVersion.
	for _, n := range []string{"celeris-adaptive-h1-async", "celeris-adaptive-h1-async-vmain", "celeris-iouring-h1-async", "celeris-iouring-h1-async-vmain"} {
		a := Registry[n]
		if gb, _ := a.Bin.(GoBinary); gb.ModuleDir != "servers/celeris" || a.Framework != "celeris" || a.FrameworkVersion != "" {
			t.Errorf("%s: candidate must run servers/celeris as celeris with no FrameworkVersion, got %q %q %q", n, gb.ModuleDir, a.Framework, a.FrameworkVersion)
		}
	}
	// The twins (B1, B2, V1, V2): v1.5.11.
	for _, n := range []string{"celeris-adaptive-h1-async-v1511-b1", "celeris-adaptive-h1-async-v1511-b2", "celeris-iouring-h1-async-v1511-b1", "celeris-iouring-h1-async-v1511-b2"} {
		a := Registry[n]
		if gb, _ := a.Bin.(GoBinary); gb.ModuleDir != BaselineModule || a.Framework != "celeris-baseline" || a.FrameworkVersion != BaselineCelerisVersion {
			t.Errorf("%s: twin must run %s as celeris-baseline %s, got %q %q %q", n, BaselineModule, BaselineCelerisVersion, gb.ModuleDir, a.Framework, a.FrameworkVersion)
		}
	}
	// No two columns that should differ share a binary-proof label (framework, version, module).
	label := func(n string) [3]string {
		a := Registry[n]
		gb, _ := a.Bin.(GoBinary)
		return [3]string{a.Framework, a.FrameworkVersion, gb.ModuleDir}
	}
	if label(diagM1) == label("celeris-adaptive-h1-async") || label(diagM1) == label("celeris-adaptive-h1-async-v1511-b1") {
		t.Errorf("an m528 column carries the label of the candidate or of the v1.5.11 twin")
	}
	if label("celeris-adaptive-h1-async") == label("celeris-adaptive-h1-async-v1511-b1") {
		t.Errorf("the candidate carries the label of the v1.5.11 twin")
	}
}

// sameAdapterBesides reports whether a and b are equal in every field but Name, FrameworkVersion and Bin.
func sameAdapterBesides(a, b Adapter) bool {
	a.Name, b.Name = "", ""
	a.FrameworkVersion, b.FrameworkVersion = "", ""
	a.Bin, b.Bin = nil, nil
	return reflect.DeepEqual(a, b)
}

// TestDiagModuleIsACopyWithOnlyThePinChanged: servers/celeris_m528 has exactly the files servers/celeris has,
// every Go file byte-identical, go.mod differing in the module line and the celeris pin only, and the pin is
// DiagM528Version (commit 528964e6c955) with its go.sum lines present.
func TestDiagModuleIsACopyWithOnlyThePinChanged(t *testing.T) {
	list := func(dir string) []string {
		ents, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range ents {
			out = append(out, e.Name())
		}
		return out
	}
	mainFiles, diagFiles := list("celeris"), list("celeris_m528")
	if !slices.Equal(mainFiles, diagFiles) {
		t.Fatalf("file lists differ:\nservers/celeris      %v\nservers/celeris_m528 %v", mainFiles, diagFiles)
	}
	read := func(dir, f string) string {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, f := range mainFiles {
		if strings.HasSuffix(f, ".go") && read("celeris", f) != read("celeris_m528", f) {
			t.Errorf("%s differs between servers/celeris and servers/celeris_m528: only the pin may differ", f)
		}
	}
	mainMod, diagMod := read("celeris", "go.mod"), read("celeris_m528", "go.mod")
	const celerisPath = "github.com/goceleris/celeris "
	var mainPin, diagPin string
	norm := func(mod string, pin *string) string {
		var out []string
		for _, line := range strings.Split(mod, "\n") {
			switch {
			case strings.HasPrefix(line, "module "):
				line = "module X"
			case strings.HasPrefix(strings.TrimSpace(line), celerisPath):
				*pin = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), celerisPath))
				line = "\t" + celerisPath + "PIN"
			}
			out = append(out, line)
		}
		return strings.Join(out, "\n")
	}
	if norm(mainMod, &mainPin) != norm(diagMod, &diagPin) {
		t.Errorf("go.mod differs beyond the module line and the celeris pin")
	}
	if !strings.HasPrefix(diagMod, "module github.com/goceleris/probatorium/servers/celeris_m528\n") {
		t.Errorf("servers/celeris_m528/go.mod has the wrong module line")
	}
	if diagPin != DiagM528Version {
		t.Errorf("servers/celeris_m528 pins celeris %q, want %q", diagPin, DiagM528Version)
	}
	if !strings.HasSuffix(DiagM528Version, "-528964e6c955") || mainPin == diagPin {
		t.Errorf("the m528 pin %q must be commit 528964e6c955 and differ from servers/celeris's %q", diagPin, mainPin)
	}
	sum := read("celeris_m528", "go.sum")
	for _, l := range []string{celerisPath + DiagM528Version + " h1:", celerisPath + DiagM528Version + "/go.mod h1:"} {
		if !strings.Contains(sum, l) {
			t.Errorf("servers/celeris_m528/go.sum has no line %q", l)
		}
	}
	if strings.Contains(sum, mainPin) {
		t.Errorf("servers/celeris_m528/go.sum still lists the candidate's pin %s", mainPin)
	}
}
