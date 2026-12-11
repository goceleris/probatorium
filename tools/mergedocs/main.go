// Command mergedocs composes the two result documents of ONE architecture (the
// E1 candidate+twin dispatch and the frameworks dispatch) into the one results
// directory that `mage Publish` publishes as one cell.
//
//	go run ./tools/mergedocs --candidate DIR --peers DIR --out DIR \
//	    [--meta-candidate FILE] [--meta-peers FILE] [--anchors gnet-h1,fiber-h1,stdhttp-h1] \
//	    [--twin separate|strip|keep] [--date YYYYMMDD] [--expect-columns FILE] \
//	    [--arch amd64|arm64 --overlap-verdict FILE --overlap-criteria FILE]
//
// It is a standalone tool: no mage target, no workflow and no cluster head
// calls it. The refusal list is REFUSALS.md (frozen by sha256). It recomputes
// no rank, ratio or tally; the only numbers it adds are the anchor drift and the
// twin comparison it records in COMPOSITION.json and twin-comparison.json.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/goceleris/probatorium/report"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// sink wraps a writer and keeps the first write error, so that the verdict
// lines of the tool are never dropped without a trace: a caller that must not
// lose them reads the err field once all lines are printed.
type sink struct {
	w   io.Writer
	err error
}

func (s *sink) printf(format string, a ...any) {
	if s.err == nil {
		_, s.err = fmt.Fprintf(s.w, format, a...)
	}
}

func (s *sink) println(a ...any) {
	if s.err == nil {
		_, s.err = fmt.Fprintln(s.w, a...)
	}
}

func run(args []string, stdout, stderr *os.File) int {
	so, se := &sink{w: stdout}, &sink{w: stderr}
	if len(args) > 0 && args[0] == "install" {
		return runInstall(args[1:], stdout, stderr)
	}
	fs := flag.NewFlagSet("mergedocs", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		cand    = fs.String("candidate", "", "run dir (or downloaded artifact dir) of the candidate+twin dispatch (d1)")
		peers   = fs.String("peers", "", "run dir (or artifact dir) of the frameworks dispatch (d2)")
		out     = fs.String("out", "", "output directory: must not exist or be an empty directory (a file, a link or a directory with content is refused and left untouched; use a fresh directory per composition)")
		mc      = fs.String("meta-candidate", "", "meta file of d1: JSON or key=value (harness_commit|headSha|head, profile, run_id, kernel, boot_id)")
		mp      = fs.String("meta-peers", "", "meta file of d2")
		anchors = fs.String("anchors", strings.Join(DefaultAnchors, ","), "drift anchors measured in both dispatches")
		twin    = fs.String("twin", "separate", "v1.5.11 twin columns: separate (strip + comparison sidecar), strip, keep")
		date    = fs.String("date", "", "publish date yyyymmdd, REQUIRED, the same for both architectures of the release")
		harness = fs.String("harness-repo", "", "probatorium checkout used to prove that two different harness commits differ only in paths that cannot change a measurement (REFUSALS.md R3: celeris pin bumps, readers, validators, tools, docs)")
		expect  = fs.String("expect-columns", "", "file listing the columns the merged document must hold (one per line)")
		arch    = fs.String("arch", "", "amd64 or arm64: read that arch's document (results-<arch>.json, timeseries-<arch>.json.gz, its SUT host's directories) from the run directory of a BENCH_TARGET=both dispatch; empty = a single-arch dispatch (results.json)")
		verdict = fs.String("overlap-verdict", "", "the recorded overlap validation verdict (docs/arch-exclusion-heavy-verdict.env of probatorium): required when the documents are of the client-lock policy heavy (REFUSALS.md R23)")
		crit    = fs.String("overlap-criteria", "", "the committed criteria hash the verdict is bound to (docs/arch-exclusion-heavy-criteria.sha256 of probatorium): required with --overlap-verdict (REFUSALS.md R23)")
		showRef = fs.Bool("print-refusals", false, "print REFUSALS.md and its sha256 and exit")
	)
	if err := fs.Parse(args); err != nil {
		return 64
	}
	if *showRef {
		so.printf("%s\nsha256 %s\n", refusalsMD, refusalsSHA256())
		if so.err != nil {
			return 1
		}
		return 0
	}
	if *cand == "" || *peers == "" || *out == "" {
		se.println("usage: mergedocs --candidate DIR --peers DIR --out DIR (see -h)")
		return 64
	}
	// before anything is read: an --out that cannot receive a composition is a
	// bad invocation (exit 64), whatever the inputs say
	if err := checkOutPath(*out); err != nil {
		se.println(err)
		return 64
	}
	opt := Options{Twin: *twin, Date: *date}
	if *harness != "" {
		opt.HarnessDiff = gitHarnessDiff(*harness)
	}
	for _, a := range strings.Split(*anchors, ",") {
		if a = strings.TrimSpace(a); a != "" {
			opt.Anchors = append(opt.Anchors, a)
		}
	}
	if *expect != "" {
		b, err := os.ReadFile(*expect)
		if err != nil {
			se.println(err)
			return 64
		}
		for _, l := range strings.Split(string(b), "\n") {
			if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
				opt.ExpectColumns = append(opt.ExpectColumns, l)
			}
		}
	}
	if *verdict != "" {
		b, err := os.ReadFile(*verdict)
		if err != nil {
			opt.OverlapVerdictErr = err
		} else if v, err := report.ParseOverlapVerdict(b); err != nil {
			opt.OverlapVerdictErr = fmt.Errorf("%s: %w", *verdict, err)
		} else {
			opt.OverlapVerdict = v
		}
	}
	if *crit != "" {
		if b, err := os.ReadFile(*crit); err != nil {
			opt.OverlapCriteriaErr = err
		} else if h, err := report.ParseCriteriaHash(b); err != nil {
			opt.OverlapCriteriaErr = fmt.Errorf("%s: %w", *crit, err)
		} else {
			opt.OverlapCriteria = h
		}
	}
	c, err := LoadDispatchArch("candidate", *cand, *mc, *arch)
	if err != nil {
		se.println(err)
		return 64
	}
	p, err := LoadDispatchArch("peers", *peers, *mp, *arch)
	if err != nil {
		se.println(err)
		return 64
	}
	res, err := Compose(c, p, opt)
	var re *RefusalError
	if errors.As(err, &re) {
		se.println(re)
		se.printf("mergedocs: %d refusal(s) (%s); nothing written; refusal list sha256 %s\n", len(re.Items), strings.Join(re.IDs(), ","), refusalsSHA256())
		return 2
	}
	if err != nil {
		se.println(err)
		return 64
	}
	if err := WriteOutput(res, *out); err != nil {
		se.println(err)
		return 1
	}
	// The output is complete on disk at this point. A summary that could not be
	// printed is still a failure of the tool: the operator must not take the
	// missing PUBLISH line or the anchor warning for "nothing to say".
	if err := printSummary(stdout, stderr, res, *out); err != nil {
		// Last resort: stderr is the stream that just failed or the one next to
		// it; there is nowhere else to report to, the exit status carries it.
		_, _ = fmt.Fprintf(stderr, "mergedocs: output written to %s but its summary could not be printed: %v\n", *out, err)
		return 1
	}
	return 0
}

func printSummary(stdout, stderr io.Writer, res *Result, out string) error {
	so, se := &sink{w: stdout}, &sink{w: stderr}
	c := res.Comp
	so.printf("merged %d columns (%s) -> %s\n", c.ColumnsN, c.Arch, out)
	so.printf("anchors %s: max_anchor_drift %.4f (%s); tie margins per scenario: %d scenarios, widest %.4f\n",
		strings.Join(c.Anchors.Names, ","), c.MaxAnchorDrift, c.Anchors.MaxDriftAnchor, len(c.TieMarginByScenario), widestMargin(c))
	so.printf("twin %s: %d column(s)\n", c.Twin.Mode, len(c.Twin.Columns))
	so.printf("publish as ONE cell on date %s:\n  PUBLISH_RESULTS=%s/results.json BENCH_START_DATE=%s PUBLISH_RUN_ID=run-1 PUBLISH_VERSION=<version> mage publish\n", c.Publish.Date, out, c.Publish.Date)
	for _, w := range c.Warnings {
		se.printf("WARNING: %s\n", w)
	}
	if c.Anchors.DriftWarning {
		se.printf("\n############################################################\n"+
			"# ANCHOR DRIFT ABOVE %.0f%% on %s: cross-dispatch comparisons\n"+
			"# are not same-run. widest tie margin is %.4f. Tell the release bot.\n"+
			"############################################################\n", driftWarnThreshold*100, c.Arch, widestMargin(c))
	}
	if so.err != nil {
		return so.err
	}
	return se.err
}

func widestMargin(c *Composition) float64 {
	w := 0.0
	for _, v := range c.TieMarginByScenario {
		if v > w {
			w = v
		}
	}
	return w
}

// runInstall: mergedocs install --composed DIR --docs DOCS_CLONE --version vX.Y.Z (before mage publish)
func runInstall(args []string, stdout, stderr *os.File) int {
	so, se := &sink{w: stdout}, &sink{w: stderr}
	fs := flag.NewFlagSet("mergedocs install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	composed := fs.String("composed", "", "the composed output directory")
	docs := fs.String("docs", "", "the goceleris/docs checkout that mage Publish will use (DOCS_REPO_DIR); run install BEFORE mage publish")
	version := fs.String("version", "", "published version (the PUBLISH_VERSION of mage Publish)")
	if err := fs.Parse(args); err != nil {
		return 64
	}
	if *composed == "" || *docs == "" || *version == "" {
		se.println("usage: mergedocs install --composed DIR --docs DIR --version vX.Y.Z")
		return 64
	}
	cell, err := Install(*composed, *docs, *version)
	if err != nil {
		se.println(err)
		return 1
	}
	so.printf("installed composition.json (+ twin.json) into %s; now run: DOCS_REPO_DIR=<same checkout> PUBLISH_VIA=git mage publish (the cell directory is added whole, so they ride in the same commit)\n", cell)
	if so.err != nil {
		return 1
	}
	return 0
}
