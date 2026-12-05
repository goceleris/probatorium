package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Mode bench of the cluster host job (cluster-host.sh, bench-obs.sh) and its
// report (benchreport.sh), run for real with fakes for go, the test binary
// and benchstat. Linux only, like the other host script tests.

// fakeBenchBin is a benchmark test binary: it records its arguments and its
// directory, and prints go's benchmark format. An arm whose checkout dir name
// ends in -NOBENCH prints no benchmark line (a regexp that matched nothing).
const fakeBenchBin = `#!/usr/bin/env bash
printf '%s | %s\n' "$PWD" "$*" >>"$FAKE_BENCH_LOG"
case "$PWD" in *celeris-B/*) [ -z "${FAKE_B_SILENT-}" ] || { printf 'PASS\n'; exit 0; } ;; esac
printf 'goos: linux\ngoarch: amd64\npkg: example.com/p\ncpu: fake\n'
printf 'BenchmarkPublish/subs=0-1 \t 1000\t %s ns/op\t 0 B/op\t 0 allocs/op\n' "$((10 + RANDOM % 3))"
printf 'PASS\n'
`

func newBenchHost(t *testing.T, arms ...string) timingHost {
	t.Helper()
	h := newTimingHost(t, arms...)
	writeExec(t, filepath.Join(h.dir, "pkg.test"), fakeBenchBin)
	for _, a := range arms {
		if err := os.MkdirAll(filepath.Join(h.dir, "celeris-"+a, "middleware", "sse"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(h.dir, "celeris-"+a, "middleware", "sse", "x.go"), "package sse\n")
	}
	log := filepath.Join(h.dir, "bench.log")
	h.env["FAKE_BENCH_LOG"] = log
	h.env["STRESS_MODE"] = "bench"
	h.env["STRESS_PACKAGES"] = "./middleware/sse"
	h.env["STRESS_RUN"] = "^BenchmarkPublish$"
	h.env["STRESS_FLAGS"] = "-benchtime=10ms"
	h.env["STRESS_TIMEOUT"] = "1m"
	return h
}

func benchLogPath(h timingHost, arm string, block int) string {
	return filepath.Join(h.env["STRESS_LOG_DIR"], arm+"__"+h.env["STRESS_ARCH"]+"__"+string(rune('0'+block))+".bench")
}

func TestBenchHostJobRunsThePrebuiltBinariesInThePlannedOrder(t *testing.T) {
	h := newBenchHost(t, "A", "B")
	h.env["STRESS_SEQUENCE"] = "A:1:11 B:1:11 B:2:12 A:2:12"
	out, code := runBash(t, h.dir, h.env, `bash "$1"`, script(t, "cluster-host.sh"))
	if code != 0 {
		t.Fatalf("cluster-host.sh: exit %d\n%s", code, out)
	}
	// go only builds (once per arm); the observations are the binaries.
	var builds int
	for _, c := range h.goCalls(t) {
		_, args, _ := strings.Cut(c, " ")
		switch {
		case strings.HasPrefix(args, "test -c "):
			builds++
			if !slices.Contains(strings.Fields(args), "-trimpath") {
				t.Errorf("a bench build without -trimpath: %s", c)
			}
			if !strings.Contains(args, "./middleware/sse") {
				t.Errorf("a bench build of another package: %s", c)
			}
		case strings.HasPrefix(args, "test "):
			t.Errorf("go test ran as an observation (a bench runs the prebuilt binary): %s", c)
		}
	}
	if builds != 2 {
		t.Errorf("%d builds, want 2", builds)
	}
	b, err := os.ReadFile(h.env["FAKE_BENCH_LOG"])
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		dir, args, _ := strings.Cut(l, " | ")
		order = append(order, filepath.Base(strings.TrimSuffix(strings.TrimSuffix(dir, "/sse"), "/middleware")))
		for _, want := range []string{"-test.run ^$", "-test.bench ^BenchmarkPublish$", "-test.benchmem", "-test.count 1", "-test.benchtime=10ms", "-test.timeout 1m"} {
			if !strings.Contains(args, want) {
				t.Errorf("binary args %q lack %q", args, want)
			}
		}
		if !strings.Contains(dir, "/middleware/sse") {
			t.Errorf("the binary ran in %s, want the arm's package dir", dir)
		}
	}
	if !slices.Equal(order, []string{"celeris-A", "celeris-B", "celeris-B", "celeris-A"}) {
		t.Errorf("observations in %v, want A B B A", order)
	}
	for _, tok := range strings.Fields(h.env["STRESS_SEQUENCE"]) {
		p := strings.Split(tok, ":")
		blk := int(p[1][0] - '0')
		log, err := os.ReadFile(benchLogPath(h, p[0], blk))
		if err != nil {
			t.Fatal(err)
		}
		s := string(log)
		for _, want := range []string{"# bench-header: arm=" + p[0], "# bench-header: block=" + p[1], "# bench-header: binary_sha256=", "# bench-header: cpuset=1", "BenchmarkPublish/subs=0-1", "# bench-trailer: exit=0 wall_ns="} {
			if !strings.Contains(s, want) {
				t.Errorf("%s log lacks %q:\n%s", tok, want, s)
			}
		}
	}

	// The report: one benchstat input per arm, in block order, and the
	// pinned benchstat run on them (a stub that prints its arguments).
	stub := filepath.Join(h.dir, "benchstat-stub")
	writeExec(t, stub, "#!/usr/bin/env bash\necho \"benchstat $*\"\nfor f in \"${@#*=}\"; do echo \"-- $f: $(grep -c '^Benchmark' \"$f\") results\"; done\n")
	rep := filepath.Join(h.dir, "report")
	plan := `{"arms":[{"name":"A","ref":"x"},{"name":"B","ref":"y"}],"cases":[{"run":"^BenchmarkPublish$","packages":["./middleware/sse"],"shards":2,"cpus":1}]}`
	out, code = runBash(t, h.dir, map[string]string{"BENCHSTAT": stub, "STRESS_PLAN": plan, "PATH": os.Getenv("PATH")},
		`bash "$1" "$2" "$3"`, script(t, "benchreport.sh"), h.env["STRESS_LOG_DIR"], rep)
	if code != 0 {
		t.Fatalf("benchreport.sh: exit %d\n%s", code, out)
	}
	for _, want := range []string{"## " + h.env["STRESS_ARCH"], "benchstat A=", "B=", "A.txt: 2 results", "B.txt: 2 results",
		"are the same commit and the same test binary", "problems noted: 0"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(rep, h.env["STRESS_ARCH"], "A.txt")); err != nil {
		t.Error(err)
	}
}

// A regexp that matches nothing in one tree must stop the job after the first
// block, not after every block.
func TestBenchHostJobStopsWhenAnArmHasNoBenchmarkResult(t *testing.T) {
	h := newBenchHost(t, "A", "B")
	h.env["FAKE_B_SILENT"] = "1"
	h.env["STRESS_SEQUENCE"] = "A:1:11 B:1:11 B:2:12 A:2:12"
	out, code := runBash(t, h.dir, h.env, `bash "$1"`, script(t, "cluster-host.sh"))
	if code != 1 {
		t.Fatalf("exit %d, want 1\n%s", code, out)
	}
	if !strings.Contains(out, "no benchmark result for arm(s) B") {
		t.Errorf("the error does not name arm B:\n%s", out)
	}
	if _, err := os.Stat(benchLogPath(h, "A", 2)); err == nil {
		t.Error("block 2 ran after the first block found no result for B")
	}
}

// Fewer CPUs of the fastest class than asked for refuses every observation
// before anything is built or run.
func TestBenchHostJobRefusesWithoutEnoughCPUs(t *testing.T) {
	h := newBenchHost(t, "A", "B")
	h.env["STRESS_SEQUENCE"], h.env["STRESS_CPUS"] = "A:1:11 B:1:11", "8"
	out, code := runBash(t, h.dir, h.env, `bash "$1"`, script(t, "cluster-host.sh"))
	if code != 1 {
		t.Errorf("exit %d, want 1\n%s", code, out)
	}
	if _, err := os.Stat(h.env["FAKE_BENCH_LOG"]); err == nil {
		t.Error("a binary ran on a refused bench")
	}
	log, err := os.ReadFile(benchLogPath(h, "A", 1))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(string(log), "# bench-header: refused=") || !strings.Contains(string(log), "# bench-trailer: exit=refused") {
		t.Errorf("the refused observation does not say so:\n%s", log)
	}
}

// bench-obs.sh alone: -tags is a build flag and is not passed to the binary;
// any other flag is refused; the env tokens reach the binary.
func TestBenchObsFlagsAndEnv(t *testing.T) {
	linuxOnly(t)
	dir := t.TempDir()
	bin := filepath.Join(dir, "b.test")
	writeExec(t, bin, "#!/usr/bin/env bash\necho \"args: $*\"\necho \"env: ${CELERIS_X-unset}\"\necho 'BenchmarkZ-1 1 1 ns/op'\n")
	ts := filepath.Join(dir, "ts")
	writeExec(t, ts, "#!/usr/bin/env bash\nshift 2\nexec \"$@\"\n") // taskset -c SET cmd...
	env := map[string]string{
		"STRESS_LOG": filepath.Join(dir, "o.bench"), "STRESS_CASE": "A", "STRESS_SHARD": "1", "STRESS_ARCH": "x86", "STRESS_CELERIS_SHA": testSHA,
		"STRESS_BENCH_BIN": bin, "STRESS_BENCH_DIR": dir, "STRESS_RUN": "^BenchmarkZ$", "STRESS_COUNT": "2", "STRESS_TIMEOUT": "30s",
		"STRESS_FLAGS": "-tags=foo -benchtime=3x", "STRESS_ENV": "CELERIS_X=1", "STRESS_CPUSET": "1", "STRESS_TASKSET": ts,
	}
	out, code := runBash(t, dir, env, `bash "$1"`, script(t, "bench-obs.sh"))
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	b, _ := os.ReadFile(env["STRESS_LOG"])
	for _, want := range []string{"-test.count 2", "-test.benchtime=3x", "env: 1", "BenchmarkZ-1", "# bench-trailer: exit=0"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("log lacks %q:\n%s", want, b)
		}
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "args:") && strings.Contains(l, "tags") {
			t.Errorf("-tags reached the binary: %s", l)
		}
	}
	env["STRESS_LOG"], env["STRESS_FLAGS"] = filepath.Join(dir, "o2.bench"), "-short"
	if out, code := runBash(t, dir, env, `bash "$1"`, script(t, "bench-obs.sh")); code != 1 || !strings.Contains(out, "not a bench flag") {
		t.Errorf("-short: exit %d, want a refusal\n%s", code, out)
	}
}

// leftovers.sh, the bench host job's last check: a process whose cwd or exe is
// under the job's roots is listed, killed and fails the step; this step's own
// shell and commands, and processes elsewhere, are not.
func TestLeftoversFindsProcessesOfTheJobOnly(t *testing.T) {
	linuxOnly(t)
	root := t.TempDir()
	ws := filepath.Join(root, "work", "ws")
	rt := filepath.Join(root, "work", "tmp")
	gt := filepath.Join(root, "gotmp")
	other := filepath.Join(root, "elsewhere")
	for _, d := range []string{ws, rt, gt, other, filepath.Join(ws, "celeris-A", "sub")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	env := func(extra map[string]string) map[string]string {
		m := map[string]string{"GITHUB_WORKSPACE": ws, "RUNNER_TEMP": rt, "STRESS_GO_TMPDIR": gt, "LEFTOVERS_WAIT_SECONDS": "1"}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}

	// Nothing of the job alive, and a process elsewhere is never listed. The
	// step's own shell (cwd = the workspace) is not a leftover either.
	bystander := exec.Command("sleep", "300")
	bystander.Dir = other
	if err := bystander.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bystander.Process.Kill(); _ = bystander.Wait() })
	out, code := runBash(t, ws, env(nil), `bash "$1"`, script(t, "leftovers.sh"))
	if code != 0 || !strings.Contains(out, "no process of this job is alive") {
		t.Fatalf("clean case: exit %d\n%s", code, out)
	}

	// One by working directory (a go test child) and one by executable (a test
	// binary run from another directory), each in a session of its own.
	cwdProc := exec.Command("setsid", "sleep", "300")
	cwdProc.Dir = filepath.Join(ws, "celeris-A", "sub")
	if err := cwdProc.Start(); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(gt, "bench", "A.test")
	sleepPath, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(sleepPath)
	if err != nil {
		t.Fatal(err)
	}
	writeExec(t, bin, string(b))
	exeProc := exec.Command(bin, "300")
	exeProc.Dir = other
	if err := exeProc.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cwdProc.Process.Kill()
		_ = cwdProc.Wait()
		_ = exeProc.Process.Kill()
		_ = exeProc.Wait()
	})
	out, code = runBash(t, ws, env(map[string]string{"LEFTOVERS_KILL": "0"}), `bash "$1"`, script(t, "leftovers.sh"))
	if code != 1 {
		t.Fatalf("exit %d, want 1\n%s", code, out)
	}
	for _, want := range []string{"::error::leftovers:", strconv.Itoa(cwdProc.Process.Pid) + " ", strconv.Itoa(exeProc.Process.Pid) + " ", "A.test"} {
		if !strings.Contains(out, want) {
			t.Errorf("the listing lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, strconv.Itoa(bystander.Process.Pid)+" ") {
		t.Errorf("a process outside the job's roots was listed:\n%s", out)
	}
	if !alive(cwdProc.Process.Pid) || !alive(exeProc.Process.Pid) {
		t.Error("LEFTOVERS_KILL=0 must not kill")
	}

	// Default: listed, killed, still a failure.
	out, code = runBash(t, ws, env(nil), `bash "$1"`, script(t, "leftovers.sh"))
	if code != 1 || !strings.Contains(out, "SIGKILL sent to "+strconv.Itoa(cwdProc.Process.Pid)) {
		t.Fatalf("kill case: exit %d\n%s", code, out)
	}
	_, _ = cwdProc.Process.Wait()
	_, _ = exeProc.Process.Wait()
	if alive(cwdProc.Process.Pid) || alive(exeProc.Process.Pid) {
		t.Error("the leftovers are still alive after the kill")
	}
	if out, code = runBash(t, ws, env(nil), `bash "$1"`, script(t, "leftovers.sh")); code != 0 {
		t.Errorf("after the kill: exit %d\n%s", code, out)
	}
	if !alive(bystander.Process.Pid) {
		t.Error("the bystander was killed")
	}
}

// A root that would match everything is refused.
func TestLeftoversRefusesWideRoots(t *testing.T) {
	linuxOnly(t)
	out, code := runBash(t, t.TempDir(), map[string]string{"GITHUB_WORKSPACE": "/tmp", "RUNNER_TEMP": "/tmp/x/y"}, `bash "$1"`, script(t, "leftovers.sh"))
	if code != 2 || !strings.Contains(out, "refusing the root") {
		t.Errorf("exit %d\n%s", code, out)
	}
}
