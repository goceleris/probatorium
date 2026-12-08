package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The frozen harsh test suite on the cluster (.github/workflows/harsh-matrix-final.yml, its cluster half, and the host scripts in harshfinal/).
// These tests pin the shape of the workflow pair as text, and run the manifest check for real.

const (
	hmFinalCaller  = ".github/workflows/harsh-matrix-final.yml"
	hmFinalCluster = ".github/workflows/harsh-matrix-final-cluster.yml"
)

func hmFinalSrc(t *testing.T, file string) string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return withoutComments(string(b))
}

func TestHarshMatrixFinalOnlyRunsWhenDispatched(t *testing.T) {
	trig := func(src string) []string {
		blk := regexp.MustCompile(`(?ms)^on:\n(.*?)^\S`).FindStringSubmatch(src + "\nX")
		if blk == nil {
			t.Fatal("no on: block")
		}
		var out []string
		for _, m := range regexp.MustCompile(`(?m)^  ([a-z_]+):`).FindAllStringSubmatch(blk[1], -1) {
			out = append(out, m[1])
		}
		return out
	}
	caller, called := hmFinalSrc(t, hmFinalCaller), hmFinalSrc(t, hmFinalCluster)
	if got := trig(caller); !slices.Equal(got, []string{"workflow_dispatch"}) {
		t.Errorf("triggers of the caller = %v, want only workflow_dispatch", got)
	}
	if got := trig(called); !slices.Equal(got, []string{"workflow_call"}) {
		t.Errorf("triggers of the cluster half = %v, want only workflow_call", got)
	}
	for _, src := range []string{caller, called} {
		if strings.Contains(src, "schedule:") || strings.Contains(src, "cron:") || strings.Contains(src, "pull_request") {
			t.Error("a schedule or a pull request trigger")
		}
	}
	// the dispatch inputs are exactly the five of the plan and the top-up's optional list
	blk := regexp.MustCompile(`(?ms)^    inputs:\n(.*?)^permissions:`).FindStringSubmatch(caller)
	if blk == nil {
		t.Fatal("no inputs block")
	}
	var names []string
	for _, m := range regexp.MustCompile(`(?m)^      ([a-z_0-9]+):\n`).FindAllStringSubmatch(blk[1], -1) {
		names = append(names, m[1])
	}
	if want := []string{"celeris_sha", "host", "mode", "manifest_sha256", "reason", "topup_list"}; !slices.Equal(names, want) {
		t.Errorf("inputs = %v, want %v", names, want)
	}
	if !strings.Contains(caller, "options: [probe, smoke, final, rerun, supplementary, topup, ctlrerun]") || !strings.Contains(caller, "options: [msa2-server, msr1, both]") {
		t.Error("the mode or host options changed")
	}
}

// The group is entered by ONE job, behind the guard, and by nothing else; the cluster half names it nowhere.
func TestHarshMatrixFinalEntersTheGroupOnlyBehindTheGuard(t *testing.T) {
	caller, called := hmFinalSrc(t, hmFinalCaller), hmFinalSrc(t, hmFinalCluster)
	if strings.Contains(called, "concurrency:") || strings.Contains(called, "matrix-tier-cluster") {
		t.Error("the cluster half names the group: a second hold of matrix-tier-cluster would wait on the caller forever")
	}
	if regexp.MustCompile(`(?m)^concurrency:`).MatchString(caller) {
		t.Error("a WORKFLOW-level concurrency group enters at dispatch, before the guard looked")
	}
	if strings.Count(caller, "group: matrix-tier-cluster") != 1 || strings.Count(caller, "concurrency:") != 1 {
		t.Error("the group must be named exactly once, by the cluster job")
	}
	cluster := jobSection(t, caller, "cluster")
	for _, want := range []string{
		"group: matrix-tier-cluster", "cancel-in-progress: false", "needs: [plan, cluster-guard]",
		"needs.cluster-guard.result == 'success'", "needs.cluster-guard.outputs.attempt == github.run_attempt",
		"uses: ./.github/workflows/harsh-matrix-final-cluster.yml",
	} {
		if !strings.Contains(cluster, want) {
			t.Errorf("the cluster job lacks %q", want)
		}
	}
	guard := jobSection(t, caller, "cluster-guard")
	if !strings.Contains(guard, "guard -idle -dir") || strings.Contains(guard, "set +e") {
		t.Error("cluster-guard must run `stresstally guard -idle` and never swallow its exit code")
	}
	if !strings.Contains(jobSection(t, caller, "plan"), "bash harshfinal/check-manifest.sh \"$IN_MANIFEST\"") {
		t.Error("the plan job does not check the manifest the dispatch named")
	}
	if strings.Contains(caller, "self-hosted") || strings.Contains(caller, "cluster-runner-up") {
		t.Error("the caller reaches a cluster host outside its cluster job")
	}
	// the final, the rerun, the supplementary run, the top-up and the control re-run come from the default branch only
	plan := jobSection(t, caller, "plan")
	if !strings.Contains(plan, `if [ "$IN_MODE" = final ] || [ "$IN_MODE" = rerun ] || [ "$IN_MODE" = supplementary ] || [ "$IN_MODE" = topup ] || [ "$IN_MODE" = ctlrerun ]; then`) || !strings.Contains(plan, `"$REF" != "refs/heads/$DEFAULT_BRANCH"`) {
		t.Error("the plan does not restrict final and rerun to the default branch")
	}
	// the control commits the plan proves are those build.sh builds
	b, err := os.ReadFile("harshfinal/build.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, sha := range []string{"12985d6372f9fadb1c12940f30f5a21970855a36", "a1154a6c998235d41d791be69731ab05e540e05c"} {
		if !strings.Contains(plan, sha) || !strings.Contains(string(b), sha) {
			t.Errorf("control commit %s is not in both the plan job and build.sh", sha)
		}
	}
}

func TestHarshMatrixFinalPinsEveryActionAndReadsOnly(t *testing.T) {
	for _, file := range []string{hmFinalCaller, hmFinalCluster} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		uses := regexp.MustCompile(`(?m)^\s*(?:- )?uses:\s*(\S+)(.*)$`).FindAllStringSubmatch(src, -1)
		if len(uses) == 0 {
			t.Fatalf("%s: no uses: lines", file)
		}
		pinned := regexp.MustCompile(`^[\w.-]+/[\w.-]+@[0-9a-f]{40}$`)
		for _, u := range uses {
			if strings.HasPrefix(u[1], "./.github/") {
				continue
			}
			if !pinned.MatchString(u[1]) || !regexp.MustCompile(`^\s+# v\d`).MatchString(u[2]) {
				t.Errorf("%s: uses %s%s: pin by full commit sha with a # vX comment", file, u[1], u[2])
			}
		}
		perms := regexp.MustCompile(`(?m)^permissions:\n((?:[ ]+.*\n)+)`).FindStringSubmatch(src)
		if perms == nil || strings.TrimSpace(perms[1]) != "contents: read" {
			t.Errorf("%s: top-level permissions must be exactly contents: read, got %q", file, perms)
		}
		for _, m := range regexp.MustCompile(`(?m)^    permissions:\n((?:      .*\n)+)`).FindAllStringSubmatch(src, -1) {
			got := strings.Fields(m[1])
			if !slices.Equal(got, []string{"actions:", "read", "contents:", "read"}) && !slices.Equal(got, []string{"contents:", "read"}) {
				t.Errorf("%s: a job asks for permissions %v; only contents: read and actions: read are allowed", file, got)
			}
		}
		if strings.Contains(src, "pull_request_target") || strings.Contains(src, "secrets: inherit") {
			t.Errorf("%s: pull_request_target or secrets: inherit", file)
		}
	}
}

// Secrets reach the hosted bootstrap and teardown jobs only, never the host job; the caller passes the four the cluster composites need, by name.
func TestHarshMatrixFinalSecretsStayOffTheHosts(t *testing.T) {
	called := hmFinalSrc(t, hmFinalCluster)
	if got := jobsWithLine(called, `secrets\.`); !slices.Equal(got, []string{"bootstrap", "teardown"}) {
		t.Errorf("secrets are read in jobs %v; only bootstrap and teardown may read them", got)
	}
	caller := hmFinalSrc(t, hmFinalCaller)
	if got := jobsWithLine(caller, `secrets\.`); !slices.Equal(got, []string{"cluster"}) {
		t.Errorf("secrets are read in caller jobs %v; only the cluster job passes them on", got)
	}
	var names []string
	for _, m := range regexp.MustCompile(`secrets\.([A-Z_]+)`).FindAllStringSubmatch(caller, -1) {
		names = append(names, m[1])
	}
	slices.Sort(names)
	if want := []string{"CLUSTER_SSH_KEY", "RUNNER_PAT", "TS_OAUTH_CLIENT_ID", "TS_OAUTH_SECRET"}; !slices.Equal(names, want) {
		t.Errorf("the caller passes secrets %v, want exactly %v", names, want)
	}
}

func TestHarshMatrixFinalHostJobStaysWithinItsLimitsAndAlwaysUploads(t *testing.T) {
	caller, called := hmFinalSrc(t, hmFinalCaller), hmFinalSrc(t, hmFinalCluster)
	plan := jobSection(t, caller, "plan")
	for _, want := range []string{"probe) host_timeout=90 run_timeout=60", "smoke) host_timeout=240 run_timeout=200", "final) host_timeout=1500 run_timeout=1420", "rerun) host_timeout=600 run_timeout=540", "supplementary) host_timeout=120 run_timeout=100", "topup) host_timeout=440 run_timeout=360", "ctlrerun) host_timeout=120 run_timeout=75",
		`if [ "$IN_MODE" = topup ] && [ -n "$IN_TOPUP_LIST" ]; then host_timeout=830 run_timeout=750; fi`} {
		if !strings.Contains(plan, want) {
			t.Errorf("the plan lacks the limits %q", want)
		}
	}
	host := jobSection(t, called, "host")
	for _, want := range []string{
		"runs-on: [self-hosted, celeris-cluster, '${{ matrix.host }}']",
		"timeout-minutes: ${{ inputs.host_timeout }}",
		"timeout-minutes: ${{ inputs.run_timeout }}",
		"exec env --default-signal=INT,QUIT,HUP bash probatorium/harshfinal/run.sh",
		"fail-fast: false",
	} {
		if !strings.Contains(host, want) {
			t.Errorf("the host job lacks %q", want)
		}
	}
	// the upload and the teardown run whatever happened
	up := regexp.MustCompile(`(?s)- name: Upload the results area\n\s+if: (.*?)\n.*?retention-days: (\d+)`).FindStringSubmatch(host)
	if up == nil || !strings.Contains(up[1], "always()") || up[2] != "30" {
		t.Errorf("the host job's upload must run if: always() and keep 30 days, got %q", up)
	}
	if !strings.Contains(jobSection(t, called, "teardown"), "if: always()") {
		t.Error("teardown is not always()")
	}
	for _, j := range []string{"bootstrap", "host", "teardown"} {
		if !strings.Contains(jobSection(t, called, j), "timeout-minutes:") {
			t.Errorf("cluster job %s has no timeout", j)
		}
	}
	for _, j := range []string{"plan", "cluster-guard", "summary"} {
		if !strings.Contains(jobSection(t, caller, j), "timeout-minutes:") {
			t.Errorf("job %s has no timeout", j)
		}
	}
	if strings.Count(called, "self-hosted") != 1 {
		t.Error("the cluster half has more than one self-hosted job")
	}
}

// HM_S: the frozen scripts fall back to the laptop's scratchpad path unless HM_S is set. The first step that runs a harshfinal script exports it
// (paths.sh writes it to GITHUB_ENV), and every other script step comes after it.
func TestHarshMatrixFinalExportsHMSBeforeAnyScriptStarts(t *testing.T) {
	called := hmFinalSrc(t, hmFinalCluster)
	host := jobSection(t, called, "host")
	steps := regexp.MustCompile(`(?m)^      - `).Split(host, -1)[1:]
	first := -1
	for i, s := range steps {
		if strings.Contains(s, "harshfinal/") && strings.Contains(s, "run:") {
			if first < 0 {
				first = i
				if !strings.Contains(s, "harshfinal/paths.sh") {
					t.Errorf("the first script step is not paths.sh: %s", s)
				}
			}
		}
	}
	if first < 0 {
		t.Fatal("no script step")
	}
	if strings.Contains(host, "HM_S:") || strings.Contains(host, "laptop") {
		t.Error("the host job sets HM_S or names the laptop path in its own env")
	}
	paths, err := os.ReadFile("harshfinal/paths.sh")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(paths), `echo "HM_S=$run_dir/hm"`) || !strings.Contains(string(paths), `${GITHUB_ENV:-/dev/stdout}`) {
		t.Error("paths.sh does not export HM_S to GITHUB_ENV")
	}
	// every script that starts a frozen one refuses to run without HM_S
	for _, f := range []string{"verify.sh", "build.sh", "run.sh", "final-rerun-loop.sh"} {
		b, err := os.ReadFile(filepath.Join("harshfinal", f))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "hm_need_hms") && !strings.Contains(string(b), `HM_S:?`) {
			t.Errorf("harshfinal/%s does not require HM_S", f)
		}
	}
}

// Public text names none of the words the project keeps out of its comments, READMEs and workflows. The list is kept as hashes of the lowercased words, so
// this file does not spell them. The frozen files under harshfinal/F are not ours to edit.
func TestHarshMatrixFinalPublicTextHasNoInternalWords(t *testing.T) {
	banned := map[string]bool{}
	for _, h := range []string{
		"2d70999ae1805e4bcef9b4ab3a4b827f578c61740f30076fcdc35c7ae7f586b3",
		"df6b07176a9b17cc4c9afc257bd404732e7d09b76436c7890f7b7be14e579794",
		"9d74932bdb6f21dc7ab21d6fc5260f474e0d538571fba7a82b74ffe47e6f9a10",
		"fe14010b4fe83303852f0467c919ef9a7ca089b91e96e3aad7d426dd87079297",
		"49f756463ad9dcfb9b6ade54d7d6f15476e7214f46a65b4b0c55d46845b12f70",
		"72d0166b5707d129dc321e56692fe454c034552ee9e2b38f5a7f1c1306a632ea",
		"a8ef01283d653e4638daca3fae06abf52711122b2701dddb349310a574c263b9",
		"5d2d3ceb7abe552344276d47d36a8175b7aeb250a9bf0bf00e850cd23ecf2e43",
		"8e7973bde39aa070168f5eed9d5b231c95f8eddcaa0dc7554a1ae14b25545450",
		"8b53639f152c8fc6ef30802fde462ba0be9cf085f7580dc69efd72e002abbb35",
		"e788103ee15318fcd2af9b73b4ebbb33a903b020de7b307d71f5fed0f433e548",
	} {
		banned[h] = true
	}
	tok := regexp.MustCompile(`\[?[A-Za-z0-9]+\]?`)
	var files []string
	files = append(files, hmFinalCaller, hmFinalCluster)
	entries, err := os.ReadDir("harshfinal")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() && !strings.HasSuffix(e.Name(), ".sha256") && !strings.HasSuffix(e.Name(), ".txt") {
			files = append(files, filepath.Join("harshfinal", e.Name()))
		}
	}
	for _, d := range []string{"bin", "smoke"} {
		ents, _ := os.ReadDir(filepath.Join("harshfinal", d))
		for _, e := range ents {
			if !e.IsDir() {
				files = append(files, filepath.Join("harshfinal", d, e.Name()))
			}
		}
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, l := range strings.Split(string(b), "\n") {
			for _, w := range tok.FindAllString(l, -1) {
				sum := sha256.Sum256([]byte(strings.ToLower(w)))
				if banned[hex.EncodeToString(sum[:])] {
					t.Errorf("%s:%d: a word the project keeps out of public text: %q", f, i+1, w)
				}
			}
		}
	}
}

// The shipped files match MANIFEST-CLUSTER.sha256 and the copy of F matches the laptop's manifest, exactly as the plan job and the host check them.
func TestHarshMatrixFinalManifestVerifies(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash")
	}
	out, err := exec.Command("bash", "harshfinal/check-manifest.sh").CombinedOutput()
	if err != nil {
		t.Fatalf("manifest check failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "manifest check OK") {
		t.Errorf("unexpected output:\n%s", out)
	}
}

// The supplementary run (harshfinal/supp, mode=supplementary): the amended copy of k_test.go differs from the frozen one only in the declared hunks, the twelve
// cells are frozen lines byte for byte, and the amended rule can fail (its unit test, which also fails when the rule is replaced by the frozen condition).
func TestHarshMatrixFinalSupplementary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash")
	}
	if out, err := exec.Command("python3", "-I", "harshfinal/supp/check.py", "all").CombinedOutput(); err != nil {
		t.Fatalf("harshfinal/supp/check.py all failed: %v\n%s", err, out)
	} else {
		t.Logf("%s", out)
	}
	// harshfinal is a module of its own: the rule and its unit test are one package there, and go test compiles them without celeris
	cmd := exec.Command("go", "test", "-count=1", "./supp/rule/")
	cmd.Dir = "harshfinal"
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go test ./supp/rule/ in harshfinal failed: %v\n%s", err, out)
	}
	called := hmFinalSrc(t, hmFinalCluster)
	if !strings.Contains(jobSection(t, called, "host"), "inputs.mode == 'smoke' || inputs.mode == 'final' || inputs.mode == 'supplementary'") {
		t.Error("the host job does not build the test binaries for mode supplementary")
	}
	b, err := os.ReadFile("harshfinal/build.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"bin-amended/hm.test", `"$FH/build_final.sh" amended`, "supp/assemble.sh"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("harshfinal/build.sh lacks %q: the supplementary run must build its own binary set", want)
		}
	}
}

// The top-up and the control re-run (harshfinal/topup, modes topup and ctlrerun): the lists are the declared files, each line one frozen lane line, the expander and the
// round-by-round assembler have their selftests, the control re-run is refused for any host but msa2-server, and the build step runs for both modes; the two named
// lists of the dispatch input topup_list are the files of the pull request, and the input is checked by the plan and handed to run.sh.
func TestHarshMatrixFinalTopup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash")
	}
	for _, args := range [][]string{{"-I", "harshfinal/topup/expand.py", "--selftest"}, {"-I", "harshfinal/topup/assemble.py", "--selftest"}} {
		cmd := exec.Command("python3", args...)
		cmd.Env = append(os.Environ(), "TMPDIR="+t.TempDir())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("python3 %v failed: %v\n%s", args, err, out)
		}
	}
	for list, want := range map[string]string{
		"harshfinal/topup/lists/msr1.runs.tsv":        "6f44125262fd5658bb496d0edc728d36178f50d8e1d67a421b48a70a7f1f3a94",
		"harshfinal/topup/lists/msa2-server.runs.tsv": "e3c1b84212ebc42fd0bb03f93884d753818400a12aa814ab82420e61e7ec5793",
	} {
		b, err := os.ReadFile(list)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		if got := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("%s has sha256 %s, the declaration says %s", list, got, want)
		}
	}
	// the two named lists (dispatch input topup_list): their hashes, their sizes (every line one frozen lane line, by the expander), each carries the control runs
	// its close-after and D-shape runs are read against (expand.py controls), and the routed list is exactly the started-server list without its K-lane tests
	named := map[string]struct {
		sum  string
		runs int
	}{
		"harshfinal/topup/lists/started-server.runs.tsv":  {"05953a27a4597f35c7507632bfc60bba4123e90a58431f2b220498e4ec77b21b", 105},
		"harshfinal/topup/lists/routed-requests.runs.tsv": {"a143451a258650b1a620643dcbb8b12c23621477739782aea18a66a7a36ebdfd", 78},
	}
	for list, want := range named {
		b, err := os.ReadFile(list)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		if got := hex.EncodeToString(sum[:]); got != want.sum {
			t.Errorf("%s has sha256 %s, want %s", list, got, want.sum)
		}
		out := filepath.Join(t.TempDir(), "lanes")
		cmd := exec.Command("python3", "-I", "harshfinal/topup/expand.py", "topup", list, out)
		if o, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("expand.py topup %s: %v\n%s", list, err, o)
		}
		exp, err := os.ReadFile(filepath.Join(out, "EXPANDED.tsv"))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(string(exp), "\n"); got != want.runs {
			t.Errorf("%s expands to %d repetitions, want %d (one per run)", list, got, want.runs)
		}
		if o, err := exec.Command("python3", "-I", "harshfinal/topup/expand.py", "controls", list).CombinedOutput(); err != nil {
			t.Errorf("%s does not carry its control runs: %v\n%s", list, err, o)
		}
		// the guard: the same list without any one of its control runs is refused
		b = []byte(strings.TrimSuffix(string(b), "\n"))
		lines := strings.Split(string(b), "\n")
		nctl := 0
		for i, l := range lines {
			if !strings.HasPrefix(l, "ctl-") {
				continue
			}
			nctl++
			cut := filepath.Join(t.TempDir(), "cut.runs.tsv")
			if err := os.WriteFile(cut, []byte(strings.Join(slices.Concat(lines[:i:i], lines[i+1:]), "\n")+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			o, err := exec.Command("python3", "-I", "harshfinal/topup/expand.py", "controls", cut).CombinedOutput()
			if err == nil || !strings.Contains(string(o), strings.Fields(l)[0]) {
				t.Errorf("%s without %s was not refused by the control guard: %v\n%s", list, strings.Fields(l)[0], err, o)
			}
		}
		if nctl == 0 {
			t.Errorf("%s carries no control run", list)
		}
	}
	started, _ := os.ReadFile("harshfinal/topup/lists/started-server.runs.tsv")
	routed, _ := os.ReadFile("harshfinal/topup/lists/routed-requests.runs.tsv")
	var keep []string
	for i, l := range strings.Split(strings.TrimSuffix(string(started), "\n"), "\n") {
		if c := strings.Split(l, "\t"); i == 0 || (len(c) == 6 && !strings.HasPrefix(strings.Fields(c[4])[2], "TestK")) {
			keep = append(keep, l)
		}
	}
	if strings.Join(keep, "\n")+"\n" != string(routed) {
		t.Error("routed-requests.runs.tsv is not the started-server list without its K-lane runs")
	}
	caller, called := hmFinalSrc(t, hmFinalCaller), hmFinalSrc(t, hmFinalCluster)
	plan := jobSection(t, caller, "plan")
	if !strings.Contains(plan, `[ "$IN_MODE" = ctlrerun ] && [ "$IN_HOST" != msa2-server ]`) {
		t.Error("the plan does not refuse a control re-run for a host but msa2-server")
	}
	for _, want := range []string{
		"IN_TOPUP_LIST: ${{ inputs.topup_list }}",
		`[ "$IN_MODE" = topup ] || { echo "::error::topup_list is for mode topup only`,
		`[[ "$IN_TOPUP_LIST" =~ ^[a-z0-9][a-z0-9-]*\.runs\.tsv$ ]]`,
		`python3 -I harshfinal/topup/expand.py topup "$tl"`,
		`python3 -I harshfinal/topup/expand.py controls "$tl"`,
		`echo "topup_list=$IN_TOPUP_LIST"`,
	} {
		if !strings.Contains(plan, want) {
			t.Errorf("the plan lacks %q", want)
		}
	}
	if !strings.Contains(jobSection(t, caller, "cluster"), "topup_list: ${{ needs.plan.outputs.topup_list }}") {
		t.Error("the caller does not pass the plan's topup_list to the cluster half")
	}
	if !strings.Contains(jobSection(t, called, "host"), "HM_TOPUP_LIST: ${{ inputs.topup_list }}") {
		t.Error("the host job does not hand topup_list to run.sh as HM_TOPUP_LIST")
	}
	// a top-up of the host lists (no topup_list) carries one line about its close-after and D-shape rows: in the plan's job summary and, through topup/note.sh
	// after the assembler, on top of the master tables; a named list gets none
	const hostListNote = "Close-after and D-shape rows of this topup are read against the controls of the run named in the 5 Dec declaration (TOPUP-DECLARATION-20261205.md); they are not a verdict by themselves."
	if o, err := exec.Command("bash", "harshfinal/topup/note.sh", "--print").Output(); err != nil || string(o) != hostListNote+"\n" {
		t.Errorf("topup/note.sh --print = %q, %v", o, err)
	}
	if !strings.Contains(plan, `if [ "$IN_MODE" = topup ] && [ -z "$IN_TOPUP_LIST" ]; then echo "- $(bash harshfinal/topup/note.sh --print)"; fi`) {
		t.Error("the plan's job summary does not carry the host-list line for a top-up without topup_list")
	}
	md := t.TempDir()
	for _, f := range []string{"MASTER.md", "MASTER-t1.md"} {
		if err := os.WriteFile(filepath.Join(md, f), []byte("# table\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if o, err := exec.Command("bash", "harshfinal/topup/note.sh", filepath.Join(md, "MASTER.md")).CombinedOutput(); err != nil {
			t.Fatalf("note.sh: %v\n%s", err, o)
		}
	}
	for _, f := range []string{"MASTER.md", "MASTER-t1.md"} {
		if b, _ := os.ReadFile(filepath.Join(md, f)); string(b) != hostListNote+"\n\n# table\n" {
			t.Errorf("%s after note.sh (twice) = %q", f, b)
		}
	}
	if rs, err := os.ReadFile("harshfinal/run.sh"); err != nil || !strings.Contains(string(rs), `if [ "$mode" = topup ] && [ -z "${HM_TOPUP_LIST:-}" ] && [ -f "$MASTER" ]; then
    bash "$HF/topup/note.sh" "$MASTER"`) {
		t.Error("run.sh does not put the host-list line on the master table of a top-up without topup_list")
	}
	if rs, err := os.ReadFile("harshfinal/run.sh"); err != nil || !strings.Contains(string(rs), `local name=${HM_TOPUP_LIST:-$HM_HOST.runs.tsv}`) || !strings.Contains(string(rs), `python3 "$HF/topup/expand.py" controls "$list"`) {
		t.Error("run.sh does not take its top-up list from HM_TOPUP_LIST, or does not check its control runs")
	}
	if !strings.Contains(jobSection(t, called, "host"), "inputs.mode == 'topup' || inputs.mode == 'ctlrerun'") {
		t.Error("the host job does not build the test binaries for the top-up and the control re-run")
	}
}

// Docker is left exactly as the benchmark flow leaves it: the bootstrap prepares it through the dbservices role and the install manifest, the host job
// removes its own objects by exact name whatever happened, and the teardown repeats that and runs the pristine check after the cleanup.
func TestHarshMatrixFinalLeavesDockerAsFound(t *testing.T) {
	called := hmFinalSrc(t, hmFinalCluster)
	boot := jobSection(t, called, "bootstrap")
	if !strings.Contains(boot, "harshfinal/docker-prepare.yml") || !strings.Contains(boot, "ANSIBLE_ROLES_PATH: ansible/roles") {
		t.Error("the bootstrap does not prepare Docker through harshfinal/docker-prepare.yml (the dbservices role)")
	}
	if !strings.Contains(boot, `[ "$HM_MODE" != probe ] || prepare=report`) {
		t.Error("a probe must only report on Docker, never install")
	}
	if strings.Contains(called, "HM_DOCKER_INSTALL") {
		t.Error("the host job must not install Docker (HM_DOCKER_INSTALL): the bootstrap does, through the manifest")
	}
	host := jobSection(t, called, "host")
	rm := regexp.MustCompile(`(?s)- name: Remove what this run created, by exact name\n\s+if: (.*?)\n.*?run: (.*?)\n`).FindStringSubmatch(host)
	if rm == nil || !strings.Contains(rm[1], "always()") || !strings.Contains(rm[2], "docker-state.sh remove") {
		t.Errorf("the host job's removal step must run if: always() and call docker-state.sh remove, got %q", rm)
	}
	if strings.Index(host, "Remove what this run created") > strings.Index(host, "Upload the results area") {
		t.Error("the removal must come before the upload")
	}
	down := jobSection(t, called, "teardown")
	i, j := strings.Index(down, "cluster-runner-down"), strings.Index(down, "harshfinal/docker-teardown.yml")
	if i < 0 || j < i {
		t.Error("the pristine check must run after cluster-runner-down (the cleanup that purges the manifest's packages)")
	}
	if !regexp.MustCompile(`(?s)Remove what the final created by exact name, and prove the hosts are pristine\n\s+if: always\(\)`).MatchString(down) {
		t.Error("the teardown's removal and pristine check must run if: always()")
	}
	for _, f := range []string{"harshfinal/docker-state.sh", "harshfinal/docker-prepare.yml", "harshfinal/docker-teardown.yml"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if regexp.MustCompile(`docker\s+(\w+\s+)?prune`).MatchString(withoutComments(string(b))) {
			t.Errorf("%s calls a docker prune: only our own objects, by exact name, may be removed", f)
		}
	}
}
