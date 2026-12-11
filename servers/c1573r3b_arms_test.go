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

// C15R3BCheckLine checks one queue line against the plan: byte-identical to C15R3BQueueLine, and it says the first difference (cell for cell).
func C15R3BCheckLine(line string) error {
	want := C15R3BQueueLine()
	if line == want {
		return nil
	}
	f, w := strings.Split(strings.TrimRight(line, "\n"), "\t"), strings.Split(strings.TrimRight(want, "\n"), "\t")
	if len(f) != 4 || f[0] != w[0] || f[1] != w[1] || f[2] != w[2] {
		return errors.New("label, ref or workflow differ (or not four tab-separated fields)")
	}
	kv := func(s string) (map[string]string, []string) {
		m := map[string]string{}
		var order []string
		t := strings.Fields(s)
		for i := 0; i+1 < len(t); i += 2 {
			k, v, _ := strings.Cut(t[i+1], "=")
			m[k] = v
			order = append(order, k)
		}
		return m, order
	}
	a, ao := kv(f[3])
	b, bo := kv(w[3])
	if !slices.Equal(ao, bo) {
		return fmt.Errorf("fields %v, want %v", ao, bo)
	}
	for k, v := range b {
		if a[k] != v {
			if k == "cells" {
				ac, bc := strings.Split(a[k], ","), strings.Split(v, ",")
				for i := 0; i < len(ac) && i < len(bc); i++ {
					if ac[i] != bc[i] {
						return fmt.Errorf("cell %d is %q, the plan has %q", i+1, ac[i], bc[i])
					}
				}
				return fmt.Errorf("%d cells, the plan has %d", len(ac), len(bc))
			}
			return errors.New("field " + k + " differs")
		}
	}
	return errors.New("fields differ (spacing)")
}

func TestC15R3BColumns(t *testing.T) {
	plan := C15R3BPlan()
	var names []string
	cells := 0
	for _, c := range plan {
		names = append(names, c.Name)
		cells += len(c.Cells)
		r, ok := Registry[c.Name]
		if !ok || r.Framework == "celeris" || r.Engine != c.Engine+"-h1-async" || len(r.SUTEnv) != 1 || r.SUTEnv[C15ColumnEnv] != c.Name {
			t.Fatalf("%s: %v %+v", c.Name, ok, r)
		}
		a := C15R3BArm(c.Arm)
		if gb, isGo := r.Bin.(GoBinary); !isGo || gb.ModuleDir != a.Dir || r.FrameworkVersion != a.Pin || len(gb.BuildTags) != 0 {
			t.Fatalf("%s: module %v pin %s", c.Name, r.Bin, r.FrameworkVersion)
		}
		want := []string{"get-simple-512c", "post-4k"}
		if c.Engine == "iouring" {
			want = []string{"get-simple-512c"}
		}
		if !slices.Equal(c.Cells, want) {
			t.Fatalf("%s: cells %v, want %v", c.Name, c.Cells, want)
		}
		if c.Engine == "iouring" && c.Arm == "ctl2" {
			t.Fatalf("%s: ctl2 runs on io_uring", c.Name)
		}
	}
	if !sort.StringsAreSorted(names) || len(plan) != 72 || cells != 112 {
		t.Fatalf("%d columns and %d cells (sorted %v), want 72 and 112", len(plan), cells, sort.StringsAreSorted(names))
	}
	// no name of the earlier lanes is reused
	var old []string
	for _, c := range C15Columns() {
		old = append(old, c.Name)
	}
	for _, c := range C15R2Plan() {
		old = append(old, c.Name)
	}
	for _, c := range C15R3Plan() {
		old = append(old, c.Name)
	}
	for _, n := range old {
		if _, ok := Registry[n]; !ok || slices.Contains(names, n) {
			t.Fatalf("earlier column %s vanished or is reused", n)
		}
	}
}

// TestC15R3BRotation: every window holds every arm of an engine once (five on epoll, four on io_uring), the epoll block first; per engine every arm takes
// every position once or twice over the eight windows; no ordered neighbour pair inside a block more than twice; the io_uring rows are the 4-arm queue's.
func TestC15R3BRotation(t *testing.T) {
	for _, eng := range C15R3BEngines {
		arms := C15R3BEngineArms(eng)
		n := len(arms)
		pos := make([][]int, n)
		for i := range pos {
			pos[i] = make([]int, n)
		}
		pair := map[string]int{}
		for w := range C15R3BWindows {
			row := C15R3BRow(w, eng)
			seen := map[int]bool{}
			for p, ai := range row {
				if ai < 0 || ai >= n {
					t.Fatalf("window %d %s: arm index %d", w+1, eng, ai)
				}
				seen[ai] = true
				pos[ai][p]++
				if p > 0 {
					pair[arms[row[p-1]]+">"+arms[ai]]++
				}
			}
			if len(row) != n || len(seen) != n {
				t.Fatalf("window %d %s holds %d distinct arms, want %d", w+1, eng, len(seen), n)
			}
		}
		for ai, cnt := range pos {
			for p, c := range cnt {
				if c < C15R3BWindows/n || c > (C15R3BWindows+n-1)/n {
					t.Errorf("%s/%s sits in position %d %d times", eng, arms[ai], p+1, c)
				}
			}
		}
		for k, c := range pair {
			if c > 2 {
				t.Errorf("%s neighbour pair %s occurs %d times", eng, k, c)
			}
		}
	}
	for w := range C15R3BWindows {
		if C15R3BIouringRows[w] != C15R2Rows[w][1] {
			t.Errorf("window %d: io_uring row %v, the 4-arm queue has %v", w+1, C15R3BIouringRows[w], C15R2Rows[w][1])
		}
	}
	for i, c := range C15R3BPlan() {
		want := "epoll"
		if i%9 >= 5 {
			want = "iouring"
		}
		if c.Engine != want || c.Window != i/9+1 {
			t.Fatalf("%s: engine %s window %d at run position %d", c.Name, c.Engine, c.Window, i+1)
		}
	}
}

// TestC15R3BPins: the four old arms are the r1 lane's modules and pins, ctl2 is its own module at the ctl2x head; each go.mod carries its pin and go.sum has it.
func TestC15R3BPins(t *testing.T) {
	rx := regexp.MustCompile(`(?m)^\s*github.com/goceleris/celeris (v\S+)\s*$`)
	for _, arm := range C15R3BArmList {
		a := C15R3BArm(arm)
		dir := strings.TrimPrefix(a.Dir, "servers/")
		b, err := os.ReadFile(dir + "/go.mod")
		if err != nil {
			t.Fatal(err)
		}
		if m := rx.FindSubmatch(b); m == nil || string(m[1]) != a.Pin {
			t.Errorf("%s: go.mod pin %q, arms file %q", arm, m, a.Pin)
		}
		sum, err := os.ReadFile(dir + "/go.sum")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(sum), "github.com/goceleris/celeris "+a.Pin+" h1:") {
			t.Errorf("%s: go.sum has no line for %s", arm, a.Pin)
		}
		if arm != "ctl2" && a != C15Arms[arm] {
			t.Errorf("%s is not the r1 lane's module and pin", arm)
		}
	}
	if c := C15R3BArm("ctl2"); c.Dir != "servers/celeris_c15ctl2" || !strings.HasSuffix(c.Pin, "-a5aee9526960") {
		t.Errorf("ctl2 is %+v", c)
	}
	// ctl2's module is the candidate's module but for the celeris pin: the same sources
	files, err := filepath.Glob("celeris_c15cand/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no candidate sources", err)
	}
	other, _ := filepath.Glob("celeris_c15ctl2/*.go")
	if len(other) != len(files) {
		t.Fatalf("ctl2 has %d go files, the candidate %d", len(other), len(files))
	}
	for _, f := range files {
		x, err1 := os.ReadFile(f)
		y, err2 := os.ReadFile(filepath.Join("celeris_c15ctl2", filepath.Base(f)))
		if err1 != nil || err2 != nil || string(x) != string(y) {
			t.Errorf("%s differs in ctl2", filepath.Base(f))
		}
	}
}

// TestC15R3BQueueFile parses the queue's TSV (C15R3B_QUEUE_DIR; skipped when unset): byte-identical to the plan's line, cell for cell.
func TestC15R3BQueueFile(t *testing.T) {
	dir := os.Getenv("C15R3B_QUEUE_DIR")
	if dir == "" {
		t.Skip("C15R3B_QUEUE_DIR unset")
	}
	b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+C15R3BLabel+".tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := C15R3BCheckLine(string(b)); err != nil {
		t.Fatal(err)
	}
	// independent count, not through the plan
	cnt := map[string]int{}
	total := 0
	for _, f := range strings.Fields(strings.Split(strings.TrimRight(string(b), "\n"), "\t")[3]) {
		if rest, ok := strings.CutPrefix(f, "cells="); ok {
			for _, c := range strings.Split(rest, ",") {
				m := regexp.MustCompile(`^([a-z0-9-]+)/pc15r3b-\d{3}-(epoll|iouring)-(\w+)$`).FindStringSubmatch(c)
				if m == nil {
					t.Fatalf("cell %q is not <scenario>/<column>", c)
				}
				cnt[m[2]+"/"+m[3]+"/"+m[1]]++
				total++
			}
		}
	}
	want := map[string]int{}
	for _, arm := range []string{"base2", "base", "ctl", "cand", "ctl2"} {
		want["epoll/"+arm+"/get-simple-512c"] = 8
		want["epoll/"+arm+"/post-4k"] = 8
	}
	for _, arm := range []string{"base2", "base", "ctl", "cand"} {
		want["iouring/"+arm+"/get-simple-512c"] = 8
	}
	if total != 112 || len(cnt) != len(want) {
		t.Fatalf("%d cells in %d groups, want 112 in %d", total, len(cnt), len(want))
	}
	for k, v := range want {
		if cnt[k] != v {
			t.Errorf("%s: %d cells, want %d", k, cnt[k], v)
		}
	}
	if !strings.Contains(string(b), "deploy_competitors=celeris_c15base,celeris_c15base2,celeris_c15ctl,celeris_c15cand,celeris_c15ctl2 ") {
		t.Error("deploy_competitors is not the five modules")
	}
}

// TestC15R3BQueueFileNegative: the checker rejects every one of these changes.
func TestC15R3BQueueFileNegative(t *testing.T) {
	good := C15R3BQueueLine()
	if err := C15R3BCheckLine(good); err != nil {
		t.Fatal(err)
	}
	var e0, i0, c2 C15R3BCol
	for _, c := range C15R3BPlan() {
		if c.Engine == "epoll" && e0.Name == "" {
			e0 = c
		}
		if c.Engine == "iouring" && i0.Name == "" {
			i0 = c
		}
		if c.Arm == "ctl2" && c2.Name == "" {
			c2 = c
		}
	}
	bads := map[string]string{
		"swapped arm":           strings.Replace(good, "get-simple-512c/"+e0.Name, "get-simple-512c/"+strings.TrimSuffix(e0.Name, e0.Arm)+"zz", 1),
		"dropped epoll post-4k": strings.Replace(good, "post-4k/"+e0.Name+",", "", 1),
		"dropped ctl2 cell":     strings.Replace(good, "get-simple-512c/"+c2.Name+",", "", 1),
		"dropped io_uring cell": strings.Replace(good, "get-simple-512c/"+i0.Name, "", 1),
		"post-4k on io_uring":   strings.Replace(good, "get-simple-512c/"+i0.Name, "post-4k/"+i0.Name+",get-simple-512c/"+i0.Name, 1),
		"ctl2 on io_uring":      strings.Replace(good, "get-simple-512c/"+i0.Name, "get-simple-512c/pc15r3b-073-iouring-ctl2,get-simple-512c/"+i0.Name, 1),
		"missing twin module":   strings.Replace(good, "celeris_c15base2,", "", 1),
		"missing ctl2 module":   strings.Replace(good, ",celeris_c15ctl2", "", 1),
		"changed ref":           strings.Replace(good, C15R3BRef, "ab/cost1573r2-20261210", 1),
		"changed label":         strings.Replace(good, C15R3BLabel, "COST1573arm64-r2", 1),
		"extra field":           strings.Replace(good, "-f publish=false", "-f publish=false -f sampler_interval=0.05", 1),
		"amd64 target":          strings.Replace(good, "target=msr1", "target=msa2-server", 1),
		"no trailing newline":   strings.TrimRight(good, "\n"),
	}
	for name, line := range bads {
		if line == good {
			t.Fatalf("%s: the mutation changed nothing", name)
		}
		if err := C15R3BCheckLine(line); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
}
