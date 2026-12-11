package report

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// The overlap validation verdict is the record that lets a document of the
// client-lock policy heavy be published. It is a small committed file
// (docs/arch-exclusion-heavy-verdict.env in probatorium), written by a reviewed
// change after the re-validation of docs/ARCH-EXCLUSION-VALIDATION.md has been
// read against its pre-registered criteria. The file is absent until then, and
// an absent file reproduces the behaviour before this record existed: a heavy
// document is data only. Policy all, policy off and single-arch runs never read
// it.
//
// The format is the same for the three gates that read it (the workflow's
// setup job in bash, BenchTier and the publish gate in Go, the composer in
// tools/mergedocs), so it is deliberately plain: one `key=value` per line, a
// line that starts with `#` or is empty is a comment, no whitespace, no
// duplicate key, no unknown key, all four keys present.
//
//	verdict=passed                      the only value that opens the gate
//	validation_runs=123456789,123456790 run ids of the validation legs (digits, comma separated)
//	criteria_sha256=<64 lowercase hex>  sha256 of the pre-registered criteria file the verdict was read against
//	validation_finished_at=2026-12-13T04:00:00Z  UTC, when the last validation run ended
//
// Any other verdict value (failed, inconclusive, ...) is a recorded verdict
// that does not pass. validation_finished_at is the not-before of the
// documents: a heavy document that started earlier than that was produced by a
// harness the validation did not read, so it is not covered (OverlapVerdict.Covers).

// OverlapVerdictFile is where the verdict lives, relative to the repository
// root. The workflow's validate step names the same path (a test keeps the two
// equal).
const OverlapVerdictFile = "docs/arch-exclusion-heavy-verdict.env"

// OverlapVerdictPassed is the one verdict value that opens the gate.
const OverlapVerdictPassed = "passed"

// ErrNoOverlapVerdict is the error of a verdict file that does not exist.
var ErrNoOverlapVerdict = errors.New("no overlap validation verdict is recorded (" + OverlapVerdictFile + " does not exist)")

// OverlapVerdict is a parsed verdict file.
type OverlapVerdict struct {
	Verdict              string
	ValidationRuns       []string
	CriteriaSHA256       string
	ValidationFinishedAt time.Time
}

var (
	verdictLineRE = regexp.MustCompile(`^([a-z_0-9]+)=([^[:space:]]*)$`)
	verdictRunsRE = regexp.MustCompile(`^[0-9]+(,[0-9]+)*$`)
	verdictSHARE  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	verdictTimeRE = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$`)
	verdictKeys   = []string{"verdict", "validation_runs", "criteria_sha256", "validation_finished_at"}
)

// ParseOverlapVerdict reads a verdict file strictly: any line that is not a
// comment or a well-formed `key=value`, an unknown or repeated key, a missing
// key or a malformed value is an error. A well-formed file whose verdict is not
// "passed" parses (it is a recorded verdict); Passed says whether it opens the
// gate. validation_finished_at must be a real UTC time.
func ParseOverlapVerdict(b []byte) (*OverlapVerdict, error) {
	got := map[string]string{}
	for i, ln := range strings.Split(string(b), "\n") {
		if ln == "" || ln[0] == '#' {
			continue
		}
		m := verdictLineRE.FindStringSubmatch(ln)
		if m == nil {
			return nil, fmt.Errorf("verdict file line %d is not `key=value` without whitespace", i+1)
		}
		known := false
		for _, k := range verdictKeys {
			known = known || k == m[1]
		}
		if !known {
			return nil, fmt.Errorf("verdict file line %d: unknown key %q", i+1, m[1])
		}
		if _, dup := got[m[1]]; dup {
			return nil, fmt.Errorf("verdict file line %d: key %q given twice", i+1, m[1])
		}
		got[m[1]] = m[2]
	}
	for _, k := range verdictKeys {
		if _, ok := got[k]; !ok {
			return nil, fmt.Errorf("verdict file has no %s", k)
		}
	}
	if got["verdict"] == "" {
		return nil, errors.New("verdict file: verdict is empty")
	}
	if !verdictRunsRE.MatchString(got["validation_runs"]) {
		return nil, fmt.Errorf("verdict file: validation_runs %q is not comma separated run ids", got["validation_runs"])
	}
	if !verdictSHARE.MatchString(got["criteria_sha256"]) {
		return nil, fmt.Errorf("verdict file: criteria_sha256 %q is not 64 lowercase hex digits", got["criteria_sha256"])
	}
	if !verdictTimeRE.MatchString(got["validation_finished_at"]) {
		return nil, fmt.Errorf("verdict file: validation_finished_at %q is not a UTC time like 2026-12-13T04:00:00Z", got["validation_finished_at"])
	}
	at, err := time.Parse(time.RFC3339, got["validation_finished_at"])
	if err != nil {
		return nil, fmt.Errorf("verdict file: validation_finished_at: %w", err)
	}
	return &OverlapVerdict{
		Verdict:              got["verdict"],
		ValidationRuns:       strings.Split(got["validation_runs"], ","),
		CriteriaSHA256:       got["criteria_sha256"],
		ValidationFinishedAt: at,
	}, nil
}

// Passed is nil only when the recorded verdict is "passed".
func (v *OverlapVerdict) Passed() error {
	if v == nil {
		return ErrNoOverlapVerdict
	}
	if v.Verdict != OverlapVerdictPassed {
		return fmt.Errorf("the recorded overlap validation verdict is %q, not %q (validation runs %s)", v.Verdict, OverlapVerdictPassed, strings.Join(v.ValidationRuns, ","))
	}
	return nil
}

// Covers is nil when a document that started at the given time was produced
// after the validation ended. A zero start is not covered.
func (v *OverlapVerdict) Covers(startedAt time.Time) error {
	if err := v.Passed(); err != nil {
		return err
	}
	if startedAt.IsZero() || startedAt.Before(v.ValidationFinishedAt) {
		return fmt.Errorf("the document started at %s, before the overlap validation ended (%s): the verdict does not cover it",
			startedAt.UTC().Format(time.RFC3339), v.ValidationFinishedAt.Format(time.RFC3339))
	}
	return nil
}
