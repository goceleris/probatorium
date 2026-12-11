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
	competitors []string
	cells       []string
	rated       []string
}

func readRevalScope(t *testing.T, file string) revalScope {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	kv := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("SCOPE line %q is not key=value", line)
		}
		kv[k] = v
	}
	for _, k := range []string{"COMPETITORS", "CELLS", "RATED_CELLS"} {
		if kv[k] == "" {
			t.Fatalf("SCOPE has no %s", k)
		}
	}
	return revalScope{
		competitors: strings.Split(kv["COMPETITORS"], ","),
		cells:       strings.Split(kv["CELLS"], ","),
		rated:       strings.Split(kv["RATED_CELLS"], ","),
	}
}

func globAny(globs []string, id string) bool {
	for _, g := range globs {
		if ok, _ := path.Match(g, id); ok {
			return true
		}
	}
	return false
}

func TestRevalScopeGate(t *testing.T) {
	file := os.Getenv("REVAL_SCOPE")
	if file == "" {
		t.Skip("REVAL_SCOPE not set")
	}
	sc := readRevalScope(t, file)
	p := budget.Full()
	cfg, err := ParseArgs([]string{"-rated", "-rated-duration", p.RatedDuration.String(), "-rated-cells", strings.Join(sc.rated, ",")}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	cols := map[string]*interleave.PlanColumn{}
	perRow := map[string]map[string]bool{}
	ratedCells := 0
	cellsN := 0
	for _, id := range realizedGrid(t) {
		scn, srv, _ := strings.Cut(id, "/")
		if !slices.Contains(sc.competitors, srv) || !globAny(sc.cells, id) {
			continue
		}
		c := cols[srv]
		if c == nil {
			c = &interleave.PlanColumn{Name: srv}
			cols[srv] = c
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
	for _, n := range sc.competitors {
		if c := cols[n]; c != nil {
			plan = append(plan, *c)
		}
	}
	t.Logf("GATE-SCOPE columns=%d cells_per_arch=%d rated_cells_per_arch=%d", len(plan), cellsN, ratedCells)
	var rows []string
	for r := range perRow {
		rows = append(rows, r)
	}
	slices.Sort(rows)
	for _, r := range rows {
		var have []string
		for _, n := range sc.competitors {
			if perRow[r][n] {
				have = append(have, n)
			}
		}
		t.Logf("GATE-ROW %-22s class=%-5s columns=%d: %s", r, scenarios.ClientLoadOf(r), len(have), strings.Join(have, " "))
	}
	if len(plan) == 0 {
		t.Fatal("no column realized")
	}
	const passes, passDur = 4, 50 * time.Second
	one := interleave.SimulateArchPlan(interleave.ArchPlan{Columns: plan}, interleave.ArchPlan{}, interleave.PlanParams{Policy: interleave.LockOff, Cooldown: 5 * time.Second})
	t.Logf("GATE-HOURS one arch alone (target=msa2-server): %.2f h", one.Makespan.Hours())
	for _, pc := range []struct {
		name   string
		policy interleave.LockPolicy
	}{
		{"A heavy lock, arm64 cells reversed", interleave.LockHeavy},
		{"B all lock, arm64 cells reversed", interleave.LockAll},
	} {
		r := interleave.SimulateArchPlan(interleave.ArchPlan{Columns: plan}, interleave.ArchPlan{Columns: plan, ReverseCells: true},
			interleave.PlanParams{Policy: pc.policy, Cooldown: 5 * time.Second})
		alone, heavy, light := r.RatedPassSharing(passes, passDur)
		hh, hl, ll := r.Overlaps()
		t.Logf("GATE-HOURS %-38s makespan %5.2f h (%.3f of one arch); rated passes alone %d, under peer light %d, under peer heavy %d; overlaps hh %d hl %d ll %d",
			pc.name, r.Makespan.Hours(), float64(r.Makespan)/float64(one.Makespan), alone, light, heavy, hh, hl, ll)
		if hh != 0 {
			t.Errorf("%s: %d heavy+heavy overlaps", pc.name, hh)
		}
		if pc.policy != interleave.LockHeavy {
			continue
		}
		pooled := [2]int{}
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
			pooled[0] += shared[0]
			pooled[1] += shared[1]
			verdict := func(n int) string {
				if n >= 3 {
					return "ok"
				}
				return "INCONCLUSIVE"
			}
			t.Logf("GATE-SHARED %-18s x86 %d of %d (%s)  arm64 %d of %d (%s)", row, shared[0], total[0], verdict(shared[0]), shared[1], total[1], verdict(shared[1]))
		}
		t.Logf("GATE-SHARED pooled over the heavy rows: x86 %d, arm64 %d (P6 needs >= 3 per arch)", pooled[0], pooled[1])
	}
}
