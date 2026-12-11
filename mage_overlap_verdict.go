//go:build mage

package main

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/goceleris/probatorium/report"
)

// loadOverlapVerdict reads the recorded overlap validation verdict
// (report.OverlapVerdictFile, relative to the repository root where mage runs;
// BENCH_OVERLAP_VERDICT names another file, for tests and a rehearsal). An
// absent file is report.ErrNoOverlapVerdict; a file that does not parse is an
// error; a well formed file is returned whatever it says (Passed reads it).
func loadOverlapVerdict() (*report.OverlapVerdict, error) {
	path := envOrDefault("BENCH_OVERLAP_VERDICT", report.OverlapVerdictFile)
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, report.ErrNoOverlapVerdict
	}
	if err != nil {
		return nil, fmt.Errorf("overlap validation verdict %s: %w", path, err)
	}
	v, err := report.ParseOverlapVerdict(b)
	if err != nil {
		return nil, fmt.Errorf("overlap validation verdict %s: %w", path, err)
	}
	return v, nil
}

// overlapVerdictDispatchProblem is why a run of policy heavy that would publish
// is refused before the bench: nil only when the verdict is recorded as passed.
// It cannot say whether the verdict will cover the documents (they do not exist
// yet; the publish gate checks that with the document's started_at).
func overlapVerdictDispatchProblem() error {
	v, err := loadOverlapVerdict()
	if err != nil {
		return err
	}
	return v.Passed()
}

// overlapVerdictProblem is why a heavy document that started at startedAt is
// not covered by the recorded verdict: nil only when the verdict is present,
// well formed, passed, and the document started after the validation ended.
func overlapVerdictProblem(startedAt time.Time) error {
	v, err := loadOverlapVerdict()
	if err != nil {
		return err
	}
	return v.Covers(startedAt)
}
