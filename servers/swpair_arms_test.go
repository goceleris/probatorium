package servers

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// main and chg are the same sources; the v1.5.11 module shares the lane's two
// files; each arm's module requires the arm's pin and does not replace celeris.
func TestSwPairModules(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("celeris_swmain", "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no sources: %v", err)
	}
	got, _ := filepath.Glob(filepath.Join("celeris_swchg", "*.go"))
	if len(got) != len(files) {
		t.Errorf("celeris_swchg has %d Go files, celeris_swmain %d", len(got), len(files))
	}
	same := func(dir, f string) {
		a, errA := os.ReadFile(filepath.Join("celeris_swmain", f))
		b, errB := os.ReadFile(filepath.Join(dir, f))
		if errA != nil || errB != nil || !bytes.Equal(a, b) {
			t.Errorf("%s differs between celeris_swmain and %s", f, dir)
		}
	}
	for _, f := range files {
		same("celeris_swchg", filepath.Base(f))
	}
	same("celeris_swv1511", "swpair_routes.go")
	same("celeris_swv1511", "swpair_buildinfo.go")
	for arm, dir := range swArmModule {
		mod, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(dir), "go.mod"))
		if err != nil {
			t.Fatal(err)
		}
		if want := "github.com/goceleris/celeris " + swArmPin[arm] + "\n"; !strings.Contains(string(mod), want) {
			t.Errorf("%s: %s/go.mod does not require %q", arm, dir, want)
		}
		if strings.Contains(string(mod), "replace github.com/goceleris/celeris") {
			t.Errorf("%s: %s/go.mod replaces celeris", arm, dir)
		}
	}
}

// 45 columns on arm64, 36 on amd64; only the w12 columns ask for 12 workers, and
// they run main's binary; the twin runs v1.5.11's.
func TestSwPairRows(t *testing.T) {
	n := map[string]int{}
	w12 := 0
	for name, a := range Registry {
		for _, arch := range []string{"arm64", "amd64"} {
			if strings.HasPrefix(name, "swv-"+arch+"-") {
				n[arch]++
			}
		}
		if !strings.HasPrefix(name, "swv-") {
			continue
		}
		if strings.HasSuffix(a.Engine, "-w12") != strings.HasSuffix(name, "-w12") {
			t.Errorf("%s: engine %s", name, a.Engine)
		}
		if strings.HasSuffix(name, "-w12") {
			w12++
			if g, ok := a.Bin.(GoBinary); !strings.HasPrefix(name, "swv-arm64-") || !ok || g.ModuleDir != "servers/celeris_swmain" {
				t.Errorf("%s: %+v", name, a.Bin)
			}
		}
	}
	if n["arm64"] != 45 || n["amd64"] != 36 || w12 != 9 {
		t.Errorf("columns %v, w12 %d; want 45, 36, 9", n, w12)
	}
}
