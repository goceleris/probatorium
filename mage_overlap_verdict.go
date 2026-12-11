//go:build mage

package main

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/goceleris/probatorium/report"
)

// The two files the overlap verdict gates read, relative to the repository root
// where mage runs. They are variables only so that tests can point the gates at
// fixtures; there is no environment knob (the workflow's setup job reads the same
// two paths, fixed in the step, and a test keeps the two equal).
var (
	overlapVerdictPath  = report.OverlapVerdictFile
	overlapCriteriaPath = report.OverlapCriteriaFile
)

// loadOverlapVerdict reads the recorded overlap validation verdict and binds it
// to the committed criteria hash: an absent verdict is report.ErrNoOverlapVerdict;
// a verdict that does not parse, a missing or malformed criteria hash file, or a
// hash that differs from the verdict's criteria_sha256 is an error. A bound
// verdict is returned whatever it says (Passed reads it).
func loadOverlapVerdict() (*report.OverlapVerdict, error) {
	b, err := os.ReadFile(overlapVerdictPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, report.ErrNoOverlapVerdict
	}
	if err != nil {
		return nil, fmt.Errorf("overlap validation verdict %s: %w", overlapVerdictPath, err)
	}
	v, err := report.ParseOverlapVerdict(b)
	if err != nil {
		return nil, fmt.Errorf("overlap validation verdict %s: %w", overlapVerdictPath, err)
	}
	cb, err := os.ReadFile(overlapCriteriaPath)
	if err != nil {
		return nil, fmt.Errorf("the verdict cannot be bound to the criteria: %s: %w", overlapCriteriaPath, err)
	}
	criteria, err := report.ParseCriteriaHash(cb)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", overlapCriteriaPath, err)
	}
	if err := v.BoundTo(criteria); err != nil {
		return nil, err
	}
	return v, nil
}

// overlapVerdictDispatchProblem is why a run of policy heavy that would publish
// is refused before the bench: nil only when the verdict is recorded as passed
// and bound to the committed criteria. It cannot say whether the verdict will
// cover the documents (they do not exist yet; the publish gate checks that with
// the document's started_at).
func overlapVerdictDispatchProblem() error {
	v, err := loadOverlapVerdict()
	if err != nil {
		return err
	}
	return v.Passed()
}

// overlapVerdictProblem is why a heavy document that started at startedAt is
// not covered by the recorded verdict: nil only when the verdict is present,
// well formed, bound to the committed criteria, passed, and the document started
// after the validation ended.
func overlapVerdictProblem(startedAt time.Time) error {
	v, err := loadOverlapVerdict()
	if err != nil {
		return err
	}
	return v.Covers(startedAt)
}
