package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// WACBENCH lane (22 Dec 2026; lane branch only, never for main): tests for the
// in-process benchmark pair of celeris#1766 / #1771 that runs as a timing of
// three arms (MAIN, TWIN = the A/A control on the same commit, FIX) with the
// overlay test files tools/stresstally/_overlay/bench_wac1766_test.go,
// bench_wac1766_cors_test.go and bench_wac1766_cluster_overlay_test.go in the package ".".

const (
	wacMain = "0f0ca768e1f3e513a4f416f05a4570bcbcf3aa47"
	wacFix  = "ae2d555d3d43f3469ec0c58e6658023814d1d6b6"
	// The pins of the three overlay files: a change to any is a new test of
	// the lane, so it must change this test too.
	wacBenchSHA   = "3605bc109338b4e794e2b00349229458c8575adf41d45b75ba24747179b5e089"
	wacWrapperSHA = "e1731ef9d56c6559ffd8cf0a3d45ee3708568ecbc4cb6dde0f3b1a2b1b5263fa"
	wacCorsSHA    = "c9a5bcb9043ddb96edd2dc9a6a020c1ff162eea17e6bd1ad1eba503b385f614e"
)

func wacInputs(refSep string) Inputs {
	return Inputs{
		Target: "cluster", Mode: "timing",
		CelerisRef: "MAIN=" + wacMain + refSep + "TWIN=" + wacMain + refSep + "FIX=" + wacFix,
		Packages:   ".", Run: "^TestWAC1766ClusterRun$", Count: "1", Shards: "12", Arches: "both",
		Memlock: "default", Race: "false", Timeout: "10m", Timing: "cpus=1 pmu=optional",
		Extra: "-cpu=1 CELERIS_WAC1766_BENCHTIME=1s CELERIS_WAC1766_REPS=3",
	}
}

// The dispatch of the lane is planned as the workflow plans it: 3 arms, 12
// blocks, so 36 observations per host (12 per arm), both hosts, and a host job
// bound under the 480 minutes a cluster run may hold.
func TestWACBenchPlanAcceptsTheLaneDispatch(t *testing.T) {
	for name, sep := range map[string]string{"comma": ",", "space": " "} {
		t.Run(name, func(t *testing.T) {
			p, err := planDispatch(wacInputs(sep))
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			if !p.IsCluster() || !p.IsTiming() || len(p.Arms) != 3 {
				t.Fatalf("not a 3-arm cluster timing: %+v", p)
			}
			for i, want := range []Arm{{"MAIN", wacMain}, {"TWIN", wacMain}, {"FIX", wacFix}} {
				if p.Arms[i] != want {
					t.Errorf("arm %d = %+v, want %+v", i, p.Arms[i], want)
				}
			}
			c := p.Cases[0]
			if !slices.Equal(c.Packages, []string{"."}) || c.Run != "^TestWAC1766ClusterRun$" || c.Count != 1 || c.Shards != 12 ||
				!slices.Equal(c.Flags, []string{"-cpu=1"}) || !slices.Equal(c.Env, []string{"CELERIS_WAC1766_BENCHTIME=1s", "CELERIS_WAC1766_REPS=3"}) ||
				c.CPUs != 1 || c.PMU != "optional" || c.Memlock != "unlimited" || c.Timeout != "10m" || c.Race {
				t.Errorf("case %+v", c)
			}
			seq := p.Sequence(1)
			if len(seq) != 36 {
				t.Fatalf("%d observations per host, want 36", len(seq))
			}
			per := map[string]int{}
			for _, tok := range seq {
				per[strings.SplitN(tok, ":", 2)[0]]++
			}
			if per["MAIN"] != 12 || per["TWIN"] != 12 || per["FIX"] != 12 {
				t.Errorf("observations per arm %v, want 12 each", per)
			}
			es := p.HostEntries(1)
			if len(es) != 2 || es[0].Host == es[1].Host {
				t.Fatalf("host entries %+v, want two hosts (msa2-server x86, msr1 arm64)", es)
			}
			if m := hostJobMinutes(p); m != 430 || m > maxClusterJobMinutes {
				t.Errorf("host job bound %d minutes, want 430 (limit %d): %s", m, maxClusterJobMinutes, hostJobFormula(p))
			}
			t.Logf("%d observations per host, hosts %s and %s, host job bound %d min of %d: %s", len(seq), es[0].Host, es[1].Host, hostJobMinutes(p), maxClusterJobMinutes, hostJobFormula(p))
		})
	}
}

// The chain's queue form (cluster-sequence-v160.sh): a queue line carries `-f key=value` tokens split on single spaces, so no value may hold a space. The arms are comma
// separated (the plan.go hunk of this lane) and the two inputs that would have held spaces are single tokens: extra=-cpu=1 (the wrapper's BENCHTIME and REPS default to 1s and 3,
// so they need no env tokens) and timing=cpus=1 (pmu defaults to optional). The plan must accept exactly this and give the same 36 observations per host.
func TestWACBenchPlanAcceptsTheQueueForm(t *testing.T) {
	in := wacInputs(",")
	in.Extra, in.Timing = "-cpu=1", "cpus=1"
	p, err := planDispatch(in)
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	c := p.Cases[0]
	if !slices.Equal(c.Flags, []string{"-cpu=1"}) || len(c.Env) != 0 || c.CPUs != 1 || c.PMU != "optional" || c.Shards != 12 || len(p.Sequence(1)) != 36 || hostJobMinutes(p) != 430 {
		t.Errorf("queue form planned as %+v (flags %v env %v cpus %d pmu %s), %d observations, bound %d", c, c.Flags, c.Env, c.CPUs, c.PMU, len(p.Sequence(1)), hostJobMinutes(p))
	}
	for _, v := range []string{in.CelerisRef, in.Packages, in.Run, in.Extra, in.Timing, in.Timeout} {
		if strings.ContainsAny(v, " \t") {
			t.Errorf("value %q holds a space: the queue dispatcher cannot carry it", v)
		}
	}
}

// What the lane dispatch must NOT be: 10 blocks (not a multiple of the 6 of
// a 3-arm Williams design), 15 minutes per test binary (a 610 minute bound),
// and a -bench flag (the plan has no door for it: the reason for the overlay).
func TestWACBenchPlanRefuses(t *testing.T) {
	for name, tc := range map[string]struct {
		mod  func(*Inputs)
		want string
	}{
		"10 shards":    {func(in *Inputs) { in.Shards = "10" }, "shards 10"},
		"15m":          {func(in *Inputs) { in.Timeout = "15m" }, "host job could run"},
		"-bench":       {func(in *Inputs) { in.Extra += " -bench=." }, "not allowed"},
		"-benchtime":   {func(in *Inputs) { in.Extra += " -benchtime=1s" }, "not allowed"},
		"two packages": {func(in *Inputs) { in.Packages = ". ./internal/conn" }, "exactly one package"},
		"pull ref":     {func(in *Inputs) { in.CelerisRef = "MAIN=" + wacMain + ",TWIN=" + wacMain + ",FIX=refs/pull/1771/head" }, "pull"},
	} {
		t.Run(name, func(t *testing.T) {
			in := wacInputs(",")
			tc.mod(&in)
			_, err := planDispatch(in)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want one naming %q", err, tc.want)
			}
		})
	}
}

// The overlay of the lane (apply_overlay, pkgpaths.sh: shard.sh and cluster-host.sh both call it) run as it is under bash in temp dirs: for the
// package "." the three files of tools/stresstally/_overlay are copied byte for byte into the checkout's root, with their sha256 in the header
// entries; a package with no overlay directory gets nothing; the PR-only test file stream_writer_close_1766_test.go is RENAMED (not deleted) in a
// checkout that has it, recorded with its sha256, and left alone in one that has not; a second call changes nothing and records the same (the
// prebuild of cluster-host.sh and then shard.sh). shard.sh itself needs a Linux host (/proc, prlimit), so its whole run is not tried here; the header
// lines it writes from these arrays are checked by text.
const wacPRFile = "stream_writer_close_1766_test.go"

func TestWACBenchOverlayApply(t *testing.T) {
	here, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	apply := func(dir string, calls int, pkgs string) (overlay, removed []string) {
		script := "sha256sum >/dev/null 2>&1 </dev/null || sha256sum() { shasum -a 256 \"$@\"; }\n" +
			"here=" + shq(here) + "\n. " + shq(filepath.Join(here, "pkgpaths.sh")) + "\n" +
			strings.Repeat("apply_overlay "+shq(dir)+" "+pkgs+"\n", calls) +
			"for h in ${overlay_hdr[@]+\"${overlay_hdr[@]}\"}; do printf 'O %s\\n' \"$h\"; done\nfor h in ${removed_hdr[@]+\"${removed_hdr[@]}\"}; do printf 'R %s\\n' \"$h\"; done\n"
		out, err := exec.Command("bash", "-c", script).CombinedOutput()
		if err != nil {
			t.Fatalf("apply_overlay failed: %v\n%s", err, out)
		}
		for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			switch {
			case strings.HasPrefix(l, "O "):
				overlay = append(overlay, l[2:])
			case strings.HasPrefix(l, "R "):
				removed = append(removed, l[2:])
			}
		}
		return overlay, removed
	}
	sum := func(b []byte) string { x := sha256.Sum256(b); return hex.EncodeToString(x[:]) }
	prFile := []byte("package celeris\n// PR-only test file of the fix\n")

	// a checkout without the PR file (MAIN, TWIN)
	dir := t.TempDir()
	ov, rm := apply(dir, 1, ".")
	want := []string{"./bench_wac1766_cluster_overlay_test.go sha256=" + wacWrapperSHA, "./bench_wac1766_cors_test.go sha256=" + wacCorsSHA, "./bench_wac1766_test.go sha256=" + wacBenchSHA}
	if !slices.Equal(ov, want) || len(rm) != 0 {
		t.Errorf("no PR file: overlay entries\n got %q\nwant %q\nremoved %q, want none", ov, want, rm)
	}
	for _, name := range []string{"bench_wac1766_test.go", "bench_wac1766_cors_test.go", "bench_wac1766_cluster_overlay_test.go"} {
		a, err1 := os.ReadFile(filepath.Join(here, "_overlay", name))
		b, err2 := os.ReadFile(filepath.Join(dir, name))
		if err1 != nil || err2 != nil || string(a) != string(b) {
			t.Errorf("%s: not copied byte for byte into the checkout (%v, %v)", name, err1, err2)
		}
	}

	// a checkout with it (FIX), applied twice (the prebuild, then shard.sh)
	fix := t.TempDir()
	if err := os.WriteFile(filepath.Join(fix, wacPRFile), prFile, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fix, "keep_test.go"), []byte("package celeris\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ov1, rm1 := apply(fix, 1, ".")
	ov2, rm2 := apply(fix, 2, ".")
	wantRm := []string{wacPRFile + " sha256=" + sum(prFile)}
	if !slices.Equal(rm1, wantRm) || !slices.Equal(rm2, wantRm) || !slices.Equal(ov1, want) || !slices.Equal(ov2, want) {
		t.Errorf("FIX checkout: removed %q then %q, want %q both times; overlay %q / %q", rm1, rm2, wantRm, ov1, ov2)
	}
	if _, err := os.Stat(filepath.Join(fix, wacPRFile)); err == nil {
		t.Error("the PR-only test file is still in the FIX checkout under its own name")
	}
	if b, err := os.ReadFile(filepath.Join(fix, wacPRFile+".removed-by-overlay")); err != nil || string(b) != string(prFile) {
		t.Errorf("the renamed file is not the original (%v)", err)
	}
	if _, err := os.Stat(filepath.Join(fix, "keep_test.go")); err != nil {
		t.Error("another test file was touched")
	}

	// a package with no overlay directory gets no overlay file, and the removal is per package directory
	other := t.TempDir()
	if err := os.MkdirAll(filepath.Join(other, "internal", "conn"), 0o755); err != nil {
		t.Fatal(err)
	}
	if ov, rm := apply(other, 1, "./internal/conn"); len(ov) != 0 || len(rm) != 0 {
		t.Errorf("package ./internal/conn: overlay %q removed %q, want none", ov, rm)
	}
	if ents, _ := os.ReadDir(filepath.Join(other, "internal", "conn")); len(ents) != 0 {
		t.Errorf("./internal/conn holds %d entries, want 0", len(ents))
	}
}

// shard.sh and cluster-host.sh both call apply_overlay, the prebuild BEFORE its compile, and both write what it found into their records.
func TestWACBenchOverlayIsWiredIntoBothScripts(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	shard, host := read("shard.sh"), read("cluster-host.sh")
	for _, w := range []string{`apply_overlay "$celeris_dir" "${pkgs[@]}"`, `hdr overlay_files "${#overlay_hdr[@]}"`, `hdr "overlay_file_$((oi + 1))"`,
		`hdr removed_test_files `, `hdr "removed_file_$((oi + 1))"`} {
		if !strings.Contains(shard, w) {
			t.Errorf("shard.sh lacks %q", w)
		}
	}
	a, c := strings.Index(host, `apply_overlay "celeris-$arm" "${pkgs[@]}"`), strings.Index(host, "go test -c")
	if a < 0 || c < 0 || a > c {
		t.Errorf("cluster-host.sh: apply_overlay at %d must come before the prebuild compile at %d", a, c)
	}
	if !strings.Contains(host, `note "prebuild $arm: overlay `) {
		t.Error("cluster-host.sh does not record the overlay in its prebuild note")
	}
}

// The prebuild of cluster-host.sh, its function run here with a fake go: the overlay is in the checkout when go test -c runs, the note says what was
// copied and removed, and a second observation's call (shard.sh's) finds the same.
func TestWACBenchPrebuildAppliesTheOverlayFirst(t *testing.T) {
	here, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	for _, arm := range []string{"MAIN", "FIX"} {
		if err := os.MkdirAll(filepath.Join(work, "celeris-"+arm), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	prFile := []byte("package celeris\n")
	if err := os.WriteFile(filepath.Join(work, "celeris-FIX", wacPRFile), prFile, 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(work, "bin")
	writeExec(t, filepath.Join(bin, "go"), "#!/bin/sh\n# fake go: record the test files in the working dir, write the -o file\nls *_test.go >>\"$FAKE_GO_LS\" 2>&1\necho \"== $PWD\" >>\"$FAKE_GO_LS\"\nwhile [ $# -gt 0 ]; do [ \"$1\" = -o ] && echo bin >\"$2\"; shift; done\n")
	notes := filepath.Join(work, "notes.txt")
	lsLog := filepath.Join(work, "ls.txt")
	script := "sha256sum >/dev/null 2>&1 </dev/null || sha256sum() { shasum -a 256 \"$@\"; }\n" +
		"export PATH=" + shq(bin) + ":$PATH FAKE_GO_LS=" + shq(lsLog) + " TMPDIR=" + shq(work) + " STRESS_RACE=false STRESS_FLAGS= STRESS_PACKAGES=. STRESS_FACTS=" + shq(filepath.Join(work, "facts.txt")) + " STRESS_CASE_SHAS='MAIN=x FIX=y'\n" +
		". " + shq(filepath.Join(here, "cluster-host.sh")) + "\n" +
		"in_session() { \"$@\"; }\nnote() { printf '%s\\n' \"$*\" >>" + shq(notes) + "; }\n" +
		"cd " + shq(work) + " && prebuild_arms\n"
	if out, err := exec.Command("bash", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("prebuild_arms: %v\n%s", err, out)
	}
	ls, _ := os.ReadFile(lsLog)
	nt, _ := os.ReadFile(notes)
	// the fake go ran in each arm's checkout after the overlay: it saw the three bench files, and not the PR file under its own name
	for _, w := range []string{"bench_wac1766_test.go", "bench_wac1766_cors_test.go", "bench_wac1766_cluster_overlay_test.go"} {
		if strings.Count(string(ls), w) != 2 {
			t.Errorf("fake go saw %s %d times, want 2 (both arms):\n%s", w, strings.Count(string(ls), w), ls)
		}
	}
	if strings.Contains(string(ls), wacPRFile) {
		t.Errorf("go test -c ran with the PR-only test file in place:\n%s", ls)
	}
	x := sha256.Sum256(prFile)
	if !strings.Contains(string(nt), "prebuild FIX: overlay ") || !strings.Contains(string(nt), "removed test files "+wacPRFile+" sha256="+hex.EncodeToString(x[:])) ||
		!strings.Contains(string(nt), "prebuild MAIN: overlay ") || !strings.Contains(string(nt), "removed test files none") {
		t.Errorf("prebuild notes:\n%s", nt)
	}
}

func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
