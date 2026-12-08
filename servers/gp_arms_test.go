package servers

import (
	"sort"
	"testing"
)

func TestGPColumns(t *testing.T) {
	for _, h := range []struct {
		prefix string
		rot    [21]string
		arms   map[string]GPArm
	}{{"pga", GPRotationAmd64, GPArmsAmd64}, {"pgr", GPRotationArm64, GPArmsArm64}} {
		var names []string
		perArm := map[string][]int{}
		for k := 1; k <= 21; k++ {
			arm := h.rot[k-1]
			n := GPName(h.prefix, k, h.rot)
			names = append(names, n)
			c, ok := Registry[n]
			if !ok {
				t.Fatalf("%s not registered", n)
			}
			a := h.arms[arm]
			if c.Framework == "celeris" || c.Engine != "epoll-h1-async" || c.SUTEnv[SFColumnEnv] != n || len(c.SUTEnv) != 1+len(a.Env) {
				t.Fatalf("%s: framework %q engine %q env %v", n, c.Framework, c.Engine, c.SUTEnv)
			}
			for ek, ev := range a.Env {
				if c.SUTEnv[ek] != ev {
					t.Fatalf("%s: env %s=%q, want %q", n, ek, c.SUTEnv[ek], ev)
				}
			}
			gb := c.Bin.(GoBinary)
			if gb.ModuleDir != "servers/celeris_gpmain" || len(gb.BuildTags) != 0 {
				t.Fatalf("%s: bin %+v", n, gb)
			}
			for ek, v := range c.SUTEnv {
				if !j2EnvValueRE.MatchString(v) {
					t.Fatalf("%s: env %s=%q outside the SUT env charset", n, ek, v)
				}
			}
			perArm[arm] = append(perArm[arm], (k-1)%7)
		}
		if len(perArm) != 7 {
			t.Fatalf("%s arms %v", h.prefix, perArm)
		}
		for arm, pos := range perArm {
			sort.Ints(pos)
			if len(pos) != 3 || pos[0] == pos[1] || pos[1] == pos[2] {
				t.Fatalf("%s arm %s positions %v: not three different positions", h.prefix, arm, pos)
			}
		}
		for w := 0; w < 3; w++ {
			seen := map[string]bool{}
			for k := 7*w + 1; k <= 7*w+7; k++ {
				seen[h.rot[k-1]] = true
			}
			if len(seen) != 7 {
				t.Fatalf("%s window %d holds %v", h.prefix, w+1, seen)
			}
		}
		follows := map[[2]string]int{}
		for w := 0; w < 3; w++ {
			for p := 1; p < 7; p++ {
				follows[[2]string{h.rot[7*w+p-1], h.rot[7*w+p]}]++
			}
		}
		for pair, n := range follows {
			if n > 1 {
				t.Fatalf("%s: %s follows %s %d times", h.prefix, pair[1], pair[0], n)
			}
		}
		if !sort.StringsAreSorted(names) {
			t.Fatalf("%s names are not in run order: %v", h.prefix, names)
		}
	}
	// the raised arms hold the loops at the host's default count; main and main2 set nothing
	for _, a := range []string{"main", "main2"} {
		if len(GPArmsAmd64[a].Env) != 0 || len(GPArmsArm64[a].Env) != 0 {
			t.Fatalf("%s must set nothing", a)
		}
	}
	for a, v := range GPArmsAmd64 {
		if a != "main" && a != "main2" && v.Env["PROBATORIUM_CELERIS_WORKERS"] != "16" {
			t.Fatalf("amd64 %s: Workers %q, want 16", a, v.Env["PROBATORIUM_CELERIS_WORKERS"])
		}
	}
	for a, v := range GPArmsArm64 {
		if a != "main" && a != "main2" && v.Env["PROBATORIUM_CELERIS_WORKERS"] != "8" {
			t.Fatalf("arm64 %s: Workers %q, want 8", a, v.Env["PROBATORIUM_CELERIS_WORKERS"])
		}
	}
}
