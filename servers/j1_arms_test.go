package servers

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

// the SUT env charset of mage_bench_window.go (sutEnvValueRE), repeated here: a column env value with a comma would be refused at dispatch.
var j1EnvValueRE = regexp.MustCompile(`^[A-Za-z0-9_./:@+=-]*$`)

// Round 2, in cell-columns (one scenario on one column).
var (
	j1WantCellCols = map[string]int{"q1": 22, "qb": 12, "q2": 94, "cf": 40, "in": 96, "il": 72}
	j1WantCols     = map[string]int{"q1": 11, "qb": 4, "q2": 22, "cf": 8, "in": 78, "il": 36}
)

func TestJ1Columns(t *testing.T) {
	plan := J1Plan()
	for _, q := range J1Queues {
		n := 0
		var names []string
		for _, c := range plan[q] {
			n += len(c.Cells)
			names = append(names, c.Name)
			r, ok := Registry[c.Name]
			if !ok {
				t.Fatalf("%s not registered", c.Name)
			}
			a := J1Arms[c.Arm]
			gb := r.Bin.(GoBinary)
			if r.Framework == "celeris" || r.FrameworkVersion != a.Pin || gb.ModuleDir != a.Dir || !slices.Equal(gb.BuildTags, a.Tags) {
				t.Fatalf("%s: framework %q version %q bin %+v", c.Name, r.Framework, r.FrameworkVersion, gb)
			}
			if (len(a.Tags) != 0) != (c.Part == "dg") {
				t.Fatalf("%s: a diag build outside (D), or (D) without one", c.Name)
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
			switch q {
			case "cf": // msa2: no mask, no GOMAXPROCS, no Workers, no interrupt map
				if env["PROBATORIUM_SUT_CPUS"] != "" || gmp != "" || w != "" || env[J1IRQEnv] != "" {
					t.Fatalf("%s: msa2 column with %v", c.Name, env)
				}
			case "in", "il": // unmasked msr1: no mask; Workers and GOMAXPROCS unset except xp4 16/12; the interrupt map on; no debug switch
				wantG, wantW := "", ""
				if c.Arm == "xp4" {
					wantG, wantW = "16", "12"
				}
				if env["PROBATORIUM_SUT_CPUS"] != "" || gmp != wantG || w != wantW || env[J1IRQEnv] != "1" || env[J1DebugStartEnv] != "" {
					t.Fatalf("%s: unmasked column with %v", c.Name, env)
				}
				if !slices.Contains([]string{"x", "base", "base2", "twin", "xp4"}, c.Arm) {
					t.Fatalf("%s: arm %s in J1INT", c.Name, c.Arm)
				}
			default: // masked msr1: 0-1,6-11 with GOMAXPROCS (the knob refuses a mask without it); no twin, no debug, no interrupt map
				wantG := map[string]string{"x": "8", "dx": "8", "xp4": "12", "base": "12", "base2": "12", "c2": "12", "dbase": "12"}[c.Arm]
				wantW := map[string]string{"x": "", "dx": "", "xp4": "8", "base": "8", "base2": "8", "c2": "8", "dbase": "8"}[c.Arm]
				if env["PROBATORIUM_SUT_CPUS"] != "0-1+6-11" || gmp == "" || gmp != wantG || w != wantW || env[J1DebugStartEnv] != "" || env[J1IRQEnv] != "" {
					t.Fatalf("%s: masked column with %v", c.Name, env)
				}
				if c.Arm == "twin" {
					t.Fatalf("%s: twin in a masked queue", c.Name)
				}
			}
			if c.Arm == "c2" && c.Engine == "adaptive" {
				t.Fatalf("%s: C2 on adaptive", c.Name)
			}
			if c.Arm == "xp4" && q != "in" && q != "il" && c.Part != "xp" {
				t.Fatalf("%s: xp4 outside its cells", c.Name)
			}
			if c.Part == "ir" && len(c.Cells) != 1 {
				t.Fatalf("%s: an interrupt-cell column with %d cells (one window per process)", c.Name, len(c.Cells))
			}
		}
		if n != j1WantCellCols[q] || len(plan[q]) != j1WantCols[q] {
			t.Fatalf("queue %s: %d cell-columns in %d columns, want %d in %d", q, n, len(plan[q]), j1WantCellCols[q], j1WantCols[q])
		}
		if !sort.StringsAreSorted(names) {
			t.Fatalf("queue %s: names are not in run order: %v", q, names)
		}
	}
	var dbg []string
	for _, c := range plan["cf"] {
		if c.Env[J1DebugStartEnv] == "1" {
			dbg = append(dbg, c.Name)
		}
	}
	if !slices.Equal(dbg, []string{"pj1cf-001-epoll-cf-x", "pj1cf-002-epoll-cf-base"}) {
		t.Fatalf("debug columns %v", dbg)
	}
}

func TestJ1Rotation(t *testing.T) {
	rows := [][]string{J1TableOrder(0), J1TableOrder(1), J1TableOrder(2)}
	for i, want := range [][]string{{"base", "base2", "c2", "x", "xp4"}, {"base", "base2", "c2", "x", "xp4"}, {"base", "base2", "x", "xp4"}} {
		got := slices.Clone(rows[i])
		sort.Strings(got)
		if !slices.Equal(got, want) {
			t.Fatalf("engine %d holds %v", i, rows[i])
		}
	}
	for p := range rows[0] {
		if rows[0][p] == rows[1][p] {
			t.Fatalf("%s in position %d on both epoll and io_uring", rows[0][p], p+1)
		}
	}
	follows := map[[2]string]int{}
	for _, r := range rows {
		for p := 1; p < len(r); p++ {
			follows[[2]string{r[p-1], r[p]}]++
		}
	}
	for pair, n := range follows {
		if n > 1 {
			t.Fatalf("%s follows %s %d times", pair[1], pair[0], n)
		}
	}
	// J1INT: per engine and cell, each window holds the five arms and each position three different arms over the windows; the loss
	// rows likewise over their three arms
	type key struct{ e, cell string }
	seq := map[key][]string{}
	var lr []string
	for _, c := range J1Plan()["in"] {
		switch c.Part {
		case "ir":
			k := key{c.Engine, c.Cells[0]}
			seq[k] = append(seq[k], c.Arm)
		case "lr":
			lr = append(lr, c.Arm)
		}
	}
	if len(seq) != 4 || len(lr) != 9 {
		t.Fatalf("interrupt blocks %v, loss rows %v", seq, lr)
	}
	check := func(what string, s []string, k int) {
		for w := 0; w < 3; w++ {
			set := map[string]bool{}
			for _, a := range s[k*w : k*w+k] {
				set[a] = true
			}
			if len(set) != k {
				t.Fatalf("%s window %d: %v", what, w+1, s[k*w:k*w+k])
			}
		}
		for p := 0; p < k; p++ {
			if len(map[string]bool{s[p]: true, s[k+p]: true, s[2*k+p]: true}) != 3 {
				t.Fatalf("%s position %d: %v", what, p+1, s)
			}
		}
	}
	for k, s := range seq {
		check(k.e+"/"+k.cell, s, 5)
	}
	check("loss rows", lr, 3)
	il := map[string][]string{}
	for _, c := range J1Plan()["il"] {
		if c.Part == "lr" {
			il[c.Engine] = append(il[c.Engine], c.Arm)
		}
	}
	if len(il) != 2 {
		t.Fatalf("J1INTLR engines %v", il)
	}
	for e, s := range il {
		check("J1INTLR "+e, s, 3)
	}
	// (D): each diag arm four times, leading twice
	dg := []string{}
	for _, c := range J1Plan()["q2"] {
		if c.Part == "dg" {
			dg = append(dg, c.Arm)
		}
	}
	if !slices.Equal(dg, J1DGOrder) || strings.Count(strings.Join(dg, ","), "dbase") != 4 {
		t.Fatalf("diag pair %v", dg)
	}
	// J1Q1 (round 3): the same two properties over its own rows
	q1 := J1Q1Rows
	for p := range q1[0] {
		if q1[0][p] == q1[1][p] {
			t.Fatalf("J1Q1: %s in position %d on both epoll and io_uring", q1[0][p], p+1)
		}
	}
	f1 := map[[2]string]int{}
	for _, r := range q1 {
		for p := 1; p < len(r); p++ {
			f1[[2]string{r[p-1], r[p]}]++
		}
	}
	for pair, n := range f1 {
		if n > 1 {
			t.Fatalf("J1Q1: %s follows %s %d times", pair[1], pair[0], n)
		}
	}
	for _, c := range J1Plan()["q1"] {
		if c.Part != "t1" || c.Arm == "xp4" || !slices.Equal(c.Cells, J1Q1Table) {
			t.Fatalf("J1Q1 column %s: part %s cells %v", c.Name, c.Part, c.Cells)
		}
	}
	a, b := J1CONFOrder(0), J1CONFOrder(1)
	for p := range a {
		if a[p] == b[p] {
			t.Fatalf("confirmation: %s in position %d on both engines", a[p], p+1)
		}
	}
}

// TestJ1ModulePins checks each module's go.mod pin and build tags against J1Arms.
func TestJ1ModulePins(t *testing.T) {
	for arm, a := range J1Arms {
		b, err := os.ReadFile(filepath.Join("..", a.Dir, "go.mod"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "\n\tgithub.com/goceleris/celeris "+a.Pin+"\n") {
			t.Fatalf("%s: %s/go.mod does not pin %s", arm, a.Dir, a.Pin)
		}
		if got, err := ModuleBuildTags(filepath.Base(a.Dir)); err != nil || !slices.Equal(got, a.Tags) {
			t.Fatalf("%s: tags %v %v, want %v", a.Dir, got, err, a.Tags)
		}
	}
}

// J1QueueFiles names each queue's label, ref and target.
var J1QueueFiles = map[string][3]string{
	"q1": {"J1Q1arm64-r3", "ab/job1gate-r2-ed45d14e-20261208", "msr1"},
	"qb": {"J1Q1Barm64-r3", "ab/job1gate-r2-ed45d14e-db25-20261208", "msr1"},
	"q2": {"J1Q2arm64-r2", "ab/job1gate-r2-ed45d14e-20261208", "msr1"},
	"cf": {"J1CONFamd64-r2", "ab/job1gate-r2-ed45d14e-20261208", "msa2-server"},
	"in": {"J1INTarm64-r1", "ab/job1gate-r2-ed45d14e-20261208", "msr1"},
	"il": {"J1INTLRarm64-r1", "ab/job1gate-r2-ed45d14e-20261208", "msr1"},
}

// TestJ1QueueFiles parses the queue TSVs gen-j1-queues.py wrote (J1_QUEUE_DIR; skipped when unset) and checks each against J1Plan:
// the same scenario/column pairs in the same order, the deploy list, the target and the ref.
func TestJ1QueueFiles(t *testing.T) {
	dir := os.Getenv("J1_QUEUE_DIR")
	if dir == "" {
		t.Skip("J1_QUEUE_DIR unset")
	}
	plan := J1Plan()
	for _, q := range J1Queues {
		label, ref, target := J1QueueFiles[q][0], J1QueueFiles[q][1], J1QueueFiles[q][2]
		b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+label+".tsv"))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
		if len(lines) != 1 {
			t.Fatalf("%s: %d lines, want 1", label, len(lines))
		}
		f := strings.Split(lines[0], "\t")
		if len(f) != 4 || f[0] != label || f[1] != ref || f[2] != "benchmark-tier.yml" {
			t.Fatalf("%s: fields %q", label, f[:min(3, len(f))])
		}
		kv := map[string]string{}
		toks := strings.Fields(f[3])
		for i := 0; i < len(toks); i += 2 {
			if toks[i] != "-f" {
				t.Fatalf("%s: token %q", label, toks[i])
			}
			k, v, _ := strings.Cut(toks[i+1], "=")
			if _, dup := kv[k]; dup {
				t.Fatalf("%s: %s twice", label, k)
			}
			kv[k] = v
		}
		if kv["target"] != target || kv["profile"] != "fast" || kv["publish"] != "false" || kv["baseline"] != "false" || kv["competitors"] != "all" {
			t.Fatalf("%s: fields %v", label, kv)
		}
		var want []string
		mods := map[string]bool{}
		for _, c := range plan[q] {
			for _, s := range c.Cells {
				want = append(want, s+"/"+c.Name)
			}
			mods[filepath.Base(J1Arms[c.Arm].Dir)] = true
		}
		if got := strings.Split(kv["cells"], ","); !slices.Equal(got, want) {
			t.Fatalf("%s: cells differ from J1Plan (%d against %d)", label, len(got), len(want))
		}
		var wantMods []string
		for m := range mods {
			wantMods = append(wantMods, m)
		}
		sort.Strings(wantMods)
		if kv["deploy_competitors"] != strings.Join(wantMods, ",") {
			t.Fatalf("%s: deploy_competitors %s, want %s", label, kv["deploy_competitors"], strings.Join(wantMods, ","))
		}
	}
}
