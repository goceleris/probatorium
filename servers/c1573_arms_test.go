package servers

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

func TestC15Columns(t *testing.T) {
	cols := C15Columns()
	if len(cols) != 24 {
		t.Fatalf("%d columns, want 24", len(cols))
	}
	var names []string
	pos := map[string]map[string]map[int]bool{} // engine -> arm -> positions
	count := map[string]int{}
	for i, c := range cols {
		names = append(names, c.Name)
		r, ok := Registry[c.Name]
		if !ok || r.Framework == "celeris" || r.Engine != c.Engine+"-h1-async" || len(r.SUTEnv) != 1 || r.SUTEnv[C15ColumnEnv] != c.Name {
			t.Fatalf("%s: %v %+v", c.Name, ok, r)
		}
		if r.Bin.(GoBinary).ModuleDir != C15Arms[c.Arm].Dir || r.FrameworkVersion != C15Arms[c.Arm].Pin {
			t.Fatalf("%s: module %v pin %s", c.Name, r.Bin, r.FrameworkVersion)
		}
		if pos[c.Engine] == nil {
			pos[c.Engine] = map[string]map[int]bool{}
		}
		if pos[c.Engine][c.Arm] == nil {
			pos[c.Engine][c.Arm] = map[int]bool{}
		}
		pos[c.Engine][c.Arm][i%4] = true
		count[c.Engine+"/"+c.Arm]++
	}
	for e, m := range pos {
		for arm, p := range m {
			if len(p) != 3 || count[e+"/"+arm] != 3 {
				t.Fatalf("%s arm %s sits in %d distinct positions in %d windows, want 3 and 3", e, arm, len(p), count[e+"/"+arm])
			}
		}
	}
	if !sort.StringsAreSorted(names) {
		t.Fatalf("names are not in run order: %v", names)
	}
	// no ordered neighbour pair more than twice
	pairs := map[string]int{}
	for i := 1; i < len(cols); i++ {
		pairs[cols[i-1].Arm+">"+cols[i].Arm]++
	}
	for p, n := range pairs {
		if n > 2 {
			t.Errorf("neighbour pair %s occurs %d times", p, n)
		}
	}
}

// The arms' module pins are the go.mod pins, the twins share theirs, the others differ.
func TestC15Pins(t *testing.T) {
	rx := regexp.MustCompile(`(?m)^\s*github.com/goceleris/celeris (v\S+)\s*$`)
	for arm, a := range C15Arms {
		b, err := os.ReadFile(strings.TrimPrefix(a.Dir, "servers/") + "/go.mod")
		if err != nil {
			t.Fatal(err)
		}
		m := rx.FindSubmatch(b)
		if m == nil || string(m[1]) != a.Pin {
			t.Errorf("%s: go.mod pin %q, arms file %q", arm, m, a.Pin)
		}
	}
	if C15Arms["base"].Pin != C15Arms["base2"].Pin || C15Arms["base"].Dir == C15Arms["base2"].Dir {
		t.Error("base and base2 must be one pin in two module copies")
	}
	if c15PinBase == c15PinCtl || c15PinBase == c15PinCand || c15PinCtl == c15PinCand {
		t.Error("base, ctl and cand pins must differ")
	}
}
