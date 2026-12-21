package servers

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// TestI98Columns recomputes the declared columns from the RULES of the declaration (addendum 1) and compares them with the registered table.
func TestI98Columns(t *testing.T) {
	hosts := map[string]struct {
		x      string
		blocks []string
	}{
		"msr1": {"r", []string{"st64", "st104", "st128", "st256", "st512", "bllo", "blband", "cy", "ch1", "ch0", "hl", "rs"}},
		"msa2": {"a", []string{"st64", "st128", "st208", "st256", "st512", "st1024", "bllo", "blband", "cy", "ch1", "ch0", "hl", "rs"}},
	}
	orders := [3][3]string{{"main", "chg", "twin"}, {"chg", "twin", "main"}, {"twin", "main", "chg"}}
	smoke := [][2]string{{"bllo", "main"}, {"bllo", "chg"}, {"hl", "chg"}, {"rs", "chg"}, {"ch1", "chg"}, {"cy", "chg"}}
	want := map[string][]string{}
	total := 0
	for _, host := range []string{"msr1", "msa2"} {
		h := hosts[host]
		n := len(h.blocks)
		for w := 1; w <= 3; w++ {
			sh := (4 * (w - 1)) % n
			order := append(append([]string{}, h.blocks[sh:]...), h.blocks[:sh]...)
			nn := 0
			var names []string
			for _, b := range order {
				i := 0
				for k, x := range h.blocks {
					if x == b {
						i = k
					}
				}
				for _, a := range orders[(w-1+i)%3] {
					nn++
					names = append(names, fmt.Sprintf("ci98%s-w%d-%02d-%s-%s", h.x, w, nn, b, a))
				}
			}
			want[host] = append(want[host], names...)
			if !sort.StringsAreSorted(names) {
				t.Fatalf("%s window %d: the rule-built names are not in run order", host, w)
			}
		}
		for i, s := range smoke {
			want[host] = append(want[host], fmt.Sprintf("ci98%s-s0-%02d-%s-%s", h.x, i+1, s[0], s[1]))
		}
		total += len(want[host])
	}
	if len(I98Columns) != total || total != 237 {
		t.Fatalf("registered %d columns, rules give %d, want 237", len(I98Columns), total)
	}
	got := map[string][]string{}
	for _, c := range I98Columns {
		got[c.Host] = append(got[c.Host], c.Name)
		a, ok := Registry[c.Name]
		if !ok {
			t.Fatalf("%s is not registered", c.Name)
		}
		module, version := I98MainModule, I98MainVersion
		if c.Arm == "chg" {
			module, version = I98ChgModule, I98ChgVersion
		}
		gb, ok := a.Bin.(GoBinary)
		if !ok || gb.ModuleDir != module || len(gb.BuildTags) != 0 || a.FrameworkVersion != version || a.Framework != "celeris-i98-"+c.Arm ||
			a.Framework == "celeris" || a.Baseline || a.SUTEnv != nil || a.Engine != "adaptive-auto+upg-async" || a.Capabilities != Registry["celeris-adaptive-auto+upg-async"].Capabilities {
			t.Fatalf("%s: %+v", c.Name, a)
		}
	}
	for host, w := range want {
		if strings.Join(got[host], ",") != strings.Join(w, ",") {
			t.Fatalf("%s: the registered columns differ from the rules", host)
		}
	}
	// every block sees chg first once, main first once, twin first once; chg is next to a main-binary column in every order
	for _, host := range []string{"msr1", "msa2"} {
		first := map[string]map[string]bool{}
		for _, name := range want[host] {
			if p := strings.Split(name, "-"); p[1] != "s0" && first[p[3]] == nil {
				first[p[3]] = map[string]bool{}
			}
		}
		for w := 1; w <= 3; w++ {
			seen := map[string]bool{}
			for _, name := range want[host] {
				p := strings.Split(name, "-")
				if p[1] != fmt.Sprintf("w%d", w) {
					continue
				}
				if !seen[p[3]] {
					seen[p[3]] = true
					first[p[3]][p[4]] = true
				}
			}
		}
		for b, m := range first {
			if len(m) != 3 {
				t.Fatalf("%s block %s sees first arms %v over the windows, want all three", host, b, m)
			}
		}
	}
	if !strings.HasSuffix(I98MainVersion, "-8e3578a8eae8") || !strings.HasPrefix(I98ChgVersion, "v1.5.12-0.") {
		t.Fatalf("pins: %s %s", I98MainVersion, I98ChgVersion)
	}
}
