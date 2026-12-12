package main

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Round 2 of the review of #577: the --out guard, the strict bench-vars.json,
// and a test for each enforced check that no other test pinned.

// snapshot is the content of a path as bytes: file bytes, link target, or the
// sorted listing of a directory with every file's bytes. Two equal snapshots
// mean the path was not touched.
func snapshot(t testing.TB, p string) string {
	t.Helper()
	var sb strings.Builder
	var walk func(string)
	walk = func(q string) {
		st, err := os.Lstat(q)
		if err != nil {
			sb.WriteString(q + ": " + err.Error() + "\n")
			return
		}
		switch {
		case st.Mode()&os.ModeSymlink != 0:
			l, _ := os.Readlink(q)
			sb.WriteString(q + " -> " + l + "\n")
		case st.IsDir():
			es, _ := os.ReadDir(q)
			names := []string{}
			for _, e := range es {
				names = append(names, e.Name())
			}
			sort.Strings(names)
			sb.WriteString(q + "/ " + strings.Join(names, ",") + "\n")
			for _, n := range names {
				walk(filepath.Join(q, n))
			}
		default:
			b, _ := os.ReadFile(q)
			sb.WriteString(q + " = " + sha256Hex(b) + "\n")
		}
	}
	walk(p)
	return sb.String()
}

// --out that is not absent or an empty directory is refused, exit 64, and left
// byte-identical; nothing appears beside it. (Review F1: a regular file there was
// deleted and replaced, exit 0.)
func TestOutMustBeAbsentOrEmptyDirectory(t *testing.T) {
	for _, tc := range []struct {
		name string
		mk   func(parent string) string
		want string // a part of the message
	}{
		{"a regular file", func(p string) string {
			o := filepath.Join(p, "out")
			must(t, os.WriteFile(o, []byte("STALE"), 0o644))
			return o
		}, "not a directory"},
		{"a regular file named like a results file", func(p string) string {
			o := filepath.Join(p, "old-results.json")
			must(t, os.WriteFile(o, []byte(`{"stale":true}`), 0o644))
			return o
		}, "not a directory"},
		{"a symlink to an empty directory", func(p string) string {
			must(t, os.Mkdir(filepath.Join(p, "real"), 0o755))
			o := filepath.Join(p, "out")
			must(t, os.Symlink(filepath.Join(p, "real"), o))
			return o
		}, "symbolic link"},
		{"a symlink to a file", func(p string) string {
			must(t, os.WriteFile(filepath.Join(p, "target"), []byte("T"), 0o644))
			o := filepath.Join(p, "out")
			must(t, os.Symlink(filepath.Join(p, "target"), o))
			return o
		}, "symbolic link"},
		{"a dangling symlink", func(p string) string {
			o := filepath.Join(p, "out")
			must(t, os.Symlink(filepath.Join(p, "nowhere"), o))
			return o
		}, "symbolic link"},
		{"a non-empty directory", func(p string) string {
			o := filepath.Join(p, "out")
			must(t, os.Mkdir(o, 0o755))
			must(t, os.WriteFile(filepath.Join(o, "keep.txt"), []byte("K"), 0o644))
			return o
		}, "not empty"},
		{"a directory with a stale results.json", func(p string) string {
			o := filepath.Join(p, "out")
			must(t, os.Mkdir(o, 0o755))
			must(t, os.WriteFile(filepath.Join(o, "results.json"), []byte("OLD"), 0o644))
			must(t, os.WriteFile(filepath.Join(o, "COMPOSITION.json"), []byte("OLD"), 0o644))
			return o
		}, "not empty"},
		{"a directory with an empty subdirectory", func(p string) string {
			o := filepath.Join(p, "out")
			must(t, os.MkdirAll(filepath.Join(o, "sub"), 0o755))
			return o
		}, "not empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			parent := t.TempDir()
			out := tc.mk(parent)
			before, beforeParent := snapshot(t, out), snapshot(t, parent)
			rc, stderr := cli(t, f.args(t, out)...)
			if rc != 64 || !strings.Contains(stderr, "nothing touched") || !strings.Contains(stderr, tc.want) {
				t.Fatalf("exit %d, stderr %q: want 64 and 'nothing touched'", rc, stderr)
			}
			if after := snapshot(t, out); after != before {
				t.Fatalf("--out changed:\n%s\nvs\n%s", before, after)
			}
			if after := snapshot(t, parent); after != beforeParent {
				t.Fatalf("something appeared beside --out:\n%s\nvs\n%s", beforeParent, after)
			}
		})
	}
}

// WriteOutput itself refuses the same targets (defence in depth: it does not rely on run()).
func TestWriteOutputRefusesWhatIsNotAbsentOrEmpty(t *testing.T) {
	f := newFixture()
	res, err := f.compose(t)
	must(t, err)
	parent := t.TempDir()
	file := filepath.Join(parent, "file")
	must(t, os.WriteFile(file, []byte("STALE"), 0o644))
	dir := filepath.Join(parent, "dir")
	must(t, os.Mkdir(dir, 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "results.json"), []byte("OLD"), 0o644))
	for _, p := range []string{file, dir} {
		before := snapshot(t, p)
		if err := WriteOutput(res, p); err == nil || !strings.Contains(err.Error(), "nothing touched") {
			t.Fatalf("%s: %v", p, err)
		}
		if snapshot(t, p) != before {
			t.Fatalf("%s changed", p)
		}
	}
	if err := checkOutPath(filepath.Join(parent, "absent")); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(parent, "empty")
	must(t, os.Mkdir(empty, 0o755))
	if err := checkOutPath(empty); err != nil {
		t.Fatal(err)
	}
}

// A kill during the write removes the scratch directory (SIGINT and SIGTERM).
func TestSignalRemovesScratch(t *testing.T) {
	for _, sig := range []string{"SIGINT", "SIGTERM"} {
		t.Run(sig, func(t *testing.T) { signalScratchTest(t, sig) })
	}
}

// bench-vars.json that is present must be the object the runner writes (review
// F2: a truncated one composed with exit 0).
func TestBenchVarsStrict(t *testing.T) {
	good := `{"competitor_columns": {"gin-h1": {"bin": "x", "engine": "e"}}}`
	for _, tc := range []struct{ name, body, want string }{
		{"truncated", `{"competitor_col`, ""},
		{"truncated inside a column", `{"competitor_columns": {"gin-h1": {"bin": "x"`, ""},
		{"empty file", ``, ""},
		{"whitespace only", " \n", ""},
		{"null", `null`, ""},
		{"an array", `[]`, ""},
		{"a string", `"competitor_columns"`, ""},
		{"an empty object (the key is missing)", `{}`, `"competitor_columns" is missing`},
		{"another key only", `{"columns": {}}`, `"competitor_columns" is missing`},
		{"competitor_columns null", `{"competitor_columns": null}`, ""},
		{"competitor_columns an array", `{"competitor_columns": []}`, ""},
		{"competitor_columns a number", `{"competitor_columns": 3}`, ""},
		{"a column that is not an object", `{"competitor_columns": {"gin-h1": 3}}`, `is not an object`},
		{"a column that is null", `{"competitor_columns": {"gin-h1": null}}`, ""},
		{"trailing garbage", good + " x", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			f.Extra = func(cr, pr string) {
				must(t, os.WriteFile(filepath.Join(pr, "bench-vars.json"), []byte(tc.body), 0o644))
			}
			parent, out := outDir(t)
			rc, stderr := cli(t, f.args(t, out)...)
			if rc != 64 || !strings.Contains(stderr, "bench-vars.json") || !strings.Contains(stderr, "nothing written") || !strings.Contains(stderr, tc.want) {
				t.Fatalf("exit %d, stderr %q (want %q)", rc, stderr, tc.want)
			}
			nothingWritten(t, parent, out)
		})
	}
	t.Run("a directory named bench-vars.json", func(t *testing.T) {
		f := newFixture()
		f.Extra = func(cr, pr string) {
			p := filepath.Join(pr, "bench-vars.json")
			must(t, os.Remove(p))
			must(t, os.Mkdir(p, 0o755))
		}
		parent, out := outDir(t)
		rc, stderr := cli(t, f.args(t, out)...)
		if rc != 64 {
			t.Fatalf("exit %d: %s", rc, stderr)
		}
		nothingWritten(t, parent, out)
	})
	t.Run("the runner's object composes; an absent file is optional", func(t *testing.T) {
		f := newFixture()
		f.Extra = func(cr, pr string) {
			must(t, os.WriteFile(filepath.Join(pr, "bench-vars.json"), []byte(good), 0o644))
			must(t, os.Remove(filepath.Join(cr, "bench-vars.json")))
		}
		if _, err := f.compose(t); err != nil {
			t.Fatal(err)
		}
	})
}

// The other tolerant reads of the loader, each pinned to its fate (see C577-REPORT.md):
// a meta file that does not decode is R19; an --expect-columns file that cannot be read is exit 64.
func TestOtherReadsAreStrictOrDocumented(t *testing.T) {
	f := newFixture()
	cr, pr, cm, pm := f.write(t)
	must(t, os.WriteFile(pm, []byte(`{"harness_commit": "abc123", "profile": "fu`), 0o644))
	parent, out := outDir(t)
	rc, stderr := cli(t, "--candidate", cr, "--peers", pr, "--out", out, "--date", "20261122", "--meta-candidate", cm, "--meta-peers", pm)
	if rc != 2 || !strings.Contains(stderr, "REFUSE R19") {
		t.Fatalf("truncated JSON meta: exit %d %s", rc, stderr)
	}
	nothingWritten(t, parent, out)

	f = newFixture()
	cr, pr, cm, pm = f.write(t)
	parent, out = outDir(t)
	rc, stderr = cli(t, "--candidate", cr, "--peers", pr, "--out", out, "--date", "20261122", "--meta-candidate", cm, "--meta-peers", pm, "--expect-columns", filepath.Join(parent, "missing.txt"))
	if rc != 64 {
		t.Fatalf("missing --expect-columns file: exit %d %s", rc, stderr)
	}
	nothingWritten(t, parent, out)
}

// ---- checks that were enforced in code and pinned by no test (review F3) ----

func init() {
	refusalCases["R16"]["a series for a server that has no row (candidate sidecar)"] = func(f *fixture) {
		f.CTS = series([]string{"s1", "s2"}, append(sorted([]string{"celeris-a", "celeris-b", twinPrefix + "a", twinPrefix + "b", "gnet-h1", "fiber-h1", "stdhttp-h1", "lithium", "h2o", "actix"}), "ghost"))
	}
	// the ONLY guard for this case is the per-input orphan check (compose.go, checkPair): after the
	// merge the row exists (from the candidate) and the series is unique, so the merged-sidecar
	// check passes and the peers' series would be published under the candidate's row
	refusalCases["R16"]["the peers sidecar has a series for a CANDIDATE column that the candidate sidecar lacks"] = func(f *fixture) {
		f.CTS = series([]string{"s1", "s2"}, sorted([]string{"celeris-b", twinPrefix + "a", twinPrefix + "b", "gnet-h1", "fiber-h1", "stdhttp-h1", "lithium", "h2o", "actix"}))
		f.PTS = series([]string{"s1", "s2"}, sorted([]string{"gin-h1", "echo-h1", "gnet-h1", "fiber-h1", "stdhttp-h1", "lithium", "h2o", "actix", "celeris-a"}))
	}
	refusalCases["R16"]["timeseries schema_version differs between the halves"] = func(f *fixture) { f.PTS.SchemaVersion = "timeseries/2" }
	refusalCases["R19"]["duration missing on both sides"] = func(f *fixture) {
		f.C.BenchmarkConfig.Duration, f.P.BenchmarkConfig.Duration = 0, 0
	}
	refusalCases["R19"]["no Go row in either document"] = func(f *fixture) {
		for i := range f.C.Benchmarks {
			f.C.Benchmarks[i].Language = "zig"
		}
		for i := range f.P.Benchmarks {
			f.P.Benchmarks[i].Language = "zig"
		}
	}
	refusalCases["R19"]["empty language_version on the Go rows"] = func(f *fixture) {
		for i := range f.C.Benchmarks {
			f.C.Benchmarks[i].LanguageVersion = ""
		}
		for i := range f.P.Benchmarks {
			f.P.Benchmarks[i].LanguageVersion = ""
		}
	}
}

// R19: a value given by the meta file and by the artifact path disagree (here the
// run id: the path says 999, the meta file says 111).
func TestMetaFileDisagreeingWithArtifactIsR19(t *testing.T) {
	f := newFixture()
	root := t.TempDir()
	cdir, pdir := filepath.Join(root, "rundir-999"), filepath.Join(root, "p")
	cr := writeDispatch(t, cdir, f.C, f.CTS, f.CMeta, f.CBench)
	pr := writeDispatch(t, pdir, f.P, f.PTS, f.PMeta, f.PBench)
	c, err := LoadDispatch("candidate", cr, filepath.Join(cdir, "meta.txt"))
	must(t, err)
	p, err := LoadDispatch("peers", pr, filepath.Join(pdir, "meta.txt"))
	must(t, err)
	opt := f.Opt
	opt.Anchors = DefaultAnchors
	_, err = Compose(c, p, opt)
	var re *RefusalError
	if !errors.As(err, &re) || len(re.IDs()) != 1 || re.IDs()[0] != "R19" || !strings.Contains(re.Error(), "meta file says") {
		t.Fatalf("got %v, want exactly R19 for the meta/artifact disagreement", err)
	}
}

// A write that fails is exit 1 and creates nothing (main.go: the WriteOutput error).
func TestRunWriteFailureExitsOne(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only directory")
	}
	f := newFixture()
	parent := t.TempDir()
	must(t, os.Chmod(parent, 0o500))
	t.Cleanup(func() { _ = os.Chmod(parent, 0o700) })
	args := f.args(t, filepath.Join(parent, "out"))
	rc, stderr := cli(t, args...)
	if rc != 1 {
		t.Fatalf("exit %d, want 1: %s", rc, stderr)
	}
	if es, _ := os.ReadDir(parent); len(es) != 0 {
		t.Fatalf("a failed write left %d entries", len(es))
	}
}

// inputguard.go: the run directory given as a symbolic link is a load stop.
func TestRunDirectoryGivenAsSymlinkIsStopped(t *testing.T) {
	f := newFixture()
	cr, pr, cm, pm := f.write(t)
	lnk := filepath.Join(t.TempDir(), "runlink")
	must(t, os.Symlink(pr, lnk))
	parent, out := outDir(t)
	rc, se := cli(t, "--candidate", cr, "--peers", lnk, "--out", out, "--date", "20261122", "--meta-candidate", cm, "--meta-peers", pm)
	if rc != 64 || !strings.Contains(se, "symbolic link") {
		t.Fatalf("exit %d: %s", rc, se)
	}
	nothingWritten(t, parent, out)
}

// A timeseries.json.gz that is present but cannot be read (here: a directory of that
// name) is a load stop, exit 64, also when BOTH sides have it: it is not "absent".
func TestUnreadableSidecarIsALoadStop(t *testing.T) {
	for _, sides := range [][]string{{"candidate", "peers"}, {"peers"}} {
		t.Run(strings.Join(sides, "+"), func(t *testing.T) {
			f := newFixture()
			f.Extra = func(cr, pr string) {
				for _, s := range sides {
					d := cr
					if s == "peers" {
						d = pr
					}
					p := filepath.Join(d, "timeseries.json.gz")
					must(t, os.Remove(p))
					must(t, os.Mkdir(p, 0o755))
				}
			}
			parent, out := outDir(t)
			rc, stderr := cli(t, f.args(t, out)...)
			if rc != 64 || !strings.Contains(stderr, "timeseries.json.gz") || !strings.Contains(stderr, "nothing written") {
				t.Fatalf("exit %d: %s", rc, stderr)
			}
			nothingWritten(t, parent, out)
		})
	}
}
