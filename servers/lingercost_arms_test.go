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

// lcCheckLine checks one queue line against the plan: byte-identical to LCQueueLine, and it says the first difference (cell for cell).
func lcCheckLine(code, arch, line string) error {
	want := LCQueueLine(code, arch)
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

func TestLCColumns(t *testing.T) {
	want := map[string]int{"ka": 24, "ch": 24, "sc": 26}
	for _, k := range LCKinds {
		plan := LCPlan(k.Code)
		var names []string
		for _, c := range plan {
			names = append(names, c.Name)
			r, ok := Registry[c.Name]
			if !ok || r.Framework != "celeris-lc-"+c.Arm || r.Engine != c.Engine || len(r.SUTEnv) != 1 || r.SUTEnv[LCColumnEnv] != c.Name {
				t.Fatalf("%s: %v %+v", c.Name, ok, r)
			}
			a := LCArms[c.Arm]
			if gb, isGo := r.Bin.(GoBinary); !isGo || gb.ModuleDir != a.Dir || r.FrameworkVersion != a.Pin || len(gb.BuildTags) != 0 {
				t.Fatalf("%s: module %v pin %s", c.Name, r.Bin, r.FrameworkVersion)
			}
			if c.Cell != k.Cell {
				t.Fatalf("%s: cell %s, want %s", c.Name, c.Cell, k.Cell)
			}
		}
		if !sort.StringsAreSorted(names) || len(plan) != want[k.Code] {
			t.Fatalf("%s: %d columns (sorted %v), want %d", k.Code, len(plan), sort.StringsAreSorted(names), want[k.Code])
		}
	}
}

// TestLCDesign: the arm of each role is what the declaration says; in every window and engine the four roles run once, in one contiguous run, base and cand
// neighbours; each role takes three distinct places over the three windows of an engine; the twin is the baseline's own module; main of the server-close
// kind runs after the windows.
func TestLCDesign(t *testing.T) {
	for _, k := range LCKinds {
		if k.RoleArm["twin"] != k.RoleArm["base"] || k.RoleArm["cand"] != "cand" {
			t.Fatalf("%s: roles %v", k.Code, k.RoleArm)
		}
		plan := LCPlan(k.Code)
		places := map[string][]int{}
		for w := 1; w <= LCWindows; w++ {
			for _, e := range LCEngines {
				var at, roles []string
				var idx []int
				for i, c := range plan {
					if c.Window == w && c.EngineShort == e[0] {
						idx = append(idx, i)
						roles = append(roles, c.Role)
						at = append(at, c.Name)
					}
				}
				sorted := slices.Clone(roles)
				slices.Sort(sorted)
				if len(idx) != 4 || idx[3]-idx[0] != 3 || fmt.Sprint(sorted) != "[base cand ctl twin]" {
					t.Fatalf("%s window %d %s: positions %v roles %v", k.Code, w, e[0], idx, roles)
				}
				if d := slices.Index(roles, "base") - slices.Index(roles, "cand"); d != 1 && d != -1 {
					t.Errorf("%s window %d %s: base and cand are not neighbours: %v", k.Code, w, e[0], roles)
				}
				for p, r := range roles {
					places[e[0]+"/"+r] = append(places[e[0]+"/"+r], p)
				}
			}
		}
		for key, p := range places {
			if len(p) != 3 || p[0] == p[1] || p[0] == p[2] || p[1] == p[2] {
				t.Errorf("%s: %s takes places %v over the windows, want three distinct", k.Code, key, p)
			}
		}
		for _, c := range plan {
			if c.Window == 0 && (c.Role != "main" || c.Seq <= 24) {
				t.Errorf("%s: tail column %+v", k.Code, c)
			}
		}
	}
	if got := fmt.Sprint(LCKindOf("sc").Tail); got != "[main]" || len(LCKindOf("ka").Tail) != 0 || len(LCKindOf("ch").Tail) != 0 {
		t.Errorf("tails %v", got)
	}
}

// TestLCPins: each module's go.mod carries its pin and 'go 1.27.5', go.sum has the pin, the five modules' sources are byte-identical, and the server mounts the
// server-close route once and adds no global middleware.
func TestLCPins(t *testing.T) {
	rx := regexp.MustCompile(`(?m)^\s*github.com/goceleris/celeris (v\S+)\s*$`)
	arms := []string{"main", "held", "cand", "ctlka", "ctlsc"}
	first := strings.TrimPrefix(LCArms["main"].Dir, "servers/")
	files, err := filepath.Glob(first + "/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no sources", err)
	}
	seen := map[string]bool{}
	for _, arm := range arms {
		a := LCArms[arm]
		dir := strings.TrimPrefix(a.Dir, "servers/")
		b, err := os.ReadFile(dir + "/go.mod")
		if err != nil {
			t.Fatal(err)
		}
		if m := rx.FindSubmatch(b); m == nil || string(m[1]) != a.Pin {
			t.Errorf("%s: go.mod pin %q, arms file %q", arm, m, a.Pin)
		}
		if !strings.Contains(string(b), "\ngo 1.27.5\n") || strings.Contains(string(b), "toolchain ") {
			t.Errorf("%s: go.mod does not say go 1.27.5 with no toolchain line", arm)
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
			t.Fatalf("%s has %d go files, main %d", arm, len(other), len(files))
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
	if err != nil || strings.Count(string(srv), "\tmountLC1698(srv)") != 1 {
		t.Error("server.go does not mount the server-close route once", err)
	}
	route, err := os.ReadFile(first + "/lc1698.go")
	if err != nil || !strings.Contains(string(route), `c.SetHeader("connection", "close")`) || !strings.Contains(string(route), `"/srvclose1698"`) {
		t.Error("lc1698.go is not the server-close route", err)
	}
	for _, f := range files {
		x, _ := os.ReadFile(f)
		if regexp.MustCompile(`\bsrv\.(Use|Pre)\(`).Match(x) {
			t.Errorf("%s adds a global middleware", f)
		}
	}
}

// TestLCQueueFiles parses the queue TSVs (LINGERCOST_QUEUE_DIR; skipped when unset): byte-identical to the plan's line, and the cells counted on their own.
func TestLCQueueFiles(t *testing.T) {
	dir := os.Getenv("LINGERCOST_QUEUE_DIR")
	if dir == "" {
		t.Skip("LINGERCOST_QUEUE_DIR unset")
	}
	var labels []string
	for _, k := range LCKinds {
		for _, a := range []string{"amd64", "arm64"} {
			labels = append(labels, k.Code+" "+a)
		}
	}
	if only := os.Getenv("LINGERCOST_QUEUES"); only != "" {
		labels = nil
		for _, l := range strings.Split(only, ",") {
			labels = append(labels, l)
		}
	}
	for _, ka := range labels {
		code, arch, _ := strings.Cut(ka, " ")
		label := LCLabel(code, arch)
		b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+label+".tsv"))
		if err != nil {
			t.Fatal(err)
		}
		if err := lcCheckLine(code, arch, string(b)); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		k := LCKindOf(code)
		cnt := map[string]int{}
		total := 0
		rx := regexp.MustCompile(`^([a-z0-9-]+)/lc` + code + `-\d{3}-(epoll|iouring)-(base|twin|cand|ctl|main)$`)
		for _, f := range strings.Fields(strings.Split(strings.TrimRight(string(b), "\n"), "\t")[3]) {
			if rest, ok := strings.CutPrefix(f, "cells="); ok {
				for _, c := range strings.Split(rest, ",") {
					m := rx.FindStringSubmatch(c)
					if m == nil || m[1] != k.Cell {
						t.Fatalf("cell %q is not %s/<column>", c, k.Cell)
					}
					cnt[m[2]+"/"+m[3]]++
					total++
				}
			}
		}
		roles := []string{"base", "twin", "cand", "ctl"}
		wantTotal := 24
		if len(k.Tail) > 0 {
			wantTotal = 26
		}
		if total != wantTotal {
			t.Fatalf("%s: %d cells, want %d", label, total, wantTotal)
		}
		for _, e := range LCEngines {
			for _, role := range roles {
				if cnt[e[0]+"/"+role] != 3 {
					t.Errorf("%s: %s/%s: %d cells, want 3", label, e[0], role, cnt[e[0]+"/"+role])
				}
			}
			if len(k.Tail) > 0 && cnt[e[0]+"/main"] != 1 {
				t.Errorf("%s: %s/main: %d cells, want 1", label, e[0], cnt[e[0]+"/main"])
			}
		}
	}
	t.Logf("%d queue files checked", len(labels))
}

// TestLCQueueNegative: the checker rejects every one of these changes.
func TestLCQueueNegative(t *testing.T) {
	for _, code := range []string{"ka", "ch", "sc"} {
		const arch = "arm64"
		good := LCQueueLine(code, arch)
		cell := LCKindOf(code).Cell
		c1 := cell + "/lc" + code + "-001-epoll-" + LCPlan(code)[0].Role
		if !strings.Contains(good, c1+",") {
			t.Fatalf("%s: first cell %s not in the line", code, c1)
		}
		bads := map[string]string{
			"swapped column":      strings.Replace(good, c1+",", cell+"/lc"+code+"-002-epoll-"+LCPlan(code)[1].Role+",", 1),
			"dropped cell":        strings.Replace(good, c1+",", "", 1),
			"missing control":     strings.Replace(good, ","+LCKindOf(code).Modules[2], "", 1),
			"changed ref":         strings.Replace(good, LCRef, "main", 1),
			"changed label":       strings.Replace(good, LCLabel(code, arch), LCLabel(code, arch)[:len(LCLabel(code, arch))-1]+"2", 1),
			"extra field":         strings.Replace(good, "-f publish=false", "-f publish=false -f sampler_interval=0.05", 1),
			"publishes":           strings.Replace(good, "-f publish=false", "-f publish=true", 1),
			"wrong target":        strings.Replace(good, "target=msr1", "target=msa2-server", 1),
			"headline profile":    strings.Replace(good, "profile=fast", "profile=headline", 1),
			"no trailing newline": strings.TrimRight(good, "\n"),
		}
		for name, line := range bads {
			if line == good {
				t.Fatalf("%s %s: the mutation changed nothing", code, name)
			}
			if err := lcCheckLine(code, arch, line); err == nil {
				t.Fatalf("%s %s: accepted", code, name)
			}
		}
	}
}
