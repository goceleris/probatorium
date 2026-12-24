package servers

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The lane's modules differ only in the celeris pin, each module requires the
// pin its columns say, and no module replaces celeris.
func TestSwPairModules(t *testing.T) {
	dirs := []string{"celeris_swmain", "celeris_swchg", "celeris_swpad"}
	files, err := filepath.Glob(filepath.Join(dirs[0], "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no sources in %s: %v", dirs[0], err)
	}
	for _, d := range dirs[1:] {
		got, _ := filepath.Glob(filepath.Join(d, "*.go"))
		if len(got) != len(files) {
			t.Errorf("%s has %d Go files, %s has %d", d, len(got), dirs[0], len(files))
		}
		for _, f := range files {
			a, errA := os.ReadFile(f)
			b, errB := os.ReadFile(filepath.Join(d, filepath.Base(f)))
			if errA != nil || errB != nil || !bytes.Equal(a, b) {
				t.Errorf("%s differs between %s and %s", filepath.Base(f), dirs[0], d)
			}
		}
	}
	for arm, dir := range swArmModule {
		mod, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(dir), "go.mod"))
		if err != nil {
			t.Fatal(err)
		}
		want := "github.com/goceleris/celeris " + swArmPin[arm]
		if !strings.Contains(string(mod), want) {
			t.Errorf("%s: %s/go.mod does not require %q", arm, dir, want)
		}
		if strings.Contains(string(mod), "replace github.com/goceleris/celeris") {
			t.Errorf("%s: %s/go.mod replaces celeris", arm, dir)
		}
	}
}

// main and chg are neighbours in every window, and every arm takes a different
// place in each window.
func TestSwPairRows(t *testing.T) {
	place := map[string]map[int]bool{}
	for w, row := range swRows {
		at := map[string]int{}
		for i, arm := range row {
			at[arm] = i
			if place[arm] == nil {
				place[arm] = map[int]bool{}
			}
			place[arm][i] = true
		}
		if d := at["main"] - at["chg"]; d != 1 && d != -1 {
			t.Errorf("window %d: main and chg are not neighbours: %v", w+1, row)
		}
	}
	for arm, p := range place {
		if len(p) != len(swRows) {
			t.Errorf("%s takes %d places over %d windows", arm, len(p), len(swRows))
		}
	}
	n := 0
	for name := range Registry {
		if strings.HasPrefix(name, "sws-") || strings.HasPrefix(name, "swe-") {
			n++
		}
	}
	if want := len(swKinds) * len(swArches) * len(swEngines) * len(swRows) * len(swRows[0]); n != want {
		t.Errorf("%d columns registered, want %d", n, want)
	}
}
