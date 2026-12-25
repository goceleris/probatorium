package servers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every column is registered; its module requires the arm's pin, does not
// replace celeris and carries a link seed.
func TestSwPairRows(t *testing.T) {
	n := 0
	for name := range Registry {
		if strings.HasPrefix(name, "swr-") {
			n++
		}
	}
	if n != len(swSpreadColumns) || n != 54 {
		t.Errorf("%d columns registered, table holds %d, want 54", n, len(swSpreadColumns))
	}
	for _, c := range swSpreadColumns {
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
		if _, err := os.Stat(filepath.Join(dir, "randlayout.seed")); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
