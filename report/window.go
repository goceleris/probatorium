package report

import "time"

// window.go is the per-SCENARIO slice of a bench column's resource
// sampling (schema v5.9, celeris#585).
//
// In the cluster harness a "cell" is one (run_index, competitor) column
// pass: the SUT is launched once, ONE `mpstat -P ALL 1 N` and ONE observer
// sidecar run for the whole guard window, and the single runner invocation
// drives every scenario the -cells glob matched back-to-back inside it.
// The column-wide ResourceStats (SummarizeResources over the whole log)
// therefore describes the average over every scenario the column ran plus
// the idle edges — the 27 scenarios of a celeris column all carried the
// identical mean_cpu_pct, and no per-cell CPU comparison was possible.
//
// WindowResources cuts the same raw series to one scenario's own runner
// window (its per-cell started_at + warm-up .. completed_at, both UTC)
// and summarises ONLY the samples that fell inside, adding mpstat %soft
// and the SUT process's own utime+stime CPU where the raw logs carry
// them. A window that caught no sample yields nil + WindowNoData — never
// a zero-valued summary — so an unjoinable window is loud.

// Window status values recorded next to a per-scenario slice so the
// absence of a slice is attributable at a glance.
const (
	// WindowOK: at least one sample fell in the window; the slice is set.
	WindowOK = "ok"
	// WindowNoData: the window is well-formed but no mpstat row and no
	// observer row carries a timestamp inside it. Typical causes: the
	// cpu.log has no parseable wall-clock (pre-ISO/TZ launch on a host
	// whose locale the parser does not know), the sampler died early, or
	// the SUT clock and the runner clock disagree.
	WindowNoData = "no_data"
	// WindowNoTimestamps: the scenario record carries no started_at /
	// completed_at (pre-v5.9 per-cell JSON), so no window can be formed.
	WindowNoTimestamps = "no_timestamps"
	// WindowEmpty: trimming the warm-up moved the start past the end (a
	// cell that died inside its warm-up); nothing to summarise.
	WindowEmpty = "empty_window"
	// WindowNoSidecar: the column ran without cpu.log and observer.sqlite
	// at all (no sampler), so there is nothing to slice.
	WindowNoSidecar = "no_sidecar"
)

// ScenarioWindow derives the measurement window of one scenario from the
// runner's per-cell timestamps: the warm-up is trimmed off the front
// (loadgen ramps during it and the numbers are discarded), the end is the
// cell's completed_at. Returns zero times when either input is zero.
func ScenarioWindow(startedAt, completedAt time.Time, warmup time.Duration) (start, end time.Time) {
	if startedAt.IsZero() || completedAt.IsZero() {
		return time.Time{}, time.Time{}
	}
	if warmup < 0 {
		warmup = 0
	}
	return startedAt.Add(warmup).UTC(), completedAt.UTC()
}

// WindowResources slices the column-wide raw series to [start, end]
// (inclusive, 1 s resolution) and summarises the slice. Only mpstat rows
// with a reconstructed wall-clock (CPUPoint.TSUnix != 0) can be placed,
// so a log without a parseable date contributes no CPU samples.
//
// The two CPU figures that are differences over the window (the SUT's own
// CPU, and the mpstat means) use only rows strictly inside it: a row at
// the window edge can describe the second before the start (the closed-
// loop warm-up at full speed) or after the end (the load already
// stopped); see processCPUPct and mpstatInterior.
//
// The returned status is one of the Window* constants; the stats are nil
// for every status but WindowOK.
func WindowResources(samples []ObserverSample, cpu []CPUPoint, start, end time.Time) (*ResourceStats, string) {
	if len(samples) == 0 && len(cpu) == 0 {
		return nil, WindowNoSidecar
	}
	if start.IsZero() || end.IsZero() {
		return nil, WindowNoTimestamps
	}
	if end.Before(start) {
		return nil, WindowEmpty
	}
	s0, s1 := start.Unix(), end.Unix()

	var obs []ObserverSample
	for _, o := range samples {
		if o.TSUnix >= s0 && o.TSUnix <= s1 {
			obs = append(obs, o)
		}
	}
	// cpuW is every mpstat row of the window: the series is joined
	// positionally with the observer rows, so it keeps the edge rows.
	// cpuIn is the interior subset the means are taken over.
	var cpuW, cpuIn []CPUPoint
	var busySum, softSum float64
	softN := 0
	for _, c := range cpu {
		if c.TSUnix == 0 || c.TSUnix < s0 || c.TSUnix > s1 {
			continue
		}
		cpuW = append(cpuW, c)
		if !mpstatInterior(c.TSUnix, start, end) {
			continue
		}
		cpuIn = append(cpuIn, c)
		busySum += c.CPUPct
		if c.SoftPct >= 0 {
			softSum += c.SoftPct
			softN++
		}
	}
	if len(obs) == 0 && len(cpuW) == 0 {
		return nil, WindowNoData
	}

	cpuOK := len(cpuIn) > 0
	cpuMean := 0.0
	if cpuOK {
		cpuMean = busySum / float64(len(cpuIn))
	}
	stats := SummarizeResources(obs, cpuMean, cpuOK, cpuW)
	// The iowait means come from the same interior rows as the CPU mean.
	in := SummarizeResources(nil, cpuMean, cpuOK, cpuIn)
	stats.Summary.MeanIOWaitPct = in.Summary.MeanIOWaitPct
	stats.Summary.MeanCPUExIOWaitPct = in.Summary.MeanCPUExIOWaitPct
	if softN > 0 {
		stats.Summary.MeanSoftPct = ptrF64(softSum / float64(softN))
	}
	if pct, ok := processCPUPct(obs, start, end); ok {
		stats.Summary.SUTProcessCPUPct = ptrF64(pct)
	}
	stats.Window = &ResourceWindow{
		Start:           start.UTC(),
		End:             end.UTC(),
		CPUSamples:      len(cpuIn),
		ObserverSamples: len(obs),
	}
	return &stats, WindowOK
}

// mpstatInterior reports whether the mpstat row stamped sec lies strictly
// inside [start, end]. A row is the mean over the second that ends at its
// stamp, whose sub-second phase p in [0, 1) is not recorded, so row T
// covers (T-1+p, T+p]. Row floor(start)+1 can still begin before start
// (on the recorded #1583 column 03 it read 70.9 % busy against 3 % in
// steady state) and row floor(end) can end after it, so the rows that
// are inside whatever p is run floor(start)+2 .. floor(end)-1.
func mpstatInterior(sec int64, start, end time.Time) bool {
	return sec >= start.Unix()+2 && sec <= end.Unix()-1
}

// processCPUPct derives the SUT process's CPU over the window from the
// first and last observer samples that carry cpu ticks and lie strictly
// inside it: (utime+stime delta / USER_HZ) / wall seconds × 100, i.e.
// percent of ONE core. obs holds the rows of seconds floor(start) ..
// floor(end).
//
// Strictly inside matters at both edges. The observer reads /proc once
// per second at some phase p in [0, 1) and stamps the row with the whole
// second, so the row stamped floor(start) may have been read before the
// window began: the interval from it holds the closed-loop warm-up
// (725 to 809 ticks/s against 53 to 57, +20 points of CPU over 35 s on
// the recorded #1583 check row). Likewise the row stamped floor(end) may
// have been read after the load stopped. A row stamped T is read at
// T+p, so seconds floor(start)+1 .. floor(end)-1 are inside whatever p
// is. These whole-second bounds are the only row selection, also for rows
// that carry ts_ms: the window start is the runner's started_at plus the
// warm-up, taken before the load generator is built, so the warm-up ends
// 40 to 250 ms AFTER it (measured on run 49178154629) and a row read just
// after start can still hold warm-up. ts_ms only gives the elapsed time
// between the two rows used, when BOTH carry it; otherwise the whole-second
// stamps do, for both.
//
// ok is false with fewer than three seconds between the first and last
// row used, or a tick counter that went backwards (the observer pinned a
// PID the respawn supervisor replaced, so the counter is not one process).
func processCPUPct(obs []ObserverSample, start, end time.Time) (float64, bool) {
	s0, s1 := start.Unix()+1, end.Unix()-1
	var first, last *ObserverSample
	for i := range obs {
		o := &obs[i]
		if !o.CPUTicksOK || o.TSUnix < s0 || o.TSUnix > s1 {
			continue
		}
		if first == nil {
			first = o
		}
		last = o
	}
	if first == nil || last == first {
		return 0, false
	}
	wall := float64(last.TSUnix - first.TSUnix)
	if first.TSMs > 0 && last.TSMs > 0 {
		wall = float64(last.TSMs-first.TSMs) / 1000
	}
	ticks := last.CPUTicks - first.CPUTicks
	if wall < 3 || ticks < 0 {
		return 0, false
	}
	return float64(ticks) / userHZ / wall * 100, true
}
