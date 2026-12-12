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

// ROWS56 A2L lane: the checks of the plan, the new module and the queue. The earlier plans' tests are unchanged and still hold: the A2L columns are numbered 601 to 615 and
// are in no other plan.

func TestRows56A2LColumns(t *testing.T) {
	plan := Rows56A2LPlan()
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
	for _, p := range Rows56A2R6Plan() {
		others[p.Name] = true
	}
	var names []string
	cells := 0
	for _, c := range plan {
		names = append(names, c.Name)
		cells += len(Rows56A2LCells)
		r, ok := Registry[c.Name]
		a := Rows56A2LArmOf(c.Arm)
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
	if !sort.StringsAreSorted(names) || len(plan) != 15 || cells != 30 || plan[0].Seq != 601 || plan[14].Seq != 615 {
		t.Fatalf("%d columns and %d cells (sorted %v), want 15 and 30, seq 601 to 615", len(plan), cells, sort.StringsAreSorted(names))
	}
	want := map[string]string{"A": "v1.5.12-0.20261212192818-94d43dba8137", "A2": "v1.5.12-0.20261212195432-74788993230d", "r5": "v1.5.12-0.20261211133046-4ce1bd53f51f",
		"A2L": "v1.5.12-0.20261212225412-1eb70a9eb292"}
	for arm, pin := range want {
		if Rows56A2LArmOf(arm).Pin != pin {
			t.Errorf("arm %s pin %s, want %s", arm, Rows56A2LArmOf(arm).Pin, pin)
		}
	}
}

// TestRows56A2LDesign: the arm of each role; every window has the five roles once each in one contiguous run; base is the neighbour of both A and A2 (one on each side);
// every role has a different place in each of the three windows.
func TestRows56A2LDesign(t *testing.T) {
	wantArm := map[string]string{"base": "r5", "twin": "r5", "A": "A", "A2": "A2", "A2L": "A2L"}
	if fmt.Sprint(Rows56A2LRoleArms) != fmt.Sprint(wantArm) {
		t.Fatalf("role arms %v", Rows56A2LRoleArms)
	}
	plan := Rows56A2LPlan()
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
		if fmt.Sprint(sorted) != "[A A2 A2L base twin]" || seqs[len(seqs)-1]-seqs[0] != len(seqs)-1 {
			t.Fatalf("window %d: seqs %v roles %v", w+1, seqs, roles)
		}
		b, c1, c2 := slices.Index(roles, "base"), slices.Index(roles, "A"), slices.Index(roles, "A2")
		if b-c1 != 1 && b-c1 != -1 || b-c2 != 1 && b-c2 != -1 || (c1-b)*(c2-b) >= 0 {
			t.Errorf("window %d: base must have A on one side and A2 on the other: %v", w+1, roles)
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

// TestRows56A2LModule: the A2L module is the A2 module with only the celeris pin changed: the same go files byte for byte (the r6 module's, as A2's are), go.mod equal but for the
// pin, go.sum equal to r6's plus the two lines of the pin (its go.mod hash equals r6's), 'go 1.27.5'.
func TestRows56A2LModule(t *testing.T) {
	a2 := strings.TrimPrefix(Rows56A2Arm.Dir, "servers/")
	dir := strings.TrimPrefix(Rows56A2LArm.Dir, "servers/")
	files, err := filepath.Glob(a2 + "/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no sources", err)
	}
	other, _ := filepath.Glob(dir + "/*.go")
	if len(other) != len(files) {
		t.Fatalf("A2L has %d go files, A2 %d", len(other), len(files))
	}
	for _, f := range files {
		x, err1 := os.ReadFile(f)
		y, err2 := os.ReadFile(filepath.Join(dir, filepath.Base(f)))
		if err1 != nil || err2 != nil || string(x) != string(y) {
			t.Errorf("%s differs from A2's (%v %v)", filepath.Base(f), err1, err2)
		}
	}
	rx := regexp.MustCompile(`(?m)^\s*github.com/goceleris/celeris (v\S+)\s*$`)
	m2, _ := os.ReadFile(a2 + "/go.mod")
	md, err := os.ReadFile(dir + "/go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if got := rx.FindStringSubmatch(string(md)); got == nil || got[1] != Rows56A2LArm.Pin {
		t.Errorf("go.mod pin %v, want %s", got, Rows56A2LArm.Pin)
	}
	if rx.ReplaceAllString(string(md), "X") != rx.ReplaceAllString(string(m2), "X") || !strings.Contains(string(md), "\ngo 1.27.5\n") {
		t.Error("go.mod differs from A2's in a line other than the celeris pin, or is not go 1.27.5")
	}
	r6 := strings.TrimPrefix(Rows56Arms["r6"].Dir, "servers/")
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
	if len(added) != 2 || !strings.HasPrefix(added[0], "github.com/goceleris/celeris "+Rows56A2LArm.Pin+" h1:") || !strings.HasPrefix(added[1], "github.com/goceleris/celeris "+Rows56A2LArm.Pin+"/go.mod h1:") {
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
	if Rows56A2LArm.Pin == Rows56A2Arm.Pin || Rows56A2LArm.Pin == Rows56AArm("A").Pin {
		t.Error("A2L's pin is A's or A2's")
	}
}

func rows56A2LCheckLine(line string) bool { return line == Rows56A2LQueueLine() }

// TestRows56A2LQueueFiles: the queue file in ROWS56_QUEUE_DIR is the plan's line, one line, and parses to 30 cells in 15 columns, three cells per (scenario, role). Skipped when
// ROWS56_QUEUE_DIR is unset; the validation requires a PASS.
func TestRows56A2LQueueFiles(t *testing.T) {
	dir := os.Getenv("ROWS56_QUEUE_DIR")
	if dir == "" {
		t.Skip("ROWS56_QUEUE_DIR unset")
	}
	b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+Rows56A2LLabel+".tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if !rows56A2LCheckLine(string(b)) {
		t.Fatal("the queue file differs from the plan's line")
	}
	f := strings.Split(strings.TrimRight(string(b), "\n"), "\t")
	if len(f) != 4 || strings.Count(string(b), "\n") != 1 || f[0] != Rows56A2LLabel {
		t.Fatal("not one line of four fields")
	}
	cnt, cols, total := map[string]int{}, map[string]bool{}, 0
	rx := regexp.MustCompile(`^(get-simple|r56-miss)/(pr56-6(?:0[1-9]|1[0-5])-row6-(base|twin|A|A2|A2L))$`)
	for _, w := range strings.Fields(f[3]) {
		if rest, ok := strings.CutPrefix(w, "cells="); ok {
			for _, c := range strings.Split(rest, ",") {
				m := rx.FindStringSubmatch(c)
				if m == nil {
					t.Fatalf("cell %q is not <scenario>/<column> of this plan", c)
				}
				cnt[m[1]+"/"+m[3]]++
				cols[m[2]] = true
				total++
			}
		}
	}
	if total != 30 || len(cols) != 15 || len(cnt) != 10 {
		t.Fatalf("%d cells in %d columns and %d groups, want 30, 15 and 10", total, len(cols), len(cnt))
	}
	for k, n := range cnt {
		if n != 3 {
			t.Errorf("%s: %d cells, want 3", k, n)
		}
	}
	if !strings.Contains(f[3], "target=msa2-server") || !strings.Contains(f[3], "deploy_competitors=celeris_r56r5,celeris_r56A,celeris_r56A2,celeris_r56A2L ") {
		t.Errorf("target or modules: %s", f[3])
	}
	t.Logf("1 queue file checked")
}

// TestRows56A2LQueueNegative: the checker rejects every one of these changes.
func TestRows56A2LQueueNegative(t *testing.T) {
	good := Rows56A2LQueueLine()
	if !rows56A2LCheckLine(good) {
		t.Fatal("the plan's own line is rejected")
	}
	bads := map[string]string{
		"swapped column":      strings.Replace(good, "get-simple/pr56-601-row6-twin", "get-simple/pr56-602-row6-A", 1),
		"dropped miss cell":   strings.Replace(good, "r56-miss/pr56-601-row6-twin,", "", 1),
		"missing A2L module":  strings.Replace(good, ",celeris_r56A2L", "", 1),
		"missing A2 module":   strings.Replace(good, ",celeris_r56A2,", ",", 1),
		"extra module":        strings.Replace(good, ",celeris_r56A2L", ",celeris_r56A2L,celeris_r56ctl6", 1),
		"changed ref":         strings.Replace(good, Rows56A2LRef, "main", 1),
		"A2R6 ref":            strings.Replace(good, Rows56A2LRef, Rows56A2R6Ref, 1),
		"changed label":       strings.Replace(good, Rows56A2LLabel, "ROWS56A2LCTLamd64-r2", 1),
		"extra field":         strings.Replace(good, "-f publish=false", "-f publish=false -f sampler_interval=0.05", 1),
		"publishes":           strings.Replace(good, "-f publish=false", "-f publish=true", 1),
		"wrong target":        strings.Replace(good, "target=msa2-server", "target=msr1", 1),
		"headline profile":    strings.Replace(good, "profile=fast", "profile=headline", 1),
		"baseline true":       strings.Replace(good, "baseline=false", "baseline=true", 1),
		"no trailing newline": strings.TrimRight(good, "\n"),
		"role order changed":  strings.Replace(good, "pr56-605-row6-A2L", "pr56-605-row6-twin", 1),
	}
	for name, line := range bads {
		if line == good {
			t.Fatalf("%s: the mutation changed nothing", name)
		}
		if rows56A2LCheckLine(line) {
			t.Errorf("%s: accepted", name)
		}
	}
}
