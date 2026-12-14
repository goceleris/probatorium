package report

import (
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// window_edge_test.go pins the window-edge rule of sut_process_cpu_pct and
// of the mpstat means against two RECORDED columns of run 49178154629
// (REQ1583Damd64-r1): testdata/cpuedge_1583_col01.txt (a column whose
// first interval is clean) and cpuedge_1583_col02.txt (one whose first
// interval holds the closed-loop warm-up). Each file is an excerpt of the
// column's observer.sqlite and cpu.log; its header gives the window.

// cpuEdgeFixture is one recorded column: the observer rows as the
// recorded DB held them (no ts_ms column), parsed by ParseObserverDB, and
// the cpu.log excerpt, parsed by ParseMPStat.
type cpuEdgeFixture struct {
	rows    []obsTickRow
	samples []ObserverSample
	cpu     []CPUPoint
}

func loadCPUEdgeFixture(t *testing.T, name string) cpuEdgeFixture {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var fx cpuEdgeFixture
	var mpstat []string
	section := ""
	for _, line := range strings.Split(string(raw), "\n") {
		switch {
		case strings.HasPrefix(line, "#"):
		case line == "[observer]" || line == "[mpstat]":
			section = line
		case section == "[observer]" && line != "":
			f := strings.Fields(line)
			if len(f) != 4 {
				t.Fatalf("%s: bad observer row %q", name, line)
			}
			var v [4]int64
			for i := range v {
				if v[i], err = strconv.ParseInt(f[i], 10, 64); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
			}
			fx.rows = append(fx.rows, obsTickRow{ts: v[0], utime: v[1], stime: v[2], rss: v[3]})
		case section == "[mpstat]":
			mpstat = append(mpstat, line)
		}
	}
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "observer.sqlite")
	writeObserverDBTicks(t, dbPath, fx.rows)
	if fx.samples, err = ParseObserverDB(dbPath); err != nil {
		t.Fatalf("ParseObserverDB: %v", err)
	}
	cpuPath := filepath.Join(dir, "cpu.log")
	if err := os.WriteFile(cpuPath, []byte(strings.Join(mpstat, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if _, fx.cpu, ok, err = ParseMPStat(cpuPath); err != nil || !ok {
		t.Fatalf("ParseMPStat: ok=%v err=%v", ok, err)
	}
	return fx
}

// processCPUPctBeforeFix is the computation as it was before the fix, kept
// as the reference the recorded windows are measured against: the first
// and last tick-bearing rows of the slice floor(start)..floor(end), over
// the difference of their whole-second stamps.
func processCPUPctBeforeFix(obs []ObserverSample) (float64, bool) {
	var first, last *ObserverSample
	for i := range obs {
		if !obs[i].CPUTicksOK {
			continue
		}
		if first == nil {
			first = &obs[i]
		}
		last = &obs[i]
	}
	if first == nil || last == first {
		return 0, false
	}
	wall := last.TSUnix - first.TSUnix
	ticks := last.CPUTicks - first.CPUTicks
	if wall <= 0 || ticks < 0 {
		return 0, false
	}
	return float64(ticks) / userHZ / float64(wall) * 100, true
}

func sliceSeconds(obs []ObserverSample, s0, s1 int64) []ObserverSample {
	var out []ObserverSample
	for _, o := range obs {
		if o.TSUnix >= s0 && o.TSUnix <= s1 {
			out = append(out, o)
		}
	}
	return out
}

// TestProcessCPUPctRecordedWindowEdge replays two recorded check-row
// columns of run 49178154629 through the old and the new computation.
func TestProcessCPUPctRecordedWindowEdge(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, file, start, end string
		// reported / reportedMean / reportedSoft are what the harness wrote
		// to raw/msa2-server.json before the fix (summary.sut_process_cpu_pct,
		// mean_cpu_pct, mean_soft_pct).
		reported, reportedMean, reportedSoft float64
		// firstDelta is the first interval of the old slice (ticks of
		// second floor(start)+1 minus second floor(start)); steady is
		// the ticks per second in the rest of the window.
		firstDelta int64
		// wantTicks over wantWall seconds is the new computation by hand:
		// observer rows floor(start)+1 .. floor(end)-1.
		wantTicks int64
		wantWall  float64
		// wantMean / wantSoft are the mpstat means over rows
		// floor(start)+2 .. floor(end)-1 (33 rows).
		wantMean, wantSoft, wantIOWait float64
		// opus is the trimmed value of the host-state read (first row
		// dropped only) and opusTol the distance the new value may have.
		opus, opusTol float64
	}{
		{
			name: "col01 w1-ep-main (fast)", file: "cpuedge_1583_col01.txt",
			start: "2026-12-13T23:28:10.126236846Z", end: "2026-12-13T23:28:45.187680397Z",
			reported: 54.114285714285714, reportedMean: 5.546111111111111, reportedSoft: 2.099166666666666,
			firstDelta: 55,
			wantTicks:  1793, wantWall: 33,
			wantMean: 2.973333, wantSoft: 1.134242, wantIOWait: 0,
			// The host-state read kept row floor(end), whose interval is 46
			// ticks: the load stopped inside it (window end .188 s, row read
			// after). Dropping it is the end-edge half of the fix, so the
			// new value sits 0.23 above 54.1.
			opus: 54.1, opusTol: 0.3,
		},
		{
			name: "col02 w1-ep-p1583 (slow)", file: "cpuedge_1583_col02.txt",
			start: "2026-12-13T23:29:52.538403395Z", end: "2026-12-13T23:30:27.5877743Z",
			reported: 72.97142857142856, reportedMean: 4.714444444444441, reportedSoft: 1.7719444444444443,
			firstDelta: 731,
			wantTicks:  1769, wantWall: 33,
			wantMean: 2.897273, wantSoft: 1.107576, wantIOWait: 0.001818,
			opus: 53.6, opusTol: 0.2,
		},
	}
	got := make([]float64, len(cases))
	for i, tc := range cases {
		start, end := utc(t, tc.start), utc(t, tc.end)
		fx := loadCPUEdgeFixture(t, tc.file)
		fs, fe := start.Unix(), end.Unix()

		// (a) The old computation reproduces the reported value.
		old := sliceSeconds(fx.samples, fs, fe)
		if len(old) != 36 {
			t.Fatalf("%s: %d rows in floor(start)..floor(end), want the recorded 36", tc.name, len(old))
		}
		oldPct, ok := processCPUPctBeforeFix(old)
		if !ok || abs(oldPct-tc.reported) > 1e-9 {
			t.Fatalf("%s: old computation %v (ok=%v), want the reported %v", tc.name, oldPct, ok, tc.reported)
		}
		if d := old[1].CPUTicks - old[0].CPUTicks; d != tc.firstDelta {
			t.Fatalf("%s: first interval %d ticks, want %d", tc.name, d, tc.firstDelta)
		}
		// Every interval but the first and the last is the steady 50 to 57.
		for j := 2; j < len(old)-1; j++ {
			if d := old[j].CPUTicks - old[j-1].CPUTicks; d < 50 || d > 57 {
				t.Fatalf("%s: interval into row %d is %d ticks, want 50..57", tc.name, old[j].TSUnix, d)
			}
		}

		// (b) The new computation, by hand and through WindowResources.
		want := float64(tc.wantTicks) / userHZ / tc.wantWall * 100
		if pct, ok := processCPUPct(old, start, end); !ok || abs(pct-want) > 1e-9 {
			t.Errorf("%s: processCPUPct=%v ok=%v, want %v", tc.name, pct, ok, want)
		}
		res, st := WindowResources(fx.samples, fx.cpu, start, end)
		if st != WindowOK || res == nil {
			t.Fatalf("%s: status=%q", tc.name, st)
		}
		assertF(t, tc.name+" sut_process_cpu_pct", res.Summary.SUTProcessCPUPct, want)
		got[i] = want
		if abs(want-tc.opus) > tc.opusTol {
			t.Errorf("%s: new %v is %v from the host-state read's %v, want within %v", tc.name, want, abs(want-tc.opus), tc.opus, tc.opusTol)
		}

		// (c) The mpstat slice: the old rows give the reported means, the
		// interior rows do not carry the warm-up row.
		var busy, soft float64
		n := 0
		for _, c := range fx.cpu {
			if c.TSUnix >= fs && c.TSUnix <= fe {
				busy += c.CPUPct
				soft += c.SoftPct
				n++
			}
		}
		if n != 36 || abs(busy/36-tc.reportedMean) > 1e-9 || abs(soft/36-tc.reportedSoft) > 1e-9 {
			t.Fatalf("%s: old mpstat rows n=%d busy=%v soft=%v, want 36 / %v / %v", tc.name, n, busy/36, soft/36, tc.reportedMean, tc.reportedSoft)
		}
		if res.Window == nil || res.Window.CPUSamples != 33 || res.Window.ObserverSamples != 36 {
			t.Fatalf("%s: window=%+v want 33 cpu / 36 observer samples", tc.name, res.Window)
		}
		if res.Summary.MeanCPUPct == nil || abs(*res.Summary.MeanCPUPct-tc.wantMean) > 1e-5 {
			t.Errorf("%s: mean_cpu_pct=%v want %v", tc.name, res.Summary.MeanCPUPct, tc.wantMean)
		}
		if res.Summary.MeanSoftPct == nil || abs(*res.Summary.MeanSoftPct-tc.wantSoft) > 1e-5 {
			t.Errorf("%s: mean_soft_pct=%v want %v", tc.name, res.Summary.MeanSoftPct, tc.wantSoft)
		}
		if res.Summary.MeanIOWaitPct == nil || abs(*res.Summary.MeanIOWaitPct-tc.wantIOWait) > 1e-5 {
			t.Errorf("%s: mean_iowait_pct=%v want %v", tc.name, res.Summary.MeanIOWaitPct, tc.wantIOWait)
		}
		// The series stays joined positionally: point i carries the mpstat
		// row of the same second as observer row i, edge rows included.
		cpuAt := map[int64]float64{}
		for _, c := range fx.cpu {
			cpuAt[c.TSUnix] = c.CPUPct
		}
		if len(res.Series) != 36 {
			t.Fatalf("%s: %d series points, want 36", tc.name, len(res.Series))
		}
		for _, p := range res.Series {
			if p.CPUPct == nil || *p.CPUPct != cpuAt[p.TSUnix] {
				t.Fatalf("%s: series point at %d carries cpu %v, want the row of that second %v", tc.name, p.TSUnix, p.CPUPct, cpuAt[p.TSUnix])
			}
		}
		// The RSS peak is not a difference of two edge rows and stays the
		// maximum over every row of the window.
		var peak int64
		for _, o := range old {
			peak = max(peak, o.RSSBytes)
		}
		if res.Summary.PeakRSSBytes == nil || *res.Summary.PeakRSSBytes != peak {
			t.Errorf("%s: peak_rss=%v want %d", tc.name, res.Summary.PeakRSSBytes, peak)
		}
	}

	// The two columns now agree: the old values were 54.1 and 73.0.
	if d := abs(got[0] - got[1]); d >= 1 {
		t.Errorf("fast %v and slow %v columns differ by %v, want under 1 point", got[0], got[1], d)
	}
}

// TestProcessCPUPctRecordedWindowWithTSMs gives the recorded rows the
// millisecond stamps their observers would have written (a constant phase
// per column, .326 s and .005 s, read off the data). The rows used are the
// same whole-second ones as without ts_ms, floor(start)+1 .. floor(end)-1;
// ts_ms only sets the elapsed time between them, so a last row read 7 ms
// late lengthens the wall to 33.007 s.
func TestProcessCPUPctRecordedWindowWithTSMs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		file, start, end string
		phaseMs          int64
		wantTicks        int64
	}{
		{"cpuedge_1583_col01.txt", "2026-12-13T23:28:10.126236846Z", "2026-12-13T23:28:45.187680397Z", 326, 1793},
		{"cpuedge_1583_col02.txt", "2026-12-13T23:29:52.538403395Z", "2026-12-13T23:30:27.5877743Z", 5, 1769},
	}
	for _, tc := range cases {
		fx := loadCPUEdgeFixture(t, tc.file)
		start, end := utc(t, tc.start), utc(t, tc.end)
		for i := range fx.samples {
			fx.samples[i].TSMs = fx.samples[i].TSUnix*1000 + tc.phaseMs
			if fx.samples[i].TSUnix == end.Unix()-1 {
				fx.samples[i].TSMs += 7
			}
		}
		res, st := WindowResources(fx.samples, fx.cpu, start, end)
		if st != WindowOK || res == nil {
			t.Fatalf("%s: status=%q", tc.file, st)
		}
		assertF(t, tc.file+" sut_process_cpu_pct", res.Summary.SUTProcessCPUPct, float64(tc.wantTicks)/userHZ/33.007*100)
	}
}

// edgeObs builds one observer row per second 0..59 of a synthetic SUT that
// burns busy ticks/s until stop (seconds since base, fractional) and idle
// ticks/s after it, read at second k + phase. The cumulative counter at a
// read is the integral of that rate, so a row read after stop holds only
// the part of its interval before it.
func edgeObs(base int64, phase, stop float64, busy, idle int64, withMs bool) []ObserverSample {
	var out []ObserverSample
	cum := int64(1000)
	for k := int64(0); k < 60; k++ {
		at := float64(k) + phase
		prev := at - 1
		if k > 0 {
			var busyPart float64
			if stop > prev {
				busyPart = min(stop, at) - prev
			}
			cum += int64(busyPart*float64(busy) + (1-busyPart)*float64(idle) + 0.5)
		}
		s := ObserverSample{TSUnix: base + k, CPUTicks: cum, CPUTicksOK: true}
		if withMs {
			s.TSMs = (base+k)*1000 + int64(phase*1000)
		}
		out = append(out, s)
	}
	return out
}

// TestProcessCPUPctSyntheticEndEdge: a saturated SUT at 1590 ticks/s whose
// load stops 0.1 s into second 45, read at phase .9, so the row stamped 45
// was read at 45.9 and its interval holds 0.2 s of load: the old slice's
// last interval reads 324 ticks and the window 2.3 % low. The window is
// rows 11..44 with and without ts_ms, and both read 1590.
func TestProcessCPUPctSyntheticEndEdge(t *testing.T) {
	t.Parallel()
	const base = 1_800_000_000
	start := time.Unix(base+10, 100_000_000) // 10.1 s
	end := time.Unix(base+45, 100_000_000)   // 45.1 s, the load stops here
	for _, withMs := range []bool{false, true} {
		obs := edgeObs(base, 0.9, 45.1, 1590, 7, withMs)
		window := sliceSeconds(obs, start.Unix(), end.Unix())
		if last := window[len(window)-1]; last.TSUnix != base+45 || last.CPUTicks-window[len(window)-2].CPUTicks != 324 {
			t.Fatalf("withMs=%v: the last interval is %d ticks, want the dead-edge 324", withMs, last.CPUTicks-window[len(window)-2].CPUTicks)
		}
		old, ok := processCPUPctBeforeFix(window)
		if !ok || old > 1560 || old < 1550 {
			t.Fatalf("withMs=%v: old computation %v, want about 1553.8 (2.3 %% low)", withMs, old)
		}
		got, ok := processCPUPct(window, start, end)
		if !ok || abs(got-1590) > 1e-9 {
			t.Errorf("withMs=%v: new computation %v ok=%v, want 1590", withMs, got, ok)
		}
	}
}

// TestProcessCPUPctWarmupEndsAfterStart: the window start is the runner's
// started_at plus the warm-up, taken before the load generator is built,
// so the measured phase begins some tens of milliseconds after it (43 to
// 59 ms on the recorded check row). Here the warm-up (1300 ticks/s) ends
// 50 ms after the start (10.5 s) and the window runs at 50 ticks/s. The
// observer reads at phase .53, so its row stamped 10 is read 30 ms AFTER
// the start and still holds warm-up in the next interval: it must not be
// used, with or without ts_ms. The phase .40 row is read before the start
// and .99 well after; every phase gives 50.
func TestProcessCPUPctWarmupEndsAfterStart(t *testing.T) {
	t.Parallel()
	const base = 1_800_000_000
	start := time.Unix(base+10, 500_000_000)
	end := time.Unix(base+45, 0)
	warmEnd := 10.55 // seconds since base: start + 50 ms
	for _, phase := range []float64{0.40, 0.53, 0.99} {
		var obs []ObserverSample
		cum := int64(1000)
		for k := int64(0); k < 60; k++ {
			at := float64(k) + phase
			if k > 0 {
				warm := 0.0
				if warmEnd > at-1 {
					warm = min(warmEnd, at) - (at - 1)
				}
				cum += int64(warm*1300 + (1-warm)*50 + 0.5)
			}
			obs = append(obs, ObserverSample{TSUnix: base + k, TSMs: (base+k)*1000 + int64(phase*1000+0.5), CPUTicks: cum, CPUTicksOK: true})
		}
		window := sliceSeconds(obs, start.Unix(), end.Unix())
		if phase == 0.53 {
			// The row read at start+30 ms exists, and taking it as the
			// first row (the ts_ms >= start rule) would read high.
			var row10, row44 ObserverSample
			for _, o := range window {
				switch o.TSUnix {
				case base + 10:
					row10 = o
				case base + 44:
					row44 = o
				}
			}
			if row10.TSMs-start.UnixMilli() != 30 {
				t.Fatalf("row 10 read at start+%d ms, want +30", row10.TSMs-start.UnixMilli())
			}
			if bad := float64(row44.CPUTicks-row10.CPUTicks) / 34; bad < 50.5 {
				t.Fatalf("control: using row 10 reads %v, want it to show the warm-up tail (over 50.5)", bad)
			}
		}
		got, ok := processCPUPct(window, start, end)
		if !ok || abs(got-50) > 1e-9 {
			t.Errorf("phase %v with ts_ms: got %v ok=%v, want 50", phase, got, ok)
		}
		for i := range window {
			window[i].TSMs = 0
		}
		if got, ok := processCPUPct(window, start, end); !ok || abs(got-50) > 1e-9 {
			t.Errorf("phase %v without ts_ms: got %v ok=%v, want 50", phase, got, ok)
		}
	}
}

// TestProcessCPUPctMixedTSMs: when only one of the two rows used carries
// ts_ms the elapsed time is the whole-second difference for both, never one
// of each.
func TestProcessCPUPctMixedTSMs(t *testing.T) {
	t.Parallel()
	const base = 1_800_000_000
	start := time.Unix(base+10, 500_000_000)
	end := time.Unix(base+45, 0)
	obs := edgeObs(base, 0.3, 1e9, 50, 50, true)
	window := sliceSeconds(obs, start.Unix(), end.Unix())
	for i := range window {
		if window[i].TSUnix == base+44 {
			window[i].TSMs = 0
		}
		if window[i].TSUnix == base+11 {
			window[i].TSMs += 500 // would make the wall 33.5 s if mixed
		}
	}
	if got, ok := processCPUPct(window, start, end); !ok || abs(got-50) > 1e-9 {
		t.Errorf("one NULL ts_ms: got %v ok=%v, want 50 from the whole-second wall", got, ok)
	}
}

// TestProcessCPUPctTooFewInteriorSeconds: fewer than three seconds between
// the first and last interior row is not a measurement.
func TestProcessCPUPctTooFewInteriorSeconds(t *testing.T) {
	t.Parallel()
	const base = 1_800_000_000
	obs := edgeObs(base, 0, 1e9, 50, 50, false)
	start := time.Unix(base+10, 500_000_000)
	// Interior rows 11..13: two seconds apart.
	if got, ok := processCPUPct(sliceSeconds(obs, base+10, base+14), start, time.Unix(base+14, 500_000_000)); ok {
		t.Errorf("2 s interior: got %v ok=true, want ok=false", got)
	}
	// Interior rows 11..14: three seconds apart.
	if got, ok := processCPUPct(sliceSeconds(obs, base+10, base+15), start, time.Unix(base+15, 500_000_000)); !ok || abs(got-50) > 1e-9 {
		t.Errorf("3 s interior: got %v ok=%v, want 50", got, ok)
	}
	// A counter that went backwards is not one process.
	obs[19].CPUTicks = obs[11].CPUTicks - 1
	if got, ok := processCPUPct(sliceSeconds(obs, base+10, base+20), start, time.Unix(base+20, 500_000_000)); ok {
		t.Errorf("backwards counter: got %v ok=true, want ok=false", got)
	}
}

// TestParseObserverDBReadsTSMs: a DB with the ts_ms column fills
// ObserverSample.TSMs (and a NULL reads as absent); a DB without it, like
// every DB recorded before the column existed, parses with TSMs 0.
func TestParseObserverDBReadsTSMs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "observer.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ddl := strings.Replace(observationsDDLTicks, "ts INTEGER PRIMARY KEY,", "ts INTEGER PRIMARY KEY,\n\tts_ms INTEGER,", 1)
	if _, err := db.Exec(ddl); err != nil {
		t.Fatalf("ddl: %v", err)
	}
	for _, r := range []struct {
		ts   int64
		tsMs any
	}{{100, 100_412}, {101, nil}} {
		if _, err := db.Exec(`INSERT INTO observations
			(ts, ts_ms, host, pid, fd_count, rss_bytes, goroutine_count, heap_inuse_bytes, gc_pause_p99_ns, accepted_conn_total, closed_conn_total, panic_count, cpu_utime_ticks, cpu_stime_ticks)
			VALUES (?, ?, 'h', 1, 0, 0, 0, 0, 0, 0, 0, 0, 5, 5)`, r.ts, r.tsMs); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	got, err := ParseObserverDB(path)
	if err != nil || len(got) != 2 {
		t.Fatalf("ParseObserverDB: n=%d err=%v", len(got), err)
	}
	if got[0].TSMs != 100_412 || got[0].TSUnix != 100 || !got[0].CPUTicksOK || got[1].TSMs != 0 {
		t.Errorf("rows: %+v", got)
	}
	// The recorded fixtures have no ts_ms column.
	fx := loadCPUEdgeFixture(t, "cpuedge_1583_col02.txt")
	for _, s := range fx.samples {
		if s.TSMs != 0 {
			t.Fatalf("row %d: TSMs=%d from a DB without the column", s.TSUnix, s.TSMs)
		}
	}
}
