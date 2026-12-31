package main

import (
	"os"
	"runtime/debug"
	"strings"
	"testing"
)

// goModCelerisVersion reads the version of the celeris requirement from this
// module's go.mod: the line "github.com/goceleris/celeris <version>", with or
// without a "require" prefix and an "// indirect" comment.
func goModCelerisVersion(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	for _, ln := range strings.Split(string(b), "\n") {
		f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(ln), "require"))
		if len(f) >= 2 && f[0] == celerisModulePath {
			return f[1]
		}
	}
	t.Fatalf("go.mod has no %s requirement", celerisModulePath)
	return ""
}

// Under go test the test binary is the main module and its build info lists
// the dependencies of the module, so the helper must return the version this
// module's go.mod requires. Comparing with go.mod (read from the file) is the
// robust check: it needs no hard-coded version, so a repin of servers/celeris
// does not break it, and it fails if the helper reads another module or none.
func TestCelerisModuleVersionIsTheGoModVersion(t *testing.T) {
	want := goModCelerisVersion(t)
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		t.Skip("no build info in this test binary")
	}
	got := celerisModuleVersion(bi, ok)
	if got != want {
		t.Errorf("celerisModuleVersion = %q, go.mod requires %q", got, want)
	}
	if line := celerisModuleLine(); line != "celeris: module "+celerisModulePath+" "+want {
		t.Errorf("celerisModuleLine = %q", line)
	}
	t.Logf("%s", celerisModuleLine())
}

func TestCelerisModuleVersionCases(t *testing.T) {
	dep := func(v string, rep *debug.Module) *debug.Module {
		return &debug.Module{Path: celerisModulePath, Version: v, Replace: rep}
	}
	other := &debug.Module{Path: "example.com/x", Version: "v9.9.9"}
	for _, c := range []struct {
		name string
		bi   *debug.BuildInfo
		ok   bool
		want string
	}{
		{"no build info", nil, false, "unknown"},
		{"ok false", &debug.BuildInfo{Deps: []*debug.Module{dep("v1.5.11", nil)}}, false, "unknown"},
		{"dependency absent", &debug.BuildInfo{Deps: []*debug.Module{other}}, true, "unknown"},
		{"plain", &debug.BuildInfo{Deps: []*debug.Module{other, dep("v1.5.11", nil)}}, true, "v1.5.11"},
		{"pseudo", &debug.BuildInfo{Deps: []*debug.Module{dep("v1.5.12-0.20261231143330-cec2fa8ea275", nil)}}, true, "v1.5.12-0.20261231143330-cec2fa8ea275"},
		{"replaced", &debug.BuildInfo{Deps: []*debug.Module{dep("v1.5.11", &debug.Module{Path: "../celeris", Version: "v0.0.1"})}}, true, "v0.0.1 (replaced)"},
	} {
		if got := celerisModuleVersion(c.bi, c.ok); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
