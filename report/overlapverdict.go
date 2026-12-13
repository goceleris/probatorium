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
//	validation_runs=<label>:<id>,...    the six runs of the two blocks, in the order of OverlapValidationLabels
//	criteria_sha256=<64 lowercase hex>  must equal the content of OverlapCriteriaFile
//	validation_finished_at=2026-12-13T04:00:00Z  UTC, when the last validation run ended
//
// The record is bound to the validation it claims. validation_runs names exactly
// the six runs of the lane (block 3 and block 1, arms A1, A2 and B of each), by
// the lane's own labels in the lane's order, each with a distinct numeric run
// id: a record with five runs, a repeated run, a run id that is not a number or
// the labels in another order is refused. criteria_sha256 must be the hash in
// OverlapCriteriaFile, a second committed file that the freeze fills with the
// sha256 of the lane's criteria file (CRITERIA.md) and that nothing else
// writes: a verdict read against other criteria is refused, and so is any
// verdict when that file is absent or malformed.
//
// Any other verdict value (failed, inconclusive, ...) is a recorded verdict
// that does not pass. validation_finished_at is the not-before of the
// documents: a heavy document that started earlier than that was produced by a
// harness the validation did not read, so it is not covered (OverlapVerdict.Covers).

// OverlapVerdictFile is where the verdict lives, relative to the repository
// root. The workflow's validate step names the same path (a test keeps the two
// equal).
const OverlapVerdictFile = "docs/arch-exclusion-heavy-verdict.env"

// OverlapCriteriaFile holds the sha256 of the pre-registered criteria the
// verdict has to be read against (64 lowercase hex digits and one newline,
// nothing else). It is committed with the gate and re-filled at the freeze
// whenever the criteria are re-hashed; the gate reads it, there is no constant.
const OverlapCriteriaFile = "docs/arch-exclusion-heavy-criteria.sha256"

// OverlapValidationLabels are the six runs of the re-validation (the final
// queue's labels), in the order validation_runs lists them: block 3 (leg 9a)
// arms A1, A2, B, then block 1 (leg 9b) arms A1, A2, B.
var OverlapValidationLabels = []string{
	"V160F-L09a-ovrv3-A1", "V160F-L09a-ovrv3-A2", "V160F-L09a-ovrv3-B",
	"V160F-L09b-ovrv1-A1", "V160F-L09b-ovrv1-A2", "V160F-L09b-ovrv1-B",
}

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
	verdictLineRE  = regexp.MustCompile(`^([a-z_0-9]+)=([^[:space:]]*)$`)
	verdictRunIDRE = regexp.MustCompile(`^[1-9][0-9]*$`)
	verdictSHARE   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	verdictTimeRE  = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$`)
	verdictKeys    = []string{"verdict", "validation_runs", "criteria_sha256", "validation_finished_at"}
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
	runs, err := parseValidationRuns(got["validation_runs"])
	if err != nil {
		return nil, err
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
		ValidationRuns:       runs,
		CriteriaSHA256:       got["criteria_sha256"],
		ValidationFinishedAt: at,
	}, nil
}

// parseValidationRuns reads `label:id,...`: exactly the six labels of
// OverlapValidationLabels, in that order, each with a distinct run id (digits,
// no leading zero). It returns the ids in that order.
func parseValidationRuns(v string) ([]string, error) {
	ents := strings.Split(v, ",")
	if len(ents) != len(OverlapValidationLabels) {
		return nil, fmt.Errorf("verdict file: validation_runs names %d runs, want the %d of the validation (%s)", len(ents), len(OverlapValidationLabels), strings.Join(OverlapValidationLabels, ","))
	}
	ids := make([]string, len(ents))
	seen := map[string]bool{}
	for i, e := range ents {
		label, id, ok := strings.Cut(e, ":")
		if !ok || label != OverlapValidationLabels[i] {
			return nil, fmt.Errorf("verdict file: validation_runs entry %d is %q, want %s:<run id>", i+1, e, OverlapValidationLabels[i])
		}
		if !verdictRunIDRE.MatchString(id) {
			return nil, fmt.Errorf("verdict file: validation_runs %s has run id %q, want digits without a leading zero", label, id)
		}
		if seen[id] {
			return nil, fmt.Errorf("verdict file: validation_runs names run %s twice", id)
		}
		seen[id] = true
		ids[i] = id
	}
	return ids, nil
}

var criteriaHashRE = regexp.MustCompile(`^[0-9a-f]{64}\n?$`)

// ParseCriteriaHash reads OverlapCriteriaFile: 64 lowercase hex digits and at
// most one newline, nothing else (no CR, no space, no file name, no second line,
// no upper case).
func ParseCriteriaHash(b []byte) (string, error) {
	if !criteriaHashRE.Match(b) {
		return "", errors.New("the criteria hash file is not 64 lowercase hex digits and one newline")
	}
	return strings.TrimSuffix(string(b), "\n"), nil
}

// BoundTo is nil only when the verdict was read against the criteria whose hash
// is given (the content of OverlapCriteriaFile, parsed).
func (v *OverlapVerdict) BoundTo(criteria string) error {
	if v == nil {
		return ErrNoOverlapVerdict
	}
	if v.CriteriaSHA256 != criteria {
		return fmt.Errorf("the verdict was read against criteria %s, not the committed criteria %s", v.CriteriaSHA256, criteria)
	}
	return nil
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
