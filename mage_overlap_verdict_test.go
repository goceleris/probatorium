//go:build mage

package main

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goceleris/probatorium/report"
)

// The overlap verdict record (report.OverlapVerdictFile, bound to the committed
// report.OverlapCriteriaFile) is read by four gates: the workflow's setup script
// (bash), BenchTier's publishPolicyGate, the publish gate checkDataCompleteness
// and, in tools/mergedocs, the composer. These tests hold them to one table: the
// table of docs/ARCH-EXCLUSION-VALIDATION.md ("The recorded verdict and the
// publish gate") and one set of verdict and criteria files
// (report/testdata/overlapverdict, report/testdata/overlapcriteria).

const fixtureCriteria = "76c14e3e28b4531b22b4e2ce34576d31eeb894f3dace9eb659078c827f6b6e21" // the hash inside the verdict fixtures

// useVerdictFiles points the Go gates at a verdict and a criteria file for the
// test (the paths are variables, not environment).
func useVerdictFiles(t *testing.T, verdict, criteria string) {
	t.Helper()
	ov, oc := overlapVerdictPath, overlapCriteriaPath
	overlapVerdictPath, overlapCriteriaPath = verdict, criteria
	t.Cleanup(func() { overlapVerdictPath, overlapCriteriaPath = ov, oc })
}

type fixtures struct {
	verdicts map[string]string // testdata name -> path; "fail-absent" is a path that does not exist
	criteria map[string]string // testdata name -> path; "ok" holds fixtureCriteria, "other" another hash, "fail-absent" does not exist
}

func writeCases(t *testing.T, dir string, glob string, into map[string]string) {
	t.Helper()
	files, err := filepath.Glob(glob)
	if err != nil || len(files) < 10 {
		t.Fatalf("%s: %d files, %v", glob, len(files), err)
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
		into[filepath.Base(f)] = p
	}
}

func verdictFixtures(t *testing.T) fixtures {
	t.Helper()
	dir := t.TempDir()
	fx := fixtures{verdicts: map[string]string{}, criteria: map[string]string{}}
	fx.verdicts["fail-absent"] = filepath.Join(dir, "does-not-exist.env")
	writeCases(t, dir, filepath.Join("report", "testdata", "overlapverdict", "*.env"), fx.verdicts)
	cdir := filepath.Join(dir, "c")
	if err := os.Mkdir(cdir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeCases(t, cdir, filepath.Join("report", "testdata", "overlapcriteria", "*.sha256"), fx.criteria)
	fx.criteria["fail-absent"] = filepath.Join(cdir, "does-not-exist.sha256")
	fx.criteria["ok"] = filepath.Join(cdir, "ok.sha256")
	fx.criteria["other"] = filepath.Join(cdir, "other.sha256")
	for p, h := range map[string]string{fx.criteria["ok"]: fixtureCriteria, fx.criteria["other"]: strings.Repeat("0", 64)} {
		if err := os.WriteFile(p, []byte(h+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return fx
}

// runSetupScript runs the workflow's "Validate dispatch inputs" script with the
// given inputs, verdict and criteria files; nil error means the dispatch is accepted.
func runSetupScript(t *testing.T, verdict, criteria string, env ...string) error {
	t.Helper()
	cmd := exec.Command("bash", "-e", "-c", validateStep(t))
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "OVERLAP_VERDICT=" + verdict, "OVERLAP_CRITERIA=" + criteria}, env...)
	out, err := cmd.CombinedOutput()
	if err != nil && !strings.Contains(string(out), "::error::") {
		t.Fatalf("the setup script failed for a reason other than a refusal: %v\n%s", err, out) // a bash error is not a refusal
	}
	return err
}

// goDispatchGate is what a dispatch with these inputs does in Go: BenchTier
// resolves the policy of the target (a single-arch run has none), and only a run
// that publishes goes through publishPolicyGate. force is BENCH_PUBLISH_FORCE=1.
func goDispatchGate(t *testing.T, verdict, criteria, profile, target, policy, publish string, force bool) error {
	t.Helper()
	useVerdictFiles(t, verdict, criteria)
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
// publishPolicyGate accept and refuse the same dispatches, for every verdict
// file, every criteria hash file and every policy, target, profile and publish
// input (no force: the workflow has no force input).
func TestOverlapVerdictGatesAgree(t *testing.T) {
	fx := verdictFixtures(t)
	check := func(name, verdict, criteria, profile, target, policy, publish string) {
		t.Helper()
		env := []string{"IN_PROFILE=" + profile, "IN_TARGET=" + target, "IN_ARCH=" + policy, "IN_PUBLISH=" + publish}
		wf := runSetupScript(t, verdict, criteria, env...) == nil
		gb := goDispatchGate(t, verdict, criteria, profile, target, policy, publish, false) == nil
		if wf != gb {
			t.Errorf("%s profile=%s target=%s arch_exclusive=%q publish=%q: workflow accepts=%v, Go accepts=%v", name, profile, target, policy, publish, wf, gb)
		}
	}
	// every verdict file against the one dispatch the record decides: it opens
	// the gate exactly when the parser says pass (bound to the matching hash).
	for name, p := range fx.verdicts {
		check(name, p, fx.criteria["ok"], "full", "both", "heavy", "true")
		want := strings.HasPrefix(name, "pass-")
		if got := goDispatchGate(t, p, fx.criteria["ok"], "full", "both", "heavy", "true", false) == nil; got != want {
			t.Errorf("%s: Go dispatch gate accepts=%v, want %v", name, got, want)
		}
	}
	// every criteria file against a passed verdict: only a well formed file with
	// the verdict's hash opens the gate. "ok" is the matching hash, "other" does
	// not match, the testdata files are well formed (pass-) or not (fail-), all
	// holding the fixture hash when they parse.
	for name, p := range fx.criteria {
		check(name, fx.verdicts["pass-passed.env"], p, "full", "both", "heavy", "true")
		want := name == "ok" || strings.HasPrefix(name, "pass-")
		if got := goDispatchGate(t, fx.verdicts["pass-passed.env"], p, "full", "both", "heavy", "true", false) == nil; got != want {
			t.Errorf("criteria %s: Go dispatch gate accepts=%v, want %v", name, got, want)
		}
	}
	// every other cell of the table, against an absent, a passed, a failed, a
	// malformed and an unbound record.
	type rec struct{ verdict, criteria string }
	records := map[string]rec{
		"absent":    {fx.verdicts["fail-absent"], fx.criteria["ok"]},
		"passed":    {fx.verdicts["pass-passed.env"], fx.criteria["ok"]},
		"failed":    {fx.verdicts["fail-failed.env"], fx.criteria["ok"]},
		"malformed": {fx.verdicts["fail-unknown-key.env"], fx.criteria["ok"]},
		"unbound":   {fx.verdicts["pass-passed.env"], fx.criteria["other"]},
	}
	for name, r := range records {
		for _, profile := range []string{"headline", "full", "fast"} {
			for _, target := range []string{"both", "msa2-server", "msr1"} {
				for _, policy := range []string{"", "all", "heavy", "off"} {
					for _, publish := range []string{"", "true", "false"} {
						check(name, r.verdict, r.criteria, profile, target, policy, publish)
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
	criteria string // fixture name ("" = ok)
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
		{"all, no record", "all", "fail-absent", "", after, false, true, true, true},
		{"all, failed record", "all", "fail-failed.env", "", after, false, true, true, true},
		{"off", "off", "pass-passed.env", "", after, false, false, false, false},
		{"off, forced", "off", "pass-passed.env", "", after, true, false, true, true},
		{"heavy, passed, after", "heavy", "pass-passed.env", "", after, false, true, true, true},
		{"heavy, passed, after, forced", "heavy", "pass-passed.env", "", after, true, true, true, true},
		{"heavy, passed, document before the validation", "heavy", "pass-passed.env", "", before, false, true, true, false},
		{"heavy, passed, document before, forced", "heavy", "pass-passed.env", "", before, true, true, true, true},
		{"heavy, absent", "heavy", "fail-absent", "", after, false, false, false, false},
		{"heavy, absent, forced", "heavy", "fail-absent", "", after, true, false, true, true},
		{"heavy, failed", "heavy", "fail-failed.env", "", after, false, false, false, false},
		{"heavy, failed, forced", "heavy", "fail-failed.env", "", after, true, false, true, true},
		{"heavy, inconclusive", "heavy", "fail-inconclusive.env", "", after, false, false, false, false},
		{"heavy, malformed", "heavy", "fail-unknown-key.env", "", after, false, false, false, false},
		{"heavy, malformed, forced", "heavy", "fail-unknown-key.env", "", after, true, false, true, true},
		{"heavy, passed but for other criteria", "heavy", "pass-passed.env", "other", after, false, false, false, false},
		{"heavy, passed but for other criteria, forced", "heavy", "pass-passed.env", "other", after, true, false, true, true},
		{"heavy, passed, no criteria hash file", "heavy", "pass-passed.env", "fail-absent", after, false, false, false, false},
		{"heavy, passed, criteria hash in upper case", "heavy", "pass-passed.env", "fail-upper-case.sha256", after, false, false, false, false},
		{"heavy, passed, criteria hash with trailing space", "heavy", "pass-passed.env", "fail-trailing-space.sha256", after, false, false, false, false},
		{"heavy, five runs", "heavy", "fail-runs-five.env", "", after, false, false, false, false},
		{"heavy, a run id twice", "heavy", "fail-runs-duplicate-id.env", "", after, false, false, false, false},
		{"heavy, a run id that is not a number", "heavy", "fail-runs-non-numeric-id.env", "", after, false, false, false, false},
	}
	for _, r := range rows {
		verdict := fx.verdicts[r.verdict]
		crit := fx.criteria["ok"]
		if r.criteria != "" {
			crit = fx.criteria[r.criteria]
		}
		// workflow setup job: publishes, target=both.
		if got := runSetupScript(t, verdict, crit, "IN_PROFILE=full", "IN_TARGET=both", "IN_ARCH="+r.policy, "IN_PUBLISH=true") == nil; got != r.workflow {
			t.Errorf("%s: workflow accepts=%v, want %v", r.name, got, r.workflow)
		}
		// BenchTier start.
		if got := goDispatchGate(t, verdict, crit, "full", "both", r.policy, "true", r.force) == nil; got != r.tier {
			t.Errorf("%s: BenchTier start accepts=%v, want %v", r.name, got, r.tier)
		}
		// publish gate on a document of that policy.
		dir := t.TempDir()
		writeArchRun(t, dir, 160)
		mergeBoth(t, dir, r.policy)
		doc := readDoc(t, filepath.Join(dir, "results-amd64.json"))
		doc.BenchmarkConfig.StartedAt = r.startAt
		doc.BenchmarkConfig.FinishedAt = r.startAt.Add(time.Hour)
		useVerdictFiles(t, verdict, crit)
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

// realAllDocument reads a document of a real run under policy all (run
// 39543338699, validation arm B of 21 Oct 2026, both arches, schema 5.22,
// arch_exclusion {policy all, checked 63/63, violations 0}), byte for byte as the
// run wrote it.
func realAllDocument(t *testing.T, arch string) report.Document {
	t.Helper()
	f, err := os.Open(filepath.Join("report", "testdata", "real-all-run39543338699-"+arch+".json.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	var d report.Document
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// TestRealAllDocumentIsJudgedLikeBefore: a real policy all document goes through
// the publish gate to a PASS (nil error), and the same PASS whatever the verdict
// files hold or lack: the record is read only for heavy.
func TestRealAllDocumentIsJudgedLikeBefore(t *testing.T) {
	t.Setenv("BENCH_PUBLISH_FORCE", "")
	fx := verdictFixtures(t)
	problems := func(verdict, crit, arch string) string {
		useVerdictFiles(t, verdict, crit)
		d := realAllDocument(t, arch)
		if ae := d.Environment.ArchExclusion; ae == nil || ae.Policy != "all" {
			t.Fatalf("%s: the fixture is not a policy all document: %+v", arch, ae)
		}
		if p := d.Environment.ArchExclusion.Problem(); p != "" {
			t.Fatalf("%s: Problem() = %q on a clean real run", arch, p)
		}
		err := checkDataCompleteness(&d)
		if err == nil {
			return ""
		}
		return err.Error()
	}
	for _, arch := range []string{"amd64", "arm64"} {
		base := problems(fx.verdicts["fail-absent"], fx.criteria["fail-absent"], arch)
		for _, c := range []struct{ verdict, crit string }{
			{fx.verdicts["pass-passed.env"], fx.criteria["ok"]},
			{fx.verdicts["pass-passed.env"], fx.criteria["other"]},
			{fx.verdicts["fail-failed.env"], fx.criteria["ok"]},
			{fx.verdicts["fail-unknown-key.env"], fx.criteria["fail-absent"]},
		} {
			if got := problems(c.verdict, c.crit, arch); got != base {
				t.Errorf("%s: the verdict files changed the judgment of a policy all document:\n before %q\n after  %q", arch, base, got)
			}
		}
		if base != "" {
			t.Errorf("%s: the real policy all document must pass the publish gate unchanged, got: %s", arch, base)
		}
		for _, banned := range []string{"client-lock policy", "arch exclusion", "verdict"} {
			if strings.Contains(base, banned) {
				t.Errorf("%s: a real policy all document is refused for %q: %s", arch, banned, base)
			}
		}
		t.Logf("%s: the publish gate's list for the real all document: %q", arch, strings.ReplaceAll(base, "\n", " | "))
	}
	// the same run's document as a heavy one would be judged differently: the
	// control that the test above can fail.
	d := realAllDocument(t, "amd64")
	d.Environment.ArchExclusion.Policy = "heavy"
	useVerdictFiles(t, fx.verdicts["fail-absent"], fx.criteria["ok"])
	if err := checkDataCompleteness(&d); err == nil || !strings.Contains(err.Error(), "client-lock policy heavy") {
		t.Errorf("control: a heavy copy of the real document must be refused without a verdict: %v", err)
	}
}

// TestPublishGateReadsTheVerdictOnlyForHeavy: policy all and policy off
// documents never read the record (a malformed file does not change their
// result), and a single-arch dispatch is not gated at all.
func TestPublishGateReadsTheVerdictOnlyForHeavy(t *testing.T) {
	fx := verdictFixtures(t)
	useVerdictFiles(t, fx.verdicts["fail-unknown-key.env"], fx.criteria["fail-absent"])
	t.Setenv("BENCH_PUBLISH_FORCE", "")
	dir := t.TempDir()
	writeArchRun(t, dir, 160)
	mergeBoth(t, dir, "all")
	doc := readDoc(t, filepath.Join(dir, "results-amd64.json"))
	if err := checkDataCompleteness(&doc); err != nil && strings.Contains(err.Error(), "client-lock policy") {
		t.Errorf("a policy all document is refused for its policy: %v", err)
	}
	if err := goDispatchGate(t, fx.verdicts["fail-unknown-key.env"], fx.criteria["fail-absent"], "full", "msr1", "heavy", "true", false); err != nil {
		t.Errorf("a single-arch dispatch is gated on the policy: %v", err)
	}
}

// TestOverlapVerdictFilePathIsTheWorkflowsPath: the paths the Go gates read are
// the ones the workflow's setup step names. The criteria hash file is committed
// (the freeze rewrites its content, never its form); the verdict file is added by
// the change that records a read verdict, never by the gate's own change, and
// once it exists it must be well formed, say passed and be bound to the criteria
// file, so that a record that cannot open the gate is caught here and not by a
// refused publish.
func TestOverlapVerdictFilePathIsTheWorkflowsPath(t *testing.T) {
	src := readWorkflow(t, "benchmark-tier.yml")
	for _, want := range []string{"OVERLAP_VERDICT: " + report.OverlapVerdictFile + "\n", "OVERLAP_CRITERIA: " + report.OverlapCriteriaFile + "\n"} {
		if !strings.Contains(src, want) {
			t.Errorf("the validate step does not name %q", strings.TrimSpace(want))
		}
	}
	if overlapVerdictPath != report.OverlapVerdictFile || overlapCriteriaPath != report.OverlapCriteriaFile {
		t.Fatalf("the gates read %s and %s by default", overlapVerdictPath, overlapCriteriaPath)
	}
	cb, err := os.ReadFile(report.OverlapCriteriaFile)
	if err != nil {
		t.Fatalf("the committed criteria hash: %v", err)
	}
	if _, err := report.ParseCriteriaHash(cb); err != nil {
		t.Fatalf("%s: %v", report.OverlapCriteriaFile, err)
	}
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
		t.Errorf("the committed record does not open the dispatch gate (is it bound to %s?): %v", report.OverlapCriteriaFile, err)
	}
}
