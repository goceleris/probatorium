package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/goceleris/probatorium/services"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/goceleris/probatorium/report"
	"github.com/goceleris/probatorium/validation"
)

// MatrixConfig captures the extra knobs that turn the validator into
// a matrix-mode driver. Embedded in the main Config when -matrix is
// set on the command line. Per #103 / #113.
//
// All fields tolerate empty values: an unset Refapps defaults to
// "auto-discover under validation/refapp/", an unset Engines defaults
// to the per-OS production set.
type MatrixConfig struct {
	// SeedServices, when non-empty, provisions the driver fixtures the
	// driver_* refapps depend on (users table + 10k rows, demo keys)
	// BEFORE the first cell runs, via services.SeedExternal -- the same
	// fixture set the bench seeds. Comma list of kind=addr:
	// postgres=<dsn>,redis=<host:port>,memcached=<host:port>. Without it
	// a fresh fixture container has no schema and every driver write
	// fails with "relation \"users\" does not exist" (the 18% 5xx that
	// hid the postgres driver from tier-1 for its entire history).
	SeedServices string
	// Enabled flips the validator from single-cell to matrix mode.
	Enabled bool
	// ResumeFrom is a results dir from an earlier, interrupted run. Cells
	// that already produced a verdict there are dropped from this run's
	// plan. Empty disables resume.
	ResumeFrom string

	// Refapps is a comma-separated list of refapp slugs. The slug
	// is the directory name under validation/refapp/. Empty (or
	// "all") auto-discovers every refapp directory that contains a
	// buildable main.go.
	Refapps string

	// Engines is a comma-separated list of celeris engine names
	// (iouring|epoll|std|adaptive). Empty (or "auto") expands to
	// the platform's production set: iouring+epoll+std+adaptive on linux,
	// std on every other GOOS. Skips engines unsupported on the
	// current host so a darwin developer can still smoke the
	// matrix locally (only the std cell runs).
	Engines string

	// RefappRoot is the directory under which refapps live; the
	// matrix runner scans for <RefappRoot>/<slug>/main.go entries.
	// Default: "validation/refapp".
	RefappRoot string

	// BinDir is where pre-built refapp binaries are looked up
	// before falling back to `go build`. The cluster deploy flow
	// stages binaries here (matches mage_cluster.go's
	// staging dir layout). Default: empty (always build).
	BinDir string
}

// Bind registers the matrix-mode flags. Called from Config.Bind
// alongside the single-cell flags so a single -h enumerates both.
func (m *MatrixConfig) Bind(fs interface {
	BoolVar(*bool, string, bool, string)
	StringVar(*string, string, string, string)
}) {
	fs.BoolVar(&m.Enabled, "matrix", m.Enabled,
		"enable matrix mode (iterate refapp × engine; populate ValidationResults.Cells[])")
	fs.StringVar(&m.Refapps, "matrix-refapps", m.Refapps,
		"comma-separated refapp slugs; empty or 'all' auto-discovers under validation/refapp/")
	fs.StringVar(&m.Engines, "matrix-engines", m.Engines,
		"comma-separated engine names; empty or 'auto' expands to the OS production set")
	fs.StringVar(&m.RefappRoot, "matrix-refapp-root", m.RefappRoot,
		"directory under which refapps live; default validation/refapp")
	fs.StringVar(&m.ResumeFrom, "matrix-resume-from", m.ResumeFrom,
		"results dir from an interrupted run; cells already final there are skipped")
	fs.StringVar(&m.SeedServices, "seed-services", m.SeedServices,
		"provision driver fixtures before the matrix: comma list of kind=addr (postgres=<dsn>,redis=<host:port>,memcached=<host:port>)")
	fs.StringVar(&m.BinDir, "matrix-bin-dir", m.BinDir,
		"pre-built refapp binary dir; falls back to `go build` per cell when empty")
}

// matrixCell is one entry in the matrix runner's iteration plan.
type matrixCell struct {
	Refapp string
	Engine string
}

// specFileSuffix is the per-refapp OpenAPI document's name suffix:
// <spec-dir>/<refapp><specFileSuffix>.
const specFileSuffix = ".openapi.yaml"

// resolveRefappSpec picks the OpenAPI document that describes slug, the
// same way the Markov yaml is picked: by refapp name. A refapp with no
// spec gets NO spec plus a reason — never another refapp's.
//
// That fallback is the defect this replaces (probatorium#300): one
// global default (auth_session_ratelimit's spec) was handed to all 48
// cells, so the moment Tier 2 got a budget, seven of eight refapps
// would have been fuzzed against an API description that does not
// describe them, and nothing in the artifact would have said so.
func resolveRefappSpec(specDir, slug string) (path, absentReason string) {
	if specDir == "" {
		specDir = "validation/spec"
	}
	candidate := filepath.Join(specDir, slug+specFileSuffix)
	if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
		return candidate, ""
	}
	return "", fmt.Sprintf("no OpenAPI spec for refapp %s (looked for %s)", slug, candidate)
}

// checkMatrixSpecFlag rejects an explicit -openapi that would have to
// describe more than one refapp. Fails before the first cell rather
// than after hours of cluster time, and points at the fix.
func checkMatrixSpecFlag(openapiPath string, plan []matrixCell) error {
	if openapiPath == "" {
		return nil
	}
	refapps := map[string]bool{}
	for _, c := range plan {
		refapps[c.Refapp] = true
	}
	if len(refapps) <= 1 {
		return nil
	}
	names := make([]string, 0, len(refapps))
	for r := range refapps {
		names = append(names, r)
	}
	sort.Strings(names)
	return fmt.Errorf("matrix: -openapi=%s names one spec but the plan covers %d refapps (%s): "+
		"drop -openapi and place per-refapp specs at <-spec-dir>/<refapp>%s",
		openapiPath, len(names), strings.Join(names, ", "), specFileSuffix)
}

// resolveMatrixPlan expands the matrix-mode flag set into a
// concrete iteration plan. Returns the ordered cell list (refapp
// outer loop, engine inner loop) so the validate-results.json
// Cells[] order is stable across runs.
//
// Errors when:
//   - Refapps == "all" and no refapps were discovered (means the
//     RefappRoot doesn't exist or contains no main.go entries).
//   - An explicit refapp slug doesn't match any directory.
//   - An explicit engine name isn't recognised.
func resolveMatrixPlan(m MatrixConfig) ([]matrixCell, error) {
	root := m.RefappRoot
	if root == "" {
		root = "validation/refapp"
	}

	want := strings.TrimSpace(m.Refapps)
	if want == "" {
		want = "all"
	}
	var refapps []string
	if want == "all" {
		// Try the source tree first (dev-Mac workflow). When that's
		// missing or empty — the cluster case, where mage Deploy
		// stages binaries only — fall back to scanning BinDir for
		// executables. Each <BinDir>/<slug> file represents a
		// pre-built refapp.
		discovered, err := discoverRefapps(root)
		if err != nil || len(discovered) == 0 {
			if m.BinDir != "" {
				binDiscovered, binErr := discoverRefappBins(m.BinDir)
				if binErr == nil && len(binDiscovered) > 0 {
					discovered = binDiscovered
					err = nil
				}
			}
		}
		if err != nil {
			return nil, err
		}
		if len(discovered) == 0 {
			return nil, fmt.Errorf("matrix: no refapps discovered under %s (and BinDir %q has no binaries)", root, m.BinDir)
		}
		refapps = discovered
	} else {
		for _, slug := range strings.Split(want, ",") {
			slug = strings.TrimSpace(slug)
			if slug == "" {
				continue
			}
			// Source-tree lookup first; cluster fallback picks the
			// slug up from BinDir if the source tree isn't staged.
			sourcePath := filepath.Join(root, slug, "main.go")
			if _, err := os.Stat(sourcePath); err == nil {
				refapps = append(refapps, slug)
				continue
			}
			if m.BinDir != "" {
				binPath := filepath.Join(m.BinDir, slug)
				if st, err := os.Stat(binPath); err == nil && !st.IsDir() {
					refapps = append(refapps, slug)
					continue
				}
			}
			return nil, fmt.Errorf("matrix: refapp %q: not found under %s or %s", slug, root, m.BinDir)
		}
	}
	sort.Strings(refapps)

	engineSpec := strings.TrimSpace(m.Engines)
	if engineSpec == "" {
		engineSpec = "auto"
	}
	engines := expandEngines(engineSpec)
	if len(engines) == 0 {
		return nil, fmt.Errorf("matrix: no engines resolved from %q", engineSpec)
	}

	plan := make([]matrixCell, 0, len(refapps)*len(engines))
	for _, r := range refapps {
		for _, e := range engines {
			plan = append(plan, matrixCell{Refapp: r, Engine: e})
		}
	}
	return plan, nil
}

// discoverRefapps returns the sorted slug list of every directory
// under root that contains a main.go entry.
func discoverRefapps(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("matrix: read %s: %w", root, err)
	}
	var slugs []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		main := filepath.Join(root, e.Name(), "main.go")
		if _, err := os.Stat(main); err == nil {
			slugs = append(slugs, e.Name())
		}
	}
	sort.Strings(slugs)
	return slugs, nil
}

// discoverRefappBins returns the sorted slug list of every executable
// file directly under binDir. Used as the cluster-side fallback when
// the validation/refapp source tree isn't staged (mage Deploy copies
// the built binaries only — there's no main.go to discover from).
func discoverRefappBins(binDir string) ([]string, error) {
	entries, err := os.ReadDir(binDir)
	if err != nil {
		return nil, fmt.Errorf("matrix: read %s: %w", binDir, err)
	}
	var slugs []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		// Pre-built refapp binaries are named after their slug (see
		// mage_cluster.go's refapp staging — dest=refapps/<slug>).
		// Skip hidden / dot files; everything else is treated as a
		// candidate binary. Caller validates each one is executable
		// before launch via findRefappBin.
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		slugs = append(slugs, name)
	}
	sort.Strings(slugs)
	return slugs, nil
}

// expandEngines turns the -matrix-engines flag value into a slug
// list. "auto" expands to the OS production set; an explicit list
// is parsed as-is but filtered by OS support so a darwin developer
// can smoke `-matrix-engines=iouring,std` and only `std` runs.
func expandEngines(spec string) []string {
	switch strings.ToLower(spec) {
	case "auto":
		if runtime.GOOS == "linux" {
			return []string{"iouring", "epoll", "std", "adaptive"}
		}
		return []string{"std"}
	}
	all := strings.Split(spec, ",")
	out := make([]string, 0, len(all))
	for _, e := range all {
		e = strings.TrimSpace(strings.ToLower(e))
		switch e {
		case "":
			continue
		case "iouring", "epoll", "adaptive":
			// adaptive composes epoll and io_uring, so celeris rejects it
			// off Linux too ("engine adaptive requires Linux"); a darwin
			// smoke that listed it would only produce a dead cell.
			if runtime.GOOS != "linux" {
				// Skip linux-only engines on other OSes.
				continue
			}
			out = append(out, e)
		case "std":
			out = append(out, e)
		default:
			// Unknown engine: keep it; the refapp will error out
			// on -engine=<unknown> and the cell fails fast.
			out = append(out, e)
		}
	}
	return out
}

// findRefappBin returns the path to a pre-built binary for slug in
// dir. Empty dir or missing binary returns "" — the matrix runner
// falls back to `go build` in that case.
//
// Naming convention mirrors the cluster deploy flow:
// <dir>/refapp-<slug>-<arch> for cross-compiled binaries,
// <dir>/<slug> for native builds.
func findRefappBin(dir, slug string) string {
	if dir == "" {
		return ""
	}
	candidates := []string{
		filepath.Join(dir, "refapp-"+slug+"-"+runtime.GOARCH),
		filepath.Join(dir, slug),
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode().Perm()&0o100 != 0 {
			return p
		}
	}
	return ""
}

// buildRefappBin compiles the refapp at root/slug into a temp binary
// and returns its path. The caller is responsible for cleanup.
func buildRefappBin(ctx context.Context, root, slug string) (string, error) {
	src := filepath.Join(root, slug)
	out, err := os.CreateTemp("", "refapp-"+slug+"-*")
	if err != nil {
		return "", err
	}
	binPath := out.Name()
	_ = out.Close()
	cmd := exec.CommandContext(ctx, "go", "build", "-o", binPath, ".")
	cmd.Dir = src
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		_ = os.Remove(binPath)
		return "", fmt.Errorf("matrix: build %s: %w", slug, err)
	}
	return binPath, nil
}

// runMatrix is the matrix-mode entry point. Iterates the resolved
// cell list, runs a fresh Orchestrator per cell with a per-cell
// time budget = total_duration / len(cells), and writes a single
// v5.1 validate-results.json with Cells[] populated.
//
// Per-cell port allocation passes "-bind 127.0.0.1:0" to the refapp,
// which binds an OS-assigned port and announces the real one on its
// "ready addr=" banner — so cells never collide, with no pre-allocation
// race, even when run in parallel by a future extension.
//
// Returns the aggregate exit error: non-nil if any cell failed
// hard. Per-cell snapshots are still recorded in Cells[] regardless
// of cell-level failures so the report shows what ran.
func runMatrix(ctx context.Context, cfg Config, matrix MatrixConfig) error {
	if matrix.SeedServices != "" {
		if err := seedServicesWithRetry(ctx, matrix.SeedServices); err != nil {
			return fmt.Errorf("matrix: seed services: %w", err)
		}
	}
	plan, err := resolveMatrixPlan(matrix)
	if err != nil {
		return err
	}
	if err := checkMatrixSpecFlag(cfg.OpenAPIPath, plan); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "matrix: %d cells (refapp × engine):\n", len(plan))
	for _, c := range plan {
		fmt.Fprintf(os.Stderr, "  - %s / %s\n", c.Refapp, c.Engine)
	}

	if cfg.OutDir == "" {
		ts := time.Now().UTC().Format("20060102-150405")
		cfg.OutDir = filepath.Join("results", ts+"-validate-matrix-"+cfg.Arch)
	}
	if err := os.MkdirAll(cfg.OutDir, 0o755); err != nil {
		return fmt.Errorf("matrix: mkdir out: %w", err)
	}

	cellBudget := cfg.Duration / time.Duration(len(plan))
	if cellBudget <= 0 {
		cellBudget = time.Minute
	}
	// Resume. The plan is filtered AND the prior run's final cells are
	// carried into this run's document, so the absolute gate judges the
	// whole soak instead of the remainder (probatorium#376). Every failure
	// to read the prior document aborts: a resume that quietly degrades into
	// a partial matrix reporting success is the failure mode the issue is
	// about, and it costs another 24 h to discover.
	var resume *resumeMerge
	if matrix.ResumeFrom != "" {
		full := len(plan)
		var err error
		plan, resume, err = planResume(plan, matrix.ResumeFrom, cfg.Arch)
		if err != nil {
			return fmt.Errorf("matrix: resume from %s: %w", matrix.ResumeFrom, err)
		}
		fmt.Fprintf(os.Stderr, "matrix: resume: %d of %d cells inherited from %s; %d to run\n",
			len(resume.Inherited), full, matrix.ResumeFrom, len(plan))
		for _, why := range resume.NotInherited {
			fmt.Fprintf(os.Stderr, "matrix: resume: NOT inherited: %s\n", why)
		}
	}
	fmt.Fprintf(os.Stderr, "matrix: per-cell budget = %s (total %s / %d cells)\n",
		cellBudget, cfg.Duration, len(plan))

	r := &matrixRunner{
		cfg:        cfg,
		plan:       plan,
		startedAt:  time.Now().UTC(),
		stagingDir: watchableStagingDir(matrix.BinDir),
		// nil for an ordinary run. On a resume it carries the prior run's
		// final cells, which the runner seeds its document with so the
		// absolute gate judges the whole soak (probatorium#376).
		resume: resume,
		runCell: func(ctx context.Context, mc matrixCell, idx int) (report.ValidationCellResult, error) {
			return runMatrixCell(ctx, cfg, matrix, mc, shapedCellBudget(cellBudget, mc.Refapp, mc.Engine, cfg.RaceTier), idx)
		},
	}
	return r.run(ctx)
}

// runMatrixCell drives one orchestrator instance for the given
// (refapp, engine) pair. Returns the per-cell ValidationCellResult
// suitable for inclusion in ValidationResults.Cells[].
//
// Best-effort: a cell-level failure produces a zero-tally
// ValidationCellResult (rather than dropping the cell entirely) so
// downstream consumers can see which cell didn't run.
func runMatrixCell(parent context.Context, cfg Config, matrix MatrixConfig,
	mc matrixCell, budget time.Duration, idx int,
) (report.ValidationCellResult, error) {
	cell := report.ValidationCellResult{
		Refapp: mc.Refapp,
		Engine: mc.Engine,
		Arch:   cfg.Arch,
	}

	// Resolve / build the refapp binary.
	root := matrix.RefappRoot
	if root == "" {
		root = "validation/refapp"
	}
	binPath := findRefappBin(matrix.BinDir, mc.Refapp)
	tempBin := ""
	if binPath == "" {
		built, err := buildRefappBin(parent, root, mc.Refapp)
		if err != nil {
			return cell, err
		}
		binPath = built
		tempBin = built
	}
	if tempBin != "" {
		defer func() { _ = os.Remove(tempBin) }()
	}

	// Bind the refapp to an OS-assigned loopback port: pass ":0" and let
	// the kernel choose. The refapp creates the listener itself, announces
	// the real port on its "ready addr=" banner, and the orchestrator
	// parses that for all traffic + forensics. This replaces the old
	// pickEphemeralPort scheme (bind :0 → close → hand the freed port to
	// the refapp, which rebound it seconds later): that close-then-rebind
	// window collided with the cell's own load test churning the ephemeral
	// range to exhaustion, so the refapp failed to bind ("address already
	// in use") and died — surfacing as a spurious std-engine I-LIVENESS.
	addr := "127.0.0.1:0"

	cellOut := filepath.Join(cfg.OutDir, cellOutDirName(idx, mc))
	if err := os.MkdirAll(cellOut, 0o755); err != nil {
		return cell, fmt.Errorf("mkdir cell out: %w", err)
	}

	// Pick the per-refapp Markov yaml. Look next to the global default
	// MarkovPath first (e.g. validation/markov/<slug>.yaml or
	// /tmp/celeris-bench/markov/<slug>.yaml), falling back to
	// cfg.MarkovPath verbatim if the slug-specific file is missing —
	// preserves the single-cell default when matrix mode runs with
	// just one refapp.
	markovPath := cfg.MarkovPath
	if cfg.MarkovPath != "" {
		candidate := filepath.Join(filepath.Dir(cfg.MarkovPath), mc.Refapp+".yaml")
		if _, err := os.Stat(candidate); err == nil {
			markovPath = candidate
		}
	}

	// Per-refapp OpenAPI spec. An explicit -openapi is only reachable
	// here for a single-refapp matrix (checkMatrixSpecFlag rejects the
	// rest); otherwise the spec is resolved by slug and a refapp
	// without one runs with NO spec. Announced per cell so the run log
	// shows which refapps have a spec at all — the count is the honest
	// upper bound on what a budgeted Tier 2 could ever cover.
	specPath := cfg.OpenAPIPath
	if specPath == "" {
		var absent string
		specPath, absent = resolveRefappSpec(cfg.SpecDir, mc.Refapp)
		if absent != "" {
			fmt.Fprintf(os.Stderr, "matrix: %s: %s — tier 2 (OpenAPI stateful fuzzing) has nothing to fuzz against\n",
				mc.Refapp, absent)
		}
	}

	cellCfg := validation.Config{
		Target:             cfg.Target,
		Arch:               cfg.Arch,
		CelerisCommit:      cfg.CelerisCommit,
		Duration:           budget,
		CheckpointInterval: cfg.CheckpointInterval,
		SoakMode:           cfg.SoakMode,
		DryRun:             cfg.DryRun,
		OutDir:             cellOut,
		CorpusPath:         cfg.CorpusPath,
		MarkovPath:         markovPath,
		OpenAPIPath:        specPath,
		CelerisBin:         binPath,
		CelerisListenAddr:  addr,
		// MetricsURL deliberately empty: addr is ":0" here, so the only
		// usable /debug/vars URL is the one the orchestrator derives
		// from the refapp's ready banner.
		PropertyTier:        cfg.PropertyTier,
		PropertyHardFail:    cfg.PropertyHardFail,
		ReplayBin:           cfg.ReplayBin,
		RefappEngine:        mc.Engine,
		RefappWorkers:       cellRefappWorkers(mc.Engine, cfg.RefappWorkers),
		ConcurrencyFloor:    cellConcurrencyFloor(mc.Engine),
		WSEchoSlowTolerance: wsEchoSlowTolerance(cfg.RaceTier),
		MarkovMinPeriod:     cellMarkovMinPeriod(mc.Refapp, mc.Engine, cfg.RaceTier),
		DriverMode:          cfg.DriverMode,
		DriverSSHUser:       cfg.DriverSSHUser,
		DriverSSHHost:       cfg.DriverSSHHost,
	}
	o, err := validation.New(cellCfg)
	if err != nil {
		return cell, fmt.Errorf("orchestrator: %w", err)
	}

	cellCtx, cellCancel := context.WithTimeout(parent, budget+30*time.Second)
	defer cellCancel()
	runErr := o.Run(cellCtx)

	res := o.Result()
	if res.Tier1Ran {
		cell.Tier1 = res.Tier1.Tier1Summary()
		cell.PropertiesPassed = res.Properties.Passed()
		cell.PropertiesFailed = res.Properties.Failed()
		cell.PropertiesNotInstrumented = res.Properties.NotInstrumented
		cell.PropertiesNotJudged = res.Properties.NotJudged
		cell.PropertiesNotJudgedByDesign = res.Properties.NotJudgedByDesign
		cell.FailureSummaries = res.Properties.FailureSummaries
	}
	if res.Tier3Ran {
		cell.Tier3 = res.Tier3.Tier3Summary()
	}
	cell.Soak = res.Soak
	// The transport, not the subject: a tier that could not build its
	// remote driver never reached the host under test, and neither will
	// any later cell. Checked before runErr because a parked tier returns
	// no error at all -- the cell just comes back empty (probatorium#359).
	if res.DriverUnavailable != "" {
		return cell, fatalDriverError(res.DriverUnavailable)
	}
	if runErr != nil && !errors.Is(runErr, context.DeadlineExceeded) {
		return cell, fmt.Errorf("cell run: %w", runErr)
	}
	// The cell measured nothing and the orchestrator did not call that an
	// error -- a T*-DRIVE incident is an infra flake by design, so the
	// tier parks and Run returns nil. It is still a cell that did not run,
	// and the driver's account of why is the only thing anyone wants from
	// it (probatorium#359).
	if !matrixCellIsFinal(cell) && res.DriveFailure != "" {
		return cell, fmt.Errorf("cell never became ready: %s", cellFailureReason(res.DriveFailure))
	}
	return cell, nil
}

// watchableStagingDir returns dir when it is readable NOW, so its later
// disappearance can be read as the cluster vanishing under the run. An
// unreadable dir at start is not that: it is a dev machine pointed at a
// stale -matrix-bin-dir, which has always degraded to `go build` per cell
// and must keep doing so (probatorium#359).
func watchableStagingDir(dir string) string {
	if dir == "" {
		return ""
	}
	if _, err := os.ReadDir(dir); err != nil {
		fmt.Fprintf(os.Stderr, "matrix: refapp staging dir %s is not readable (%v); cells will build from source\n", dir, err)
		return ""
	}
	return dir
}

// cellOutDirName is the per-cell artifact directory, relative to the run's
// OutDir. Shared with the failure summary so the ledger can point at the
// directory that holds a failed cell's evidence.
func cellOutDirName(idx int, mc matrixCell) string {
	return fmt.Sprintf("cell-%02d-%s-%s", idx, mc.Refapp, mc.Engine)
}

// writeJSON marshals v to path with indent=2 + trailing newline. A
// thin wrapper around encoding/json so the matrix runner doesn't
// need to import the validation package's private helper.
func writeJSON(path string, v any) error {
	buf, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	buf = append(buf, '\n')
	return os.WriteFile(path, buf, 0o644)
}

// seedServicesWithRetry provisions the driver fixtures for spec
// ("kind=addr,..."). A freshly initialised postgres restarts once after its
// init scripts, so the first connection can be reset; retry the seed itself
// for up to a minute rather than trusting a readiness probe.
func seedServicesWithRetry(ctx context.Context, spec string) error {
	var pgDSN, redisAddr, mcAddr string
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		kind, addr, ok := strings.Cut(part, "=")
		if !ok {
			return fmt.Errorf("bad -seed-services entry %q (want kind=addr)", part)
		}
		switch strings.TrimSpace(kind) {
		case "postgres", "pg":
			pgDSN = strings.TrimSpace(addr)
		case "redis":
			redisAddr = strings.TrimSpace(addr)
		case "memcached", "mc":
			mcAddr = strings.TrimSpace(addr)
		default:
			return fmt.Errorf("unknown -seed-services kind %q", kind)
		}
	}
	deadline := time.Now().Add(60 * time.Second)
	var last error
	for attempt := 1; ; attempt++ {
		sctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		err := services.SeedExternal(sctx, pgDSN, redisAddr, mcAddr)
		if err == nil {
			err = services.VerifySeed(sctx, pgDSN, redisAddr, mcAddr)
		}
		cancel()
		if err == nil {
			fmt.Fprintf(os.Stderr, "matrix: seeded driver fixtures (pg=%t redis=%t mc=%t) on attempt %d\n",
				pgDSN != "", redisAddr != "", mcAddr != "", attempt)
			return nil
		}
		last = err
		if time.Now().After(deadline) || ctx.Err() != nil {
			return fmt.Errorf("after %d attempts: %w", attempt, last)
		}
		fmt.Fprintf(os.Stderr, "matrix: seed attempt %d failed (%v), retrying\n", attempt, err)
		select {
		case <-time.After(3 * time.Second):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// The adaptive engine starts on epoll and promotes new connections to
// io_uring only when the controller's conns-per-worker ratio crosses a
// threshold (celeris internal/adaptive/controller.go). An adaptive cell sized below
// that line validates epoll under another name, so the matrix sizes these
// cells deliberately and the gate's ExpectAdaptiveSwitch proves it worked.
//
// SIZED FOR THE FAST PATH, NOT THE SUSTAIN PATH — this is the whole point,
// and the first 64-cell nightly (probatorium run 34864823296) is why. The
// controller has two ways up: `cpw >= upThreshold` (24) held for
// sustainTicks (2) consecutive one-second ticks, or `cpw >= highWatermark`
// (48), which snaps on a SINGLE tick. The first sizing aimed at the
// sustain path: 2 workers x 60 walkers gave ~56 active connections, i.e.
// 28 per worker against a threshold of 24 — a 17% margin. Measured result:
// **9 of 16 adaptive cells promoted and 7 did not**, with the active-
// connection count IDENTICAL between the two groups (p50 54-56 in both),
// on both architectures and across six different refapps. There was no
// pattern to find: a 17% margin against a two-tick sustain requirement is
// a coin flip, because either tick dipping under the line resets the streak.
//
// So size for the single-tick snap instead. At the celeris minimum of 2
// workers the high watermark is 96 active connections, and the measured
// ratio on this cluster is 0.93-0.97 active connections per walker (the
// nightly and soak artifacts, and the 56/60 above), so 110 walkers hold
// ~103-107. That clears 96 with room for the sampling dip, and promotion
// stops depending on two consecutive lucky ticks.
//
// An explicit -refapp-workers cap still applies to every engine; the floor
// only ever raises the walker count.
const (
	adaptiveCellWorkers          = 2
	adaptiveCellConcurrencyFloor = 110
)

func cellRefappWorkers(engine string, capFromFlag int) int {
	if capFromFlag > 0 || engine != "adaptive" {
		return capFromFlag
	}
	return adaptiveCellWorkers
}

// wsEchoSlowTolerance is the ws_echo SLOW_CLASS tolerance a run takes: N in
// the race tier (-race-tier), 0 everywhere else (validation/ws_echo_slow.go).
func wsEchoSlowTolerance(raceTier bool) int {
	if raceTier {
		return report.WSEchoSlowTolerance
	}
	return 0
}

// raceAdaptiveMarkovMinPeriod is the least time between the STARTS of two
// requests of one Markov walker in ONE cell of the race tier: the ADAPTIVE cell
// of auth_session_ratelimit (raceShapedRefapp), on both arches. Every other cell
// of the matrix is untouched. Nothing else is paced in that cell: the worker
// count (2), the walker count (110) and the connections they hold are exactly the
// sizing above, because the controller promotes on conns per worker, and each
// walker keeps its keep-alive connection while it waits.
//
// WHY. That sizing is closed-loop: 67 Markov walkers each send the next request
// the instant the last one is answered. Without the detector that is a rate the
// two engine loops carry (nightly 39599497495: the same cell, same sizing, every
// gated signal zero). Under -race every request costs several times the CPU, and
// the cell saturates its loops: auth_session_ratelimit/adaptive/amd64 failed the
// race gate in every run since 39560945814, with a fourth SLOW_CLASS ws_echo
// timeout over the tolerated N = 3 and, now and then, a reset-type counter
// (h2c_hang, ws_handshake_fail, sse_handshake_fail, ws_echo_missing), always
// with the loops busy and the refapp alive. The same race build as a pure engine
// (4 to 16 loops, 10 walkers) passes. The echo and the connection churners are
// the victims, not the load: the Markov fleet is the one slice with no pacing.
//
// WHY OPEN LOOP. A pause after the response (a think time) leaves the offered
// rate at 67 / (pause + response time), and the response time was mostly
// queueing on the saturated loops: 4 ms of think time would still have allowed
// 67 / 4 ms = 16.75k requests a second, the rate that saturated. A minimum
// period between STARTS caps the fleet at 67 / period whatever the loops do.
//
// THE NUMBERS (run 39560945814, msa2-server adaptive/amd64 cell, from its
// properties_series.csv and tier1_tally.json; derivation in RACESHAPE/PREREG.md).
//   - Measured: the 67 Markov walkers sent 16.56k requests a second over the 38
//     loaded ticks (requests_sent 629112), 93.5% of the engine's 17.7k; closed
//     loop that is ~4.05 ms a request, mostly queueing. The pure engines that
//     pass carry ~3.6k a loop on 16 loops; this cell carried ~8.9k a loop on 2.
//
// raceshape:derived begin (rewritten by `go run ./tools/raceshape repin`; do not edit by hand)
//   - Floor: the controller refuses to promote on a tick whose bytes per request
//     (engine read+written bytes over engine requests) is >= 8192, and a healthy
//     64 KiB echo adds up to ~49 MB a tick without counting a request. With the
//     717 B/request of a pure epoll cell: >= 6.61k requests a second; with the
//     1452 B/request this cell ran at: >= 7.33k; with that cell's ~13 MB a second
//     of bytes that do not scale with requests stacked on top: >= 8.35k. Taken
//     as the floor: 8.35k.
//   - Chosen: 6.5 ms. The ceiling is 67 / 6.5 ms = 10.3k a second; a start is
//     booked from the actual start of the last, so timer lateness (0.1 to 0.4 ms)
//     only lowers it, to ~9.71 to 10.2k: 16 to 21% above the floor, and 61% of the
//     rate that saturated. Predicted, not measured: the acceptance read decides.
//
// raceshape:derived end
//
// Promotion is still checked by the gate in every default race run
// (ExpectAdaptiveSwitch), and a shaped cell that misses it says it was shaped.
//
// WHY ONE CELL. Shaping costs race-detector coverage (fewer interleavings
// under load) and only the cell with measured saturation pays for it. The other
// seven refapps' adaptive cells are green at full load, and they run 77 Markov
// walkers (no /ws, so the ws and sse slots go back to the Markov mix), not 67: the
// first period pinned, 6.5 ms, would have kept only 21 to 46% of their request volume on amd64
// (postgres 21%, swagger 23%, memcached 33%, kitchen_sink 34%, jwt 35%,
// observability 39%, redis 46%) and left the arm64 redis, memcached and
// observability cells (closed-loop 7 to 9 ms a request) effectively unshaped:
// a cost with no evidence behind it, unevenly spread. The arm64 cell of the
// shaped refapp carried 18.6k requests a second with a healthy echo and passed;
// the ceiling above cuts it, which it has headroom for. Another refapp's
// adaptive cell joins the shaped set only if a run shows a SLOW or reset-type
// counter in THAT cell with the loops busy (PREREG.md), never pre-emptively.
//
// This is a load shape, not a threshold: no tolerance, no N, no timeout and no
// oracle moves (probatorium#481).
const raceAdaptiveMarkovMinPeriod = 6500 * time.Microsecond

// raceShapedRefapp is the one refapp whose adaptive cell is shaped.
const raceShapedRefapp = "auth_session_ratelimit"

// shapedCellBudget is the time budget of one cell, given the equal share of the
// matrix. The one cell whose load is shaped gets 7/4 of it; every other cell
// gets the share. Pacing lowers how many requests the shaped cell starts, so a
// stall that shows once in so many requests is less likely to show: the cell
// gets its starts back in time (ruling of 2026-12-11, celeris#871). At the
// default 1h over 32 cells: 196.875s instead of 112.5s, which after the 30s
// warm-up predicts about 1.6M starts, against about 1.31M (arm64, measured) to
// 1.41M (amd64, extrapolated) unshaped. The cell records them:
// tier_1.requests_sent + tier_1.walker_relogins.
func shapedCellBudget(share time.Duration, refapp, engine string, raceTier bool) time.Duration {
	if cellMarkovMinPeriod(refapp, engine, raceTier) > 0 {
		return share * 7 / 4
	}
	return share
}

// cellMarkovMinPeriod is the Markov walkers' minimum period between request
// starts for a cell: the race tier's adaptive cell of auth_session_ratelimit
// only (-race-tier is passed by the playbook for the -race refapp set only, like
// WSEchoSlowTolerance), zero for every other cell, which keeps every other cell's
// walkers closed-loop exactly as they have always run.
func cellMarkovMinPeriod(refapp, engine string, raceTier bool) time.Duration {
	if raceTier && engine == "adaptive" && refapp == raceShapedRefapp {
		return raceAdaptiveMarkovMinPeriod
	}
	return 0
}

func cellConcurrencyFloor(engine string) int {
	if engine != "adaptive" {
		return 0
	}
	return adaptiveCellConcurrencyFloor
}
