package servers

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

// rows56CheckLine checks one queue line against the plan: byte-identical to Rows56QueueLine, and it says the first difference (cell for cell).
func rows56CheckLine(label, line string) error {
	want := Rows56QueueLine(label)
	if line == want {
		return nil
	}
	f, w := strings.Split(strings.TrimRight(line, "\n"), "\t"), strings.Split(strings.TrimRight(want, "\n"), "\t")
	if len(f) != 4 || f[0] != w[0] || f[1] != w[1] || f[2] != w[2] {
		return errors.New("label, ref or workflow differ (or not four tab-separated fields)")
	}
	a, b := strings.Fields(f[3]), strings.Fields(w[3])
	if len(a) != len(b) {
		return fmt.Errorf("%d argument words, want %d", len(a), len(b))
	}
	for i := range b {
		if a[i] == b[i] {
			continue
		}
		if x, ok := strings.CutPrefix(a[i], "cells="); ok {
			ac, bc := strings.Split(x, ","), strings.Split(strings.TrimPrefix(b[i], "cells="), ",")
			for j := 0; j < len(ac) && j < len(bc); j++ {
				if ac[j] != bc[j] {
					return fmt.Errorf("cell %d is %q, the plan has %q", j, ac[j], bc[j])
				}
			}
			return fmt.Errorf("%d cells, the plan has %d", len(ac), len(bc))
		}
		return fmt.Errorf("argument %q, want %q", a[i], b[i])
	}
	return errors.New("fields differ (spacing or newline)")
}

func TestRows56Columns(t *testing.T) {
	plan := Rows56Plan()
	var names []string
	cells := 0
	for _, c := range plan {
		names = append(names, c.Name)
		cells += len(c.Cells)
		r, ok := Registry[c.Name]
		if !ok || r.Framework != "celeris-r56-"+c.Arm || r.Engine != c.Engine || len(r.SUTEnv) != 1 || r.SUTEnv[Rows56ColumnEnv] != c.Name {
			t.Fatalf("%s: %v %+v", c.Name, ok, r)
		}
		a := Rows56Arms[c.Arm]
		if gb, isGo := r.Bin.(GoBinary); !isGo || gb.ModuleDir != a.Dir || r.FrameworkVersion != a.Pin || len(gb.BuildTags) != 0 {
			t.Fatalf("%s: module %v pin %s", c.Name, r.Bin, r.FrameworkVersion)
		}
	}
	if !sort.StringsAreSorted(names) || len(plan) != 30 || cells != 45 {
		t.Fatalf("%d columns and %d cells (sorted %v), want 30 and 45", len(plan), cells, sort.StringsAreSorted(names))
	}
}

// TestRows56Design: the arm of each role is what the declaration says; in every window each block has its five roles once, in one contiguous run, with
// base and cand neighbours; the twin is the baseline's own module; r1's four roles keep r1's order and the tag takes a different place in each window.
func TestRows56Design(t *testing.T) {
	want := map[string]map[string]string{
		"row6": {"base": "r5", "twin": "r5", "cand": "r6", "ctl": "ctl6", "tag": "tag"},
		"row5": {"base": "base", "twin": "base", "cand": "r5", "ctl": "ctl5", "tag": "tag"},
	}
	r1Order := [Rows56Windows][]string{{"twin", "base", "cand", "ctl"}, {"ctl", "cand", "base", "twin"}, {"base", "cand", "ctl", "twin"}}
	tagAt := map[int]bool{}
	for _, b := range Rows56Blocks {
		if fmt.Sprint(b.Roles) != fmt.Sprint(want[b.Name]) {
			t.Fatalf("%s: roles %v", b.Name, b.Roles)
		}
	}
	plan := Rows56Plan()
	for w := range Rows56Windows {
		for _, b := range Rows56Blocks {
			var at []int
			var roles []string
			for i, c := range plan {
				if c.Window == w+1 && c.Block == b.Name {
					at = append(at, i)
					roles = append(roles, c.Role)
				}
			}
			sorted := slices.Clone(roles)
			slices.Sort(sorted)
			if len(at) != 5 || at[4]-at[0] != 4 || fmt.Sprint(sorted) != "[base cand ctl tag twin]" {
				t.Fatalf("window %d %s: positions %v roles %v", w+1, b.Name, at, roles)
			}
			tagAt[slices.Index(roles, "tag")] = true
			if r1 := slices.DeleteFunc(slices.Clone(roles), func(r string) bool { return r == "tag" }); fmt.Sprint(r1) != fmt.Sprint(r1Order[w]) {
				t.Errorf("window %d %s: without the tag the roles are %v, r1 had %v", w+1, b.Name, r1, r1Order[w])
			}
			if d := slices.Index(roles, "base") - slices.Index(roles, "cand"); d != 1 && d != -1 {
				t.Errorf("window %d %s: base and cand are not neighbours: %v", w+1, b.Name, roles)
			}
		}
	}
	if len(tagAt) != Rows56Windows {
		t.Errorf("the tag takes %d different places over %d windows: %v", len(tagAt), Rows56Windows, tagAt)
	}
}

// rows56StripGCOption drops every line from a "// gc-option:begin" line to its "// gc-option:end" line, both included (the helper of servers/baseline_test.go
// is a closure in another test; this is the same rule).
func rows56StripGCOption(s string) string {
	var out []string
	skip := false
	for _, ln := range strings.Split(s, "\n") {
		switch tl := strings.TrimSpace(ln); {
		case strings.HasPrefix(tl, "// gc-option:begin"):
			skip = true
		case strings.HasPrefix(tl, "// gc-option:end"):
			skip = false
		case !skip:
			out = append(out, ln)
		}
	}
	return strings.Join(out, "\n")
}

// TestRows56Pins: each module's go.mod carries its pin and 'go 1.27.5', go.sum has the pin, and the six modules' sources are byte-identical, except that the tag
// module (celeris v1.5.11, which has no Config.GCPercent) is base's source with the gc-option blocks stripped and without gcpercent.go and gcpercent_test.go,
// as servers/celeris_v1511 has them, and nothing else; its go.mod is base's with the celeris pin changed (x/net, x/sys and every other line the same).
func TestRows56Pins(t *testing.T) {
	rx := regexp.MustCompile(`(?m)^\s*github.com/goceleris/celeris (v\S+)\s*$`)
	const gcBegin, gcEnd = "// gc-option:begin", "// gc-option:end"
	first := strings.TrimPrefix(Rows56Arms["base"].Dir, "servers/")
	files, err := filepath.Glob(first + "/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no sources", err)
	}
	// the exact number of gc-option blocks in the base source: server.go has two, debugvars.go one, the rest none
	for _, f := range files {
		src, _ := os.ReadFile(f)
		want := map[string]int{"server.go": 2, "debugvars.go": 1}[filepath.Base(f)]
		if nb, ne := strings.Count(string(src), gcBegin), strings.Count(string(src), gcEnd); nb != want || ne != want {
			t.Errorf("%s has %d %q and %d %q markers, want %d of each", f, nb, gcBegin, ne, gcEnd, want)
		}
	}
	baseMod, err := os.ReadFile(first + "/go.mod")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, arm := range Rows56ArmOrder {
		a := Rows56Arms[arm]
		dir := strings.TrimPrefix(a.Dir, "servers/")
		b, err := os.ReadFile(dir + "/go.mod")
		if err != nil {
			t.Fatal(err)
		}
		if m := rx.FindSubmatch(b); m == nil || string(m[1]) != a.Pin {
			t.Errorf("%s: go.mod pin %q, arms file %q", arm, m, a.Pin)
		}
		if !strings.Contains(string(b), "\ngo 1.27.5\n") {
			t.Errorf("%s: go.mod does not say go 1.27.5", arm)
		}
		if got := rx.ReplaceAllString(string(b), "X"); got != rx.ReplaceAllString(string(baseMod), "X") {
			t.Errorf("%s: go.mod differs from base's in a line other than the celeris pin", arm)
		}
		sum, err := os.ReadFile(dir + "/go.sum")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(sum), "github.com/goceleris/celeris "+a.Pin+" h1:") {
			t.Errorf("%s: go.sum has no line for %s", arm, a.Pin)
		}
		if seen[a.Pin] {
			t.Errorf("%s: pin %s used twice", arm, a.Pin)
		}
		seen[a.Pin] = true
		other, _ := filepath.Glob(dir + "/*.go")
		wantFiles := len(files)
		if arm == "tag" {
			wantFiles -= 2 // gcpercent.go and gcpercent_test.go: they use Config.GCPercent, which v1.5.11 lacks
		}
		if len(other) != wantFiles {
			t.Fatalf("%s has %d go files, want %d (base has %d)", arm, len(other), wantFiles, len(files))
		}
		for _, f := range files {
			if arm == "tag" && strings.HasPrefix(filepath.Base(f), "gcpercent") {
				if _, err := os.Stat(filepath.Join(dir, filepath.Base(f))); err == nil {
					t.Errorf("tag has %s", filepath.Base(f))
				}
				continue
			}
			x, err1 := os.ReadFile(f)
			y, err2 := os.ReadFile(filepath.Join(dir, filepath.Base(f)))
			if err1 != nil || err2 != nil {
				t.Fatal(err1, err2)
			}
			want := string(x)
			if arm == "tag" {
				if strings.Contains(string(y), "gc-option") {
					t.Errorf("tag: %s carries a gc-option marker", filepath.Base(f))
				}
				want = rows56StripGCOption(want)
			}
			if want != string(y) {
				t.Errorf("%s differs in %s", filepath.Base(f), arm)
			}
		}
	}
	if !seen["v1.5.11"] {
		t.Error("no arm pins the v1.5.11 release")
	}
	srv, err := os.ReadFile(first + "/server.go")
	if err != nil || strings.Index(string(srv), "mountRows56(srv)") < 0 || strings.Index(string(srv), "mountRows56(srv)") > strings.Index(string(srv), "\tregisterRoutes(srv)") {
		t.Error("server.go does not mount the rows56 shape before registerRoutes", err)
	}
}

// TestRows56QueueFiles parses the queue TSVs (ROWS56_QUEUE_DIR; skipped when unset): byte-identical to the plan's line, and the cells counted on their own.
func TestRows56QueueFiles(t *testing.T) {
	dir := os.Getenv("ROWS56_QUEUE_DIR")
	if dir == "" {
		t.Skip("ROWS56_QUEUE_DIR unset")
	}
	labels := []string{"ROWS56amd64-r2", "ROWS56arm64-r2"}
	if only := os.Getenv("ROWS56_QUEUES"); only != "" {
		labels = strings.Fields(only)
	}
	for _, label := range labels {
		b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+label+".tsv"))
		if err != nil {
			t.Fatal(err)
		}
		if err := rows56CheckLine(label, string(b)); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		cnt := map[string]int{}
		total := 0
		rx := regexp.MustCompile(`^([a-z0-9-]+)/pr56-\d{3}-(row5|row6)-(base|twin|cand|ctl|tag)$`)
		for _, f := range strings.Fields(strings.Split(strings.TrimRight(string(b), "\n"), "\t")[3]) {
			if rest, ok := strings.CutPrefix(f, "cells="); ok {
				for _, c := range strings.Split(rest, ",") {
					m := rx.FindStringSubmatch(c)
					if m == nil {
						t.Fatalf("cell %q is not <scenario>/<column>", c)
					}
					cnt[m[2]+"/"+m[1]+"/"+m[3]]++
					total++
				}
			}
		}
		if total != 45 || len(cnt) != 15 {
			t.Fatalf("%s: %d cells in %d groups, want 45 in 15", label, total, len(cnt))
		}
		for _, k := range []string{"row6/r56-miss", "row6/get-simple", "row5/r56-miss-h2"} {
			for _, role := range []string{"base", "twin", "cand", "ctl", "tag"} {
				if cnt[k+"/"+role] != 3 {
					t.Errorf("%s: %s/%s: %d cells, want 3", label, k, role, cnt[k+"/"+role])
				}
			}
		}
	}
	t.Logf("%d queue files checked", len(labels))
}

// TestRows56QueueNegative: the checker rejects every one of these changes.
func TestRows56QueueNegative(t *testing.T) {
	const label = "ROWS56arm64-r2"
	good := Rows56QueueLine(label)
	if err := rows56CheckLine(label, good); err != nil {
		t.Fatal(err)
	}
	bads := map[string]string{
		"swapped column":      strings.Replace(good, "get-simple/pr56-001-row6-twin", "get-simple/pr56-002-row6-base", 1),
		"dropped miss cell":   strings.Replace(good, "r56-miss/pr56-001-row6-twin,", "", 1),
		"dropped h2 cell":     strings.Replace(good, "r56-miss-h2/pr56-006-row5-twin,", "", 1),
		"missing control5":    strings.Replace(good, ",celeris_r56ctl5", "", 1),
		"missing control6":    strings.Replace(good, ",celeris_r56ctl6", "", 1),
		"missing tag module":  strings.Replace(good, ",celeris_r56tag", "", 1),
		"dropped tag cell":    strings.Replace(good, "r56-miss-h2/pr56-010-row5-tag,", "", 1),
		"changed ref":         strings.Replace(good, Rows56Ref, "main", 1),
		"changed label":       strings.Replace(good, label, "ROWS56arm64-r3", 1),
		"extra field":         strings.Replace(good, "-f publish=false", "-f publish=false -f sampler_interval=0.05", 1),
		"publishes":           strings.Replace(good, "-f publish=false", "-f publish=true", 1),
		"wrong target":        strings.Replace(good, "target=msr1", "target=msa2-server", 1),
		"headline profile":    strings.Replace(good, "profile=fast", "profile=headline", 1),
		"no trailing newline": strings.TrimRight(good, "\n"),
	}
	for name, line := range bads {
		if line == good {
			t.Fatalf("%s: the mutation changed nothing", name)
		}
		if err := rows56CheckLine(label, line); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
}
