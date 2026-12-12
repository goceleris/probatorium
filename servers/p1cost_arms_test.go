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

// p1CheckLine checks one queue line against the plan: byte-identical to P1QueueLine, and it says the first difference (cell for cell).
func p1CheckLine(q P1Queue, line string) error {
	want := P1QueueLine(q)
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

func TestP1Columns(t *testing.T) {
	qs := P1Queues()
	if len(qs) != 18 {
		t.Fatalf("%d queues, want 18", len(qs))
	}
	want := map[string]int{"carm64": 8, "camd64": 6, "rarm64": 6}
	for _, q := range qs {
		var names []string
		for _, c := range q.Cols {
			names = append(names, c.Name)
			r, ok := Registry[c.Name]
			if !ok || r.Framework != "celeris-p1-"+c.Arm || r.Engine != c.Engine || len(r.SUTEnv) != 2 || r.SUTEnv[P1ColumnEnv] != c.Name || r.SUTEnv[P1DebugStartEnv] != "1" {
				t.Fatalf("%s: %v %+v", c.Name, ok, r)
			}
			for k := range r.SUTEnv {
				if strings.Contains(k, "WORKERS") || k == "GOMAXPROCS" {
					t.Fatalf("%s: the column sets %s", c.Name, k)
				}
			}
			a := P1Arms[c.Arm]
			if gb, isGo := r.Bin.(GoBinary); !isGo || gb.ModuleDir != a.Dir || r.FrameworkVersion != a.Pin || len(gb.BuildTags) != 0 {
				t.Fatalf("%s: module %v pin %s", c.Name, r.Bin, r.FrameworkVersion)
			}
		}
		if !sort.StringsAreSorted(names) || len(q.Cols) != want[q.Kind+q.Arch] {
			t.Fatalf("%s: %d columns (sorted %v), want %d", q.Label, len(q.Cols), sort.StringsAreSorted(names), want[q.Kind+q.Arch])
		}
	}
	if len(P1Cells) != 6 || !sort.StringsAreSorted(P1Cells) {
		t.Fatalf("cells %v", P1Cells)
	}
}

// TestP1Design: in every window of every queue the roles run once, in one contiguous run, main and p1 neighbours where both are there; the twin is main's module; ctl2 is only on msr1; over the six windows each
// core role takes at least two different places; the refs queues carry main, n1581 and v1511.
func TestP1Design(t *testing.T) {
	if got := fmt.Sprint(P1RoleArm); got != "map[ctl2:ctl2 main:main n1581:n1581 p1:p1 twin:main v1511:v1511]" {
		t.Fatalf("roles %v", got)
	}
	places := map[string]map[string]map[int]bool{}
	for _, q := range P1Queues() {
		for _, pr := range P1Pairs {
			if pr.Name != q.Pair {
				continue
			}
			for _, w := range pr.Wins {
				var roles []string
				var idx []int
				for i, c := range q.Cols {
					if c.Window == w {
						roles = append(roles, c.Role)
						idx = append(idx, i)
					}
				}
				sorted := slices.Clone(roles)
				slices.Sort(sorted)
				wantRoles := "[ctl2 main p1 twin]"
				switch {
				case q.Kind == "r":
					wantRoles = "[main n1581 v1511]"
				case q.Arch == "amd64":
					wantRoles = "[main p1 twin]"
				}
				if fmt.Sprint(sorted) != wantRoles || idx[len(idx)-1]-idx[0] != len(idx)-1 {
					t.Fatalf("%s window %d: roles %v at %v", q.Label, w, roles, idx)
				}
				if q.Kind == "c" {
					if d := slices.Index(roles, "main") - slices.Index(roles, "p1"); d != 1 && d != -1 {
						t.Errorf("%s window %d: main and p1 are not neighbours: %v", q.Label, w, roles)
					}
					key := q.Arch + q.EngineShort
					if places[key] == nil {
						places[key] = map[string]map[int]bool{}
					}
					for p, r := range roles {
						if places[key][r] == nil {
							places[key][r] = map[int]bool{}
						}
						places[key][r][p] = true
					}
				}
			}
		}
	}
	for key, m := range places {
		for r, ps := range m {
			if len(ps) < 2 {
				t.Errorf("%s: %s always takes the same place", key, r)
			}
		}
	}
}

// TestP1Pins: each module's go.mod carries its pin and 'go 1.27.5', go.sum has the pin, the sources of main, p1, ctl2 and n1581 are byte-identical, v1511's are the same without the gc-option blocks and gcpercent*.go,
// the server mounts nothing of its own and sets neither Workers nor GOMAXPROCS.
func TestP1Pins(t *testing.T) {
	rx := regexp.MustCompile(`(?m)^\s*github.com/goceleris/celeris (v\S+)\s*$`)
	gc := regexp.MustCompile(`(?s)[ \t]*// gc-option:begin\n.*?[ \t]*// gc-option:end\n`)
	first := strings.TrimPrefix(P1Arms["main"].Dir, "servers/")
	files, err := filepath.Glob(first + "/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no sources", err)
	}
	seen := map[string]bool{}
	for _, arm := range []string{"main", "p1", "ctl2", "n1581", "v1511"} {
		a := P1Arms[arm]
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
		for _, f := range files {
			x, err1 := os.ReadFile(f)
			y, err2 := os.ReadFile(filepath.Join(dir, filepath.Base(f)))
			if arm == "v1511" {
				if strings.HasPrefix(filepath.Base(f), "gcpercent") {
					if err2 == nil {
						t.Errorf("v1511 carries %s", filepath.Base(f))
					}
					continue
				}
				x = gc.ReplaceAll(x, nil)
			}
			if err1 != nil || err2 != nil || string(x) != string(y) {
				t.Errorf("%s differs in %s", filepath.Base(f), arm)
			}
		}
	}
	srv, err := os.ReadFile(first + "/server.go")
	s := string(srv)
	if err != nil || strings.Count(s, "sutKnobStart(os.Getenv)") != 1 || strings.Count(s, "workersFromEnv(os.Getenv)") != 1 || strings.Count(s, "debugStartLogger(os.Getenv)") != 1 || strings.Count(s, "sutKnobAfterStart()") != 1 {
		t.Error("server.go does not carry the lane's four calls once each", err)
	}
	for _, f := range files {
		x, _ := os.ReadFile(f)
		if regexp.MustCompile(`\bsrv\.(Use|Pre)\(`).Match(x) {
			t.Errorf("%s adds a global middleware", f)
		}
		if strings.Contains(filepath.Base(f), "workers_env") {
			continue
		}
		if regexp.MustCompile(`runtime\.GOMAXPROCS\([1-9]`).Match(x) {
			t.Errorf("%s sets GOMAXPROCS", f)
		}
	}
}

// TestP1QueueFiles parses the queue TSVs (P1COST_QUEUE_DIR; skipped when unset): byte-identical to the plan's line, and the cells counted on their own.
func TestP1QueueFiles(t *testing.T) {
	dir := os.Getenv("P1COST_QUEUE_DIR")
	if dir == "" {
		t.Skip("P1COST_QUEUE_DIR unset")
	}
	only := strings.Fields(os.Getenv("P1COST_QUEUES"))
	n := 0
	rx := regexp.MustCompile(`^([a-z0-9-]+)/(p1[cr]-(?:arm64|amd64)-(?:ep|iu)-\d\d-\d{3}-w\d-(?:main|twin|p1|ctl2|n1581|v1511))$`)
	for _, q := range P1Queues() {
		if len(only) > 0 && !slices.Contains(only, q.Label) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+q.Label+".tsv"))
		if err != nil {
			t.Fatal(err)
		}
		if err := p1CheckLine(q, string(b)); err != nil {
			t.Fatalf("%s: %v", q.Label, err)
		}
		cnt := map[string]int{}
		total := 0
		for _, f := range strings.Fields(strings.Split(strings.TrimRight(string(b), "\n"), "\t")[3]) {
			if rest, ok := strings.CutPrefix(f, "cells="); ok {
				for _, c := range strings.Split(rest, ",") {
					m := rx.FindStringSubmatch(c)
					if m == nil {
						t.Fatalf("%s: cell %q is not <scenario>/<column>", q.Label, c)
					}
					cnt[m[1]]++
					total++
				}
			}
		}
		if total != 6*len(q.Cols) || len(cnt) != 6 {
			t.Fatalf("%s: %d cells over %d scenarios, want %d over 6", q.Label, total, len(cnt), 6*len(q.Cols))
		}
		for sc, k := range cnt {
			if k != len(q.Cols) {
				t.Errorf("%s: %s in %d columns, want %d", q.Label, sc, k, len(q.Cols))
			}
		}
		n++
	}
	t.Logf("%d queue files checked", n)
}

// TestP1QueueNegative: the checker rejects every one of these changes.
func TestP1QueueNegative(t *testing.T) {
	for _, q := range P1Queues() {
		if q.EngineShort != "ep" || q.Pair != "12" {
			continue
		}
		good := P1QueueLine(q)
		first := "driver-mc-get/" + q.Cols[0].Name + ","
		if !strings.Contains(good, first) {
			t.Fatalf("%s: first cell not in the line", q.Label)
		}
		bads := map[string]string{
			"swapped column":      strings.Replace(good, first, "driver-mc-get/"+q.Cols[1].Name+",", 1),
			"dropped cell":        strings.Replace(good, first, "", 1),
			"missing module":      strings.Replace(good, ","+q.Modules[strings.LastIndex(q.Modules, ",")+1:], "", 1),
			"changed ref":         strings.Replace(good, P1Ref, "main", 1),
			"changed label":       strings.Replace(good, q.Label, strings.TrimSuffix(q.Label, "1")+"2", 1),
			"extra field":         strings.Replace(good, "-f publish=false", "-f publish=false -f sampler_interval=0.05", 1),
			"publishes":           strings.Replace(good, "-f publish=false", "-f publish=true", 1),
			"wrong target":        strings.Replace(good, "target="+P1Hosts[q.Arch], "target=other", 1),
			"headline profile":    strings.Replace(good, "profile=fast", "profile=headline", 1),
			"no trailing newline": strings.TrimRight(good, "\n"),
		}
		for name, line := range bads {
			if line == good {
				t.Fatalf("%s %s: the mutation changed nothing", q.Label, name)
			}
			if err := p1CheckLine(q, line); err == nil {
				t.Fatalf("%s %s: accepted", q.Label, name)
			}
		}
	}
}
