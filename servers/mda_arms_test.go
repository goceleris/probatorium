package servers

import (
	"os"
	"regexp"
	"sort"
	"testing"
)

func TestMDAColumns(t *testing.T) {
	if len(MDASlots) != 27 {
		t.Fatalf("want 27 columns, have %d", len(MDASlots))
	}
	var names []string
	pos := map[string]map[int]bool{}
	for i, s := range MDASlots {
		n := MDAName(s)
		names = append(names, n)
		c, ok := Registry[n]
		if !ok || c.Framework == "celeris" || c.Engine != MDAEngine || c.SUTEnv[SFColumnEnv] != n || len(c.SUTEnv) != 1 {
			t.Fatalf("%s: %v %+v", n, ok, c)
		}
		if c.Bin.(GoBinary).ModuleDir != MDAModules[MDAModuleKey(s.PR, s.Arm)][0] {
			t.Fatalf("%s: module %v", n, c.Bin)
		}
		k := s.PR + s.Arm
		if pos[k] == nil {
			pos[k] = map[int]bool{}
		}
		pos[k][i%9%3] = true
	}
	for k, p := range pos {
		if len(p) != 3 {
			t.Fatalf("arm %s sits in %d distinct positions of its three, want 3", k, len(p))
		}
	}
	if !sort.StringsAreSorted(names) {
		t.Fatal("names not in run order")
	}
}

// TestMDAPins: the pin in the arms file is the pin in the module's go.mod.
func TestMDAPins(t *testing.T) {
	re := regexp.MustCompile(`(?m)^\s*github.com/goceleris/celeris (v\S+)$`)
	for k, m := range MDAModules {
		b, err := os.ReadFile(m[0][len("servers/"):] + "/go.mod")
		if err != nil {
			t.Fatal(err)
		}
		g := re.FindSubmatch(b)
		if g == nil || string(g[1]) != m[1] {
			t.Fatalf("%s: go.mod pin %q, arms file %q", k, g, m[1])
		}
	}
}
