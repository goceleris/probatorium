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
	h := newBenchHost(t, "A", "B")
	// A keeps the package where v1.5.11 does, B where main does (celeris#443): one row, two directories.
	for arm, dir := range map[string]string{"A": "engine/iouring", "B": "internal/engine/iouring"} {
		d := filepath.Join(h.dir, "celeris-"+arm, filepath.FromSlash(dir))
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(d, "x.go"), "package iouring\n")
	}
	h.env["STRESS_PACKAGES"] = "./engine/iouring"
	h.env["STRESS_RUN"] = "^BenchmarkCloseRetire(Recv|ZCNotif)$"
	h.env["STRESS_SEQUENCE"] = "A:1:11 B:1:11"
	out, code := runBash(t, h.dir, h.env, `bash "$1"`, script(t, "cluster-host.sh"))
	if code != 0 {
		t.Fatalf("cluster-host.sh: exit %d\n%s", code, out)
	}
	const name = "zz_bench884box2_test.go"
	facts, err := os.ReadFile(h.env["STRESS_FACTS"])
	if err != nil {
		t.Fatal(err)
	}
	for arm, dir := range map[string]string{"A": "engine/iouring", "B": "internal/engine/iouring"} {
		src, err := os.ReadFile(filepath.Join("_overlay", filepath.FromSlash(dir), name))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(src)
		got, err := os.ReadFile(filepath.Join(h.dir, "celeris-"+arm, filepath.FromSlash(dir), name))
		if err != nil {
			t.Fatalf("arm %s: the overlay file was not copied: %v", arm, err)
		}
		if string(got) != string(src) {
			t.Errorf("arm %s: the copied file differs from the overlay's", arm)
		}
		note := "prebuild " + arm + ": overlay " + dir + "/" + name + " sha256=" + hex.EncodeToString(sum[:])
		ni := strings.Index(string(facts), note)
		bi := strings.Index(string(facts), "prebuild "+arm+": binary ")
		if ni < 0 {
			t.Errorf("the host facts lack %q:\n%s", note, facts)
		}
		if bi < 0 || ni > bi {
			t.Errorf("arm %s: the overlay note (at %d) must come before the build note (at %d)", arm, ni, bi)
		}
		if !strings.Contains(string(facts), "prebuild "+arm+": overlay_files=1") {
			t.Errorf("the host facts lack overlay_files=1 for arm %s", arm)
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
	if !strings.Contains(string(f2), "prebuild A: overlay_files=0") || strings.Contains(string(f2), "overlay middleware/") {
		t.Errorf("a package with no overlay directory must note overlay_files=0 and copy nothing:\n%s", f2)
	}
}
