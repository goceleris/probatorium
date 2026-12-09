package servers

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// TestJ1CTLColumns checks the control run's plan: counts, the env of each part, the module and pin of each arm, the interleave.
func TestJ1CTLColumns(t *testing.T) {
	plan := J1CTLPlan()
	cc := 0
	var names []string
	perPart := map[string]int{}
	for _, c := range plan {
		cc += len(c.Cells)
		names = append(names, c.Name)
		perPart[c.Part+"/"+c.Engine] += len(c.Cells)
		r, ok := Registry[c.Name]
		if !ok {
			t.Fatalf("%s not registered", c.Name)
		}
		a := J1CTLArm(c.Arm)
		gb := r.Bin.(GoBinary)
		if r.Framework == "celeris" || r.FrameworkVersion != a.Pin || gb.ModuleDir != a.Dir || len(gb.BuildTags) != 0 || len(a.Tags) != 0 {
			t.Fatalf("%s: framework %q version %q bin %+v", c.Name, r.Framework, r.FrameworkVersion, gb)
		}
		if r.Engine != Registry[c.Base].Engine || !strings.HasPrefix(r.Engine, c.Engine+"-") {
			t.Fatalf("%s: engine %q, base %s", c.Name, r.Engine, c.Base)
		}
		if r.SUTEnv[SFColumnEnv] != c.Name || len(r.SUTEnv) != 1+len(c.Env) {
			t.Fatalf("%s: env %v", c.Name, r.SUTEnv)
		}
		for k, v := range r.SUTEnv {
			if !j1EnvValueRE.MatchString(v) {
				t.Fatalf("%s: env %s=%q outside the SUT env charset", c.Name, k, v)
			}
		}
		env := r.SUTEnv
		gmp, w := env["GOMAXPROCS"], env["PROBATORIUM_CELERIS_WORKERS"]
		if env[J1DebugStartEnv] != "" {
			t.Fatalf("%s: debug switch", c.Name)
		}
		switch c.Part {
		case "lr", "l2": // unmasked: no mask, GOMAXPROCS and Workers unset, the interrupt map on (the gate's J1INT/J1INTLR shape); no xp4 here
			if env["PROBATORIUM_SUT_CPUS"] != "" || gmp != "" || w != "" || env[J1IRQEnv] != "1" || len(env) != 2 {
				t.Fatalf("%s: unmasked column with %v", c.Name, env)
			}
		case "gs": // masked 0-1,6-11 as J1Q1: x 8; base base2 c2 12 + Workers 8; v1511 12 (its loops ignore the mask); no interrupt map
			wantG := map[string]string{"x": "8", "base": "12", "base2": "12", "c2": "12", "v1511": "12"}[c.Arm]
			wantW := map[string]string{"x": "", "base": "8", "base2": "8", "c2": "8", "v1511": ""}[c.Arm]
			if env["PROBATORIUM_SUT_CPUS"] != "0-1+6-11" || gmp != wantG || w != wantW || env[J1IRQEnv] != "" {
				t.Fatalf("%s: masked column with %v", c.Name, env)
			}
		default:
			t.Fatalf("%s: part %s", c.Name, c.Part)
		}
		if (c.Part == "l2") != strings.HasSuffix(c.Base, "-auto+upg-async") {
			t.Fatalf("%s: base %s for part %s", c.Name, c.Base, c.Part)
		}
	}
	if !sort.StringsAreSorted(names) || len(slices.Compact(slices.Clone(names))) != len(names) {
		t.Fatalf("names are not unique and in run order")
	}
	want := map[string]int{"lr/epoll": 45, "lr/iouring": 45, "l2/epoll": 15, "l2/iouring": 15, "gs/epoll": 15, "gs/iouring": 15, "gs/adaptive": 15}
	for k, n := range want {
		if perPart[k] != n {
			t.Fatalf("%s: %d cell-columns, want %d", k, perPart[k], n)
		}
	}
	if cc != 165 || len(plan) != 105 {
		t.Fatalf("%d cell-columns in %d columns, want 165 in 105", cc, len(plan))
	}
}

// TestJ1CTLRotation: in every block each window holds the five arms, each position three different arms over the windows, and no arm
// follows the same arm twice; the windows are outermost.
func TestJ1CTLRotation(t *testing.T) {
	type key struct{ e, part string }
	byBlock := map[key][][]string{}
	var lastWindow int
	nb := len(J1CTLBlocks)
	for i, c := range J1CTLPlan() {
		w := i / (5 * nb)
		if w < lastWindow {
			t.Fatalf("window order broken at %s", c.Name)
		}
		lastWindow = w
		k := key{c.Engine, c.Part}
		for len(byBlock[k]) <= w {
			byBlock[k] = append(byBlock[k], nil)
		}
		byBlock[k][w] = append(byBlock[k][w], c.Arm)
	}
	if len(byBlock) != nb {
		t.Fatalf("%d blocks, want %d", len(byBlock), nb)
	}
	for k, rows := range byBlock {
		if len(rows) != J1CTLWindows {
			t.Fatalf("%v: %d windows", k, len(rows))
		}
		follows := map[[2]string]int{}
		for w, r := range rows {
			s := slices.Clone(r)
			sort.Strings(s)
			want := slices.Clone(J1CTLArms[:])
			sort.Strings(want)
			if !slices.Equal(s, want) {
				t.Fatalf("%v window %d holds %v", k, w+1, r)
			}
			for p := 1; p < len(r); p++ {
				follows[[2]string{r[p-1], r[p]}]++
			}
		}
		for pair, n := range follows {
			if n > 1 {
				t.Fatalf("%v: %s follows %s %d times", k, pair[1], pair[0], n)
			}
		}
		for p := 0; p < 5; p++ {
			if len(map[string]bool{rows[0][p]: true, rows[1][p]: true, rows[2][p]: true}) != 3 {
				t.Fatalf("%v position %d: %v", k, p+1, rows)
			}
		}
	}
	// the control's arms are the gate's modules: x, base, base2, c2 as J1Arms says, v1511 the gate's twin module
	for _, a := range J1CTLArms {
		if J1CTLArm(a).Dir == "" {
			t.Fatalf("arm %s has no module", a)
		}
	}
	if J1CTLArm("v1511").Dir != "servers/celeris_j1twin" || J1CTLArm("v1511").Pin != "v1.5.11" {
		t.Fatalf("v1511 arm: %+v", J1CTLArm("v1511"))
	}
}

// TestJ1CTLQueueFilesCTL parses the control queue's TSV (J1CTL_QUEUE_DIR; skipped when unset) and checks it against J1CTLPlan: the same
// scenario/column pairs in the same order, the deploy list, the target, the ref, and the fixed fields. The name matches -run TestJ1QueueFiles.
func TestJ1QueueFilesCTL(t *testing.T) {
	dir := os.Getenv("J1CTL_QUEUE_DIR")
	if dir == "" {
		t.Skip("J1CTL_QUEUE_DIR unset")
	}
	b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+J1CTLLabel+".tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("%d lines, want 1", len(lines))
	}
	f := strings.Split(lines[0], "\t")
	if len(f) != 4 || f[0] != J1CTLLabel || f[1] != J1CTLRef || f[2] != "benchmark-tier.yml" {
		t.Fatalf("fields %q", f[:min(3, len(f))])
	}
	kv := map[string]string{}
	toks := strings.Fields(f[3])
	for i := 0; i < len(toks); i += 2 {
		if toks[i] != "-f" {
			t.Fatalf("token %q", toks[i])
		}
		k, v, _ := strings.Cut(toks[i+1], "=")
		if _, dup := kv[k]; dup {
			t.Fatalf("%s twice", k)
		}
		kv[k] = v
	}
	if kv["target"] != J1CTLTarget || kv["profile"] != "fast" || kv["publish"] != "false" || kv["baseline"] != "false" || kv["competitors"] != "all" {
		t.Fatalf("fields %v", kv)
	}
	if len(kv) != 7 {
		t.Fatalf("fields %v: want profile target baseline competitors deploy_competitors publish cells (the dispatcher refuses any other input, sampler_interval among them)", kv)
	}
	var want []string
	mods := map[string]bool{}
	for _, c := range J1CTLPlan() {
		for _, s := range c.Cells {
			want = append(want, s+"/"+c.Name)
		}
		mods[filepath.Base(J1CTLArm(c.Arm).Dir)] = true
	}
	if got := strings.Split(kv["cells"], ","); !slices.Equal(got, want) {
		t.Fatalf("cells differ from J1CTLPlan (%d against %d)", len(got), len(want))
	}
	var wantMods []string
	for m := range mods {
		wantMods = append(wantMods, m)
	}
	sort.Strings(wantMods)
	if kv["deploy_competitors"] != strings.Join(wantMods, ",") {
		t.Fatalf("deploy_competitors %s, want %s", kv["deploy_competitors"], strings.Join(wantMods, ","))
	}
}
