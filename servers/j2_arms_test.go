package servers

import (
	"regexp"
	"slices"
	"sort"
	"testing"
)

// the SUT env charset of mage_bench_window.go (sutEnvValueRE), repeated here: a column env value with a comma would be refused at dispatch.
var j2EnvValueRE = regexp.MustCompile(`^[A-Za-z0-9_./:@+=-]*$`)

func TestJ2Columns(t *testing.T) {
	var names []string
	perArm := map[string][]int{}
	for k := 1; k <= 24; k++ {
		arm := J2CRotation[k-1]
		n := J2CName(k)
		names = append(names, n)
		c, ok := Registry[n]
		if !ok {
			t.Fatalf("%s not registered", n)
		}
		a := J2Arms[arm]
		if c.Framework == "celeris" || c.Engine != "epoll-h1-async" || c.SUTEnv[SFColumnEnv] != n || len(c.SUTEnv) != 1+len(a.Env) {
			t.Fatalf("%s: framework %q engine %q env %v", n, c.Framework, c.Engine, c.SUTEnv)
		}
		gb := c.Bin.(GoBinary)
		if gb.ModuleDir != a.Dir || len(gb.BuildTags) != 0 {
			t.Fatalf("%s: bin %+v", n, gb)
		}
		for k, v := range c.SUTEnv {
			if !j2EnvValueRE.MatchString(v) {
				t.Fatalf("%s: env %s=%q outside the SUT env charset", n, k, v)
			}
		}
		perArm[arm] = append(perArm[arm], (k-1)%8)
	}
	if len(perArm) != 8 {
		t.Fatalf("arms %v", perArm)
	}
	for arm, pos := range perArm {
		sort.Ints(pos)
		if len(pos) != 3 || pos[0] == pos[1] || pos[1] == pos[2] {
			t.Fatalf("arm %s positions %v: not three different positions", arm, pos)
		}
	}
	for w := 0; w < 3; w++ {
		seen := map[string]bool{}
		for k := 8*w + 1; k <= 8*w+8; k++ {
			seen[J2CRotation[k-1]] = true
		}
		if len(seen) != 8 {
			t.Fatalf("window %d holds %v", w+1, seen)
		}
	}
	// first-order carry-over: across the three rows no arm follows the same arm twice (Williams rows 1-3)
	follows := map[[2]string]int{}
	for w := 0; w < 3; w++ {
		for p := 1; p < 8; p++ {
			follows[[2]string{J2CRotation[8*w+p-1], J2CRotation[8*w+p]}]++
		}
	}
	for pair, n := range follows {
		if n > 1 {
			t.Fatalf("%s follows %s %d times", pair[1], pair[0], n)
		}
	}
	if !sort.StringsAreSorted(names) {
		t.Fatalf("JOB2CAUSE names are not in run order: %v", names)
	}

	names = nil
	for k := 1; k <= 9; k++ {
		arm := J2WRotation[k-1]
		for _, p := range []string{"h1", "h2"} {
			n := J2WName(k, p)
			names = append(names, n)
			c, ok := Registry[n]
			if !ok {
				t.Fatalf("%s not registered", n)
			}
			want := "epoll-h1-async"
			if p == "h2" {
				want = "epoll-auto+upg-async"
			}
			gb := c.Bin.(GoBinary)
			if c.Engine != want || gb.ModuleDir != J2Arms[arm].Dir || !slices.Equal(gb.BuildTags, []string{"lpcause"}) || len(c.SUTEnv) != 1 {
				t.Fatalf("%s: engine %s bin %+v env %v", n, c.Engine, gb, c.SUTEnv)
			}
		}
	}
	for w := 0; w < 3; w++ {
		seen := map[string]bool{}
		for k := 3*w + 1; k <= 3*w+3; k++ {
			seen[J2WRotation[k-1]] = true
		}
		if len(seen) != 3 {
			t.Fatalf("JOB2WORST window %d holds %v", w+1, seen)
		}
	}
	for p := 0; p < 3; p++ {
		seen := map[string]bool{}
		for w := 0; w < 3; w++ {
			seen[J2WRotation[3*w+p]] = true
		}
		if len(seen) != 3 {
			t.Fatalf("JOB2WORST position %d holds %v", p+1, seen)
		}
	}
	if !sort.StringsAreSorted(names) {
		t.Fatalf("JOB2WORST names are not in run order: %v", names)
	}

	for _, m := range []string{"celeris_j2base", "celeris_j2lp", "celeris_j2lpw"} {
		if got, err := ModuleBuildTags(m); err != nil || got != nil {
			t.Fatalf("%s: tags %v %v, want none", m, got, err)
		}
	}
	for _, m := range []string{"celeris_j2dbase", "celeris_j2dlp", "celeris_j2dlpw"} {
		if got, err := ModuleBuildTags(m); err != nil || !slices.Equal(got, []string{"lpcause"}) {
			t.Fatalf("%s: tags %v %v, want lpcause", m, got, err)
		}
	}
}
