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
	if !sort.StringsAreSorted(names) || len(plan) != 24 || cells != 36 {
		t.Fatalf("%d columns and %d cells (sorted %v), want 24 and 36", len(plan), cells, sort.StringsAreSorted(names))
	}
}

// TestRows56Design: the arm of each role is what the declaration says; in every window each block has its four roles once, in one contiguous run, with
// base and cand neighbours; the twin is the baseline's own module.
func TestRows56Design(t *testing.T) {
	want := map[string]map[string]string{
		"row6": {"base": "r5", "twin": "r5", "cand": "r6", "ctl": "ctl6"},
		"row5": {"base": "base", "twin": "base", "cand": "r5", "ctl": "ctl5"},
	}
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
			if len(at) != 4 || at[3]-at[0] != 3 || fmt.Sprint(sorted) != "[base cand ctl twin]" {
				t.Fatalf("window %d %s: positions %v roles %v", w+1, b.Name, at, roles)
			}
			if d := slices.Index(roles, "base") - slices.Index(roles, "cand"); d != 1 && d != -1 {
				t.Errorf("window %d %s: base and cand are not neighbours: %v", w+1, b.Name, roles)
			}
		}
	}
}

// TestRows56Pins: each module's go.mod carries its pin and 'go 1.27.5', go.sum has the pin, and the five modules' sources are byte-identical.
func TestRows56Pins(t *testing.T) {
	rx := regexp.MustCompile(`(?m)^\s*github.com/goceleris/celeris (v\S+)\s*$`)
	first := strings.TrimPrefix(Rows56Arms["base"].Dir, "servers/")
	files, err := filepath.Glob(first + "/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no sources", err)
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
		if len(other) != len(files) {
			t.Fatalf("%s has %d go files, base %d", arm, len(other), len(files))
		}
		for _, f := range files {
			x, err1 := os.ReadFile(f)
			y, err2 := os.ReadFile(filepath.Join(dir, filepath.Base(f)))
			if err1 != nil || err2 != nil || string(x) != string(y) {
				t.Errorf("%s differs in %s", filepath.Base(f), arm)
			}
		}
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
	labels := []string{"ROWS56amd64-r1", "ROWS56arm64-r1"}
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
		rx := regexp.MustCompile(`^([a-z0-9-]+)/pr56-\d{3}-(row5|row6)-(base|twin|cand|ctl)$`)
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
		if total != 36 || len(cnt) != 12 {
			t.Fatalf("%s: %d cells in %d groups, want 36 in 12", label, total, len(cnt))
		}
		for _, k := range []string{"row6/r56-miss", "row6/get-simple", "row5/r56-miss-h2"} {
			for _, role := range []string{"base", "twin", "cand", "ctl"} {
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
	const label = "ROWS56arm64-r1"
	good := Rows56QueueLine(label)
	if err := rows56CheckLine(label, good); err != nil {
		t.Fatal(err)
	}
	bads := map[string]string{
		"swapped column":      strings.Replace(good, "get-simple/pr56-001-row6-twin", "get-simple/pr56-002-row6-base", 1),
		"dropped miss cell":   strings.Replace(good, "r56-miss/pr56-001-row6-twin,", "", 1),
		"dropped h2 cell":     strings.Replace(good, "r56-miss-h2/pr56-005-row5-twin,", "", 1),
		"missing control5":    strings.Replace(good, ",celeris_r56ctl5", "", 1),
		"missing control6":    strings.Replace(good, ",celeris_r56ctl6", "", 1),
		"changed ref":         strings.Replace(good, Rows56Ref, "main", 1),
		"changed label":       strings.Replace(good, label, "ROWS56arm64-r2", 1),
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
