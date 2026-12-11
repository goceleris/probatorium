package main

import (
	"bufio"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/goceleris/probatorium/budget"
	"github.com/goceleris/probatorium/interleave"
	"github.com/goceleris/probatorium/scenarios"
	"github.com/goceleris/probatorium/servers"
)

// The overlap re-validation lane (CUT/OVERLAP-REVAL-20261211). This is the
// planner gate for the dispatch of that lane: it reads the EXACT scope of the
// dispatch (competitors, cells, rated_cells) from the one SCOPE.env file the
// queue generator also reads (REVAL_SCOPE=<path>), so the planner and the queue
// cannot drift, and it prints, per arch and per heavy row, how many cells have
// at least a quarter of their saturation window under a peer light cell (the
// "shared" cells of P6). It is skipped without REVAL_SCOPE. Lane test, not for
// merge.

type revalScope struct {
	competitors []string // nil = every column (competitors=all)
	cells       []string
	rated       []string // nil = the budget model's rated cells (the workflow's default)
	baseline    bool
}

func readRevalScope(t *testing.T, file string) revalScope {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	kv := map[string]string{}
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 1<<20), 1<<20)
	for scan.Scan() {
		line := strings.TrimSpace(scan.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("SCOPE line %q is not key=value", line)
		}
		kv[k] = v
	}
	for _, k := range []string{"COMPETITORS", "CELLS"} {
		if kv[k] == "" {
			t.Fatalf("SCOPE has no %s", k)
		}
	}
	sc := revalScope{cells: strings.Split(kv["CELLS"], ","), baseline: kv["BASELINE"] == "true"}
	if kv["COMPETITORS"] != "all" {
		sc.competitors = strings.Split(kv["COMPETITORS"], ",")
	}
	if kv["RATED_CELLS"] != "" {
		sc.rated = strings.Split(kv["RATED_CELLS"], ",")
	}
	return sc
}

// globAny is the runner's cells filter: a cell is in when some plain glob matches and no '!' glob does.
func globAny(globs []string, id string) bool {
	in := false
	for _, g := range globs {
		if neg, ok := strings.CutPrefix(g, "!"); ok {
			if m, _ := path.Match(neg, id); m {
				return false
			}
			continue
		}
		if m, _ := path.Match(g, id); m {
			in = true
		}
	}
	return in
}

func TestRevalScopeGate(t *testing.T) {
	files := os.Getenv("REVAL_SCOPE")
	if files == "" {
		t.Skip("REVAL_SCOPE not set")
	}
	for _, f := range strings.Split(files, ",") {
		t.Run(path.Base(f), func(t *testing.T) { revalScope1(t, f) })
	}
}

func revalScope1(t *testing.T, file string) {
	name := path.Base(file)
	sc := readRevalScope(t, file)
	if sc.baseline {
		t.Setenv(servers.BaselineEnvVar, "1")
	}
	p := budget.Full()
	ratedGlob := budget.RatedGlob(p)
	if sc.rated != nil {
		ratedGlob = strings.Join(sc.rated, ",")
	}
	cfg, err := ParseArgs([]string{"-rated", "-rated-duration", p.RatedDuration.String(), "-rated-cells", ratedGlob}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	cols := map[string]*interleave.PlanColumn{}
	var order []string // registry order of the columns, as the runner walks them
	perRow := map[string]map[string]bool{}
	ratedCells, cellsN := 0, 0
	for _, id := range realizedGrid(t) {
		scn, srv, _ := strings.Cut(id, "/")
		if (sc.competitors != nil && !slices.Contains(sc.competitors, srv)) || !globAny(sc.cells, id) {
			continue
		}
		c := cols[srv]
		if c == nil {
			c = &interleave.PlanColumn{Name: srv}
			cols[srv] = c
			order = append(order, srv)
		}
		d := p.Warmup + p.Duration + budget.PerCellOverhead
		var rated time.Duration
		if cfg.ratesCell(id) {
			rated = time.Duration(p.RatedPasses) * (p.Warmup + p.RatedDuration)
			d += rated
			ratedCells++
		}
		cellsN++
		if perRow[scn] == nil {
			perRow[scn] = map[string]bool{}
		}
		perRow[scn][srv] = true
		c.Cells = append(c.Cells, interleave.PlanCell{Scenario: scn, Heavy: scenarios.ClientLoadOf(scn) == scenarios.LoadHeavy, Dur: d, Rated: rated})
	}
	var plan []interleave.PlanColumn
	for _, n := range order {
		plan = append(plan, *cols[n])
	}
	if len(plan) == 0 {
		t.Fatal("no column realized")
	}
	t.Logf("GATE-SCOPE %s columns=%d cells_per_arch=%d rated_cells_per_arch=%d baseline=%v", name, len(plan), cellsN, ratedCells, sc.baseline)
	var rows []string
	for r := range perRow {
		rows = append(rows, r)
	}
	slices.Sort(rows)
	for _, r := range rows {
		if len(rows) > 12 {
			break // the real grid has ~60 rows: GATE-EXPOSURE lines carry the counts
		}
		var have []string
		for _, n := range order {
			if perRow[r][n] {
				have = append(have, n)
			}
		}
		t.Logf("GATE-ROW %s %-22s class=%-5s columns=%d: %s", name, r, scenarios.ClientLoadOf(r), len(have), strings.Join(have, " "))
	}
	one := interleave.SimulateArchPlan(interleave.ArchPlan{Columns: plan}, interleave.ArchPlan{}, interleave.PlanParams{Policy: interleave.LockOff, Cooldown: 5 * time.Second})
	t.Logf("GATE-HOURS %s one arch alone: %.2f h", name, one.Makespan.Hours())
	for _, pc := range []struct {
		label  string
		policy interleave.LockPolicy
	}{{"heavy", interleave.LockHeavy}, {"all", interleave.LockAll}} {
		r := interleave.SimulateArchPlan(interleave.ArchPlan{Columns: plan}, interleave.ArchPlan{Columns: plan, ReverseCells: true},
			interleave.PlanParams{Policy: pc.policy, Cooldown: 5 * time.Second})
		hh, hl, ll := r.Overlaps()
		t.Logf("GATE-HOURS %s policy=%s makespan %.2f h (%.3f of one arch); overlaps hh %d hl %d ll %d", name, pc.label, r.Makespan.Hours(), float64(r.Makespan)/float64(one.Makespan), hh, hl, ll)
		if hh != 0 {
			t.Errorf("%s %s: %d heavy+heavy overlaps", name, pc.label, hh)
		}
		if pc.policy != interleave.LockHeavy {
			continue
		}
		// per arch and per heavy row: the cells with at least a quarter of their saturation window under a peer light cell (P6's "shared")
		for _, row := range rows {
			if scenarios.ClientLoadOf(row) != scenarios.LoadHeavy {
				continue
			}
			var shared, total [2]int
			for side := 0; side < 2; side++ {
				for _, x := range r.Slots[side] {
					if x.Scenario != row {
						continue
					}
					total[side]++
					satEnd := x.End
					if x.RatedStart != 0 {
						satEnd = x.RatedStart
					}
					var ov time.Duration
					for _, y := range r.Slots[1-side] {
						if y.Heavy {
							continue
						}
						lo, hi := max(x.Start, y.Start), min(satEnd, y.End)
						if hi > lo {
							ov += hi - lo
						}
					}
					if ov*4 >= satEnd-x.Start {
						shared[side]++
					}
				}
			}
			t.Logf("GATE-EXPOSURE %s %-22s x86 %d of %d arm64 %d of %d", name, row, shared[0], total[0], shared[1], total[1])
		}
	}
}
