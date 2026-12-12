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

// ROWS56 DIAGNOSTIC lane (not a cost run, never judged): the checks of the diagnostic plan, arm and queue. The r2 tests (rows56_arms_test.go) are unchanged and
// still hold: the diagnostic columns are numbered 101 to 112 and are not in Rows56Plan.

func TestRows56DiagColumns(t *testing.T) {
	plan := Rows56DiagPlan()
	var names []string
	cells := 0
	for _, c := range plan {
		names = append(names, c.Name)
		cells++
		r, ok := Registry[c.Name]
		arm, armName := Rows56Arms["r6"], "r6"
		if c.Role == "diag" {
			arm, armName = Rows56DiagArm, "diag"
		}
		if !ok || r.Framework != "celeris-r56-"+armName || r.Engine != "epoll-h1-sync" || len(r.SUTEnv) != 1 || r.SUTEnv[Rows56ColumnEnv] != c.Name {
			t.Fatalf("%s: %v %+v", c.Name, ok, r)
		}
		if gb, isGo := r.Bin.(GoBinary); !isGo || gb.ModuleDir != arm.Dir || r.FrameworkVersion != arm.Pin || len(gb.BuildTags) != 0 {
			t.Fatalf("%s: module %v pin %s", c.Name, r.Bin, r.FrameworkVersion)
		}
		if _, inR2 := func() (Rows56Col, bool) {
			for _, p := range Rows56Plan() {
				if p.Name == c.Name {
					return p, true
				}
			}
			return Rows56Col{}, false
		}(); inR2 {
			t.Errorf("%s is also a column of the r2 plan", c.Name)
		}
	}
	if !sort.StringsAreSorted(names) || len(plan) != 12 || cells != 12 || cells > 14 {
		t.Fatalf("%d columns and %d cells (sorted %v), want 12 and 12 (at most 14)", len(plan), cells, sort.StringsAreSorted(names))
	}
	if Rows56Arms["r6"].Pin != "v1.5.12-0.20261211143037-71e925309d9e" || Rows56DiagArm.Pin != "v1.5.12-0.20261212183608-4a900b02930d" {
		t.Errorf("pins: r6 %s diag %s", Rows56Arms["r6"].Pin, Rows56DiagArm.Pin)
	}
}

// TestRows56DiagDesign: six windows of two adjacent columns, each role once per window; each role first in three windows; round 2 (windows 4 to 6) is the
// whole round-1 sequence (windows 1 to 3) reversed.
func TestRows56DiagDesign(t *testing.T) {
	plan := Rows56DiagPlan()
	var seq []string
	first := map[string]int{}
	for w := 1; w <= 6; w++ {
		var in []string
		for _, c := range plan {
			if c.Window == w {
				in = append(in, c.Role)
			}
		}
		if len(in) != 2 || in[0] == in[1] {
			t.Fatalf("window %d: roles %v", w, in)
		}
		first[in[0]]++
		seq = append(seq, in...)
	}
	if first["cand"] != 3 || first["diag"] != 3 {
		t.Errorf("first in a window: %v, want 3 and 3", first)
	}
	if slices.Compare(slices.Clone(seq[:6]), []string{"cand", "diag", "diag", "cand", "cand", "diag"}) != 0 {
		t.Errorf("round 1 is %v", seq[:6])
	}
	rev := slices.Clone(seq[:6])
	slices.Reverse(rev)
	if slices.Compare(seq[6:], rev) != 0 {
		t.Errorf("round 2 %v is not round 1 %v reversed", seq[6:], seq[:6])
	}
}

// TestRows56DiagModule: the diagnostic module is the r6 module with only the celeris pin changed: the same go files byte for byte, go.mod equal but for the
// pin, go.sum equal plus the two lines of the pin, 'go 1.27.5'.
func TestRows56DiagModule(t *testing.T) {
	r6, dg := strings.TrimPrefix(Rows56Arms["r6"].Dir, "servers/"), strings.TrimPrefix(Rows56DiagArm.Dir, "servers/")
	files, err := filepath.Glob(r6 + "/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no sources", err)
	}
	other, _ := filepath.Glob(dg + "/*.go")
	if len(other) != len(files) {
		t.Fatalf("diag has %d go files, r6 %d", len(other), len(files))
	}
	for _, f := range files {
		x, err1 := os.ReadFile(f)
		y, err2 := os.ReadFile(filepath.Join(dg, filepath.Base(f)))
		if err1 != nil || err2 != nil || string(x) != string(y) {
			t.Errorf("%s differs in the diag module (%v %v)", filepath.Base(f), err1, err2)
		}
	}
	rx := regexp.MustCompile(`(?m)^\s*github.com/goceleris/celeris (v\S+)\s*$`)
	m6, err1 := os.ReadFile(r6 + "/go.mod")
	md, err2 := os.ReadFile(dg + "/go.mod")
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if got := rx.FindStringSubmatch(string(md)); got == nil || got[1] != Rows56DiagArm.Pin {
		t.Errorf("diag go.mod pin %v, want %s", got, Rows56DiagArm.Pin)
	}
	if got := rx.FindStringSubmatch(string(m6)); got == nil || got[1] != Rows56Arms["r6"].Pin {
		t.Errorf("r6 go.mod pin %v, want %s", got, Rows56Arms["r6"].Pin)
	}
	if rx.ReplaceAllString(string(md), "X") != rx.ReplaceAllString(string(m6), "X") || !strings.Contains(string(md), "\ngo 1.27.5\n") {
		t.Error("diag go.mod differs from r6's in a line other than the celeris pin, or is not go 1.27.5")
	}
	s6, err1 := os.ReadFile(r6 + "/go.sum")
	sd, err2 := os.ReadFile(dg + "/go.sum")
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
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
			t.Errorf("diag go.sum lacks r6's line %q", l)
		}
	}
	if len(added) != 2 || !strings.HasPrefix(added[0], "github.com/goceleris/celeris "+Rows56DiagArm.Pin+" h1:") || !strings.HasPrefix(added[1], "github.com/goceleris/celeris "+Rows56DiagArm.Pin+"/go.mod h1:") {
		t.Errorf("diag go.sum adds %v, want the two lines of the pin", added)
	}
	// the go.mod hash of the pin is the one of r6's pin: the diagnostic commit changes no go.mod, go.sum or dependency of celeris
	var h6, hd string
	for _, l := range l6 {
		if strings.HasPrefix(l, "github.com/goceleris/celeris "+Rows56Arms["r6"].Pin+"/go.mod ") {
			h6 = strings.Fields(l)[2]
		}
	}
	for _, l := range ld {
		if strings.HasPrefix(l, "github.com/goceleris/celeris "+Rows56DiagArm.Pin+"/go.mod ") {
			hd = strings.Fields(l)[2]
		}
	}
	if h6 == "" || h6 != hd {
		t.Errorf("go.mod hashes: r6 %q diag %q", h6, hd)
	}
}

// rows56DiagCheckLine checks one queue line against the plan, byte for byte.
func rows56DiagCheckLine(line string) bool { return line == Rows56DiagQueueLine() }

// TestRows56DiagQueueFile: the queue file in ROWS56_QUEUE_DIR is the plan's line, one line, and its sidecar names its basename and verifies.
func TestRows56DiagQueueFile(t *testing.T) {
	dir := os.Getenv("ROWS56_QUEUE_DIR")
	if dir == "" {
		t.Skip("ROWS56_QUEUE_DIR unset")
	}
	b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+Rows56DiagLabel+".tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if !rows56DiagCheckLine(string(b)) {
		t.Fatalf("the queue file differs from the plan's line")
	}
	f := strings.Split(strings.TrimRight(string(b), "\n"), "\t")
	if len(f) != 4 || strings.Count(string(b), "\n") != 1 {
		t.Fatalf("not one line of four fields")
	}
	n, rx := 0, regexp.MustCompile(`^r56-miss/pr56-1(0[1-9]|1[0-2])-row6-(cand|diag)$`)
	for _, w := range strings.Fields(f[3]) {
		if rest, ok := strings.CutPrefix(w, "cells="); ok {
			for _, c := range strings.Split(rest, ",") {
				if !rx.MatchString(c) {
					t.Errorf("cell %q", c)
				}
				n++
			}
		}
	}
	if n != 12 {
		t.Errorf("%d cells, want 12", n)
	}
	if !strings.Contains(f[3], "deploy_competitors=celeris_r56r6,celeris_r56diag ") || strings.Contains(f[3], "get-simple") || strings.Contains(f[3], "r56-miss-h2") {
		t.Errorf("modules or cells beyond the diagnostic's: %s", f[3])
	}
}

// TestRows56DiagQueueNegative: the checker rejects every one of these changes.
func TestRows56DiagQueueNegative(t *testing.T) {
	good := Rows56DiagQueueLine()
	if !rows56DiagCheckLine(good) {
		t.Fatal("the plan's own line is rejected")
	}
	bads := map[string]string{
		"swapped column":     strings.Replace(good, "r56-miss/pr56-101-row6-cand", "r56-miss/pr56-102-row6-diag", 1),
		"dropped cell":       strings.Replace(good, "r56-miss/pr56-101-row6-cand,", "", 1),
		"added get-simple":   strings.Replace(good, "cells=", "cells=get-simple/pr56-101-row6-cand,", 1),
		"missing diag mod":   strings.Replace(good, ",celeris_r56diag", "", 1),
		"extra module":       strings.Replace(good, "celeris_r56diag", "celeris_r56diag,celeris_r56r5", 1),
		"changed ref":        strings.Replace(good, Rows56DiagRef, "main", 1),
		"r2 ref":             strings.Replace(good, Rows56DiagRef, Rows56Ref, 1),
		"changed label":      strings.Replace(good, Rows56DiagLabel, "ROWS56DIAGamd64-r2", 1),
		"publishes":          strings.Replace(good, "-f publish=false", "-f publish=true", 1),
		"wrong target":       strings.Replace(good, "target=msa2-server", "target=msr1", 1),
		"no trailing":        strings.TrimSuffix(good, "\n"),
		"baseline true":      strings.Replace(good, "baseline=false", "baseline=true", 1),
		"extra field":        strings.Replace(good, "-f publish=false", "-f publish=false -f sampler_interval=0.05", 1),
		"first role changed": strings.Replace(good, "pr56-103-row6-diag", "pr56-103-row6-cand", 1),
	}
	for name, line := range bads {
		if rows56DiagCheckLine(line) {
			t.Errorf("%s: accepted", name)
		}
	}
}
