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

// hdr1695CheckLine checks one queue line against the plan: byte-identical to HDR1695QueueLine, and it says the first difference (cell for cell).
func hdr1695CheckLine(label, line string) error {
	want := HDR1695QueueLine(label)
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

func TestHDR1695Columns(t *testing.T) {
	plan := HDR1695Plan()
	var names []string
	cells := 0
	for _, c := range plan {
		names = append(names, c.Name)
		cells += len(c.Cells)
		r, ok := Registry[c.Name]
		if !ok || r.Framework != "celeris-h95-"+c.Arm || r.Engine != c.Engine || len(r.SUTEnv) != 1 || r.SUTEnv[HDR1695ColumnEnv] != c.Name {
			t.Fatalf("%s: %v %+v", c.Name, ok, r)
		}
		a := HDR1695Arms[c.Arm]
		if gb, isGo := r.Bin.(GoBinary); !isGo || gb.ModuleDir != a.Dir || r.FrameworkVersion != a.Pin || len(gb.BuildTags) != 0 {
			t.Fatalf("%s: module %v pin %s", c.Name, r.Bin, r.FrameworkVersion)
		}
	}
	if !sort.StringsAreSorted(names) || len(plan) != 24 || cells != 36 {
		t.Fatalf("%d columns and %d cells (sorted %v), want 24 and 36", len(plan), cells, sort.StringsAreSorted(names))
	}
}

// TestHDR1695Design: the arm of each role is what the declaration says; in every window each block has its four roles once, in one contiguous run, with
// base and cand neighbours; the twin is the baseline's own module.
func TestHDR1695Design(t *testing.T) {
	if got := fmt.Sprint(HDR1695RoleArm); got != "map[base:base cand:cand ctl:ctl twin:base]" {
		t.Fatalf("roles %v", got)
	}
	plan := HDR1695Plan()
	for w := range HDR1695Windows {
		for _, b := range HDR1695Blocks {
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

// TestHDR1695Pins: each module's go.mod carries its pin and 'go 1.27.5', go.sum has the pin, the three modules' sources are byte-identical, and the
// server mounts the header-heavy route without any middleware of the lane's own.
func TestHDR1695Pins(t *testing.T) {
	rx := regexp.MustCompile(`(?m)^\s*github.com/goceleris/celeris (v\S+)\s*$`)
	first := strings.TrimPrefix(HDR1695Arms["base"].Dir, "servers/")
	files, err := filepath.Glob(first + "/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no sources", err)
	}
	seen := map[string]bool{}
	for _, arm := range HDR1695ArmOrder {
		a := HDR1695Arms[arm]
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
	if err != nil || strings.Count(string(srv), "\tmountHDR1695(srv)") != 1 {
		t.Error("server.go does not mount the hdr1695 route once", err)
	}
	for _, f := range files {
		x, _ := os.ReadFile(f)
		if regexp.MustCompile(`\bsrv\.(Use|Pre)\(`).Match(x) {
			t.Errorf("%s adds a global middleware: get-json-h2 would no longer take the pre-encoded block", f)
		}
	}
}

// TestHDR1695QueueFiles parses the queue TSVs (HDR1695_QUEUE_DIR; skipped when unset): byte-identical to the plan's line, and the cells counted on their own.
func TestHDR1695QueueFiles(t *testing.T) {
	dir := os.Getenv("HDR1695_QUEUE_DIR")
	if dir == "" {
		t.Skip("HDR1695_QUEUE_DIR unset")
	}
	labels := []string{"HDR95amd64-r1", "HDR95arm64-r1"}
	if only := os.Getenv("HDR1695_QUEUES"); only != "" {
		labels = strings.Fields(only)
	}
	for _, label := range labels {
		b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+label+".tsv"))
		if err != nil {
			t.Fatal(err)
		}
		if err := hdr1695CheckLine(label, string(b)); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		cnt := map[string]int{}
		total := 0
		rx := regexp.MustCompile(`^([a-z0-9-]+)/pr95-\d{3}-(h1|h2)-(base|twin|cand|ctl)$`)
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
		for _, k := range []string{"h2/hdr1695-h2", "h2/get-json-h2", "h1/get-simple"} {
			for _, role := range []string{"base", "twin", "cand", "ctl"} {
				if cnt[k+"/"+role] != 3 {
					t.Errorf("%s: %s/%s: %d cells, want 3", label, k, role, cnt[k+"/"+role])
				}
			}
		}
	}
	t.Logf("%d queue files checked", len(labels))
}

// TestHDR1695QueueNegative: the checker rejects every one of these changes.
func TestHDR1695QueueNegative(t *testing.T) {
	const label = "HDR95arm64-r1"
	good := HDR1695QueueLine(label)
	if err := hdr1695CheckLine(label, good); err != nil {
		t.Fatal(err)
	}
	bads := map[string]string{
		"swapped column":      strings.Replace(good, "get-json-h2/pr95-001-h2-twin", "get-json-h2/pr95-002-h2-base", 1),
		"dropped heavy cell":  strings.Replace(good, "hdr1695-h2/pr95-001-h2-twin,", "", 1),
		"dropped simple h2":   strings.Replace(good, "get-json-h2/pr95-001-h2-twin,", "", 1),
		"dropped h1 cell":     strings.Replace(good, "get-simple/pr95-005-h1-twin,", "", 1),
		"missing control":     strings.Replace(good, ",celeris_h95ctl", "", 1),
		"changed ref":         strings.Replace(good, HDR1695Ref, "main", 1),
		"changed label":       strings.Replace(good, label, "HDR95arm64-r2", 1),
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
		if err := hdr1695CheckLine(label, line); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
}
