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
// The extra arm x starts the main binary with Workers = 12 through its
// engine name; v and m keep the registry's own.
func TestSwPairTriArms(t *testing.T) {
	x, m := 0, 0
	for _, c := range swWideTriColumns {
		reg := Registry[c.name].Engine
		switch {
		case strings.Contains(c.name, "-x"):
			x++
			if c.engineArg != c.engine+"-w12" || reg != c.engine+"-w12" {
				t.Errorf("%s: engine arg %q, registered %q, want %q", c.name, c.engineArg, reg, c.engine+"-w12")
			}
		default:
			m++
			if c.engineArg != "" || reg != c.engine {
				t.Errorf("%s: engine arg %q, registered %q, want the registry's %q", c.name, c.engineArg, reg, c.engine)
			}
		}
	}
	if x != 24 || m != 48 {
		t.Errorf("%d x columns and %d v or m columns, want 24 and 48", x, m)
	}
}

func TestSwPairRows(t *testing.T) {
	n := 0
	for name := range Registry {
		if strings.HasPrefix(name, "satw-") || strings.HasPrefix(name, "satr-") {
			n++
		}
	}
	if n != len(swWideColumns)+len(swWideTriColumns) || n != 366 {
		t.Errorf("%d columns registered, table holds %d, want 366", n, len(swWideColumns))
	}
	all := append([]struct{ name, engine, module, pin string }{}, swWideColumns...)
	for _, c := range swWideTriColumns {
		all = append(all, struct{ name, engine, module, pin string }{c.name, c.engine, c.module, c.pin})
	}
	for _, c := range all {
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
