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
	if total != 237 {
		t.Fatalf("the full lane rules give %d columns, want 237", total)
	}
	// cy-only re-run (addendum 4 of the declaration): only the cy block, names ci98<X>-y<k>-<NN>-cy-<arm> and the smoke ci98<X>-y0-01-cy-chg;
	// the arm order of window k is O[(k-1+i) mod 3], i = the index of cy in the DECLARED block list (the full lane's rule)
	cyWant := map[string][]string{}
	for _, host := range []string{"msr1", "msa2"} {
		h := hosts[host]
		ci := -1
		for k, b := range h.blocks {
			if b == "cy" {
				ci = k
			}
		}
		if ci != map[string]int{"msr1": 7, "msa2": 8}[host] {
			t.Fatalf("%s: cy is block %d of the declared list, the declaration says 7 (msr1) and 8 (msa2)", host, ci)
		}
		leaders := map[string]bool{}
		for w := 1; w <= 3; w++ {
			var names []string
			for k, a := range orders[(w-1+ci)%3] {
				names = append(names, fmt.Sprintf("ci98%s-y%d-%02d-cy-%s", h.x, w, k+1, a))
			}
			if !sort.StringsAreSorted(names) {
				t.Fatalf("%s cy-only window %d: the rule-built names are not in run order", host, w)
			}
			leaders[orders[(w-1+ci)%3][0]] = true
			// the same arm order as the cy block of the full lane in that window
			var full []string
			for _, n := range want[host] {
				if p := strings.Split(n, "-"); p[1] == fmt.Sprintf("w%d", w) && p[3] == "cy" {
					full = append(full, p[4])
				}
			}
			if strings.Join(full, ",") != strings.Join(orders[(w-1+ci)%3][:], ",") {
				t.Fatalf("%s window %d: the cy arm order of the full lane is %v, the cy-only rule gives %v", host, w, full, orders[(w-1+ci)%3])
			}
			cyWant[host] = append(cyWant[host], names...)
		}
		if len(leaders) != 3 {
			t.Fatalf("%s: the cy-only windows are led by %v, want main, chg and twin once each", host, leaders)
		}
		cyWant[host] = append(cyWant[host], fmt.Sprintf("ci98%s-y0-01-cy-chg", h.x))
		total += len(cyWant[host])
	}
	if len(I98Columns) != total || total != 257 {
		t.Fatalf("registered %d columns, rules give %d, want 257 (237 + 20 cy-only)", len(I98Columns), total)
	}
	got := map[string][]string{}
	cyGot := map[string][]string{}
	for _, c := range I98Columns {
		if strings.HasPrefix(strings.Split(c.Name, "-")[1], "y") {
			if c.Block != "cy" {
				t.Fatalf("%s: a cy-only column of block %s", c.Name, c.Block)
			}
			cyGot[c.Host] = append(cyGot[c.Host], c.Name)
		} else {
			got[c.Host] = append(got[c.Host], c.Name)
		}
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
		if strings.Join(cyGot[host], ",") != strings.Join(cyWant[host], ",") {
			t.Fatalf("%s: the registered cy-only columns differ from the rules", host)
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
