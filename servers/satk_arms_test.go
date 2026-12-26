package servers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every column is registered with its -engine value; its module requires the
// arm's pin, does not replace celeris, carries a link seed and knows the value.
func TestSwPairKeyRows(t *testing.T) {
	if len(satkColumns) != 51 {
		t.Fatalf("%d columns, want 51", len(satkColumns))
	}
	for _, c := range satkColumns {
		if got := Registry[c.name].Engine; got != c.arg {
			t.Errorf("%s: engine value %q, want %q", c.name, got, c.arg)
		}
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
		if src, err := os.ReadFile(filepath.Join(dir, "server.go")); err != nil || !strings.Contains(string(src), "\""+c.arg+"\"") {
			t.Errorf("%s: %s/server.go has no engine value %q (%v)", c.name, c.module, c.arg, err)
		}
	}
}
