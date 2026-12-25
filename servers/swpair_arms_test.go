package servers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every column is registered; its module requires the arm's pin and does not
// replace celeris; a repeat column's module carries a link seed, a first-pass
// column's does not.
func TestSwPairRows(t *testing.T) {
	n := 0
	for name := range Registry {
		if strings.HasPrefix(name, "satw-") || strings.HasPrefix(name, "satr-") {
			n++
		}
	}
	if n != len(swWideColumns) || n != 270 {
		t.Errorf("%d columns registered, table holds %d, want 270", n, len(swWideColumns))
	}
	for _, c := range swWideColumns {
		dir := filepath.Join("..", filepath.FromSlash(c.module))
		mod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err != nil {
			t.Fatal(err)
		}
		if want := "github.com/goceleris/celeris " + c.pin + "\n"; !strings.Contains(string(mod), want) {
			t.Errorf("%s: %s/go.mod does not require %q", c.name, c.module, want)
		}
		if strings.Contains(string(mod), "replace github.com/goceleris/celeris") {
			t.Errorf("%s: %s/go.mod replaces celeris", c.name, c.module)
		}
		if _, err := os.Stat(filepath.Join(dir, "randlayout.seed")); (err == nil) != strings.HasPrefix(c.name, "satr-") {
			t.Errorf("%s: seed file: %v", c.name, err)
		}
	}
}
