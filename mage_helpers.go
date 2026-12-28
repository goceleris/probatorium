//go:build mage

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
)

// Internal helpers shared by mage_*.go targets. None of these are
// exported — mage discovers exported funcs as targets, so anything in
// this file stays out of the user-visible surface.

// Cluster orchestration constants. The ansible directory holds every
// playbook; bench state lives under /tmp on each node so reboot wipes
// it (matches inventory.yml `bench_root` / `results_root`).
const (
	ansibleDir       = "ansible"
	deployPlaybook   = "deploy.yml"
	cleanupPlaybook  = "cleanup.yml"
	benchPlaybook    = "bench.yml"
	validatePlaybook = "validate.yml"
	fuzzPlaybook     = "fuzz.yml"
	manifestRemote   = "/tmp/celeris-bench-manifest.json"
	// sshUser mirrors `ansible_user` in inventory.yml. The cluster nodes
	// only have a `mini` account, so any direct SSH must specify it
	// explicitly — Tailscale SSH otherwise tries to map the dev Mac's
	// current login (`fuming`) onto the target and fails with
	// "tailscale: failed to look up local user".
	sshUser = "mini"
)

// defaultClusterTarget is the default BENCH_TARGET / VALIDATE_TARGET when the
// user doesn't set one.
//
// arm64 benchmarking is ENABLED (re-enabled 2026-08-28). msr1 was gated out in
// 2026-06 under celeris#312 (hard hang under sustained NIC load). After the
// 2026-08-27 kernel 7.0.0-30 + linux-firmware update the hang no longer
// reproduces: msr1 survived a 59min synthetic soak (iperf3 bidir 14.9 Gbit/s +
// all-core stress, 2.4B packets) and a 3h real bench in its historical failing
// role (Actions runner + ansible conductor + SUT), with zero heartbeat gaps and
// zero kernel warnings. #312 is NOT formally closed — see the arm64 columns of
// the next full run for confirmation.
const defaultClusterTarget = "both"

// lanIPs maps inventory hostname to the LAN-pinned DHCP reservation
// used when CLUSTER_USE_LAN=1 forces traffic over the 20G LACP fabric
// instead of Tailscale's overlay. Update here AND in
// ansible/inventory.yml when a reservation changes.
var lanIPs = map[string]string{
	"msa2-server": "192.168.50.65",
	"msa2-client": "192.168.50.195",
	"msr1":        "192.168.50.199",
}

// lanIPForHost returns the LAN IP for a known cluster host, or "" if
// the host isn't in the static map.
func lanIPForHost(host string) string {
	return lanIPs[host]
}

// loadgenHost is the host that always drives load, regardless of which
// bench_target is under test. ansible/bench.yml hardcodes the same name in its
// end_host filter; keep the two in step.
const loadgenHost = "msa2-client"

// clusterLimitForTarget returns an ansible --limit expression naming only the
// hosts a bench actually needs: the bench target(s) plus the loadgen. It returns
// "" for "both"/"all", meaning no limit.
//
// Why this exists (2026-08-28): bench.yml already filters non-target hosts with
// `meta: end_host`, but that is a TASK — ansible must CONNECT to a host before
// it can run it. So an amd64-only bench still opened SSH to the arm64 box, and
// when that box was rebooted for unrelated work the play hit UNREACHABLE and
// any_errors_fatal killed a 34-hour run at 63% completion.
//
// --limit acts at host SELECTION, before any connection is attempted, so a host
// outside the limit can be rebooted, reinstalled or powered off mid-bench
// without the run noticing. That is the property we actually want: the bench
// depends only on the hosts it is measuring.
func clusterLimitForTarget(target string) string {
	switch target {
	case "", "both", "all":
		return ""
	}
	return target + "," + loadgenHost
}

// envOrDefault returns os.Getenv(k) if non-empty, otherwise d. Used
// for every bench/validate knob — keep the defaults next to the call
// site so each target's docstring reads as self-contained.
func envOrDefault(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

// requireAnsible returns a friendly error if ansible-playbook is not
// on PATH. Every cluster-driven target calls this first so the dev
// gets a one-line install hint instead of an opaque exec error.
func requireAnsible() error {
	if _, err := exec.LookPath("ansible-playbook"); err != nil {
		return fmt.Errorf("ansible not installed — run `brew install ansible` (see ansible/README.md)")
	}
	return nil
}

// crossCompileGoBinary builds a Go package for linux/<arch> from
// moduleDir. Output is written to outputPath (resolved to absolute
// before the build so a non-cwd moduleDir doesn't drop the binary in
// the wrong place). -trimpath + `-s -w` keep the binary reproducible
// and small; CGO_ENABLED=0 keeps it statically linked so the cluster
// nodes don't need a matching libc.
//
// extraArgs are spliced in before -o, so a caller can add build tags or
// -gcflags for a variant binary (the -tags=checkptr refapps) without the
// default job list changing shape.
func crossCompileGoBinary(moduleDir, pkgRel, outputPath, arch string, extraArgs ...string) error {
	absOut, err := filepath.Abs(outputPath)
	if err != nil {
		return err
	}
	args := []string{"build", "-trimpath", "-ldflags=-s -w"}
	args = append(args, extraArgs...)
	args = append(args, "-o", absOut, pkgRel)
	cmd := exec.Command("go", args...)
	cmd.Dir = moduleDir
	cmd.Env = append(os.Environ(),
		"GOOS=linux",
		"GOARCH="+arch,
		"CGO_ENABLED=0",
	)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	return recordGoVersion(absOut)
}

// recordGoVersion appends `go version <binary>` to the file named by
// GO_VERSION_RECORD, as "<file name>: go1.x.y", so that a run's artifact says
// which toolchain built each binary it measured. Unset: nothing is recorded.
func recordGoVersion(binary string) error {
	record := os.Getenv("GO_VERSION_RECORD")
	if record == "" {
		return nil
	}
	out, err := exec.Command("go", "version", binary).Output()
	if err != nil {
		return fmt.Errorf("go version %s: %w", binary, err)
	}
	f, err := os.OpenFile(record, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(filepath.Base(binary) + strings.TrimPrefix(string(out), binary)); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// raceCompileGoBinary builds pkgRel for linux/arch with -race. The race
// runtime is cgo, so unlike crossCompileGoBinary this needs a C compiler
// for the TARGET: the host's own for its arch, the GNU cross compiler
// (gcc-aarch64-linux-gnu / gcc-x86-64-linux-gnu) for the other. That is
// why the race variants are built on a GitHub-hosted runner, where an
// apt install is cheap and ephemeral, and shipped to the cluster as an
// artifact: the nodes have no Go, and each has only its own compiler.
// The result links glibc dynamically; the nodes' 2.43 is newer than
// ubuntu-latest's, so symbols resolve.
func raceCompileGoBinary(moduleDir, pkgRel, outputPath, arch string) error {
	absOut, err := filepath.Abs(outputPath)
	if err != nil {
		return err
	}
	// -tags=validation: the race tier's refapps carry the validation
	// counters (SQE checker, and the SEND_ZC exposure counters of
	// celeris#591) so a clean race_reports=0 can be paired with proof that
	// the instrumented branches actually ran (celeris#587); the tag adds
	// one atomic per event, never per request.
	cmd := exec.Command("go", "build", "-race", "-tags=validation", "-trimpath", "-ldflags=-s -w", "-o", absOut, pkgRel)
	cmd.Dir = moduleDir
	cmd.Env = append(os.Environ(),
		"GOOS=linux",
		"GOARCH="+arch,
		"CGO_ENABLED=1",
	)
	if cc := raceCrossCC(arch); cc != "" {
		cmd.Env = append(cmd.Env, "CC="+cc)
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// raceCrossCC names the C compiler for a linux/arch cgo build from this
// host: empty (the default cc) when the host already is that arch.
func raceCrossCC(arch string) string {
	if runtime.GOOS == "linux" && runtime.GOARCH == arch {
		return ""
	}
	switch arch {
	case "arm64":
		return "aarch64-linux-gnu-gcc"
	case "amd64":
		return "x86_64-linux-gnu-gcc"
	}
	return ""
}

// raceVariantName is the staged file name of a -race refapp: the slug
// and arch are what Deploy's prebuilt ingestion parses back out.
func raceVariantName(slug, arch string) string { return "refapp-" + slug + "-race-" + arch }

// collectPrebuiltRace reads a directory of raceVariantName files (the
// artifact BuildRaceRefapps produced on the GitHub-hosted runner) into
// the slug -> arch -> path map deploy.yml's refapp_race_binaries expects.
// Anything else in the directory is an error, not a skip: the validator
// discovers refapps by listing a directory, so a stray file would become
// a ninth slug on the nodes.
func collectPrebuiltRace(dir string) (map[string]map[string]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		m := raceVariantRe.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("prebuilt race dir %s: %q is not a refapp-<slug>-race-<arch> file", dir, e.Name())
		}
		abs, err := filepath.Abs(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		if out[m[1]] == nil {
			out[m[1]] = map[string]string{}
		}
		out[m[1]][m[2]] = abs
	}
	return out, nil
}

var raceVariantRe = regexp.MustCompile(`^refapp-([a-z0-9_]+)-race-(amd64|arm64)$`)

// Manifest mirrors the JSON written to /tmp/celeris-bench-manifest.json
// on each cluster node by the deploy playbook. The playbook is the
// source of truth for the on-disk shape — the field names here match
// `ansible/deploy.yml`'s `Persist deploy manifest` task verbatim.
//
//   - installed_packages: apt packages the playbook installed (so
//     cleanup can apt-purge them).
//   - prior_sysctl:       map of sysctl key → previous value, used to
//     restore kernel knobs the bench mutated.
//   - installed_toolchains: per-language toolchain dirs the playbook
//     created under bench_root (rust, bun, python, etc.). Each entry
//     is { lang, path, apt_pkgs }. Stored as a generic any so this
//     struct doesn't have to track the full schema as it evolves.
//   - fetched_versions:   pure-informational map of "always-latest"
//     resolutions (rustc, bun, python3.13, uv, ...) at deploy time.
type Manifest struct {
	InstalledPackages   []string          `json:"installed_packages,omitempty"`
	PriorSysctl         map[string]string `json:"prior_sysctl,omitempty"`
	InstalledToolchains []any             `json:"installed_toolchains,omitempty"`
	// FetchedVersions values are heterogeneous — each role writes
	// whatever the host's resolver returned. rustc / bun / uv stash
	// a version string; dbservices stashes a []string of image
	// digests. Decode loosely with `any` so Status doesn't choke
	// on either shape.
	FetchedVersions map[string]any `json:"fetched_versions,omitempty"`
}

// IsEmpty reports whether the manifest carries no installs / no
// sysctl mutations — i.e. the host is pristine from the bench's
// perspective even if the manifest file itself is present. A Go-only
// deploy on a fresh node produces an empty manifest because no
// toolchains/packages/sysctls are needed.
func (m Manifest) IsEmpty() bool {
	return len(m.InstalledPackages) == 0 &&
		len(m.PriorSysctl) == 0 &&
		len(m.InstalledToolchains) == 0 &&
		len(m.FetchedVersions) == 0
}

// manifestRead ssh's into host and dumps the bench manifest. Returns
// (false, zero, nil) when the manifest file is absent — that's how a
// freshly provisioned host looks. Returns (true, manifest, nil) when
// the file is present (which a Go-only deploy still produces, just
// with every field empty — call m.IsEmpty() to distinguish that
// case). Any SSH / JSON failure is surfaced as (false, zero, err).
//
// Routing:
//   - Always logs in as `mini` (matches inventory.yml ansible_user) —
//     bare-hostname SSH would inherit the current Mac user and fail
//     Tailscale SSH's local-user lookup.
//   - When CLUSTER_USE_LAN=1, targets the LAN IP directly (LACP fabric)
//     so Status() works even if Tailscale is offline / re-auth-pending.
func manifestRead(host string) (bool, Manifest, error) {
	var m Manifest
	target := sshUser + "@" + host
	if os.Getenv("CLUSTER_USE_LAN") == "1" {
		if ip := lanIPForHost(host); ip != "" {
			target = sshUser + "@" + ip
		}
	}
	// Use a sentinel marker so we can disambiguate "file absent" from
	// "file present but empty" — `cat … || true` collapses both to an
	// empty body without it.
	const marker = "__MANIFEST_ABSENT__"
	script := fmt.Sprintf("if [ -f %s ]; then cat %s; else printf '%%s' %s; fi",
		manifestRemote, manifestRemote, marker)
	cmd := exec.Command("ssh",
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=10",
		"-o", "StrictHostKeyChecking=accept-new",
		target,
		script,
	)
	out, err := cmd.Output()
	if err != nil {
		return false, m, fmt.Errorf("ssh %s: %w", target, err)
	}
	raw := strings.TrimSpace(string(out))
	if raw == marker || raw == "" {
		return false, m, nil
	}
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return false, m, fmt.Errorf("parse manifest from %s: %w", host, err)
	}
	return true, m, nil
}

// celerisVersion auto-detects the celeris release tag pinned in the
// caller's go.mod (fallback: env CELERIS_VERSION, then "dev"). Used
// to label result directories and the docs publish payload so a
// bench run is always traceable to a specific celeris version.
//
// Looks at the require block — `github.com/goceleris/celeris vX.Y.Z`
// — and returns the trimmed version. Returns ("dev", nil) if the
// dependency isn't present (e.g. running probatorium standalone).
func celerisVersion() (string, error) {
	if v := os.Getenv("CELERIS_VERSION"); v != "" {
		return v, nil
	}
	// Root go.mod first (probatorium standalone could pin celeris directly).
	if v := requireVersionFromFile("go.mod", "github.com/goceleris/celeris"); v != "" {
		return v, nil
	}
	// Fall back to the celeris ADAPTER's go.mod: probatorium's root module does
	// NOT require celeris (only the servers/celeris SUT does), so without this
	// the version degrades to "dev" even on a tagged release — which is exactly
	// what mislabeled the v1.5.5 publish (run dir "...-bench-dev"). The adapter
	// pin is the version actually benched, so use it for the run-dir name and
	// the publish version. PUBLISH_VERSION / CELERIS_VERSION still override.
	if v := requireVersionFromFile("servers/celeris/go.mod", "github.com/goceleris/celeris"); v != "" {
		return v, nil
	}
	return "dev", nil
}

// requireVersionFromFile returns the version pinned for modPath in the named
// go.mod, or "" when the file or require is absent. It matches the module path
// exactly (so "…/celeris" never matches "…/celeris/middleware/metrics") and
// only accepts a require line (version starts with "v"), so a `replace …=>…`
// directive for the same module is ignored.
func requireVersionFromFile(file, modPath string) string {
	data, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && fields[0] == modPath && strings.HasPrefix(fields[1], "v") {
			return fields[1]
		}
	}
	return ""
}

// goModRequireVersion returns the version pinned for modPath in the
// caller's go.mod, or "" when absent. Used to populate the v5.1
// BenchmarkConfig.loadgen_version from the require block without the
// env-override / "dev" fallback celerisVersion applies — an absent
// dependency should leave the field empty rather than misleading.
func goModRequireVersion(modPath string) string {
	data, err := os.ReadFile("go.mod")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && fields[0] == modPath {
			return fields[1]
		}
	}
	return ""
}

// prefixWriter prefixes every complete line with a tag and serialises writes
// through a shared mutex, so the two parallel arch passes (#168) interleave
// at line granularity instead of shredding each other mid-line. Partial lines
// are buffered until their newline arrives; flush emits any trailing remainder.
type prefixWriter struct {
	mu     *sync.Mutex
	w      io.Writer
	prefix string
	buf    []byte
}

func (p *prefixWriter) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := len(b)
	p.buf = append(p.buf, b...)
	for {
		i := bytes.IndexByte(p.buf, '\n')
		if i < 0 {
			break
		}
		if _, err := p.w.Write(append([]byte(p.prefix), p.buf[:i+1]...)); err != nil {
			return n, err
		}
		p.buf = p.buf[i+1:]
	}
	return n, nil
}

func (p *prefixWriter) flush() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.buf) > 0 {
		_, _ = p.w.Write(append([]byte(p.prefix), append(p.buf, '\n')...))
		p.buf = nil
	}
}
