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

// The declaration's model, in cell-columns (one scenario on one column): Q1 84 (A) + 9 (XP4) + 36 (C); (B) 15; Q2 98 (A) + 9 (XP4);
// the confirmation 40.
var j1WantCellCols = map[string]int{"q1": 129, "qb": 15, "q2": 107, "cf": 40}

func TestJ1Columns(t *testing.T) {
	plan := J1Plan()
	for q, want := range j1WantCellCols {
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
			if r.Framework == "celeris" || r.FrameworkVersion != a.Pin || gb.ModuleDir != a.Dir || len(gb.BuildTags) != 0 {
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
			_, mask := r.SUTEnv["PROBATORIUM_SUT_CPUS"]
			_, gmp := r.SUTEnv["GOMAXPROCS"]
			if q == "cf" {
				// msa2: no mask, no GOMAXPROCS, no Workers
				if mask || gmp || r.SUTEnv["PROBATORIUM_CELERIS_WORKERS"] != "" {
					t.Fatalf("%s: msa2 column with %v", c.Name, r.SUTEnv)
				}
				continue
			}
			// msr1: every column masked to 0-1,6-11, with GOMAXPROCS (the knob refuses a mask without it); no debug switch
			if !mask || !gmp || r.SUTEnv["PROBATORIUM_SUT_CPUS"] != "0-1+6-11" || r.SUTEnv[J1DebugStartEnv] != "" {
				t.Fatalf("%s: msr1 column with %v", c.Name, r.SUTEnv)
			}
			want := map[string]string{"x": "8", "xp4": "12", "base": "12", "base2": "12", "c2": "12", "twin": "12"}[c.Arm]
			wantW := map[string]string{"x": "", "xp4": "8", "base": "8", "base2": "8", "c2": "8", "twin": ""}[c.Arm]
			if r.SUTEnv["GOMAXPROCS"] != want || r.SUTEnv["PROBATORIUM_CELERIS_WORKERS"] != wantW {
				t.Fatalf("%s: GOMAXPROCS %q Workers %q, want %q %q", c.Name, r.SUTEnv["GOMAXPROCS"], r.SUTEnv["PROBATORIUM_CELERIS_WORKERS"], want, wantW)
			}
		}
		if n != want {
			t.Fatalf("queue %s: %d cell-columns, want %d", q, n, want)
		}
		if !sort.StringsAreSorted(names) {
			t.Fatalf("queue %s: names are not in run order: %v", q, names)
		}
	}
	// the debug switch: exactly the first x and the first base column of the confirmation
	var dbg []string
	for _, c := range plan["cf"] {
		if c.Env[J1DebugStartEnv] == "1" {
			dbg = append(dbg, c.Name)
		}
	}
	if !slices.Equal(dbg, []string{"pj1cf-001-epoll-cf-x", "pj1cf-002-epoll-cf-base"}) {
		t.Fatalf("debug columns %v", dbg)
	}
	// C2 never on adaptive; XP4 only on its six cells
	for _, cs := range plan {
		for _, c := range cs {
			if c.Arm == "c2" && c.Engine == "adaptive" {
				t.Fatalf("%s: C2 on adaptive", c.Name)
			}
			if (c.Arm == "xp4") != (c.Part == "xp") {
				t.Fatalf("%s: arm %s part %s", c.Name, c.Arm, c.Part)
			}
		}
	}
}

func TestJ1Rotation(t *testing.T) {
	rows := [][]string{J1TableOrder(0), J1TableOrder(1), J1TableOrder(2)}
	for i := 0; i < 2; i++ {
		got := slices.Clone(rows[i])
		sort.Strings(got)
		want := slices.Clone(J1Arms6[:])
		sort.Strings(want)
		if !slices.Equal(got, want) {
			t.Fatalf("engine %d holds %v", i, rows[i])
		}
	}
	got := slices.Clone(rows[2])
	sort.Strings(got)
	if !slices.Equal(got, []string{"base", "base2", "twin", "x", "xp4"}) {
		t.Fatalf("adaptive holds %v", rows[2])
	}
	// epoll and io_uring: every arm in a different position
	for p := range rows[0] {
		if rows[0][p] == rows[1][p] {
			t.Fatalf("%s in position %d on both epoll and io_uring", rows[0][p], p+1)
		}
	}
	// first-order carry-over: over the three engines no arm follows the same arm twice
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
	// the interrupt cell: per engine and cell, each window holds the three arms, and each position holds the three arms over the windows
	type key struct{ e, cell string }
	seq := map[key][]string{}
	for _, c := range J1Plan()["q1"] {
		if c.Part == "ir" {
			k := key{c.Engine, c.Cells[0]}
			seq[k] = append(seq[k], c.Arm)
		}
	}
	if len(seq) != 4 {
		t.Fatalf("interrupt blocks %v", seq)
	}
	for k, s := range seq {
		if len(s) != 9 {
			t.Fatalf("%v: %v", k, s)
		}
		for w := 0; w < 3; w++ {
			if len(map[string]bool{s[3*w]: true, s[3*w+1]: true, s[3*w+2]: true}) != 3 {
				t.Fatalf("%v window %d: %v", k, w+1, s[3*w:3*w+3])
			}
		}
		for p := 0; p < 3; p++ {
			if len(map[string]bool{s[p]: true, s[3+p]: true, s[6+p]: true}) != 3 {
				t.Fatalf("%v position %d: %v", k, p+1, s)
			}
		}
	}
	// the confirmation: each engine holds the four arms, each arm in a different position on the two engines
	a, b := J1CONFOrder(0), J1CONFOrder(1)
	for p := range a {
		if a[p] == b[p] {
			t.Fatalf("confirmation: %s in position %d on both engines", a[p], p+1)
		}
	}
}

// TestJ1ModulePins checks each module's go.mod pin against J1Arms.
func TestJ1ModulePins(t *testing.T) {
	for arm, a := range J1Arms {
		b, err := os.ReadFile(filepath.Join("..", a.Dir, "go.mod"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "\n\tgithub.com/goceleris/celeris "+a.Pin+"\n") {
			t.Fatalf("%s: %s/go.mod does not pin %s", arm, a.Dir, a.Pin)
		}
		if got, err := ModuleBuildTags(filepath.Base(a.Dir)); err != nil || got != nil {
			t.Fatalf("%s: tags %v %v, want none", a.Dir, got, err)
		}
	}
}

// TestJ1QueueFiles parses the queue TSVs gen-j1-queues.py wrote (J1_QUEUE_DIR; skipped when unset) and checks each against J1Plan:
// the same scenario/column pairs in the same order, the deploy list, the target and the db cpuset ref.
func TestJ1QueueFiles(t *testing.T) {
	dir := os.Getenv("J1_QUEUE_DIR")
	if dir == "" {
		t.Skip("J1_QUEUE_DIR unset")
	}
	plan := J1Plan()
	files := map[string]string{"q1": "J1Q1arm64-r1", "qb": "J1Q1Barm64-r1", "q2": "J1Q2arm64-r1", "cf": "J1CONFamd64-r1"}
	for q, label := range files {
		b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+label+".tsv"))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
		if len(lines) != 1 {
			t.Fatalf("%s: %d lines, want 1", label, len(lines))
		}
		f := strings.Split(lines[0], "\t")
		if len(f) != 4 || f[0] != label || f[2] != "benchmark-tier.yml" {
			t.Fatalf("%s: fields %q", label, f[:min(3, len(f))])
		}
		wantRef := "ab/job1gate-ed45d14e-20261208"
		if q == "qb" {
			wantRef = "ab/job1gate-ed45d14e-db25-20261208"
		}
		if f[1] != wantRef {
			t.Fatalf("%s: ref %s, want %s", label, f[1], wantRef)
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
		target := "msr1"
		if q == "cf" {
			target = "msa2-server"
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
