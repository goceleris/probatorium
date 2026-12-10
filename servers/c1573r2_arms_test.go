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

// C15R2CheckLine checks one queue line against the plan: byte-identical to C15R2QueueLine, and it says the first difference (cell for cell).
func C15R2CheckLine(line string) error {
	want := C15R2QueueLine()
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

func TestC15R2Columns(t *testing.T) {
	plan := C15R2Plan()
	var names []string
	cells := 0
	for _, c := range plan {
		names = append(names, c.Name)
		cells += len(c.Cells)
		r, ok := Registry[c.Name]
		if !ok || r.Framework == "celeris" || r.Engine != c.Engine+"-h1-async" || len(r.SUTEnv) != 1 || r.SUTEnv[C15ColumnEnv] != c.Name {
			t.Fatalf("%s: %v %+v", c.Name, ok, r)
		}
		a := C15R2Arm(c.Arm)
		if gb, isGo := r.Bin.(GoBinary); !isGo || gb.ModuleDir != a.Dir || r.FrameworkVersion != a.Pin || len(gb.BuildTags) != 0 {
			t.Fatalf("%s: module %v pin %s", c.Name, r.Bin, r.FrameworkVersion)
		}
		want := []string{"post-4k", "get-simple-512c"}
		if c.Engine == "iouring" {
			want = []string{"get-simple-512c"}
		}
		if !slices.Equal(c.Cells, want) {
			t.Fatalf("%s: cells %v, want %v", c.Name, c.Cells, want)
		}
	}
	n := len(C15R2ArmList)
	if !sort.StringsAreSorted(names) || len(plan) != C15R2Windows*2*n || cells != C15R2Windows*3*n {
		t.Fatalf("%d columns and %d cells (sorted %v), want %d and %d", len(plan), cells, sort.StringsAreSorted(names), C15R2Windows*2*n, C15R2Windows*3*n)
	}
	// no name of the r1 lane is reused
	for _, c := range C15Columns() {
		if _, clash := Registry[c.Name]; !clash {
			t.Fatalf("r1 column %s vanished", c.Name)
		}
		for _, p := range plan {
			if p.Name == c.Name {
				t.Fatalf("%s reuses an r1 column name", p.Name)
			}
		}
	}
}

// TestC15R2Rotation: every window holds every arm once per engine; per engine every arm takes every position equally often (N/arms, +-1 when it does not divide);
// no ordered neighbour pair inside a block more than twice per engine.
func TestC15R2Rotation(t *testing.T) {
	n := len(C15R2ArmList)
	pos := map[string][]int{} // engine/arm -> count per position
	pair := map[string]int{}  // engine/a>b
	for _, c := range C15R2Plan() {
		k := c.Engine + "/" + c.Arm
		if pos[k] == nil {
			pos[k] = make([]int, n)
		}
		pos[k][(c.Seq-1)%(2*n)%n]++
	}
	for w := 0; w < C15R2Windows; w++ {
		for e, eng := range C15R2Engines {
			seen := map[int]bool{}
			for p, ai := range C15R2Rows[w][e] {
				seen[ai] = true
				if p > 0 {
					pair[fmt.Sprintf("%s/%s>%s", eng, C15R2ArmList[C15R2Rows[w][e][p-1]], C15R2ArmList[ai])]++
				}
			}
			if len(seen) != n {
				t.Fatalf("window %d %s holds %d distinct arms, want %d", w+1, eng, len(seen), n)
			}
		}
	}
	lo, hi := C15R2Windows/n, (C15R2Windows+n-1)/n
	for k, cnt := range pos {
		for p, c := range cnt {
			if c < lo || c > hi || (C15R2Windows%n == 0 && c != lo) {
				t.Errorf("%s sits in position %d %d times over %d windows (want %d to %d)", k, p+1, c, C15R2Windows, lo, hi)
			}
		}
	}
	for k, c := range pair {
		if c > 2 {
			t.Errorf("neighbour pair %s occurs %d times", k, c)
		}
	}
	for _, eng := range C15R2Engines {
		for _, arm := range C15R2ArmList {
			if c := len(pos[eng+"/"+arm]); c != n {
				t.Errorf("%s/%s has %d positions", eng, arm, c)
			}
		}
	}
}

// TestC15R2Pins: the arms are the r1 lane's modules (no new module for the 4-arm queue) and each module's go.mod carries its pin.
func TestC15R2Pins(t *testing.T) {
	rx := regexp.MustCompile(`(?m)^\s*github.com/goceleris/celeris (v\S+)\s*$`)
	for _, arm := range C15R2ArmList {
		a := C15R2Arm(arm)
		b, err := os.ReadFile(strings.TrimPrefix(a.Dir, "servers/") + "/go.mod")
		if err != nil {
			t.Fatal(err)
		}
		if m := rx.FindSubmatch(b); m == nil || string(m[1]) != a.Pin {
			t.Errorf("%s: go.mod pin %q, arms file %q", arm, m, a.Pin)
		}
		if arm != "cand2" && a != C15Arms[arm] {
			t.Errorf("%s is not the r1 lane's module and pin", arm)
		}
	}
}

// TestC15R2QueueFile parses the queue's TSV (C15R2_QUEUE_DIR; skipped when unset): byte-identical to the plan's line, cell for cell.
func TestC15R2QueueFile(t *testing.T) {
	dir := os.Getenv("C15R2_QUEUE_DIR")
	if dir == "" {
		t.Skip("C15R2_QUEUE_DIR unset")
	}
	b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+C15R2Label+".tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := C15R2CheckLine(string(b)); err != nil {
		t.Fatal(err)
	}
	// independent count: every arm, engine and cell appears once per window
	cnt := map[string]int{}
	for _, f := range strings.Split(strings.Split(strings.TrimRight(string(b), "\n"), "\t")[3], " ") {
		if rest, ok := strings.CutPrefix(f, "cells="); ok {
			for _, c := range strings.Split(rest, ",") {
				m := regexp.MustCompile(`^([a-z0-9-]+)/pc15r2-\d{3}-(epoll|iouring)-(\w+)$`).FindStringSubmatch(c)
				if m == nil {
					t.Fatalf("cell %q is not <scenario>/<column>", c)
				}
				cnt[m[2]+"/"+m[3]+"/"+m[1]]++
			}
		}
	}
	for _, arm := range C15R2ArmList {
		for _, x := range []string{"epoll/post-4k", "epoll/get-simple-512c", "iouring/get-simple-512c"} {
			e, s, _ := strings.Cut(x, "/")
			if cnt[e+"/"+arm+"/"+s] != C15R2Windows {
				t.Errorf("%s %s %s: %d cells, want %d", e, arm, s, cnt[e+"/"+arm+"/"+s], C15R2Windows)
			}
		}
		if cnt["iouring/"+arm+"/post-4k"] != 0 {
			t.Errorf("io_uring %s runs post-4k", arm)
		}
	}
}

// TestC15R2QueueFileNegative: the checker rejects a swapped column, a dropped cell, post-4k on an io_uring column, a missing arm, a changed ref or label, an extra field.
func TestC15R2QueueFileNegative(t *testing.T) {
	good := C15R2QueueLine()
	if err := C15R2CheckLine(good); err != nil {
		t.Fatal(err)
	}
	plan := C15R2Plan()
	var e0, i0 C15R2Col
	for _, c := range plan {
		if c.Engine == "epoll" && e0.Name == "" {
			e0 = c
		}
		if c.Engine == "iouring" && i0.Name == "" {
			i0 = c
		}
	}
	bads := map[string]string{
		"swapped arm":           strings.Replace(good, "get-simple-512c/"+e0.Name, "get-simple-512c/"+strings.TrimSuffix(e0.Name, e0.Arm)+"zz", 1),
		"dropped epoll post-4k": strings.Replace(good, "post-4k/"+e0.Name+",", "", 1),
		"dropped cell":          strings.Replace(good, "get-simple-512c/"+i0.Name, "", 1),
		"post-4k on io_uring":   strings.Replace(good, "get-simple-512c/"+i0.Name, "post-4k/"+i0.Name+",get-simple-512c/"+i0.Name, 1),
		"missing arm":           strings.ReplaceAll(good, "celeris_c15base2,", ""),
		"changed ref":           strings.Replace(good, C15R2Ref, "ab/cost1573-20261209", 1),
		"changed label":         strings.Replace(good, C15R2Label, "COST1573arm64-r1", 1),
		"extra field":           strings.Replace(good, "-f publish=false", "-f publish=false -f sampler_interval=0.05", 1),
		"amd64 target":          strings.Replace(good, "target=msr1", "target=msa2-server", 1),
		"no trailing newline":   strings.TrimRight(good, "\n"),
	}
	for name, line := range bads {
		if line == good {
			t.Fatalf("%s: the mutation changed nothing", name)
		}
		if err := C15R2CheckLine(line); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
}
