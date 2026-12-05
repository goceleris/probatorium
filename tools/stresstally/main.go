// Command stresstally plans and judges the celeris stress workflow
// (.github/workflows/celeris-stress.yml), which runs celeris tests many times
// on GitHub-hosted x86 and arm64 runners, or on the bare-metal cluster
// (target cluster, .github/workflows/celeris-stress-cluster.yml), to measure
// flakes and their rates, and on the cluster pre-registered A/B timings.
//
//	stresstally plan        validate the dispatch inputs and emit the matrix
//	stresstally guard       refuse a cluster run that would cancel a pending
//	                        run of the matrix-tier-cluster group; with -idle,
//	                        refuse unless nothing holds or waits in it (the
//	                        host reboot, cluster-reboot.yml)
//	stresstally summarize   judge every case of a run from its shard logs
//	stresstally tally DIR   judge a directory of shard logs (local use)
//	stresstally compare BASE BRANCH
//	                        set two runs' per-process counts side by side,
//	                        refusing a pair that differs in more than the
//	                        celeris commit, the probatorium commit included
//	                        (local use)
//
// plan reads STRESS_EVENT, STRESS_RUN_ID, STRESS_REF, STRESS_DEFAULT_BRANCH
// (a dispatch on the default branch is refused), STRESS_PROBATORIUM_SHA (the
// run's github.sha, recorded in the plan) and the dispatch inputs from
// IN_CELERIS_REF, IN_PACKAGES, IN_RUN, IN_COUNT, IN_SHARDS, IN_ARCHES,
// IN_MEMLOCK, IN_RACE, IN_TIMEOUT, IN_EXTRA, IN_TARGET, IN_MODE and
// IN_TIMING, and writes the outputs `plan`, `matrix`, `celeris_ref`,
// `target`, `mode` and `refs` to $GITHUB_OUTPUT. The matrix is one entry per
// shard per arch on GitHub, one entry per arch (HostEntry) on the cluster.
// Inputs arrive through the environment, never through the workflow's
// expression syntax.
//
// summarize takes a cluster run's per-case commits from STRESS_CASE_SHAS
// (CASE=SHA ...): each case's shards must have tested its own commit (a
// timing's arms may differ).
//
// summarize reads the plan from STRESS_PLAN and the celeris commit every
// shard must have tested from STRESS_CELERIS_SHA, reads <case>__<arch>__<n>.log
// for every expected shard under -logs, and writes summary.md, report.json
// and tests.tsv to -out. It exits 0 only if every case came out as its plan
// expects: for a dispatch run, that the one case PASSed.
//
// The tally counts ONLY `--- PASS: `, `--- FAIL: ` and `--- SKIP: ` lines
// (subtests included). A SKIP is never a pass. A shard whose log has no
// verdict, a panic, a timeout, no trailer, or a test that ran without a
// verdict is UNPARSED, a shard with no log is MISSING, and a shard that ran
// in another shape than the one asked for is WRONG-SHAPE; each is its own
// class and fails the case. So does a test that reached a verdict on one
// arch and never on the other (arch-gap). The fail rate is per process (one
// package in one shard), with its exact interval; -count iterations share
// their process and are reported as counts only.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var code int
	switch os.Args[1] {
	case "plan":
		code = cmdPlan(os.Stdout, os.Getenv)
	case "summarize":
		code = cmdSummarize(os.Args[2:], os.Stdout, os.Getenv)
	case "guard":
		code = cmdGuard(os.Args[2:], os.Stdout)
	case "tally":
		code = cmdTally(os.Args[2:], os.Stdout)
	case "compare":
		code = cmdCompare(os.Args[2:], os.Stdout)
	default:
		usage()
	}
	os.Exit(code)
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: stresstally plan | guard -dir DIR -self RUN_ID [-idle] | summarize -logs DIR -out DIR | tally [-case NAME] DIR | compare BASE BRANCH")
	os.Exit(2)
}

// inputsFrom reads the dispatch inputs the workflow passes as IN_<NAME>. A
// dispatch reads them from the environment; the self-test cases are written
// as the same IN_* values and read through this same function.
func inputsFrom(getenv func(string) string) Inputs {
	return Inputs{
		CelerisRef: getenv("IN_CELERIS_REF"),
		Packages:   getenv("IN_PACKAGES"),
		Run:        getenv("IN_RUN"),
		Count:      getenv("IN_COUNT"),
		Shards:     getenv("IN_SHARDS"),
		Arches:     getenv("IN_ARCHES"),
		Memlock:    getenv("IN_MEMLOCK"),
		Race:       getenv("IN_RACE"),
		Timeout:    getenv("IN_TIMEOUT"),
		Extra:      getenv("IN_EXTRA"),
		Target:     getenv("IN_TARGET"),
		Mode:       getenv("IN_MODE"),
		Timing:     getenv("IN_TIMING"),
	}
}

// cmdPlan validates the inputs and writes the workflow outputs. A dispatch
// and the pull_request self-test take the same path: the default-branch
// refusal, then planDispatch on IN_* inputs (the self-test's are fixed, see
// selfTests), then Entries.
func cmdPlan(stdout io.Writer, getenv func(string) string) int {
	ev := getenv("STRESS_EVENT")
	if ev != "workflow_dispatch" && ev != "pull_request" {
		say(stdout, "::error::stresstally plan: event %q is not supported (workflow_dispatch or pull_request)\n", ev)
		return 2
	}
	// A pull_request run is on refs/pull/<n>/merge, never on the default
	// branch, so the self-test passes this check on every run and a
	// dispatch meets the very same code.
	if err := refuseDefaultBranch(getenv("STRESS_REF"), getenv("STRESS_DEFAULT_BRANCH")); err != nil {
		say(stdout, "::error::%v\n", err)
		return 2
	}
	// The probatorium commit this run's workflow and tool come from
	// (github.sha). It goes into the plan, and so into report.json, where
	// compare checks that both arms of a pair ran the same one.
	probatorium := getenv("STRESS_PROBATORIUM_SHA")
	if !commitRe.MatchString(probatorium) {
		say(stdout, "::error::STRESS_PROBATORIUM_SHA %q is not the full commit sha of this run (github.sha); refusing\n", probatorium)
		return 2
	}
	var (
		plan Plan
		err  error
	)
	if ev == "workflow_dispatch" {
		plan, err = planDispatch(inputsFrom(getenv))
	} else {
		plan, err = planSelfTest()
	}
	if err != nil {
		for _, line := range strings.Split(err.Error(), "\n") {
			say(stdout, "::error::%s\n", line)
		}
		return 2
	}
	plan.ProbatoriumSHA = probatorium

	var runID int64
	if s := getenv("STRESS_RUN_ID"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 0 || n > 1<<50 {
			say(stdout, "::error::STRESS_RUN_ID %q is not a run id\n", s)
			return 2
		}
		runID = n
	}
	var (
		matrix any
		jobs   int
	)
	if plan.IsCluster() {
		es := plan.HostEntries(runID)
		matrix, jobs = map[string][]HostEntry{"include": es}, len(es)
	} else {
		es := plan.Entries(runID)
		matrix, jobs = map[string][]Entry{"include": es}, len(es)
	}
	planJSON, err := json.Marshal(plan)
	if err != nil {
		say(stdout, "::error::%v\n", err)
		return 2
	}
	matrixJSON, err := json.Marshal(matrix)
	if err != nil {
		say(stdout, "::error::%v\n", err)
		return 2
	}

	target, mode := "github", "stress"
	if plan.IsCluster() {
		target = "cluster"
	}
	// celeris_ref is the one ref the plan job's resolve step pins (a timing's
	// first arm); refs names every case's ref as CASE=REF, which the cluster
	// resolves and checks for provenance case by case.
	celerisRef, refs := plan.CelerisRef, "stress="+plan.CelerisRef
	if plan.IsTiming() {
		mode = "timing"
		if plan.IsBench() {
			mode = "bench"
		}
		celerisRef = plan.Arms[0].Ref
		var r []string
		for _, a := range plan.Arms {
			r = append(r, a.Name+"="+a.Ref)
		}
		refs = strings.Join(r, " ")
	}
	unit := "shard job(s)"
	if plan.IsCluster() {
		unit = "cluster host job(s)"
	}
	say(stdout, "event %s; probatorium commit %s; celeris ref %s; target %s; mode %s; %d case(s), %d %s\n",
		plan.Event, plan.ProbatoriumSHA, plan.CelerisRef, target, mode, len(plan.Cases), jobs, unit)
	for _, c := range plan.Cases {
		limit := jobMinutes(c)
		if plan.IsCluster() {
			limit = hostJobMinutes(plan)
		}
		say(stdout, "  case %s: packages %q run %q count %d shards %d arches %v memlock %s race %t timeout %s per test binary (job limit %d min) flags %q env %q shuffle %q; expect %s\n",
			c.Name, strings.Join(c.Packages, " "), c.Run, c.Count, c.Shards, c.Arches, c.Memlock, c.Race, c.Timeout, limit,
			strings.Join(c.Flags, " "), strings.Join(c.Env, " "), c.Shuffle, c.Expect.Verdict)
	}
	if plan.IsCluster() {
		m := hostJobMinutes(plan)
		say(stdout, "cluster: %d go test process(es) per host, hosts in parallel; host job limit %d min (%s); "+
			"matrix-tier-cluster held at most %d min (bootstrap %d + host job %d + teardown %d)\n",
			len(plan.Sequence(runID)), m, hostJobFormula(plan), clusterBootstrapMinutes+m+clusterTeardownMinutes,
			clusterBootstrapMinutes, m, clusterTeardownMinutes)
		if plan.IsTiming() {
			say(stdout, "%s: %d arm(s), %d block(s), order %s; each observation pinned to %d CPU(s), pmu %s\n",
				mode, len(plan.Arms), plan.Cases[0].Shards, strings.Join(plan.Sequence(runID), " "), plan.Cases[0].CPUs, plan.Cases[0].PMU)
		}
	}

	lines := fmt.Sprintf("plan=%s\nmatrix=%s\nceleris_ref=%s\ntarget=%s\nmode=%s\nrefs=%s\n", planJSON, matrixJSON, celerisRef, target, mode, refs)
	out := getenv("GITHUB_OUTPUT")
	if out == "" {
		say(stdout, "%s", lines)
		return 0
	}
	f, err := os.OpenFile(out, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		say(stdout, "::error::open GITHUB_OUTPUT: %v\n", err)
		return 2
	}
	// Single-line values only: JSON never contains a raw newline, and the
	// validated refs cannot contain one.
	_, err = io.WriteString(f, lines)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		say(stdout, "::error::write GITHUB_OUTPUT: %v\n", err)
		return 2
	}
	return 0
}

// commitRe is a full git commit sha, as github.sha is.
var commitRe = regexp.MustCompile(`^[0-9a-f]{40}$`)

// parseCaseSHAs reads CASE=SHA tokens and checks they name exactly the
// plan's cases, each with a full commit sha.
func parseCaseSHAs(s string, plan Plan) (map[string]string, error) {
	out := map[string]string{}
	for _, tok := range strings.Fields(s) {
		name, sha, ok := strings.Cut(tok, "=")
		if !ok || !commitRe.MatchString(sha) {
			return nil, fmt.Errorf("%q is not CASE=<full commit sha>", tok)
		}
		out[name] = sha
	}
	for _, c := range plan.Cases {
		if out[c.Name] == "" {
			return nil, fmt.Errorf("no commit for case %s", c.Name)
		}
	}
	if len(out) != len(plan.Cases) {
		return nil, fmt.Errorf("%d commit(s) for %d case(s)", len(out), len(plan.Cases))
	}
	return out, nil
}

// refuseDefaultBranch keeps the code under test out of every run on the
// default branch. A shard runs whatever celeris commit it was given, and code
// a job runs holds that job's runtime token. The workflow's cache-mode: none
// already gives that token no cache access at all (enforced by GitHub, not by
// any action), so the code cannot write the cache that every workflow here
// restores from, the cluster tiers included. This refusal is the second
// wall, kept for defence in depth: if cache-mode were ever removed or not
// honoured, a run on a branch other than the default one could still write
// only that branch's cache scope; and no artifact or commit status on the
// default branch is ever produced by the code under test. Fails closed when
// either value is missing.
func refuseDefaultBranch(ref, defaultBranch string) error {
	if ref == "" || defaultBranch == "" {
		return fmt.Errorf("cannot tell which ref this run is on (ref %q, default branch %q); refusing", ref, defaultBranch)
	}
	if ref == "refs/heads/"+defaultBranch {
		return fmt.Errorf("dispatch this workflow from a branch other than %s, e.g. gh workflow run celeris-stress.yml --ref stress/runs: "+
			"a shard runs the celeris code under test, and on %s that code could write to the Actions cache every workflow here "+
			"restores from, the cluster tiers included (see docs/STRESS.md)", defaultBranch, defaultBranch)
	}
	return nil
}

// cmdSummarize judges every case of the plan and writes the reports.
func cmdSummarize(args []string, stdout io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("summarize", flag.ContinueOnError)
	logs := fs.String("logs", "logs", "directory holding every shard log")
	outDir := fs.String("out", "out", "directory for summary.md, report.json and tests.tsv")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	var plan Plan
	if err := json.Unmarshal([]byte(getenv("STRESS_PLAN")), &plan); err != nil || len(plan.Cases) == 0 {
		say(stdout, "::error::STRESS_PLAN is not a plan with at least one case (%v)\n", err)
		return 2
	}
	sha := getenv("STRESS_CELERIS_SHA")
	// On the cluster every case's commit comes from the plan job's
	// provenance check (STRESS_CASE_SHAS, CASE=SHA): a timing's arms each
	// test their own, and each arm's shards are held to it. A cluster plan
	// without them fails closed.
	caseSHA := map[string]string{}
	if plan.IsCluster() {
		m, err := parseCaseSHAs(getenv("STRESS_CASE_SHAS"), plan)
		if err != nil {
			say(stdout, "::error::STRESS_CASE_SHAS: %v\n", err)
			return 2
		}
		caseSHA = m
		if !plan.IsTiming() {
			sha = m[plan.Cases[0].Name]
		}
	}
	reports := make([]CaseReport, 0, len(plan.Cases))
	for _, c := range plan.Cases {
		s := sha
		if x, ok := caseSHA[c.Name]; ok {
			s = x
		}
		reports = append(reports, judgeCase(c, *logs, s))
	}
	// A timing's binaries can fail an arm, so they are checked before any
	// report is written.
	var binaries []string
	if plan.IsTiming() {
		binaries = checkBinaries(plan, reports)
	}
	if err := writeReports(*outDir, plan, sha, reports); err != nil {
		say(stdout, "::error::%v\n", err)
		return 2
	}
	if plan.IsTiming() {
		if err := writeTiming(*outDir, plan, reports, binaries); err != nil {
			say(stdout, "::error::%v\n", err)
			return 2
		}
	}
	return verdictText(stdout, plan, reports)
}

// cmdTally judges a directory of logs without a plan: every log in it is a
// shard, grouped into cases by file name. Nothing can be MISSING and nothing
// is expected beyond PASS; it is for looking at logs by hand.
func cmdTally(args []string, stdout io.Writer) int {
	fs := flag.NewFlagSet("tally", flag.ContinueOnError)
	only := fs.String("case", "", "judge only this case")
	outDir := fs.String("out", "", "also write summary.md, report.json and tests.tsv here")
	if err := fs.Parse(args); err != nil || fs.NArg() != 1 {
		say(stdout, "%v\n", "usage: stresstally tally [-case NAME] [-out DIR] DIR")
		return 2
	}
	dir := fs.Arg(0)
	// Logs may sit flat in dir or one artifact directory deep, the way
	// `gh run download -p 'stress-log-*'` leaves them.
	byFile := map[string]string{}
	var paths []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ok, _ := filepath.Match("*__*__*.log", d.Name()); ok && !d.IsDir() {
			if _, dup := byFile[d.Name()]; !dup {
				byFile[d.Name()] = p
				paths = append(paths, p)
			}
		}
		return nil
	})
	if err != nil || len(paths) == 0 {
		say(stdout, "no <case>__<arch>__<shard>.log files under %s (%v)\n", dir, err)
		return 2
	}
	plan := Plan{Event: "local"}
	byName := map[string]*Case{}
	var names []string
	for _, p := range paths {
		parts := strings.Split(strings.TrimSuffix(filepath.Base(p), ".log"), "__")
		n, err := strconv.Atoi(parts[len(parts)-1])
		if len(parts) != 3 || err != nil || (*only != "" && parts[0] != *only) {
			continue
		}
		h := parseShardFile(p).header
		c := byName[parts[0]]
		if c == nil {
			count, _ := strconv.Atoi(h["count"])
			c = &Case{Name: parts[0], Packages: strings.Fields(h["packages"]), Run: h["run"], Count: count,
				Memlock: memlockLabel(h["memlock_limit"]), Race: h["race"] == "true", Timeout: h["timeout"],
				Flags: strings.Fields(h["flags"]), Env: strings.Fields(h["env"]), Expect: Expect{Verdict: "PASS"}}
			if c.Flags == nil {
				c.Flags = []string{}
			}
			if c.Env == nil {
				c.Env = []string{}
			}
			byName[parts[0]] = c
			names = append(names, parts[0])
		}
		if !slices.Contains(c.Arches, parts[1]) {
			c.Arches = append(c.Arches, parts[1])
		}
		c.Shards = max(c.Shards, n)
	}
	slices.Sort(names)
	for _, n := range names {
		plan.Cases = append(plan.Cases, *byName[n])
	}
	var reports []CaseReport
	for _, c := range plan.Cases {
		reports = append(reports, judgeCaseFrom(c, func(name string) string {
			if p, ok := byFile[name]; ok {
				return p
			}
			return filepath.Join(dir, name)
		}, ""))
	}
	if *outDir != "" {
		if err := writeReports(*outDir, plan, "", reports); err != nil {
			say(stdout, "%v\n", err)
			return 2
		}
	}
	return verdictText(stdout, plan, reports)
}

func memlockLabel(limit string) string {
	for k, v := range memlocks {
		if v == limit {
			return k
		}
	}
	return limit
}

func writeReports(dir string, plan Plan, sha string, reports []CaseReport) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var md strings.Builder
	ok := 0
	for _, r := range reports {
		if r.OK() {
			ok++
		}
	}
	say(&md, "# celeris stress: %d of %d case(s) as expected\n\n", ok, len(reports))
	if plan.Event == "pull_request" {
		md.WriteString("This pull request run is the workflow's self-test: each case has a fixed configuration and a fixed expected outcome, " +
			"including the cases that must FAIL. The run is green only when every case comes out exactly as expected.\n\n")
	}
	if plan.IsTiming() {
		var arms []string
		for i, a := range plan.Arms {
			c := ""
			if i < len(reports) {
				c = reports[i].CelerisSHA
			}
			arms = append(arms, fmt.Sprintf("%s `%s` commit `%s`", inline(a.Name), inline(a.Ref), inline(c)))
		}
		say(&md, "Timing of %d arm(s): %s", len(plan.Arms), strings.Join(arms, "; "))
	} else {
		say(&md, "celeris ref `%s`, commit `%s`", inline(plan.CelerisRef), inline(sha))
	}
	if plan.IsCluster() {
		md.WriteString("; on the bare-metal cluster (x86 on msa2-server, arm64 on msr1)")
	}
	if plan.ProbatoriumSHA != "" {
		say(&md, "; probatorium commit `%s`", inline(plan.ProbatoriumSHA))
	}
	md.WriteString(".\n\n")
	for _, r := range reports {
		r.Markdown(&md)
	}
	if err := os.WriteFile(filepath.Join(dir, "summary.md"), []byte(md.String()), 0o644); err != nil {
		return err
	}
	j, err := json.MarshalIndent(map[string]any{"plan": plan, "celeris_sha": sha, "cases": reports}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "report.json"), j, 0o644); err != nil {
		return err
	}
	var tsv strings.Builder
	tsv.WriteString(tsvHeader)
	for _, r := range reports {
		r.TSV(&tsv)
	}
	return os.WriteFile(filepath.Join(dir, "tests.tsv"), []byte(tsv.String()), 0o644)
}

// verdictText prints every case and returns the exit status: 0 only if
// every case came out as expected.
func verdictText(w io.Writer, plan Plan, reports []CaseReport) int {
	bad := 0
	for _, r := range reports {
		r.Text(w)
		for _, x := range r.Warnings {
			say(w, "::warning::case %s: %s\n", r.Case, x)
		}
		if !r.OK() {
			bad++
			say(w, "::error::case %s: %s\n", r.Case, strings.Join(r.Mismatches, "; "))
		}
	}
	say(w, "stress summary: %d of %d case(s) as expected\n", len(reports)-bad, len(reports))
	if bad > 0 {
		return 1
	}
	return 0
}
