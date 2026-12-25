package servers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every column is registered on its module; the module requires the arm's pin
// and does not replace celeris.
func TestSwPairRows(t *testing.T) {
	n := 0
	for name := range Registry {
		if strings.HasPrefix(name, "swv-") || strings.HasPrefix(name, "swz-") {
			n++
		}
	}
	if n != len(swStepColumns) || n != 58 {
		t.Errorf("%d columns registered, table holds %d, want 58", n, len(swStepColumns))
	}
	for _, c := range swStepColumns {
		mod, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(c.module), "go.mod"))
		if err != nil {
			t.Fatal(err)
		}
		if want := "github.com/goceleris/celeris " + c.pin + "\n"; !strings.Contains(string(mod), want) {
			t.Errorf("%s: %s/go.mod does not require %q", c.name, c.module, want)
		}
		if strings.Contains(string(mod), "replace github.com/goceleris/celeris") {
			t.Errorf("%s: %s/go.mod replaces celeris", c.name, c.module)
		}
	}
}
