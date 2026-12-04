package servers

import (
	"slices"
	"strings"
	"testing"
)

func TestYLaneColumns(t *testing.T) {
	for _, e := range YLaneEngines {
		base := Registry["celeris-"+e]
		if len(base.SUTEnv) != 0 {
			t.Errorf("celeris-%s carries env %v: the base column must stay untouched", e, base.SUTEnv)
		}
		for _, c := range YLaneConfigs {
			var want []string
			for si, r := range YLaneRoles {
				name := YLaneName(e, c, si+1)
				want = append(want, name)
				col, ok := Registry[name]
				if !ok {
					t.Fatalf("column %s not registered", name)
				}
				mod, _ := col.Bin.(GoBinary)
				if mod.ModuleDir != YLaneModule(c, r.Main) {
					t.Errorf("%s: module %q, want %q", name, mod.ModuleDir, YLaneModule(c, r.Main))
				}
				if col.Framework != base.Framework || col.Engine != base.Engine || col.Category != base.Category || col.Baseline {
					t.Errorf("%s differs from its base column", name)
				}
				if col.SUTEnv[YLaneColumnEnv] != name {
					t.Errorf("%s: %s=%q, want its own name", name, YLaneColumnEnv, col.SUTEnv[YLaneColumnEnv])
				}
				for k, v := range c.Env {
					if col.SUTEnv[k] != v {
						t.Errorf("%s: env %s=%q, want %q", name, k, col.SUTEnv[k], v)
					}
				}
				if _, burn := col.SUTEnv[YLaneBurnEnv]; burn != (c.Letter == "e") {
					t.Errorf("%s: %s set=%v, only the e columns spin", name, YLaneBurnEnv, burn)
				}
			}
			// the twin of main is the same module as main; final is the other one
			m1, _ := Registry[want[0]].Bin.(GoBinary)
			f, _ := Registry[want[1]].Bin.(GoBinary)
			m2, _ := Registry[want[2]].Bin.(GoBinary)
			if m1.ModuleDir != m2.ModuleDir || m1.ModuleDir == f.ModuleDir {
				t.Errorf("config %s: main %q, final %q, main2 %q", c.Letter, m1.ModuleDir, f.ModuleDir, m2.ModuleDir)
			}
			// the sorted name order is the run order: main, final, main2
			var got []string
			for _, n := range Names() {
				if slices.Contains(want, n) {
					got = append(got, n)
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s config %s: sorted order %v, want %v", e, c.Letter, got, want)
			}
		}
	}
	// the sorted order across configs of one engine is a, b, c, d, e (slot digits 1..3 inside each)
	var cols []string
	for _, n := range Names() {
		if strings.HasPrefix(n, "celeris-epoll-h1-async-"+YLanePrefixLetter) {
			cols = append(cols, n)
		}
	}
	if len(cols) != len(YLaneConfigs)*len(YLaneRoles) || !slices.IsSorted(cols) {
		t.Errorf("epoll columns: %d, sorted %v", len(cols), slices.IsSorted(cols))
	}
}
