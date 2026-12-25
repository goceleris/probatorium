package servers

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// main and allcpu are the same sources; the v1.5.11 module shares the lane's two
// files; each arm's module requires the arm's pin and does not replace celeris.
func TestSwPairModules(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("celeris_swmain", "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no sources: %v", err)
	}
	got, _ := filepath.Glob(filepath.Join("celeris_swallcpu", "*.go"))
	if len(got) != len(files) {
		t.Errorf("celeris_swallcpu has %d Go files, celeris_swmain %d", len(got), len(files))
	}
	same := func(dir, f string) {
		a, errA := os.ReadFile(filepath.Join("celeris_swmain", f))
		b, errB := os.ReadFile(filepath.Join(dir, f))
		if errA != nil || errB != nil || !bytes.Equal(a, b) {
			t.Errorf("%s differs between celeris_swmain and %s", f, dir)
		}
	}
	for _, f := range files {
		same("celeris_swallcpu", filepath.Base(f))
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

// 12 columns, all arm64 epoll, three of each arm, on the arm's module.
func TestSwPairRows(t *testing.T) {
	n := map[string]int{}
	for name, a := range Registry {
		if !strings.HasPrefix(name, "swv-") {
			continue
		}
		arm := name[strings.LastIndex(name, "-")+1:]
		n[arm]++
		if !strings.HasPrefix(name, "swv-arm64-") || !strings.Contains(name, "-ep-w") || a.Engine != swEngine {
			t.Errorf("%s: engine %s", name, a.Engine)
		}
		if g, ok := a.Bin.(GoBinary); !ok || g.ModuleDir != swArmModule[arm] {
			t.Errorf("%s: %+v", name, a.Bin)
		}
	}
	if len(n) != 4 || n["v1511"] != 3 || n["main"] != 3 || n["allcpu"] != 3 || n["twin"] != 3 {
		t.Errorf("columns %v; want 3 of each of v1511, main, allcpu, twin", n)
	}
}
