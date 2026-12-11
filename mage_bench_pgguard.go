//go:build mage

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/goceleris/probatorium/report"
)

// pgGuardFile is the per-column record ansible/files/pg_writes.sh writes on the
// bench target: whether the data tmpfs of the shared Postgres fixture passed its
// use limit during the column, or the column did not start from an empty
// bench_writes (probatorium#589).
const pgGuardFile = "pg-tmpfs-guard.json"

// pgGuardErrorPrefix names the failure in the cell's error field, so a cell the
// guard failed can be told from a cell the server failed.
const pgGuardErrorPrefix = "pg-tmpfs-guard: "

type pgGuardRecord struct {
	Tripped bool   `json:"tripped"`
	Reason  string `json:"reason"`
	// FirstOverLimitUnix is the first sample past the limit and
	// LastUnderLimitUnix the last one before it; both 0 when the guard
	// tripped for the column as a whole.
	FirstOverLimitUnix int64 `json:"first_over_limit_unix"`
	LastUnderLimitUnix int64 `json:"last_under_limit_unix"`
}

// pgGuardClockMargin covers the clocks of the two hosts: the samples carry the
// bench target's time, a cell's completed_at the loadgen host's.
const pgGuardClockMargin = 5 * time.Second

// readPGGuard returns the guard record of one column, or nil when the column
// has none (no database fixtures, or a run from before the guard). The record
// is written on the bench target and the cells on the loadgen host, each under
// its own <stamp>-bench-<host> dir; the stamps are taken per host and can
// differ by a second, so a sibling dir of the same host is searched too. A
// record that cannot be parsed counts as tripped.
func readPGGuard(resultsDir, benchDir, host, column string) (*pgGuardRecord, error) {
	paths := []string{filepath.Join(resultsDir, benchDir, column, pgGuardFile)}
	siblings, err := filepath.Glob(filepath.Join(resultsDir, "*-bench-"+host, column, pgGuardFile))
	if err != nil {
		return nil, err
	}
	for _, p := range append(paths, siblings...) {
		data, err := os.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var g pgGuardRecord
		if err := json.Unmarshal(data, &g); err != nil {
			return &pgGuardRecord{Tripped: true, Reason: "unreadable guard record: " + err.Error()}, nil
		}
		return &g, nil
	}
	return nil, nil
}

// applyPGGuard fails the driver-pg cells of a column whose guard tripped: they
// become DNF, carry no measurement, and name the guard in their error. A cell
// that had completed before the last sample still under the limit (less the
// clock margin) keeps its result. Every other cell is untouched. Returns how
// many cells it failed.
func applyPGGuard(g *pgGuardRecord, recs []cellRecord) int {
	if g == nil || !g.Tripped {
		return 0
	}
	failed := 0
	for i := range recs {
		r := &recs[i]
		if !strings.HasPrefix(r.Scenario, "driver-pg") {
			continue
		}
		if g.FirstOverLimitUnix > 0 && g.LastUnderLimitUnix > 0 && !r.CompletedAt.IsZero() &&
			r.CompletedAt.Before(time.Unix(g.LastUnderLimitUnix, 0).Add(-pgGuardClockMargin)) {
			continue
		}
		msg := pgGuardErrorPrefix + g.Reason
		if r.Error != "" {
			msg += fmt.Sprintf(" (the runner recorded: %s)", r.Error)
		}
		r.Status = string(report.CellDNF)
		r.Error = msg
		r.Loadgen = nil
		r.RatedPasses = nil
		r.SaturationModeRPS = 0
		failed++
	}
	return failed
}
