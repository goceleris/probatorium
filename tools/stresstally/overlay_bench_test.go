package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Lane 884BOX2 (19 Dec 2026, this branch only): cluster-host.sh's prebuild_bench copies tools/stresstally/_overlay/<package
// dir>/*_test.go into each arm's checkout, where that arm keeps the package (pkgpaths.sh), before it builds the arm's test
// binary, and notes each file's sha256 and the arm's count in the host facts. Linux only, like the other host script tests.
func TestBenchHostJobOverlaysTheBenchmarkFileIntoEveryArmBeforeTheBuild(t *testing.T) {
	// Lane CRFIX (r3): two files per arm, the benchmark and its timed loop; the arm named Fix has its own loop file (arm-Fix/) that
	// replaces the common one for that arm alone.
	h := newBenchHost(t, "A", "Fix")
	// A keeps the package where v1.5.11 does, Fix where main does (celeris#443): one row, two directories.
	arms := map[string]string{"A": "engine/iouring", "Fix": "internal/engine/iouring"}
	for arm, dir := range arms {
		d := filepath.Join(h.dir, "celeris-"+arm, filepath.FromSlash(dir))
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(d, "x.go"), "package iouring\n")
	}
	h.env["STRESS_PACKAGES"] = "./engine/iouring"
	h.env["STRESS_RUN"] = "^BenchmarkCloseRetire(Recv|ZCNotif)$"
	h.env["STRESS_SEQUENCE"] = "A:1:11 Fix:1:11"
	out, code := runBash(t, h.dir, h.env, `bash "$1"`, script(t, "cluster-host.sh"))
	if code != 0 {
		t.Fatalf("cluster-host.sh: exit %d\n%s", code, out)
	}
	const bench, loop = "zz_bench884box2_test.go", "zz_bench884box2_loop_test.go"
	facts, err := os.ReadFile(h.env["STRESS_FACTS"])
	if err != nil {
		t.Fatal(err)
	}
	for arm, dir := range arms {
		bi := strings.Index(string(facts), "prebuild "+arm+": binary ")
		for _, name := range []string{bench, loop} {
			src, err := os.ReadFile(filepath.Join("_overlay", filepath.FromSlash(dir), name))
			if err != nil {
				t.Fatal(err)
			}
			want := src
			if arm == "Fix" && name == loop {
				// the arm's own loop replaces the common one
				if want, err = os.ReadFile(filepath.Join("_overlay", filepath.FromSlash(dir), "arm-Fix", name)); err != nil {
					t.Fatal(err)
				}
				if string(want) == string(src) {
					t.Fatal("the Fix arm's loop file is the common one")
				}
			}
			got, err := os.ReadFile(filepath.Join(h.dir, "celeris-"+arm, filepath.FromSlash(dir), name))
			if err != nil {
				t.Fatalf("arm %s: the overlay file %s was not copied: %v", arm, name, err)
			}
			if string(got) != string(want) {
				t.Errorf("arm %s: the copied %s is not the expected overlay file", arm, name)
			}
			sum := sha256.Sum256(src)
			note := "prebuild " + arm + ": overlay " + dir + "/" + name + " sha256=" + hex.EncodeToString(sum[:])
			ni := strings.Index(string(facts), note)
			if ni < 0 {
				t.Errorf("the host facts lack %q:\n%s", note, facts)
			}
			if bi < 0 || ni > bi {
				t.Errorf("arm %s: the overlay note (at %d) must come before the build note (at %d)", arm, ni, bi)
			}
		}
		wantArm := "overlay_files=2 overlay_arm_files=0"
		if arm == "Fix" {
			wantArm = "overlay_files=2 overlay_arm_files=1"
			asum := sha256.Sum256(mustRead(t, filepath.Join("_overlay", filepath.FromSlash(dir), "arm-Fix", loop)))
			an := "prebuild Fix: overlay-arm " + dir + "/" + loop + " sha256=" + hex.EncodeToString(asum[:])
			if !strings.Contains(string(facts), an) {
				t.Errorf("the host facts lack %q:\n%s", an, facts)
			}
		} else if strings.Contains(string(facts), "prebuild "+arm+": overlay-arm") {
			t.Errorf("arm %s must have no arm-specific overlay file", arm)
		}
		if !strings.Contains(string(facts), "prebuild "+arm+": "+wantArm) {
			t.Errorf("the host facts lack %q for arm %s:\n%s", wantArm, arm, facts)
		}
	}
	// The overlay is of the lane's package only: a package without an overlay directory copies nothing and says so.
	h2 := newBenchHost(t, "A", "B")
	h2.env["STRESS_SEQUENCE"] = "A:1:11 B:1:11"
	if out, code := runBash(t, h2.dir, h2.env, `bash "$1"`, script(t, "cluster-host.sh")); code != 0 {
		t.Fatalf("cluster-host.sh (no overlay): exit %d\n%s", code, out)
	}
	f2, err := os.ReadFile(h2.env["STRESS_FACTS"])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(f2), "prebuild A: overlay_files=0 overlay_arm_files=0") || strings.Contains(string(f2), "overlay middleware/") {
		t.Errorf("a package with no overlay directory must note overlay_files=0 and copy nothing:\n%s", f2)
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
