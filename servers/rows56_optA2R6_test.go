package servers

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

// ROWS56 A2R6 lane: the checks of the plan, the diagA2 module and the two queues. Earlier plans' tests are unchanged and still hold.

func TestRows56A2R6Columns(t *testing.T) {
	plan := Rows56A2R6Plan()
	others := map[string]bool{}
	for _, p := range Rows56Plan() {
		others[p.Name] = true
	}
	for _, p := range Rows56DiagPlan() {
		others[p.Name] = true
	}
	for _, p := range Rows56APlan() {
		others[p.Name] = true
	}
	for _, p := range Rows56A2Plan() {
		others[p.Name] = true
	}
	var names []string
	cells := 0
	for _, c := range plan {
		names = append(names, c.Name)
		cells += len(c.Cells)
		r, ok := Registry[c.Name]
		a := Rows56A2R6ArmOf(c.Arm)
		if !ok || r.Framework != "celeris-r56-"+c.Arm || r.Engine != c.Engine || len(r.SUTEnv) != 1 || r.SUTEnv[Rows56ColumnEnv] != c.Name {
			t.Fatalf("%s: %v %+v", c.Name, ok, r)
		}
		if gb, isGo := r.Bin.(GoBinary); !isGo || gb.ModuleDir != a.Dir || r.FrameworkVersion != a.Pin || len(gb.BuildTags) != 0 {
			t.Fatalf("%s: module %v pin %s", c.Name, r.Bin, r.FrameworkVersion)
		}
		if others[c.Name] {
			t.Errorf("%s is also a column of another plan", c.Name)
		}
	}
	if !sort.StringsAreSorted(names) || len(plan) != 42 || cells != 66 || plan[0].Seq != 501 || plan[41].Seq != 542 {
		t.Fatalf("%d columns and %d cells (sorted %v), want 42 and 66, seq 501 to 542", len(plan), cells, sort.StringsAreSorted(names))
	}
	want := map[string]string{"A": "v1.5.12-0.20261212192818-94d43dba8137", "A2": "v1.5.12-0.20261212195432-74788993230d", "diagA2": "v1.5.12-0.20261212201947-52e6ffd1b6bd",
		"r6": "v1.5.12-0.20261211143037-71e925309d9e", "r5": "v1.5.12-0.20261211133046-4ce1bd53f51f", "ctl6": "v1.5.12-0.20261211143722-22659c2c9d86", "tag": "v1.5.11"}
	for arm, pin := range want {
		if Rows56A2R6ArmOf(arm).Pin != pin {
			t.Errorf("arm %s pin %s, want %s", arm, Rows56A2R6ArmOf(arm).Pin, pin)
		}
	}
}

// TestRows56A2R6Design: the roles and arms of each block; in every window each block has its roles once in one contiguous run; base has cand on one side and cand2 on the
// other; every role has a different place in each of the three windows; the block order is r2's.
func TestRows56A2R6Design(t *testing.T) {
	wantRoles := map[string]string{"row6": "[base cand cand2 ctl diag r6 tag twin]", "row5": "[base cand cand2 r6 tag twin]"}
	if fmt.Sprint(Rows56A2R6Blocks["row6"].Roles) != fmt.Sprint(map[string]string{"base": "r5", "twin": "r5", "cand": "A", "cand2": "A2", "r6": "r6", "ctl": "ctl6", "tag": "tag", "diag": "diagA2"}) ||
		fmt.Sprint(Rows56A2R6Blocks["row5"].Roles) != fmt.Sprint(map[string]string{"base": "r5", "twin": "r5", "cand": "A", "cand2": "A2", "r6": "r6", "tag": "tag"}) {
		t.Fatalf("block roles: %v %v", Rows56A2R6Blocks["row6"].Roles, Rows56A2R6Blocks["row5"].Roles)
	}
	if fmt.Sprint(Rows56A2R6BlockRows) != fmt.Sprint([Rows56Windows][2]string{{"row6", "row5"}, {"row5", "row6"}, {"row6", "row5"}}) {
		t.Errorf("block order %v", Rows56A2R6BlockRows)
	}
	plan := Rows56A2R6Plan()
	for bn, wr := range wantRoles {
		place := map[string]map[int]bool{}
		for w := range Rows56Windows {
			var roles []string
			var seqs []int
			for _, c := range plan {
				if c.Window == w+1 && c.Block == bn {
					roles = append(roles, c.Role)
					seqs = append(seqs, c.Seq)
				}
			}
			sorted := slices.Clone(roles)
			slices.Sort(sorted)
			if fmt.Sprint(sorted) != wr || seqs[len(seqs)-1]-seqs[0] != len(seqs)-1 {
				t.Fatalf("%s window %d: seqs %v roles %v", bn, w+1, seqs, roles)
			}
			b, c1, c2 := slices.Index(roles, "base"), slices.Index(roles, "cand"), slices.Index(roles, "cand2")
			if b-c1 != 1 && b-c1 != -1 || b-c2 != 1 && b-c2 != -1 || (c1-b)*(c2-b) >= 0 {
				t.Errorf("%s window %d: base must have cand on one side and cand2 on the other: %v", bn, w+1, roles)
			}
			for i, r := range roles {
				if place[r] == nil {
					place[r] = map[int]bool{}
				}
				place[r][i] = true
			}
		}
		for r, p := range place {
			if len(p) != Rows56Windows {
				t.Errorf("%s: role %s takes %d different places over %d windows: %v", bn, r, len(p), Rows56Windows, p)
			}
		}
	}
}

// TestRows56A2R6DiagModule: the diagA2 module is the r6 module with only the celeris pin changed.
func TestRows56A2R6DiagModule(t *testing.T) {
	r6 := strings.TrimPrefix(Rows56Arms["r6"].Dir, "servers/")
	dir := strings.TrimPrefix(Rows56DiagA2Arm.Dir, "servers/")
	files, err := filepath.Glob(r6 + "/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no sources", err)
	}
	other, _ := filepath.Glob(dir + "/*.go")
	if len(other) != len(files) {
		t.Fatalf("diagA2 has %d go files, r6 %d", len(other), len(files))
	}
	for _, f := range files {
		x, err1 := os.ReadFile(f)
		y, err2 := os.ReadFile(filepath.Join(dir, filepath.Base(f)))
		if err1 != nil || err2 != nil || string(x) != string(y) {
			t.Errorf("%s differs from r6's (%v %v)", filepath.Base(f), err1, err2)
		}
	}
	rx := regexp.MustCompile(`(?m)^\s*github.com/goceleris/celeris (v\S+)\s*$`)
	m6, _ := os.ReadFile(r6 + "/go.mod")
	md, err := os.ReadFile(dir + "/go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if got := rx.FindStringSubmatch(string(md)); got == nil || got[1] != Rows56DiagA2Arm.Pin {
		t.Errorf("go.mod pin %v, want %s", got, Rows56DiagA2Arm.Pin)
	}
	if rx.ReplaceAllString(string(md), "X") != rx.ReplaceAllString(string(m6), "X") || !strings.Contains(string(md), "\ngo 1.27.5\n") {
		t.Error("go.mod differs from r6's in a line other than the celeris pin, or is not go 1.27.5")
	}
	s6, _ := os.ReadFile(r6 + "/go.sum")
	sd, err := os.ReadFile(dir + "/go.sum")
	if err != nil {
		t.Fatal(err)
	}
	l6, ld := strings.Split(strings.TrimRight(string(s6), "\n"), "\n"), strings.Split(strings.TrimRight(string(sd), "\n"), "\n")
	var added []string
	for _, l := range ld {
		if !slices.Contains(l6, l) {
			added = append(added, l)
		}
	}
	for _, l := range l6 {
		if !slices.Contains(ld, l) {
			t.Errorf("go.sum lacks r6's line %q", l)
		}
	}
	if len(added) != 2 || !strings.HasPrefix(added[0], "github.com/goceleris/celeris "+Rows56DiagA2Arm.Pin+" h1:") || !strings.HasPrefix(added[1], "github.com/goceleris/celeris "+Rows56DiagA2Arm.Pin+"/go.mod h1:") {
		t.Fatalf("go.sum adds %v, want the two lines of the pin", added)
	}
	var h6 string
	for _, l := range l6 {
		if strings.HasPrefix(l, "github.com/goceleris/celeris "+Rows56Arms["r6"].Pin+"/go.mod ") {
			h6 = strings.Fields(l)[2]
		}
	}
	if h6 == "" || strings.Fields(added[1])[2] != h6 {
		t.Errorf("go.mod hash %q, r6's %q", strings.Fields(added[1])[2], h6)
	}
}

func rows56A2R6CheckLine(label, line string) bool { return line == Rows56A2R6QueueLine(label) }

// TestRows56A2R6QueueFiles: the queue files in ROWS56_QUEUE_DIR are the plan's lines and parse to 66 cells in 42 columns: row6 24 columns x 2 cells, row5 18 columns x 1 cell,
// three cells per (scenario, role). Skipped when ROWS56_QUEUE_DIR is unset; the validation script requires a PASS.
func TestRows56A2R6QueueFiles(t *testing.T) {
	dir := os.Getenv("ROWS56_QUEUE_DIR")
	if dir == "" {
		t.Skip("ROWS56_QUEUE_DIR unset")
	}
	labels := Rows56A2R6Labels
	if only := os.Getenv("ROWS56A2R6_QUEUES"); only != "" {
		labels = strings.Fields(only)
	}
	for _, label := range labels {
		b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+label+".tsv"))
		if err != nil {
			t.Fatal(err)
		}
		if !rows56A2R6CheckLine(label, string(b)) {
			t.Fatalf("%s: the queue file differs from the plan's line", label)
		}
		f := strings.Split(strings.TrimRight(string(b), "\n"), "\t")
		if len(f) != 4 || strings.Count(string(b), "\n") != 1 {
			t.Fatalf("%s: not one line of four fields", label)
		}
		cnt, cols, total := map[string]int{}, map[string]bool{}, 0
		rx := regexp.MustCompile(`^(get-simple|r56-miss|r56-miss-h2)/(pr56-5(?:0[1-9]|[1-3][0-9]|4[0-2])-(row6|row5)-(base|twin|cand|cand2|r6|ctl|tag|diag))$`)
		for _, w := range strings.Fields(f[3]) {
			if rest, ok := strings.CutPrefix(w, "cells="); ok {
				for _, c := range strings.Split(rest, ",") {
					m := rx.FindStringSubmatch(c)
					if m == nil || (m[1] == "r56-miss-h2") != (m[3] == "row5") {
						t.Fatalf("%s: cell %q is not <scenario>/<column> of its block", label, c)
					}
					cnt[m[1]+"/"+m[4]]++
					cols[m[2]] = true
					total++
				}
			}
		}
		if total != 66 || len(cols) != 42 || len(cnt) != 22 {
			t.Fatalf("%s: %d cells in %d columns and %d groups, want 66, 42 and 22", label, total, len(cols), len(cnt))
		}
		for k, n := range cnt {
			if n != 3 {
				t.Errorf("%s: %s: %d cells, want 3", label, k, n)
			}
		}
		if strings.Contains(f[3], "celeris_r56base") || strings.Contains(f[3], "celeris_r56ctlA") || regexp.MustCompile(`celeris_r56diagA[, ]`).MatchString(f[3]) {
			t.Errorf("%s: a module beyond the A2R6 lane's: %s", label, f[3])
		}
	}
	t.Logf("%d queue files checked", len(labels))
}

// TestRows56A2R6QueueNegative: the checker rejects every one of these changes.
func TestRows56A2R6QueueNegative(t *testing.T) {
	const label = "ROWS56A2R6arm64-r1"
	good := Rows56A2R6QueueLine(label)
	if !rows56A2R6CheckLine(label, good) {
		t.Fatal("the plan's own line is rejected")
	}
	bads := map[string]string{
		"swapped column":      strings.Replace(good, "get-simple/pr56-501-row6-twin", "get-simple/pr56-502-row6-cand", 1),
		"dropped miss cell":   strings.Replace(good, "r56-miss/pr56-501-row6-twin,", "", 1),
		"dropped h2 cell":     strings.Replace(good, "r56-miss-h2/pr56-509-row5-twin,", "", 1),
		"dropped r6 h2 cell":  strings.Replace(good, ",r56-miss-h2/pr56-513-row5-r6", "", 1),
		"missing A2 module":   strings.Replace(good, ",celeris_r56A2", "", 1),
		"missing r6 module":   strings.Replace(good, ",celeris_r56r6", "", 1),
		"missing diagA2":      strings.Replace(good, ",celeris_r56diagA2", "", 1),
		"old diagA":           strings.Replace(good, "celeris_r56diagA2", "celeris_r56diagA", 1),
		"ctlA added":          strings.Replace(good, ",celeris_r56diagA2", ",celeris_r56ctlA,celeris_r56diagA2", 1),
		"changed ref":         strings.Replace(good, Rows56A2R6Ref, "main", 1),
		"A2 ref":              strings.Replace(good, Rows56A2R6Ref, Rows56A2Ref, 1),
		"changed label":       strings.Replace(good, label, "ROWS56A2R6arm64-r2", 1),
		"extra field":         strings.Replace(good, "-f publish=false", "-f publish=false -f sampler_interval=0.05", 1),
		"publishes":           strings.Replace(good, "-f publish=false", "-f publish=true", 1),
		"wrong target":        strings.Replace(good, "target=msr1", "target=msa2-server", 1),
		"headline profile":    strings.Replace(good, "profile=fast", "profile=headline", 1),
		"baseline true":       strings.Replace(good, "baseline=false", "baseline=true", 1),
		"no trailing newline": strings.TrimRight(good, "\n"),
		"role order changed":  strings.Replace(good, "pr56-507-row6-r6", "pr56-507-row6-ctl", 1),
	}
	for name, line := range bads {
		if line == good {
			t.Fatalf("%s: the mutation changed nothing", name)
		}
		if rows56A2R6CheckLine(label, line) {
			t.Errorf("%s: accepted", name)
		}
	}
}
