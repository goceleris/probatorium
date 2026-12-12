package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/goceleris/probatorium/report"
)

// twinPrefix is servers.BaselinePrefix (a test pins the equality; the servers
// package is not imported so the composer does not link the adapter registry).
const twinPrefix = "baseline-celeris-v1511-"

// twinCategory is the category of a v1.5.11 twin column.
const twinCategory = "celeris-baseline"

// DefaultAnchors are the saturation-only columns measured in both dispatches.
var DefaultAnchors = []string{"gnet-h1", "fiber-h1", "stdhttp-h1", "lithium", "h2o", "actix"}

// Options are the composer's knobs. There is no option that relaxes a refusal.
type Options struct {
	Anchors []string
	Twin    string // "separate" (default), "strip" or "keep"
	Date    string // yyyymmdd, REQUIRED: the same date for both architectures
	// HarnessDiff returns the files that differ between two harness commits.
	// nil means no checkout was given, so differing commits are a refusal.
	HarnessDiff   func(a, b string) (names []string, err error)
	ExpectColumns []string
	Now           func() time.Time
	// OverlapVerdict is the recorded overlap validation verdict
	// (report.ParseOverlapVerdict of --overlap-verdict FILE); nil when none was
	// given or it did not parse, and OverlapVerdictErr then says why. A document of
	// the client-lock policy heavy is composed only under a verdict that passed and
	// covers it (R23).
	OverlapVerdict    *report.OverlapVerdict
	OverlapVerdictErr error
	// OverlapCriteria is the committed criteria hash the verdict must be bound to
	// (report.ParseCriteriaHash of --overlap-criteria FILE); empty when none was
	// given or it did not parse, and OverlapCriteriaErr then says why.
	OverlapCriteria    string
	OverlapCriteriaErr error
}

var dateRE = regexp.MustCompile(`^[0-9]{8}$`)

func (o *Options) normalise() error {
	if o.Twin == "" {
		o.Twin = "separate"
	}
	switch o.Twin {
	case "separate", "strip", "keep":
	default:
		return fmt.Errorf("--twin=%q: want separate, strip or keep", o.Twin)
	}
	if !dateRE.MatchString(o.Date) {
		return fmt.Errorf("--date is required (yyyymmdd, got %q): publish both architectures of a release under the SAME date, because the README scripts read results/<version>/<date>/{x86_64,arm64}", o.Date)
	}
	if len(o.Anchors) == 0 {
		return fmt.Errorf("at least one drift anchor is required (default %s)", strings.Join(DefaultAnchors, ","))
	}
	seen := map[string]bool{}
	for _, a := range o.Anchors {
		if a == "" || seen[a] {
			return fmt.Errorf("--anchors: empty or repeated name %q", a)
		}
		seen[a] = true
	}
	if o.Now == nil {
		o.Now = func() time.Time { return time.Now().UTC() }
	}
	return nil
}

func archTag(hostArchPair string) string {
	_, goarch, _ := strings.Cut(hostArchPair, "/")
	switch goarch {
	case "amd64", "x86_64":
		return "x86_64"
	case "arm64", "aarch64":
		return "arm64"
	}
	return goarch
}

func isTwin(b *report.ServerResult) bool {
	return strings.HasPrefix(b.Name, twinPrefix) || b.Category == twinCategory
}

// Result is a composition ready to be written.
type Result struct {
	Doc         *report.Document
	TS          *report.TimeseriesDoc // nil when neither input has a sidecar
	Comp        *Composition
	Twin        *TwinOutput // nil unless --twin=separate and twins exist
	BenchVars   map[string]json.RawMessage
	C, P        *Dispatch
	ResultsJSON []byte
}

// Compose checks the pair against REFUSALS.md and merges it.
func Compose(c, p *Dispatch, opt Options) (*Result, error) {
	if err := opt.normalise(); err != nil {
		return nil, err
	}
	var rf refusals
	checkPair(&rf, c, p, opt)
	if err := rf.err(); err != nil {
		return nil, err
	}

	// --- merge (every refusal passed: both Docs are non-nil) ---
	anchorSet := map[string]bool{}
	for _, a := range opt.Anchors {
		anchorSet[a] = true
	}
	byNameC := indexRows(c.Doc)
	byNameP := indexRows(p.Doc)

	columns := map[string]string{}
	var rows []report.ServerResult
	var twinRows []report.ServerResult
	var twinNames []string
	add := func(r report.ServerResult, role string) {
		if isTwin(&r) && opt.Twin != "keep" {
			twinRows = append(twinRows, r)
			twinNames = append(twinNames, r.Name)
			return
		}
		rows = append(rows, r)
		columns[r.Name] = role
	}
	for _, r := range c.Doc.Benchmarks {
		add(r, "candidate")
	}
	for _, r := range p.Doc.Benchmarks {
		if anchorSet[r.Name] {
			continue // the anchor row ships from the candidate dispatch
		}
		add(r, "peers")
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	sort.Strings(twinNames)

	var missing []string
	for _, n := range opt.ExpectColumns {
		if _, ok := columns[n]; !ok {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		rf.add("R21", "expected column(s) missing from the merged document: %s", strings.Join(missing, ", "))
		return nil, rf.err()
	}

	doc := *c.Doc
	if ca, pa := c.Doc.Environment.ArchExclusion, p.Doc.Environment.ArchExclusion; ca != nil && pa != nil {
		doc.Environment.ArchExclusion = sumArchExclusion(ca, pa)
	}
	doc.Benchmarks = rows
	bc := doc.BenchmarkConfig
	if p.Doc.BenchmarkConfig.StartedAt.Before(bc.StartedAt) {
		bc.StartedAt = p.Doc.BenchmarkConfig.StartedAt
	}
	if p.Doc.BenchmarkConfig.FinishedAt.After(bc.FinishedAt) {
		bc.FinishedAt = p.Doc.BenchmarkConfig.FinishedAt
	}
	doc.BenchmarkConfig = bc
	// load windows: concatenated and sorted; nil stays nil.
	if len(c.Doc.LoadWindows)+len(p.Doc.LoadWindows) > 0 {
		lw := append(append([]report.LoadWindow{}, c.Doc.LoadWindows...), p.Doc.LoadWindows...)
		sort.SliceStable(lw, func(i, j int) bool {
			if !lw[i].Start.Equal(lw[j].Start) {
				return lw[i].Start.Before(lw[j].Start)
			}
			if lw[i].Competitor != lw[j].Competitor {
				return lw[i].Competitor < lw[j].Competitor
			}
			return lw[i].Scenario < lw[j].Scenario
		})
		doc.LoadWindows = lw
	}
	resJSON, err := json.MarshalIndent(&doc, "", "  ")
	if err != nil {
		return nil, err
	}

	// --- timeseries ---
	var ts *report.TimeseriesDoc
	var twinSeries []report.ScenarioSeries
	if c.HasTS {
		out := *c.TS
		out.Scenarios = nil
		if p.TS.GeneratedAt.After(out.GeneratedAt) {
			out.GeneratedAt = p.TS.GeneratedAt
		}
		keep := func(s report.ScenarioSeries, role string) {
			if role == "peers" && anchorSet[s.Server] {
				return
			}
			if r := rowOf(byNameC, byNameP, s.Server, role); r != nil && isTwin(r) && opt.Twin != "keep" {
				twinSeries = append(twinSeries, s)
				return
			}
			out.Scenarios = append(out.Scenarios, s)
		}
		for _, s := range c.TS.Scenarios {
			keep(s, "candidate")
		}
		for _, s := range p.TS.Scenarios {
			keep(s, "peers")
		}
		sortSeries(out.Scenarios)
		sortSeries(twinSeries)
		ts = &out
		if err := checkMergedTS(ts, &doc); err != nil {
			rf.add("R16", "%v", err)
			return nil, rf.err()
		}
	}

	scenarios := map[string]bool{}
	for _, r := range rows {
		for sc := range r.SaturationModeRPS {
			scenarios[sc] = true
		}
	}
	var scList []string
	for sc := range scenarios {
		scList = append(scList, sc)
	}
	sort.Strings(scList)
	anchors := buildAnchors(opt.Anchors, scList, byNameC, byNameP)
	reboot := c.Meta.BootID != p.Meta.BootID
	if reboot {
		if bad := rebootDrift(anchors); len(bad) > 0 {
			rf.add("R7", "the SUT host rebooted between the dispatches and the anchors show more than the %.0f%% floor on: %s", tieMarginFloor*100, strings.Join(bad, ", "))
			return nil, rf.err()
		}
	}
	date := opt.Date
	comp := &Composition{
		ComposerVersion: composerVersion,
		GeneratedAt:     opt.Now().UTC().Format(time.RFC3339),
		RefusalsSHA256:  refusalsSHA256(),
		HostArchPair:    doc.HostArchPair,
		Arch:            archTag(doc.HostArchPair),
		Publish: PublishRecord{
			Date: date, RunID: "run-1",
			Note: "ONE results.json, ONE date: publish once with BENCH_START_DATE=" + date + " and PUBLISH_RUN_ID=run-1",
		},
		Dispatches: map[string]DispatchRecord{
			"candidate": dispatchRecord(c),
			"peers":     dispatchRecord(p),
		},
		Anchors:  anchors,
		Columns:  columns,
		Twin:     TwinRecord{Mode: opt.Twin, Columns: twinNames},
		ColumnsN: len(rows),

		ArchExclusion: archExclusionRecord(c, p, opt),
	}
	comp.MaxAnchorDrift = anchors.MaxAnchorDrift
	comp.TieMarginByScenario = map[string]float64{}
	for sc, m := range anchors.ByScenario {
		comp.TieMarginByScenario[sc] = m.Margin
	}
	if reboot {
		comp.Reboot = RebootRecord{BetweenDispatches: true, Note: "The SUT host rebooted between the two dispatches of this architecture (same kernel, same boot command line; every anchor within the 5% floor on every scenario). Schedule the two dispatches of one architecture as close together as the gates allow."}
		comp.Warnings = append(comp.Warnings, "a reboot lay between the two dispatches (accepted: same kernel and command line, anchors within the floor)")
	}
	comp.Warnings = append(comp.Warnings, anchors.Warnings...)
	if c.Doc.BenchmarkConfig.GitRef != p.Doc.BenchmarkConfig.GitRef || c.Doc.BenchmarkConfig.CelerisVer != p.Doc.BenchmarkConfig.CelerisVer {
		comp.Warnings = append(comp.Warnings, fmt.Sprintf("celeris pin differs between the dispatches (candidate %s, peers %s); the peers document carries no celeris column",
			c.Doc.BenchmarkConfig.CelerisVer, p.Doc.BenchmarkConfig.CelerisVer))
	}
	if !sameCommit(c.Meta.HarnessCommit, p.Meta.HarnessCommit) {
		// checkPair accepted the pair, so the diff is provable here too
		rec, _ := harnessVerdict(opt, c.Meta.HarnessCommit, p.Meta.HarnessCommit)
		comp.HarnessDiff = &rec
		comp.Warnings = append(comp.Warnings, fmt.Sprintf("harness commits differ (%s, %s) in %d file(s), none of them a measurement path (R3): %d celeris pin bump file(s), %d reader/validator/tool/test/doc file(s) (proved with --harness-repo; the list is in COMPOSITION.json harness_diff)", c.Meta.HarnessCommit, p.Meta.HarnessCommit, rec.FilesChanged, len(rec.PinBumps), len(rec.NonMeasurement)))
	}
	if gap := p.Doc.BenchmarkConfig.StartedAt.Sub(c.Doc.BenchmarkConfig.FinishedAt); gap > 0 {
		comp.GapHours = gap.Hours()
	} else if gap2 := c.Doc.BenchmarkConfig.StartedAt.Sub(p.Doc.BenchmarkConfig.FinishedAt); gap2 > 0 {
		comp.GapHours = gap2.Hours()
	}
	sum := sha256.Sum256(resJSON)
	comp.Publish.ResultsSHA256 = hex.EncodeToString(sum[:])

	res := &Result{Doc: &doc, TS: ts, Comp: comp, C: c, P: p, ResultsJSON: resJSON}
	res.BenchVars = mergeBenchVars(c, p, anchorSet)
	if opt.Twin == "separate" && len(twinRows) > 0 {
		res.Twin = buildTwin(twinRows, twinSeries, c.Doc.Benchmarks)
		comp.Twin.Sidecars = []string{"twin-comparison.json", "twin-rows.json"}
	}
	return res, nil
}

const composerVersion = "mergedocs/1"

func indexRows(d *report.Document) map[string]*report.ServerResult {
	m := map[string]*report.ServerResult{}
	for i := range d.Benchmarks {
		m[d.Benchmarks[i].Name] = &d.Benchmarks[i]
	}
	return m
}

func rowOf(c, p map[string]*report.ServerResult, name, role string) *report.ServerResult {
	if role == "candidate" {
		return c[name]
	}
	return p[name]
}

func sortSeries(s []report.ScenarioSeries) {
	sort.SliceStable(s, func(i, j int) bool {
		if s[i].Scenario != s[j].Scenario {
			return s[i].Scenario < s[j].Scenario
		}
		return s[i].Server < s[j].Server
	})
}

func checkMergedTS(ts *report.TimeseriesDoc, doc *report.Document) error {
	gz, err := ts.MarshalGzip()
	if err != nil {
		return err
	}
	if err := report.CheckTimeseriesForArch(gz, archTag(doc.HostArchPair)); err != nil {
		return fmt.Errorf("merged sidecar: %w", err)
	}
	names := map[string]bool{}
	for _, b := range doc.Benchmarks {
		names[b.Name] = true
	}
	for _, s := range ts.Scenarios {
		if !names[s.Server] {
			return fmt.Errorf("merged sidecar holds a series for %q, which has no row in the merged document", s.Server)
		}
	}
	return nil
}

func mergeBenchVars(c, p *Dispatch, anchors map[string]bool) map[string]json.RawMessage {
	if c.BenchVars == nil && p.BenchVars == nil {
		return nil
	}
	out := map[string]json.RawMessage{}
	for k, v := range p.BenchVars {
		if !anchors[k] {
			out[k] = v
		}
	}
	for k, v := range c.BenchVars {
		out[k] = v
	}
	return out
}

// checkPair evaluates every refusal of REFUSALS.md and collects all of them.
func checkPair(rf *refusals, c, p *Dispatch, opt Options) {
	for _, d := range []*Dispatch{c, p} {
		if d.RoundTripErr != "" {
			rf.add("R20", "%s", d.RoundTripErr)
		}
		if d.Composed {
			rf.add("R22", "%s: %s already carries a COMPOSITION.json", d.Role, d.Dir)
		}
		for _, cf := range d.Meta.conflicts {
			rf.add("R19", "%s: %s", d.Role, cf)
		}
	}
	if c.Doc == nil || p.Doc == nil {
		return
	}
	cd, pd := c.Doc, p.Doc

	// R2, R1
	if rf.need("candidate", "schema_version", cd.SchemaVersion) && rf.need("peers", "schema_version", pd.SchemaVersion) && cd.SchemaVersion != pd.SchemaVersion {
		rf.add("R2", "schema_version %q (candidate) != %q (peers)", cd.SchemaVersion, pd.SchemaVersion)
	}
	for _, x := range []struct{ side, v string }{{"candidate", cd.SchemaVersion}, {"peers", pd.SchemaVersion}} {
		if x.v != "" {
			if why := schemaUnknown(x.v); why != "" {
				rf.add("R2", "%s: schema_version %s", x.side, why)
			}
		}
	}
	if rf.need("candidate", "host_arch_pair", cd.HostArchPair) && rf.need("peers", "host_arch_pair", pd.HostArchPair) && cd.HostArchPair != pd.HostArchPair {
		rf.add("R1", "host_arch_pair %q (candidate) != %q (peers): one composition is one architecture", cd.HostArchPair, pd.HostArchPair)
	}
	for _, d := range []*Dispatch{c, p} {
		if d.HasTS && d.TS != nil {
			want := archTag(d.Doc.HostArchPair)
			if d.TS.Arch == "" {
				rf.add("R1", "%s: %s carries no arch label (an unlabelled sidecar cannot be told from a both-machine one)", d.Role, d.TSName)
			} else if d.TS.Arch != want {
				rf.add("R1", "%s: %s is labelled %q, the document is %q", d.Role, d.TSName, d.TS.Arch, want)
			}
		}
	}

	// R1 again: the architecture asked for with --arch is the one of the document.
	for _, d := range []*Dispatch{c, p} {
		if d.Arch != "" && d.Doc.HostArchPair != "" {
			if got := normArch(archTag(d.Doc.HostArchPair)); got != d.Arch {
				rf.add("R1", "%s: %s is asked for as %s but its host_arch_pair %q is %s", d.Role, d.ResultsName, d.Arch, d.Doc.HostArchPair, got)
			}
		}
	}

	// R3..R8: metadata
	cm, pm := c.Meta, p.Meta
	cmp := func(id, what, a, b string, eq func(a, b string) bool) {
		okA := rf.need("candidate", what, a)
		okB := rf.need("peers", what, b)
		if okA && okB && !eq(a, b) {
			rf.add(id, "%s %q (candidate) != %q (peers)", what, a, b)
		}
	}
	same := func(a, b string) bool { return a == b }
	if okA, okB := rf.need("candidate", "harness commit", cm.HarnessCommit), rf.need("peers", "harness commit", pm.HarnessCommit); okA && okB && !sameCommit(cm.HarnessCommit, pm.HarnessCommit) {
		if _, why := harnessVerdict(opt, cm.HarnessCommit, pm.HarnessCommit); why != "" {
			rf.add("R3", "harness commit %q (candidate) != %q (peers): %s", cm.HarnessCommit, pm.HarnessCommit, why)
		}
	}
	cmp("R4", "loadgen_version", cd.BenchmarkConfig.LoadgenVer, pd.BenchmarkConfig.LoadgenVer, same)
	cmp("R6", "kernel", cm.Kernel, pm.Kernel, kernelEq)
	// R7: a reboot between the dispatches is accepted only with the same kernel
	// (R6), the same boot command line, and anchor drift within the floor on every
	// scenario (checked in Compose, once the anchors are measured).
	if okA, okB := rf.need("candidate", "boot id", cm.BootID), rf.need("peers", "boot id", pm.BootID); okA && okB && cm.BootID != pm.BootID {
		switch {
		case cm.BootCmdline == "" || pm.BootCmdline == "":
			rf.add("R7", "the SUT host rebooted between the dispatches (boot id %q != %q) and the boot command line is missing on a side (meta key boot_cmdline), so a changed command line cannot be ruled out", cm.BootID, pm.BootID)
		case cm.BootCmdline != pm.BootCmdline:
			rf.add("R7", "the SUT host rebooted between the dispatches and the boot command line differs: %q != %q", cm.BootCmdline, pm.BootCmdline)
		}
	}
	cmp("R8", "profile", cm.Profile, pm.Profile, same)
	rf.need("candidate", "run id", cm.RunID)
	rf.need("peers", "run id", pm.RunID)
	rf.need("candidate", "SUT host", cm.SUTHost)
	rf.need("peers", "SUT host", pm.SUTHost)
	if cm.SUTHost != "" && pm.SUTHost != "" && cm.SUTHost != pm.SUTHost {
		rf.add("R1", "SUT host %q (candidate) != %q (peers): one composition is one machine", cm.SUTHost, pm.SUTHost)
	}

	// R5: Go toolchain
	gc, okc := goToolchain(rf, "candidate", cd)
	gp, okp := goToolchain(rf, "peers", pd)
	if okc && okp && gc != gp {
		rf.add("R5", "Go toolchain %q (candidate) != %q (peers)", gc, gp)
	}

	// R9
	cb, pb := cd.BenchmarkConfig, pd.BenchmarkConfig
	if cb.Duration == 0 || pb.Duration == 0 {
		rf.add("R19", "benchmark_config.duration is missing on a side")
	}
	if cb.Duration != pb.Duration || cb.Warmup != pb.Warmup || cb.Runs != pb.Runs || cb.ScenariosFilter != pb.ScenariosFilter {
		rf.add("R9", "window differs: candidate duration=%s warmup=%s runs=%d scenarios_filter=%q, peers duration=%s warmup=%s runs=%d scenarios_filter=%q",
			cb.Duration, cb.Warmup, cb.Runs, cb.ScenariosFilter, pb.Duration, pb.Warmup, pb.Runs, pb.ScenariosFilter)
	}

	// R10
	if cb.GitRef != pb.GitRef || cb.CelerisVer != pb.CelerisVer {
		for _, b := range pd.Benchmarks {
			if b.Category == "celeris" || b.Framework == "celeris" {
				rf.add("R10", "celeris pin differs (candidate git_ref=%s celeris_version=%s; peers git_ref=%s celeris_version=%s) and the peers document carries the celeris column %q",
					cb.GitRef, cb.CelerisVer, pb.GitRef, pb.CelerisVer, b.Name)
				break
			}
		}
	}

	// R11
	if a, b := envConfig(cd.Environment), envConfig(pd.Environment); !reflect.DeepEqual(a, b) {
		aj, _ := json.Marshal(a)
		bj, _ := json.Marshal(b)
		rf.add("R11", "environment configuration differs: candidate %s | peers %s", aj, bj)
	}

	// R23: the arch-exclusion verdict of each document (a both-arch dispatch
	// stamps one into each arch's document).
	for _, d := range []*Dispatch{c, p} {
		checkArchExclusion(rf, d, opt)
	}

	// R12
	if cm.RunID != "" && cm.RunID == pm.RunID {
		rf.add("R12", "both documents are run %s", cm.RunID)
	}
	if string(c.DocRaw) == string(p.DocRaw) {
		rf.add("R12", "the two results.json are byte-identical")
	}
	if cb.StartedAt.IsZero() || cb.FinishedAt.IsZero() || pb.StartedAt.IsZero() || pb.FinishedAt.IsZero() {
		rf.add("R19", "started_at/finished_at is missing on a side")
	} else if cb.StartedAt.Before(pb.FinishedAt) && pb.StartedAt.Before(cb.FinishedAt) {
		rf.add("R12", "the dispatch windows overlap (candidate %s..%s, peers %s..%s): one cluster cannot run two dispatches at once",
			cb.StartedAt.Format(time.RFC3339), cb.FinishedAt.Format(time.RFC3339), pb.StartedAt.Format(time.RFC3339), pb.FinishedAt.Format(time.RFC3339))
	}

	// R13, R14, R15
	anchorSet := map[string]bool{}
	for _, a := range opt.Anchors {
		anchorSet[a] = true
	}
	cnames, pnames := map[string]int{}, map[string]int{}
	for _, b := range cd.Benchmarks {
		cnames[b.Name]++
	}
	for _, b := range pd.Benchmarks {
		pnames[b.Name]++
	}
	for _, x := range []struct {
		role string
		m    map[string]int
	}{{"candidate", cnames}, {"peers", pnames}} {
		for n, k := range x.m {
			if k > 1 {
				rf.add("R14", "%s: column %q appears %d times", x.role, n, k)
			}
		}
	}
	var dups []string
	for n := range cnames {
		if pnames[n] > 0 && !anchorSet[n] {
			dups = append(dups, n)
		}
	}
	sort.Strings(dups)
	if len(dups) > 0 {
		rf.add("R13", "column(s) in both documents that are not declared anchors: %s", strings.Join(dups, ", "))
	}
	byC, byP := indexRows(cd), indexRows(pd)
	for _, a := range opt.Anchors {
		rc, rp := byC[a], byP[a]
		if rc == nil || rp == nil {
			rf.add("R15", "drift anchor %q is missing from the %s document", a, missingSide(rc == nil, rp == nil))
			continue
		}
		if diff := anchorIdentityDiff(rc, rp); diff != "" {
			rf.add("R15", "drift anchor %q is not the same artifact in both documents: %s", a, diff)
			continue
		}
		if !hasPairedSaturation(rc, rp) {
			rf.add("R15", "drift anchor %q has no saturation scenario measured ok in both documents", a)
		}
	}

	// R16
	if c.HasTS != p.HasTS {
		rf.add("R16", "only the %s document has a %s sidecar", map[bool]string{true: "candidate", false: "peers"}[c.HasTS], "timeseries.json.gz")
	}
	for _, d := range []*Dispatch{c, p} {
		if d.TSErr != "" {
			rf.add("R16", "%s", d.TSErr)
			continue
		}
		if !d.HasTS {
			continue
		}
		if err := report.CheckTimeseriesForArch(d.TSGz, archTag(d.Doc.HostArchPair)); err != nil && d.TS.Arch != "" {
			// label mismatch is R1; only the duplicate case is R16
			if strings.Contains(err.Error(), "appear more than once") {
				rf.add("R16", "%s: %v", d.Role, err)
			}
		}
		names := map[string]bool{}
		for _, b := range d.Doc.Benchmarks {
			names[b.Name] = true
		}
		orphans := map[string]bool{}
		for _, s := range d.TS.Scenarios {
			if !names[s.Server] {
				orphans[s.Server] = true
			}
		}
		if len(orphans) > 0 {
			var o []string
			for n := range orphans {
				o = append(o, n)
			}
			sort.Strings(o)
			rf.add("R16", "%s: series for server(s) with no row in the document: %s", d.Role, strings.Join(o, ", "))
		}
	}
	if c.HasTS && p.HasTS && c.TS != nil && p.TS != nil && c.TS.SchemaVersion != p.TS.SchemaVersion {
		rf.add("R16", "timeseries schema_version %q != %q", c.TS.SchemaVersion, p.TS.SchemaVersion)
	}

	// R17
	for _, d := range []*Dispatch{c, p} {
		if d.Doc.Validation != nil || d.Doc.Soak != nil {
			rf.add("R17", "%s: validation_results or soak_summary is present", d.Role)
		}
	}

	// R18
	cdirs := map[string]bool{}
	for _, bd := range c.BenchDirs {
		cdirs[bd.Name] = true
	}
	for _, bd := range p.BenchDirs {
		if cdirs[bd.Name] {
			rf.add("R18", "both run directories carry %q", bd.Name)
		}
	}
}

// sameCommit: equal, or one is an abbreviation (7+ hex) of the other.
func sameCommit(a, b string) bool {
	if a == b {
		return true
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	return len(a) >= 7 && strings.HasPrefix(b, a)
}

// harnessVerdict says whether two different harness commits differ only in
// paths that cannot change a measurement (R3, see harness_paths.go). reason is
// non-empty when that cannot be established.
func harnessVerdict(opt Options, a, b string) (rec HarnessDiff, reason string) {
	if opt.HarnessDiff == nil {
		return HarnessDiff{}, "no --harness-repo was given to prove that they differ only in paths that cannot change a measurement"
	}
	names, err := opt.HarnessDiff(a, b)
	if err != nil {
		return HarnessDiff{}, "the diff could not be read: " + err.Error()
	}
	return judgeHarnessDiff(names)
}

// rebootDrift lists the anchor/scenario cells that are not verifiably within the
// floor: drift above it, or a scenario measured in one dispatch only or not ok.
func rebootDrift(a AnchorSection) []string {
	var bad []string
	for _, p := range a.Per {
		for _, mp := range p.Metrics[driftMetric] {
			if mp.Ratio == nil || symDrift(*mp.Ratio) > tieMarginFloor {
				bad = append(bad, p.Name+"/"+mp.Key)
			}
		}
		for _, k := range p.Unpaired {
			bad = append(bad, p.Name+"/"+k+" (one dispatch only)")
		}
		for _, k := range p.NotOK {
			bad = append(bad, p.Name+"/"+k+" (not ok)")
		}
	}
	sort.Strings(bad)
	return bad
}

func missingSide(c, p bool) string {
	switch {
	case c && p:
		return "candidate and peers"
	case c:
		return "candidate"
	}
	return "peers"
}

func goToolchain(rf *refusals, role string, d *report.Document) (string, bool) {
	vs := map[string]bool{}
	for _, b := range d.Benchmarks {
		if b.Language == "go" {
			vs[b.LanguageVersion] = true
		}
	}
	if len(vs) == 0 {
		rf.add("R19", "%s: no Go row, so the Go toolchain cannot be established", role)
		return "", false
	}
	if len(vs) > 1 {
		var l []string
		for v := range vs {
			l = append(l, fmt.Sprintf("%q", v))
		}
		sort.Strings(l)
		rf.add("R5", "%s: the Go rows carry several language_version values: %s", role, strings.Join(l, ", "))
		return "", false
	}
	for v := range vs {
		if v == "" {
			rf.add("R19", "%s: the Go rows carry an empty language_version", role)
			return "", false
		}
		return v, true
	}
	return "", false
}

// peerExposure is the class of peer exposure a half was measured under, from the
// counters its document carries (there is no per-cell record of the peer): whether
// the peer arch was loaded at all (peer_checked above 0) or dark, whether any heavy
// window of this arch shared the client with a light window of the peer, and whether
// any light window did. Two halves measured under different classes (a dark peer
// against a loaded one, heavy cells under peer load against none) are not
// comparable.
func peerExposure(a *report.ArchExclusion) string {
	yn := func(b bool, s string) string {
		if b {
			return s + "=yes"
		}
		return s + "=no"
	}
	return strings.Join([]string{yn(a.PeerChecked > 0, "peer_loaded"), yn(a.HeavyLightOverlaps > 0, "heavy_under_light"), yn(a.LightLightOverlaps > 0, "light_under_light")}, ",")
}

// checkArchExclusion is R23 for one document: a document of a both-arch
// dispatch carries its arch-exclusion verdict; the verdict must be clean
// (report.ArchExclusion.Problem: no overlapping pair, no window without a usable
// time, something compared, policy not off); and a document of the policy heavy
// is composed only under a recorded overlap validation verdict that passed and
// covers it (the document started after the validation ended).
func checkArchExclusion(rf *refusals, d *Dispatch, opt Options) {
	ae := d.Doc.Environment.ArchExclusion
	if ae != nil && d.Arch == "" {
		// Only a both-arch dispatch records arch_exclusion, and its run directory
		// holds both SUT hosts: read without --arch (the per-arch file renamed to
		// results.json) it would load both hosts' directories and raw files. A
		// legacy single-arch document carries no record and is not affected.
		rf.add("R23", "%s: %s carries environment.arch_exclusion, so it is one arch of a both-arch dispatch: read it with --arch", d.Role, d.ResultsName)
		return
	}
	if ae == nil {
		if d.Arch != "" {
			rf.add("R23", "%s: %s carries no environment.arch_exclusion: a both-arch document records the verdict of its dispatch", d.Role, d.ResultsName)
		}
		return
	}
	if p := ae.Problem(); p != "" {
		rf.add("R23", "%s: %s", d.Role, p)
	}
	if ae.Policy != report.ExclusionHeavy {
		return
	}
	err := opt.OverlapVerdict.Covers(d.Doc.BenchmarkConfig.StartedAt)
	switch {
	case opt.OverlapVerdict == nil && opt.OverlapVerdictErr != nil:
		err = opt.OverlapVerdictErr
	case opt.OverlapVerdict != nil && opt.OverlapCriteriaErr != nil:
		err = fmt.Errorf("the verdict cannot be bound to the criteria: %w", opt.OverlapCriteriaErr)
	case opt.OverlapVerdict != nil && opt.OverlapCriteria == "":
		err = errors.New("the verdict cannot be bound to the criteria: no --overlap-criteria file was given")
	case opt.OverlapVerdict != nil:
		if berr := opt.OverlapVerdict.BoundTo(opt.OverlapCriteria); berr != nil {
			err = berr
		}
	}
	if err != nil {
		rf.add("R23", "%s: the document is of the client-lock policy heavy, which is composed only under a recorded passed overlap validation verdict that covers it (--overlap-verdict): %v", d.Role, err)
	}
}

// archExclusionRecord is what the composition says about the arch policy: the
// policy, and for heavy the verdict it was composed under. The counters stay in
// environment.arch_exclusion of the composed document (summed over both halves).
func archExclusionRecord(c, p *Dispatch, opt Options) *ArchExclusionRecord {
	ca, pa := c.Doc.Environment.ArchExclusion, p.Doc.Environment.ArchExclusion
	if ca == nil || pa == nil {
		return nil
	}
	r := &ArchExclusionRecord{Policy: ca.Policy, PeerArch: ca.PeerArch, CellOrder: ca.CellOrder, PeerExposure: peerExposure(ca)}
	if ca.Policy == report.ExclusionHeavy && opt.OverlapVerdict != nil {
		r.Verdict = &VerdictRecord{
			ValidationRuns:       opt.OverlapVerdict.ValidationRuns,
			CriteriaSHA256:       opt.OverlapVerdict.CriteriaSHA256,
			ValidationFinishedAt: opt.OverlapVerdict.ValidationFinishedAt.UTC().Format(time.RFC3339),
		}
	}
	return r
}

// sumArchExclusion is the verdict of the composed document: the counters of the
// two halves added, so the composed document's load_windows (the two halves'
// windows) and its record cover the same passes. R11 made the configuration the
// same, R23 made both halves clean.
func sumArchExclusion(a, b *report.ArchExclusion) *report.ArchExclusion {
	s := *a
	s.Checked += b.Checked
	s.PeerChecked += b.PeerChecked
	s.HeavyHeavyOverlaps += b.HeavyHeavyOverlaps
	s.HeavyLightOverlaps += b.HeavyLightOverlaps
	s.LightLightOverlaps += b.LightLightOverlaps
	s.Violations += b.Violations
	s.MissingTimestamps += b.MissingTimestamps
	s.LockWaitSeconds += b.LockWaitSeconds
	return &s
}

// envConfig is the configuration part of the environment: the measurements of
// the NIC placement readback are dropped.
func envConfig(e report.Environment) any {
	type nic struct {
		Host, Interface, Vector, Binding string
		CPU                              int
	}
	var n *nic
	if e.NICIRQPlacement != nil {
		x := e.NICIRQPlacement
		n = &nic{x.Host, x.Interface, x.Vector, x.Binding, x.CPU}
	}
	// arch_exclusion: the configuration of the lock (policy, peer arch, cell
	// order) and the class of peer exposure the half was measured under
	// (peerExposure). Its counters (windows checked, overlaps, lock wait) are
	// measurements of one dispatch and differ between two dispatches of the same
	// configuration, so they are not compared; R23 checks each document's own
	// verdict.
	ae := ""
	if x := e.ArchExclusion; x != nil {
		ae = x.Policy + "|" + x.PeerArch + "|" + x.CellOrder + "|" + peerExposure(x)
	}
	return struct {
		Sysctls     []string          `json:"kernel_sysctls_applied"`
		LoadgenHost string            `json:"loadgen_host"`
		Fabric      string            `json:"fabric"`
		Line        int64             `json:"fabric_line_rate_bits_per_sec"`
		SUTEnv      map[string]string `json:"sut_env"`
		NIC         *nic              `json:"nic_irq_placement"`
		ArchExcl    string            `json:"arch_exclusion"`
	}{e.KernelSysctlsApplied, e.LoadgenHost, e.Fabric, e.FabricLineRateBitsPerSec, e.SUTEnv, n, ae}
}

func anchorIdentityDiff(a, b *report.ServerResult) string {
	var d []string
	chk := func(n, x, y string) {
		if x != y {
			d = append(d, fmt.Sprintf("%s %q != %q", n, x, y))
		}
	}
	chk("category", a.Category, b.Category)
	chk("language", a.Language, b.Language)
	chk("framework", a.Framework, b.Framework)
	chk("framework_version", a.FrameworkVersion, b.FrameworkVersion)
	chk("engine", a.Engine, b.Engine)
	if !reflect.DeepEqual(a.CompileOptions, b.CompileOptions) {
		d = append(d, fmt.Sprintf("compile_options %v != %v", a.CompileOptions, b.CompileOptions))
	}
	return strings.Join(d, "; ")
}
