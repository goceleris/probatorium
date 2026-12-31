package main

import (
	"context"
	"fmt"

	"github.com/goceleris/loadgen"

	"github.com/goceleris/probatorium/scenarios"
)

// The companion population of a cell (scenarios.Companion), throwaway branch
// ab/accept-idle-gap-20261230, not for merge: a second loadgen run that starts
// with the scenario's own and has the same warmup, duration and context. Its
// numbers go to the cell JSON ("companion") and are never added to the cell's
// throughput.

// companionFile is the "companion" field of a per-cell JSON file.
type companionFile struct {
	// Connections is the companion's connection count.
	Connections int `json:"connections"`
	// Requests, Errors and RequestsPerSec are the companion loadgen's measured
	// window: GET requests, not SSE events.
	Requests       int64   `json:"requests"`
	Errors         int64   `json:"errors"`
	RequestsPerSec float64 `json:"requests_per_sec"`
	// MinRPS is the floor the cell needs the companion to reach.
	MinRPS float64 `json:"min_rps"`
	// Error is the companion's loadgen.Run error, empty when it ran.
	Error string `json:"error,omitempty"`
}

// companionRun is a running companion loadgen.
type companionRun struct {
	cf   companionFile
	done chan struct{}
}

// buildCompanionConfig is the companion's loadgen.Config: the scenario's
// CompanionWorkload with the run's duration and warmup, one worker per
// connection (as buildCellConfig maps it), and no CPU sampler (the cell's own
// loadgen samples the host).
func buildCompanionConfig(cs scenarios.Companion, baseURL string, cfg Config) loadgen.Config {
	c := cs.CompanionWorkload(baseURL)
	c.Duration = cfg.Duration
	c.Warmup = cfg.Warmup
	if c.Connections > 0 {
		c.Workers = c.Connections
	}
	if c.Workers == 0 {
		c.Workers = 64
	}
	return c
}

// startCompanion builds the companion loadgen and starts its run in the
// background; wait collects it.
func startCompanion(ctx context.Context, cs scenarios.Companion, baseURL string, cfg Config) (*companionRun, error) {
	lc := buildCompanionConfig(cs, baseURL, cfg)
	bm, err := loadgen.New(lc)
	if err != nil {
		return nil, err
	}
	r := &companionRun{
		cf:   companionFile{Connections: lc.Connections, MinRPS: cs.CompanionMinRPS()},
		done: make(chan struct{}),
	}
	go func() {
		defer close(r.done)
		res, err := bm.Run(ctx)
		if err != nil {
			r.cf.Error = err.Error()
		}
		if res != nil {
			r.cf.Requests, r.cf.Errors, r.cf.RequestsPerSec = res.Requests, res.Errors, res.RequestsPerSec
		}
	}()
	return r, nil
}

// wait blocks until the companion run has ended and returns its record.
func (r *companionRun) wait() companionFile {
	<-r.done
	return r.cf
}

// companionVerdict is the cell error a companion's record makes, or "" when the
// companion ran and reached its floor.
func companionVerdict(c companionFile) string {
	switch {
	case c.Error != "":
		return "companion: loadgen.Run: " + c.Error
	case c.RequestsPerSec < c.MinRPS:
		return fmt.Sprintf("companion: GET load measured %.0f requests/s, below its %.0f requests/s floor (errors=%d requests=%d)",
			c.RequestsPerSec, c.MinRPS, c.Errors, c.Requests)
	}
	return ""
}
