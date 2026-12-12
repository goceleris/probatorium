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

// ROWS56 option A lane: the checks of the plan, the three new modules and the two queues. The r2 tests (rows56_arms_test.go) and the diagnostic tests
// (rows56_diag_test.go) are unchanged and still hold: the A columns are numbered 201 to 221 and are in neither plan.

func TestRows56AColumns(t *testing.T) {
	plan := Rows56APlan()
	var names []string
	cells := 0
	r2 := map[string]bool{}
	for _, p := range Rows56Plan() {
		r2[p.Name] = true
	}
	diag := map[string]bool{}
	for _, p := range Rows56DiagPlan() {
		diag[p.Name] = true
	}
	for _, c := range plan {
		names = append(names, c.Name)
		cells += len(Rows56ACells)
		r, ok := Registry[c.Name]
		a := Rows56AArm(c.Arm)
		if !ok || r.Framework != "celeris-r56-"+c.Arm || r.Engine != "epoll-h1-sync" || len(r.SUTEnv) != 1 || r.SUTEnv[Rows56ColumnEnv] != c.Name {
			t.Fatalf("%s: %v %+v", c.Name, ok, r)
		}
		if gb, isGo := r.Bin.(GoBinary); !isGo || gb.ModuleDir != a.Dir || r.FrameworkVersion != a.Pin || len(gb.BuildTags) != 0 {
			t.Fatalf("%s: module %v pin %s", c.Name, r.Bin, r.FrameworkVersion)
		}
		if r2[c.Name] || diag[c.Name] {
			t.Errorf("%s is also a column of the r2 or the diagnostic plan", c.Name)
		}
	}
	if !sort.StringsAreSorted(names) || len(plan) != 21 || cells != 42 || plan[0].Seq != 201 || plan[20].Seq != 221 {
		t.Fatalf("%d columns and %d cells (sorted %v), want 21 and 42, seq 201 to 221", len(plan), cells, sort.StringsAreSorted(names))
	}
	want := map[string]string{
		"A": "v1.5.12-0.20261212192818-94d43dba8137", "ctlA": "v1.5.12-0.20261212192823-e02dd3576638", "diagA": "v1.5.12-0.20261212192922-6359f0255c58",
		"r5": "v1.5.12-0.20261211133046-4ce1bd53f51f", "ctl6": "v1.5.12-0.20261211143722-22659c2c9d86", "tag": "v1.5.11",
	}
	for arm, pin := range want {
		if Rows56AArm(arm).Pin != pin {
			t.Errorf("arm %s pin %s, want %s", arm, Rows56AArm(arm).Pin, pin)
		}
	}
}

// TestRows56ADesign: the arm of each role is what the addendum says; in every window the seven roles run once each in one contiguous run; r2's five roles keep
// r2's order and base and cand are neighbours with nothing between them; the tag and the two extra roles have a different place in each of the three windows.
func TestRows56ADesign(t *testing.T) {
	wantArm := map[string]string{"base": "r5", "twin": "r5", "cand": "A", "ctl": "ctl6", "tag": "tag", "r6like": "ctlA", "diag": "diagA"}
	if fmt.Sprint(Rows56ARoleArms) != fmt.Sprint(wantArm) {
		t.Fatalf("role arms %v", Rows56ARoleArms)
	}
	if Rows56ARoleArms["base"] != Rows56Blocks[0].Roles["base"] || Rows56ARoleArms["ctl"] != Rows56Blocks[0].Roles["ctl"] || Rows56ARoleArms["tag"] != Rows56Blocks[0].Roles["tag"] {
		t.Error("base, ctl or tag differ from r2's row6 block")
	}
	plan := Rows56APlan()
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
		if len(roles) != 7 || seqs[6]-seqs[0] != 6 || fmt.Sprint(sorted) != "[base cand ctl diag r6like tag twin]" {
			t.Fatalf("window %d: seqs %v roles %v", w+1, seqs, roles)
		}
		var five []string
		for _, r := range roles {
			if r != "r6like" && r != "diag" {
				five = append(five, r)
			}
		}
		if fmt.Sprint(five) != fmt.Sprint(Rows56RoleRows[w]) {
			t.Errorf("window %d: r2's five roles are %v, r2 had %v", w+1, five, Rows56RoleRows[w])
		}
		if d := slices.Index(roles, "base") - slices.Index(roles, "cand"); d != 1 && d != -1 {
			t.Errorf("window %d: base and cand are not neighbours: %v", w+1, roles)
		}
		for i, r := range roles {
			if place[r] == nil {
				place[r] = map[int]bool{}
			}
			place[r][i] = true
		}
	}
	for _, r := range []string{"tag", "r6like", "diag"} { // the three roles rotated through the window; r2's four main roles keep r1's order, not r1's places
		p := place[r]
		if len(p) != Rows56Windows {
			t.Errorf("role %s takes %d different places over %d windows: %v", r, len(p), Rows56Windows, p)
		}
	}
}

// TestRows56AModules: each new module is the r6 module with only the celeris pin changed: the same go files byte for byte, go.mod equal but for the pin, go.sum
// equal plus the two lines of the pin (the go.mod hash of every pin equals r6's: no commit changed a dependency), 'go 1.27.5'.
func TestRows56AModules(t *testing.T) {
	r6 := strings.TrimPrefix(Rows56Arms["r6"].Dir, "servers/")
	files, err := filepath.Glob(r6 + "/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no sources", err)
	}
	rx := regexp.MustCompile(`(?m)^\s*github.com/goceleris/celeris (v\S+)\s*$`)
	m6, err1 := os.ReadFile(r6 + "/go.mod")
	s6, err2 := os.ReadFile(r6 + "/go.sum")
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	l6 := strings.Split(strings.TrimRight(string(s6), "\n"), "\n")
	var h6 string
	for _, l := range l6 {
		if strings.HasPrefix(l, "github.com/goceleris/celeris "+Rows56Arms["r6"].Pin+"/go.mod ") {
			h6 = strings.Fields(l)[2]
		}
	}
	seen := map[string]bool{Rows56Arms["r6"].Pin: true}
	for name, arm := range Rows56AArms {
		dir := strings.TrimPrefix(arm.Dir, "servers/")
		other, _ := filepath.Glob(dir + "/*.go")
		if len(other) != len(files) {
			t.Fatalf("%s has %d go files, r6 %d", name, len(other), len(files))
		}
		for _, f := range files {
			x, err1 := os.ReadFile(f)
			y, err2 := os.ReadFile(filepath.Join(dir, filepath.Base(f)))
			if err1 != nil || err2 != nil || string(x) != string(y) {
				t.Errorf("%s: %s differs from r6's (%v %v)", name, filepath.Base(f), err1, err2)
			}
		}
		md, err := os.ReadFile(dir + "/go.mod")
		if err != nil {
			t.Fatal(err)
		}
		if got := rx.FindStringSubmatch(string(md)); got == nil || got[1] != arm.Pin {
			t.Errorf("%s: go.mod pin %v, want %s", name, got, arm.Pin)
		}
		if rx.ReplaceAllString(string(md), "X") != rx.ReplaceAllString(string(m6), "X") || !strings.Contains(string(md), "\ngo 1.27.5\n") {
			t.Errorf("%s: go.mod differs from r6's in a line other than the celeris pin, or is not go 1.27.5", name)
		}
		if seen[arm.Pin] {
			t.Errorf("%s: pin %s used twice", name, arm.Pin)
		}
		seen[arm.Pin] = true
		sd, err := os.ReadFile(dir + "/go.sum")
		if err != nil {
			t.Fatal(err)
		}
		ld := strings.Split(strings.TrimRight(string(sd), "\n"), "\n")
		var added []string
		for _, l := range ld {
			if !slices.Contains(l6, l) {
				added = append(added, l)
			}
		}
		for _, l := range l6 {
			if !slices.Contains(ld, l) {
				t.Errorf("%s: go.sum lacks r6's line %q", name, l)
			}
		}
		if len(added) != 2 || !strings.HasPrefix(added[0], "github.com/goceleris/celeris "+arm.Pin+" h1:") || !strings.HasPrefix(added[1], "github.com/goceleris/celeris "+arm.Pin+"/go.mod h1:") {
			t.Errorf("%s: go.sum adds %v, want the two lines of the pin", name, added)
			continue
		}
		if h6 == "" || strings.Fields(added[1])[2] != h6 {
			t.Errorf("%s: go.mod hash %q, r6's %q", name, strings.Fields(added[1])[2], h6)
		}
	}
	if len(Rows56AArms) != 3 {
		t.Errorf("%d new arms, want 3", len(Rows56AArms))
	}
}

// rows56ACheckLine checks one queue line against the plan, byte for byte.
func rows56ACheckLine(label, line string) bool { return line == Rows56AQueueLine(label) }

// TestRows56AQueueFiles: the queue files in ROWS56_QUEUE_DIR are the plan's lines, one line each, and parse to 42 cells in 21 columns, three cells per
// (scenario, role). Skipped when ROWS56_QUEUE_DIR is unset; the validation script sets it and requires a PASS, not a SKIP.
func TestRows56AQueueFiles(t *testing.T) {
	dir := os.Getenv("ROWS56_QUEUE_DIR")
	if dir == "" {
		t.Skip("ROWS56_QUEUE_DIR unset")
	}
	labels := Rows56ALabels
	if only := os.Getenv("ROWS56A_QUEUES"); only != "" {
		labels = strings.Fields(only)
	}
	for _, label := range labels {
		b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+label+".tsv"))
		if err != nil {
			t.Fatal(err)
		}
		if !rows56ACheckLine(label, string(b)) {
			t.Fatalf("%s: the queue file differs from the plan's line", label)
		}
		f := strings.Split(strings.TrimRight(string(b), "\n"), "\t")
		if len(f) != 4 || strings.Count(string(b), "\n") != 1 {
			t.Fatalf("%s: not one line of four fields", label)
		}
		cnt, cols, total := map[string]int{}, map[string]bool{}, 0
		rx := regexp.MustCompile(`^(get-simple|r56-miss)/(pr56-2(?:0[1-9]|1[0-9]|2[01])-row6-(base|twin|cand|ctl|tag|r6like|diag))$`)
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
		if total != 42 || len(cols) != 21 || len(cnt) != 14 {
			t.Fatalf("%s: %d cells in %d columns and %d groups, want 42, 21 and 14", label, total, len(cols), len(cnt))
		}
		for k, n := range cnt {
			if n != 3 {
				t.Errorf("%s: %s: %d cells, want 3", label, k, n)
			}
		}
		if strings.Contains(f[3], "r56-miss-h2") || strings.Contains(f[3], "row5") || strings.Contains(f[3], "celeris_r56base") || strings.Contains(f[3], "celeris_r56r6") {
			t.Errorf("%s: a row5 cell or a module of r2 beyond the A lane's: %s", label, f[3])
		}
	}
	t.Logf("%d queue files checked", len(labels))
}

// TestRows56AQueueNegative: the checker rejects every one of these changes.
func TestRows56AQueueNegative(t *testing.T) {
	const label = "ROWS56Aarm64-r1"
	good := Rows56AQueueLine(label)
	if !rows56ACheckLine(label, good) {
		t.Fatal("the plan's own line is rejected")
	}
	bads := map[string]string{
		"swapped column":      strings.Replace(good, "get-simple/pr56-201-row6-twin", "get-simple/pr56-202-row6-base", 1),
		"dropped miss cell":   strings.Replace(good, "r56-miss/pr56-201-row6-twin,", "", 1),
		"dropped diag cell":   strings.Replace(good, ",r56-miss/pr56-220-row6-diag", "", 1),
		"added row5 cell":     strings.Replace(good, "cells=", "cells=r56-miss-h2/pr56-006-row5-twin,", 1),
		"missing A module":    strings.Replace(good, ",celeris_r56A", "", 1),
		"missing ctl6":        strings.Replace(good, ",celeris_r56ctl6", "", 1),
		"missing ctlA":        strings.Replace(good, ",celeris_r56ctlA", "", 1),
		"missing diagA":       strings.Replace(good, ",celeris_r56diagA", "", 1),
		"extra module":        strings.Replace(good, ",celeris_r56diagA", ",celeris_r56diagA,celeris_r56r6", 1),
		"r6 for A":            strings.Replace(good, "celeris_r56A,", "celeris_r56r6,", 1),
		"changed ref":         strings.Replace(good, Rows56ARef, "main", 1),
		"r2 ref":              strings.Replace(good, Rows56ARef, Rows56Ref, 1),
		"changed label":       strings.Replace(good, label, "ROWS56Aarm64-r2", 1),
		"extra field":         strings.Replace(good, "-f publish=false", "-f publish=false -f sampler_interval=0.05", 1),
		"publishes":           strings.Replace(good, "-f publish=false", "-f publish=true", 1),
		"wrong target":        strings.Replace(good, "target=msr1", "target=msa2-server", 1),
		"headline profile":    strings.Replace(good, "profile=fast", "profile=headline", 1),
		"baseline true":       strings.Replace(good, "baseline=false", "baseline=true", 1),
		"no trailing newline": strings.TrimRight(good, "\n"),
		"role order changed":  strings.Replace(good, "pr56-209-row6-tag", "pr56-209-row6-ctl", 1),
	}
	for name, line := range bads {
		if line == good {
			t.Fatalf("%s: the mutation changed nothing", name)
		}
		if rows56ACheckLine(label, line) {
			t.Errorf("%s: accepted", name)
		}
	}
}
