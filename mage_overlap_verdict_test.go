//go:build mage

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goceleris/probatorium/report"
)

// The overlap verdict record (report.OverlapVerdictFile) is read by four gates:
// the workflow's setup script (bash), BenchTier's publishPolicyGate, the publish
// gate checkDataCompleteness and, in tools/mergedocs, the composer. These tests
// hold them to one table: the table of docs/ARCH-EXCLUSION-VALIDATION.md ("The
// recorded verdict and the publish gate") and one set of verdict files
// (report/testdata/overlapverdict).

// verdictFixtures returns the verdict file of every case, by name, plus "absent"
// (a path that does not exist). The value is the path to give the gates.
func verdictFixtures(t *testing.T) map[string]string {
	t.Helper()
	dir := t.TempDir()
	out := map[string]string{}
	out["fail-absent"] = filepath.Join(dir, "does-not-exist.env")
	files, err := filepath.Glob(filepath.Join("report", "testdata", "overlapverdict", "*.env"))
	if err != nil || len(files) < 30 {
		t.Fatalf("verdict fixtures: %d files, %v", len(files), err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, filepath.Base(f))
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(f)] = p
	}
	return out
}

// runSetupScript runs the workflow's "Validate dispatch inputs" script with the
// given inputs and verdict file; nil error means the dispatch is accepted.
func runSetupScript(t *testing.T, verdict string, env ...string) error {
	t.Helper()
	cmd := exec.Command("bash", "-e", "-c", validateStep(t))
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "OVERLAP_VERDICT=" + verdict}, env...)
	out, err := cmd.CombinedOutput()
	if err != nil && !strings.Contains(string(out), "::error::") {
		t.Fatalf("the setup script failed for a reason other than a refusal: %v\n%s", err, out) // a bash error is not a refusal
	}
	return err
}

// goDispatchGate is what a dispatch with these inputs does in Go: BenchTier
// resolves the policy of the target (a single-arch run has none), and only a run
// that publishes goes through publishPolicyGate. force is BENCH_PUBLISH_FORCE=1.
func goDispatchGate(t *testing.T, verdict, profile, target, policy, publish string, force bool) error {
	t.Helper()
	t.Setenv("BENCH_OVERLAP_VERDICT", verdict)
	t.Setenv("BENCH_ARCH_EXCLUSIVE", policy)
	t.Setenv("BENCH_PUBLISH_FORCE", map[bool]string{true: "1", false: ""}[force])
	pol, err := resolveArchExclusion(target)
	if err != nil {
		t.Fatal(err)
	}
	if profile == "fast" || publish == "false" { // the workflow's BENCH_PUBLISH expression
		return nil
	}
	return publishPolicyGate(pol)
}

// TestOverlapVerdictGatesAgree: the workflow's setup script and BenchTier's
// publishPolicyGate accept and refuse the same dispatches, for every verdict file
// and every policy, target, profile and publish input (no force: the workflow has
// no force input).
func TestOverlapVerdictGatesAgree(t *testing.T) {
	fx := verdictFixtures(t)
	check := func(name, verdict, profile, target, policy, publish string) {
		t.Helper()
		env := []string{"IN_PROFILE=" + profile, "IN_TARGET=" + target, "IN_ARCH=" + policy, "IN_PUBLISH=" + publish}
		wf := runSetupScript(t, verdict, env...) == nil
		gb := goDispatchGate(t, verdict, profile, target, policy, publish, false) == nil
		if wf != gb {
			t.Errorf("%s profile=%s target=%s arch_exclusive=%q publish=%q: workflow accepts=%v, Go accepts=%v", name, profile, target, policy, publish, wf, gb)
		}
	}
	// every verdict file against the one dispatch the record decides.
	for name, p := range fx {
		check(name, p, "full", "both", "heavy", "true")
		// and the Go parser's own opinion of the file is the expectation.
		want := strings.HasPrefix(name, "pass-")
		if got := goDispatchGate(t, p, "full", "both", "heavy", "true", false) == nil; got != want {
			t.Errorf("%s: Go dispatch gate accepts=%v, want %v", name, got, want)
		}
	}
	// every other cell of the table, against an absent, a passed and a failed record.
	records := map[string]string{"absent": fx["fail-absent"], "passed": fx["pass-passed.env"], "failed": fx["fail-failed.env"], "malformed": fx["fail-unknown-key.env"]}
	for rec, p := range records {
		for _, profile := range []string{"headline", "full", "fast"} {
			for _, target := range []string{"both", "msa2-server", "msr1"} {
				for _, policy := range []string{"", "all", "heavy", "off"} {
					for _, publish := range []string{"", "true", "false"} {
						check(rec, p, profile, target, policy, publish)
					}
				}
			}
		}
	}
}

// publishTableRow is one row of the table in docs/ARCH-EXCLUSION-VALIDATION.md.
type publishTableRow struct {
	name     string
	policy   string
	verdict  string // fixture name
	startAt  time.Time
	force    bool
	workflow bool // accepted by the workflow's setup job (no force input there)
	tier     bool // accepted at the start of BenchTier
	publish  bool // accepted by the publish gate for its policy
}

// TestPublishTableMatchesTheDocs runs every row of the docs table through the
// three gates of the real code: the setup script, publishPolicyGate and
// checkDataCompleteness.
func TestPublishTableMatchesTheDocs(t *testing.T) {
	fx := verdictFixtures(t)
	after := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)    // after validation_finished_at 2026-12-13T04:00:00Z
	before := time.Date(2026, 10, 21, 2, 27, 20, 0, time.UTC) // the 21 October heavy documents
	rows := []publishTableRow{
		{"all, any record", "all", "fail-absent", after, false, true, true, true},
		{"all, failed record", "all", "fail-failed.env", after, false, true, true, true},
		{"off", "off", "pass-passed.env", after, false, false, false, false},
		{"off, forced", "off", "pass-passed.env", after, true, false, true, true},
		{"heavy, passed, after", "heavy", "pass-passed.env", after, false, true, true, true},
		{"heavy, passed, after, forced", "heavy", "pass-passed.env", after, true, true, true, true},
		{"heavy, passed, document before the validation", "heavy", "pass-passed.env", before, false, true, true, false},
		{"heavy, passed, document before, forced", "heavy", "pass-passed.env", before, true, true, true, true},
		{"heavy, absent", "heavy", "fail-absent", after, false, false, false, false},
		{"heavy, absent, forced", "heavy", "fail-absent", after, true, false, true, true},
		{"heavy, failed", "heavy", "fail-failed.env", after, false, false, false, false},
		{"heavy, failed, forced", "heavy", "fail-failed.env", after, true, false, true, true},
		{"heavy, inconclusive", "heavy", "fail-inconclusive.env", after, false, false, false, false},
		{"heavy, malformed", "heavy", "fail-unknown-key.env", after, false, false, false, false},
		{"heavy, malformed, forced", "heavy", "fail-unknown-key.env", after, true, false, true, true},
	}
	for _, r := range rows {
		verdict := fx[r.verdict]
		// workflow setup job: publishes, target=both.
		if got := runSetupScript(t, verdict, "IN_PROFILE=full", "IN_TARGET=both", "IN_ARCH="+r.policy, "IN_PUBLISH=true") == nil; got != r.workflow {
			t.Errorf("%s: workflow accepts=%v, want %v", r.name, got, r.workflow)
		}
		// BenchTier start.
		if got := goDispatchGate(t, verdict, "full", "both", r.policy, "true", r.force) == nil; got != r.tier {
			t.Errorf("%s: BenchTier start accepts=%v, want %v", r.name, got, r.tier)
		}
		// publish gate on a document of that policy.
		dir := t.TempDir()
		writeArchRun(t, dir, 160)
		mergeBoth(t, dir, r.policy)
		doc := readDoc(t, filepath.Join(dir, "results-amd64.json"))
		doc.BenchmarkConfig.StartedAt = r.startAt
		doc.BenchmarkConfig.FinishedAt = r.startAt.Add(time.Hour)
		t.Setenv("BENCH_OVERLAP_VERDICT", verdict)
		t.Setenv("BENCH_PUBLISH_FORCE", map[bool]string{true: "1", false: ""}[r.force])
		err := checkDataCompleteness(&doc)
		// what refuses a document of this policy: heavy by the verdict gate, off
		// by the overlap check (Problem), all by neither.
		marker := map[string]string{"heavy": "client-lock policy heavy", "off": "arch exclusion policy is off", "all": "\x00"}[r.policy]
		refused := err != nil && strings.Contains(err.Error(), marker)
		if refused == r.publish {
			t.Errorf("%s: publish gate refused=%v, want accepted=%v (err %v)", r.name, refused, r.publish, err)
		}
	}
}

// TestPublishGateReadsTheVerdictOnlyForHeavy: policy all and policy off
// documents never read the record (a malformed file does not change their
// result), and a single-arch dispatch is not gated at all.
func TestPublishGateReadsTheVerdictOnlyForHeavy(t *testing.T) {
	fx := verdictFixtures(t)
	t.Setenv("BENCH_OVERLAP_VERDICT", fx["fail-unknown-key.env"])
	t.Setenv("BENCH_PUBLISH_FORCE", "")
	dir := t.TempDir()
	writeArchRun(t, dir, 160)
	mergeBoth(t, dir, "all")
	doc := readDoc(t, filepath.Join(dir, "results-amd64.json"))
	if err := checkDataCompleteness(&doc); err != nil && strings.Contains(err.Error(), "client-lock policy") {
		t.Errorf("a policy all document is refused for its policy: %v", err)
	}
	if err := goDispatchGate(t, fx["fail-unknown-key.env"], "full", "msr1", "heavy", "true", false); err != nil {
		t.Errorf("a single-arch dispatch is gated on the policy: %v", err)
	}
}

// TestOverlapVerdictFilePathIsTheWorkflowsPath: the one path the Go gates read
// by default is the one the workflow's setup step names. The verdict file is
// added by the change that records a read verdict, never by the gate's own
// change; once it exists it must be well formed and say passed, so that a record
// that cannot open the gate is caught here and not by a refused publish.
func TestOverlapVerdictFilePathIsTheWorkflowsPath(t *testing.T) {
	src := readWorkflow(t, "benchmark-tier.yml")
	if !strings.Contains(src, "OVERLAP_VERDICT: "+report.OverlapVerdictFile+"\n") {
		t.Errorf("the validate step does not name %s", report.OverlapVerdictFile)
	}
	t.Setenv("BENCH_OVERLAP_VERDICT", "")
	b, err := os.ReadFile(report.OverlapVerdictFile)
	if os.IsNotExist(err) {
		if err := overlapVerdictDispatchProblem(); err != report.ErrNoOverlapVerdict {
			t.Errorf("with no file the default path must report ErrNoOverlapVerdict, got %v", err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	v, err := report.ParseOverlapVerdict(b)
	if err != nil {
		t.Fatalf("%s is committed but does not parse: %v", report.OverlapVerdictFile, err)
	}
	if err := v.Passed(); err != nil {
		t.Errorf("%s is committed and does not open the gate: %v", report.OverlapVerdictFile, err)
	}
	if err := overlapVerdictDispatchProblem(); err != nil {
		t.Errorf("the committed record does not open the dispatch gate: %v", err)
	}
}
