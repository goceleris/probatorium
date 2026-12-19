package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Lane LANE885 (19 Dec 2026, this branch only): the overlay hook of lane 884BOX2 (cluster-host.sh's overlay_apply) copies every
// tools/stresstally/_overlay/<package dir>/*_test.go into each arm's checkout, where that arm keeps the package (pkgpaths.sh),
// before it builds the arm's test binary. This lane's package is epoll and its overlay has TWO files per layout (the benchmark,
// the same bytes in both, and the engine adapter, which names the layout's own import paths). Linux only, like the other host
// script tests.
func TestBenchHostJobOverlaysTheEpollBenchmarkAndAdapterIntoEveryArmBeforeTheBuild(t *testing.T) {
	h := newBenchHost(t, "A", "B")
	// A keeps the package where v1.5.11 does, B where the commit before celeris#960 and main do (celeris#443): one row, two directories.
	dirs := map[string]string{"A": "engine/epoll", "B": "internal/engine/epoll"}
	for arm, dir := range dirs {
		d := filepath.Join(h.dir, "celeris-"+arm, filepath.FromSlash(dir))
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(d, "x.go"), "package epoll\n")
	}
	h.env["STRESS_PACKAGES"] = "./engine/epoll"
	h.env["STRESS_RUN"] = "^BenchmarkCloseWithContendedDriverWrite$"
	h.env["STRESS_SEQUENCE"] = "A:1:11 B:1:11"
	out, code := runBash(t, h.dir, h.env, `bash "$1"`, script(t, "cluster-host.sh"))
	if code != 0 {
		t.Fatalf("cluster-host.sh: exit %d\n%s", code, out)
	}
	facts, err := os.ReadFile(h.env["STRESS_FACTS"])
	if err != nil {
		t.Fatal(err)
	}
	for arm, dir := range dirs {
		for _, name := range []string{"zz_bench885_test.go", "zz_bench885_adapter_test.go"} {
			src, err := os.ReadFile(filepath.Join("_overlay", filepath.FromSlash(dir), name))
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(src)
			got, err := os.ReadFile(filepath.Join(h.dir, "celeris-"+arm, filepath.FromSlash(dir), name))
			if err != nil {
				t.Fatalf("arm %s: %s was not copied: %v", arm, name, err)
			}
			if string(got) != string(src) {
				t.Errorf("arm %s: the copied %s differs from the overlay's", arm, name)
			}
			note := "prebuild " + arm + ": overlay " + dir + "/" + name + " sha256=" + hex.EncodeToString(sum[:])
			ni := strings.Index(string(facts), note)
			bi := strings.Index(string(facts), "prebuild "+arm+": binary ")
			if ni < 0 {
				t.Errorf("the host facts lack %q:\n%s", note, facts)
			}
			if bi < 0 || ni > bi {
				t.Errorf("arm %s: the overlay note for %s (at %d) must come before the build note (at %d)", arm, name, ni, bi)
			}
		}
		if !strings.Contains(string(facts), "prebuild "+arm+": overlay_files=2") {
			t.Errorf("the host facts lack overlay_files=2 for arm %s", arm)
		}
	}
	// The two layouts' benchmark files are the same bytes; only the adapters differ.
	a, _ := os.ReadFile(filepath.Join("_overlay", "engine", "epoll", "zz_bench885_test.go"))
	b, _ := os.ReadFile(filepath.Join("_overlay", "internal", "engine", "epoll", "zz_bench885_test.go"))
	if len(a) == 0 || string(a) != string(b) {
		t.Errorf("zz_bench885_test.go must be byte-identical in the two layouts")
	}
	aa, _ := os.ReadFile(filepath.Join("_overlay", "engine", "epoll", "zz_bench885_adapter_test.go"))
	ab, _ := os.ReadFile(filepath.Join("_overlay", "internal", "engine", "epoll", "zz_bench885_adapter_test.go"))
	if len(aa) == 0 || string(aa) == string(ab) {
		t.Errorf("the adapters of the two layouts must differ (their import paths)")
	}
}
