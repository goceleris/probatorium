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

// ROWS56 option A2 lane: the checks of the plan, the new module and the two queues. The r2, diagnostic and option A tests are unchanged and still hold: the A2
// columns are numbered 301 to 324 and are in no other plan.

func TestRows56A2Columns(t *testing.T) {
	plan := Rows56A2Plan()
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
	var names []string
	cells := 0
	for _, c := range plan {
		names = append(names, c.Name)
		cells += len(Rows56A2Cells)
		r, ok := Registry[c.Name]
		a := Rows56A2ArmOf(c.Arm)
		if !ok || r.Framework != "celeris-r56-"+c.Arm || r.Engine != "epoll-h1-sync" || len(r.SUTEnv) != 1 || r.SUTEnv[Rows56ColumnEnv] != c.Name {
			t.Fatalf("%s: %v %+v", c.Name, ok, r)
		}
		if gb, isGo := r.Bin.(GoBinary); !isGo || gb.ModuleDir != a.Dir || r.FrameworkVersion != a.Pin || len(gb.BuildTags) != 0 {
			t.Fatalf("%s: module %v pin %s", c.Name, r.Bin, r.FrameworkVersion)
		}
		if others[c.Name] {
			t.Errorf("%s is also a column of another plan", c.Name)
		}
	}
	if !sort.StringsAreSorted(names) || len(plan) != 24 || cells != 48 || plan[0].Seq != 301 || plan[23].Seq != 324 {
		t.Fatalf("%d columns and %d cells (sorted %v), want 24 and 48, seq 301 to 324", len(plan), cells, sort.StringsAreSorted(names))
	}
	if Rows56A2Arm.Pin != "v1.5.12-0.20261212195432-74788993230d" || Rows56A2ArmOf("A").Pin != "v1.5.12-0.20261212192818-94d43dba8137" || Rows56A2ArmOf("ctl6").Pin != "v1.5.12-0.20261211143722-22659c2c9d86" {
		t.Errorf("pins: A2 %s", Rows56A2Arm.Pin)
	}
}

// TestRows56A2Design: the arm of each role is what the addendum says; every window has the eight roles once each in one contiguous run; base is the neighbour of both
// cand and cand2 (one on each side); every role has a different place in each of the three windows.
func TestRows56A2Design(t *testing.T) {
	wantArm := map[string]string{"base": "r5", "twin": "r5", "cand": "A", "cand2": "A2", "ctl": "ctl6", "tag": "tag", "r6like": "ctlA", "diag": "diagA"}
	if fmt.Sprint(Rows56A2RoleArms) != fmt.Sprint(wantArm) {
		t.Fatalf("role arms %v", Rows56A2RoleArms)
	}
	plan := Rows56A2Plan()
	place := map[string]map[int]bool{}
	for w := range Rows56Windows {
		var roles []string
		var seqs []int
		for _, c := range plan {
			if c.Window == w+1 {
				roles = append(roles, c.Role)
				seqs = append(seqs, c.Seq)
			}
		}
		sorted := slices.Clone(roles)
		slices.Sort(sorted)
		if len(roles) != 8 || seqs[7]-seqs[0] != 7 || fmt.Sprint(sorted) != "[base cand cand2 ctl diag r6like tag twin]" {
			t.Fatalf("window %d: seqs %v roles %v", w+1, seqs, roles)
		}
		b, c1, c2 := slices.Index(roles, "base"), slices.Index(roles, "cand"), slices.Index(roles, "cand2")
		if b-c1 != 1 && b-c1 != -1 || b-c2 != 1 && b-c2 != -1 || c1 == c2 || (c1-b)*(c2-b) >= 0 {
			t.Errorf("window %d: base must have cand on one side and cand2 on the other: %v", w+1, roles)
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
			t.Errorf("role %s takes %d different places over %d windows: %v", r, len(p), Rows56Windows, p)
		}
	}
}

// TestRows56A2Module: the A2 module is the r6 module with only the celeris pin changed: the same go files byte for byte, go.mod equal but for the pin, go.sum equal
// plus the two lines of the pin (its go.mod hash equals r6's), 'go 1.27.5'.
func TestRows56A2Module(t *testing.T) {
	r6 := strings.TrimPrefix(Rows56Arms["r6"].Dir, "servers/")
	dir := strings.TrimPrefix(Rows56A2Arm.Dir, "servers/")
	files, err := filepath.Glob(r6 + "/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no sources", err)
	}
	other, _ := filepath.Glob(dir + "/*.go")
	if len(other) != len(files) {
		t.Fatalf("A2 has %d go files, r6 %d", len(other), len(files))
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
	if got := rx.FindStringSubmatch(string(md)); got == nil || got[1] != Rows56A2Arm.Pin {
		t.Errorf("go.mod pin %v, want %s", got, Rows56A2Arm.Pin)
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
	if len(added) != 2 || !strings.HasPrefix(added[0], "github.com/goceleris/celeris "+Rows56A2Arm.Pin+" h1:") || !strings.HasPrefix(added[1], "github.com/goceleris/celeris "+Rows56A2Arm.Pin+"/go.mod h1:") {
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
	for name, a := range Rows56AArms {
		if a.Pin == Rows56A2Arm.Pin {
			t.Errorf("A2's pin is also arm %s's", name)
		}
	}
}

func rows56A2CheckLine(label, line string) bool { return line == Rows56A2QueueLine(label) }

// TestRows56A2QueueFiles: the queue files in ROWS56_QUEUE_DIR are the plan's lines, one line each, and parse to 48 cells in 24 columns, three cells per (scenario,
// role). Skipped when ROWS56_QUEUE_DIR is unset; the validation script sets it and requires a PASS.
func TestRows56A2QueueFiles(t *testing.T) {
	dir := os.Getenv("ROWS56_QUEUE_DIR")
	if dir == "" {
		t.Skip("ROWS56_QUEUE_DIR unset")
	}
	labels := Rows56A2Labels
	if only := os.Getenv("ROWS56A2_QUEUES"); only != "" {
		labels = strings.Fields(only)
	}
	for _, label := range labels {
		b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+label+".tsv"))
		if err != nil {
			t.Fatal(err)
		}
		if !rows56A2CheckLine(label, string(b)) {
			t.Fatalf("%s: the queue file differs from the plan's line", label)
		}
		f := strings.Split(strings.TrimRight(string(b), "\n"), "\t")
		if len(f) != 4 || strings.Count(string(b), "\n") != 1 {
			t.Fatalf("%s: not one line of four fields", label)
		}
		cnt, cols, total := map[string]int{}, map[string]bool{}, 0
		rx := regexp.MustCompile(`^(get-simple|r56-miss)/(pr56-3(?:0[1-9]|1[0-9]|2[0-4])-row6-(base|twin|cand|cand2|ctl|tag|r6like|diag))$`)
		for _, w := range strings.Fields(f[3]) {
			if rest, ok := strings.CutPrefix(w, "cells="); ok {
				for _, c := range strings.Split(rest, ",") {
					m := rx.FindStringSubmatch(c)
					if m == nil {
						t.Fatalf("%s: cell %q is not <scenario>/<column>", label, c)
					}
					cnt[m[1]+"/"+m[3]]++
					cols[m[2]] = true
					total++
				}
			}
		}
		if total != 48 || len(cols) != 24 || len(cnt) != 16 {
			t.Fatalf("%s: %d cells in %d columns and %d groups, want 48, 24 and 16", label, total, len(cols), len(cnt))
		}
		for k, n := range cnt {
			if n != 3 {
				t.Errorf("%s: %s: %d cells, want 3", label, k, n)
			}
		}
		if strings.Contains(f[3], "r56-miss-h2") || strings.Contains(f[3], "row5") || strings.Contains(f[3], "celeris_r56base") || strings.Contains(f[3], "celeris_r56r6") {
			t.Errorf("%s: a row5 cell or a module beyond the A2 lane's: %s", label, f[3])
		}
	}
	t.Logf("%d queue files checked", len(labels))
}

// TestRows56A2QueueNegative: the checker rejects every one of these changes.
func TestRows56A2QueueNegative(t *testing.T) {
	const label = "ROWS56A2arm64-r1"
	good := Rows56A2QueueLine(label)
	if !rows56A2CheckLine(label, good) {
		t.Fatal("the plan's own line is rejected")
	}
	bads := map[string]string{
		"swapped column":      strings.Replace(good, "get-simple/pr56-301-row6-twin", "get-simple/pr56-302-row6-cand", 1),
		"dropped miss cell":   strings.Replace(good, "r56-miss/pr56-301-row6-twin,", "", 1),
		"dropped cand2 cell":  strings.Replace(good, ",r56-miss/pr56-319-row6-cand2", "", 1),
		"added row5 cell":     strings.Replace(good, "cells=", "cells=r56-miss-h2/pr56-006-row5-twin,", 1),
		"missing A2 module":   strings.Replace(good, ",celeris_r56A2", "", 1),
		"missing A module":    strings.Replace(good, ",celeris_r56A,", ",", 1),
		"missing ctl6":        strings.Replace(good, ",celeris_r56ctl6", "", 1),
		"missing diagA":       strings.Replace(good, ",celeris_r56diagA", "", 1),
		"extra module":        strings.Replace(good, ",celeris_r56diagA", ",celeris_r56diagA,celeris_r56r6", 1),
		"r6 for A2":           strings.Replace(good, "celeris_r56A2", "celeris_r56r6", 1),
		"changed ref":         strings.Replace(good, Rows56A2Ref, "main", 1),
		"option A ref":        strings.Replace(good, Rows56A2Ref, Rows56ARef, 1),
		"changed label":       strings.Replace(good, label, "ROWS56A2arm64-r2", 1),
		"extra field":         strings.Replace(good, "-f publish=false", "-f publish=false -f sampler_interval=0.05", 1),
		"publishes":           strings.Replace(good, "-f publish=false", "-f publish=true", 1),
		"wrong target":        strings.Replace(good, "target=msr1", "target=msa2-server", 1),
		"headline profile":    strings.Replace(good, "profile=fast", "profile=headline", 1),
		"baseline true":       strings.Replace(good, "baseline=false", "baseline=true", 1),
		"no trailing newline": strings.TrimRight(good, "\n"),
		"role order changed":  strings.Replace(good, "pr56-310-row6-r6like", "pr56-310-row6-ctl", 1),
	}
	for name, line := range bads {
		if line == good {
			t.Fatalf("%s: the mutation changed nothing", name)
		}
		if rows56A2CheckLine(label, line) {
			t.Errorf("%s: accepted", name)
		}
	}
}
