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
// bench target. It holds two guards (probatorium#589): whether the data tmpfs of
// the shared Postgres fixture passed its use limit during the column (or the
// column did not start from an empty bench_writes), and whether MemAvailable of
// the host fell under its floor.
const pgGuardFile = "pg-tmpfs-guard.json"

// The prefixes name the failure in the cell's error field, so a cell a guard
// failed can be told from a cell the server failed, and the two guards apart.
const (
	pgGuardErrorPrefix    = "pg-tmpfs-guard: "
	pgMemGuardErrorPrefix = "pg-memavail-guard: "
)

type pgGuardRecord struct {
	Tripped bool   `json:"tripped"`
	Reason  string `json:"reason"`
	// FirstOverLimitUnix is the first sample past the limit and
	// LastUnderLimitUnix the last one before it; both 0 when the guard
	// tripped for the column as a whole.
	FirstOverLimitUnix int64 `json:"first_over_limit_unix"`
	LastUnderLimitUnix int64 `json:"last_under_limit_unix"`

	MemTripped bool   `json:"mem_tripped"`
	MemReason  string `json:"mem_reason"`
	// MemLowFromUnix is the last reading at or above the floor before the first
	// one under it, MemLowToUnix the first one back at or above it after the
	// last one under it. 0 means from the start, or to the end, of the column.
	MemLowFromUnix int64 `json:"mem_low_from_unix"`
	MemLowToUnix   int64 `json:"mem_low_to_unix"`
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

// isDeadSUTError reports whether a cell's error is the runner's dead-SUT verdict.
// The publish integrity gate refuses a run with such cells (mage_publish.go).
func isDeadSUTError(msg string) bool {
	return strings.HasPrefix(msg, "server-died") || strings.HasPrefix(msg, "server-down:")
}

// tmpfsHits reports whether the tmpfs guard fails this cell: a driver-pg cell
// that had not completed before the last reading still under the limit (less the
// clock margin).
func (g *pgGuardRecord) tmpfsHits(r *cellRecord) bool {
	if !g.Tripped || !strings.HasPrefix(r.Scenario, "driver-pg") {
		return false
	}
	return g.FirstOverLimitUnix <= 0 || g.LastUnderLimitUnix <= 0 || r.CompletedAt.IsZero() ||
		!r.CompletedAt.Before(time.Unix(g.LastUnderLimitUnix, 0).Add(-pgGuardClockMargin))
}

// memHits reports whether the memory guard fails this cell: any scenario, if the
// cell was running while MemAvailable was under the floor (within the clock
// margin). The server under test serves every scenario of the column.
func (g *pgGuardRecord) memHits(r *cellRecord) bool {
	if !g.MemTripped {
		return false
	}
	if g.MemLowFromUnix > 0 && !r.CompletedAt.IsZero() &&
		r.CompletedAt.Before(time.Unix(g.MemLowFromUnix, 0).Add(-pgGuardClockMargin)) {
		return false // over before the memory fell
	}
	if g.MemLowToUnix > 0 && !r.StartedAt.IsZero() &&
		r.StartedAt.After(time.Unix(g.MemLowToUnix, 0).Add(pgGuardClockMargin)) {
		return false // started after it was back
	}
	return true
}

// summary is the reasons of the guards that tripped, for the merge log.
func (g *pgGuardRecord) summary() string {
	var s []string
	if g.Tripped {
		s = append(s, pgGuardErrorPrefix+g.Reason)
	}
	if g.MemTripped {
		s = append(s, pgMemGuardErrorPrefix+g.MemReason)
	}
	return strings.Join(s, "; ")
}

// applyPGGuard fails the cells a column's guards hit: they become DNF, carry no
// measurement, and name the guard (both, when both hit) in their error. Every
// other cell is untouched. Returns how many cells it failed.
func applyPGGuard(g *pgGuardRecord, recs []cellRecord) int {
	if g == nil {
		return 0
	}
	failed := 0
	for i := range recs {
		r := &recs[i]
		var why []string
		if g.tmpfsHits(r) {
			why = append(why, pgGuardErrorPrefix+g.Reason)
		}
		if g.memHits(r) {
			why = append(why, pgMemGuardErrorPrefix+g.MemReason)
		}
		if len(why) == 0 {
			continue
		}
		msg := strings.Join(why, "; ")
		switch {
		case isDeadSUTError(r.Error):
			// A SUT the runner found dead stays a dead SUT to the publish
			// integrity gate, which counts the prefix: the runner's verdict
			// stays first, and the guard is named after it.
			msg = fmt.Sprintf("%s (also failed by the guard: %s)", r.Error, msg)
		case r.Error != "":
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
