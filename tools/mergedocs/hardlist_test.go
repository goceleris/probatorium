package main

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// HARD LIST: a wrong composition is refused, never written. Every case below
// runs the command (run(), as the operator does), with --out an existing empty
// directory, and checks the exit status, the refusal IDs on stderr and that the
// directory is still empty and nothing else appeared beside it.

// write lays out both dispatches of the fixture without loading them (a load
// error is the case under test for some of them).
func (f *fixture) write(t testing.TB) (cr, pr, cm, pm string) {
	t.Helper()
	root := t.TempDir()
	cdir, pdir := filepath.Join(root, "c"), filepath.Join(root, "p")
	cr = writeDispatch(t, cdir, f.C, f.CTS, f.CMeta, f.CBench)
	pr = writeDispatch(t, pdir, f.P, f.PTS, f.PMeta, f.PBench)
	if f.Extra != nil {
		f.Extra(cr, pr)
	}
	return cr, pr, filepath.Join(cdir, "meta.txt"), filepath.Join(pdir, "meta.txt")
}

// cli runs the command and returns its exit status and what it printed on stderr.
func cli(t testing.TB, args ...string) (int, string) {
	t.Helper()
	d := t.TempDir()
	so, err := os.Create(filepath.Join(d, "stdout"))
	must(t, err)
	se, err := os.Create(filepath.Join(d, "stderr"))
	must(t, err)
	rc := run(args, so, se)
	must(t, so.Close())
	must(t, se.Close())
	b, err := os.ReadFile(filepath.Join(d, "stderr"))
	must(t, err)
	return rc, string(b)
}

// outDir is an existing empty directory inside a parent that holds nothing else.
func outDir(t testing.TB) (parent, out string) {
	t.Helper()
	parent = t.TempDir()
	out = filepath.Join(parent, "out")
	must(t, os.Mkdir(out, 0o755))
	return parent, out
}

// nothingWritten fails unless out is still empty and parent holds only out.
func nothingWritten(t testing.TB, parent, out string) {
	t.Helper()
	es, err := os.ReadDir(out)
	must(t, err)
	if len(es) != 0 {
		t.Fatalf("--out is not empty after a refusal: %d entries, first %s", len(es), es[0].Name())
	}
	ps, err := os.ReadDir(parent)
	must(t, err)
	if len(ps) != 1 || ps[0].Name() != "out" {
		var n []string
		for _, p := range ps {
			n = append(n, p.Name())
		}
		t.Fatalf("something was written beside --out: %v", n)
	}
}

func (f *fixture) args(t testing.TB, out string) []string {
	t.Helper()
	cr, pr, cm, pm := f.write(t)
	args := []string{"--candidate", cr, "--peers", pr, "--out", out, "--date", "20261122", "--meta-candidate", cm, "--meta-peers", pm}
	if len(f.Opt.ExpectColumns) > 0 {
		ef := filepath.Join(t.TempDir(), "expect.txt")
		must(t, os.WriteFile(ef, []byte(strings.Join(f.Opt.ExpectColumns, "\n")+"\n"), 0o644))
		args = append(args, "--expect-columns", ef)
	}
	return args
}

// Every mutation of refusalCases (R1..R22, 46 cases) through the command: exit
// 2, the declared ID on stderr, and nothing written.
func TestEveryRefusalCaseWritesNothing(t *testing.T) {
	n := 0
	for id, cases := range refusalCases {
		for name, mut := range cases {
			n++
			t.Run(id+"/"+name, func(t *testing.T) {
				f := newFixture()
				mut(f)
				if name := unmappedOption(f); name != "" {
					t.Skipf("the case sets %s, which the command-line test does not map to a flag (the library test TestRefusalCases covers it)", name)
				}
				parent, out := outDir(t)
				rc, stderr := cli(t, f.args(t, out)...)
				if rc != 2 {
					t.Fatalf("exit %d, want 2:\n%s", rc, stderr)
				}
				var got []string
				for _, l := range strings.Split(stderr, "\n") {
					if strings.HasPrefix(l, "REFUSE ") {
						got = append(got, strings.TrimSuffix(strings.SplitN(l, ":", 2)[0][len("REFUSE "):], " "))
					}
				}
				sort.Strings(got)
				got = uniq(got)
				// the exact set is checked by TestRefusalCases; here the declared ID must
				// be printed (a stacked rule may add its own ID on the command line, where
				// no option can supply what that rule asks for)
				found := false
				for _, g := range got {
					found = found || g == id
				}
				if !found {
					t.Fatalf("stderr names %v, want %s among them:\n%s", got, id, stderr)
				}
				if !strings.Contains(stderr, "nothing written") {
					t.Fatalf("stderr does not say 'nothing written':\n%s", stderr)
				}
				nothingWritten(t, parent, out)
			})
		}
	}
	if n < 40 {
		t.Fatalf("only %d refusal cases ran", n)
	}
}

// unmappedOption names the first Options field, or the fixture's Arch field if a
// stacked change gave it one, that a case sets and that f.args does not turn
// into a flag ("" when there is none). Date, Now, Anchors (the defaults), Twin
// and ExpectColumns are mapped; HarnessDiff is not set by any case.
func unmappedOption(f *fixture) string {
	mapped := map[string]bool{"Date": true, "Now": true, "Anchors": true, "Twin": true, "ExpectColumns": true}
	v := reflect.ValueOf(f.Opt)
	for i := 0; i < v.NumField(); i++ {
		if n := v.Type().Field(i).Name; !mapped[n] && !v.Field(i).IsZero() {
			return "Options." + n
		}
	}
	if a := reflect.ValueOf(f).Elem().FieldByName("Arch"); a.IsValid() && !a.IsZero() {
		return "fixture.Arch"
	}
	return ""
}

func uniq(s []string) []string {
	var o []string
	for i, x := range s {
		if i == 0 || x != s[i-1] {
			o = append(o, x)
		}
	}
	return o
}

// The cases the release lead named, each to the item of REFUSALS.md that
// refuses it (the mutation itself is in refusalCases above).
func TestHardListNamedCases(t *testing.T) {
	for _, h := range []struct{ what, id, mutation string }{
		{"two halves of different harness commits", "R3", "harness commit differs"},
		{"different loadgen", "R4", "loadgen differs"},
		{"different Go", "R5", "toolchain differs between documents"},
		{"different kernel", "R6", "kernel differs"},
		{"reboot between the halves (boot command line missing)", "R7", "reboot, boot command line missing"},
		{"reboot between the halves (anchor above the floor)", "R7", "reboot, an anchor above the floor on one scenario"},
		{"overlapping windows", "R12", "windows overlap"},
		{"a missing drift anchor", "R15", "anchor missing from peers"},
		{"the same cell (column) in both halves", "R13", "non-anchor column in both (C2/C2b)"},
		{"a half from a different architecture", "R1", "arch differs (C4)"},
	} {
		if _, ok := refusalCases[h.id][h.mutation]; !ok {
			t.Errorf("%s: no mutation %q under %s in refusalCases", h.what, h.mutation, h.id)
		}
	}
}

// Input the composer cannot trust is refused at load, before anything is built:
// exit 64 and nothing written.
func TestUnreadableOrUnsafeInputWritesNothing(t *testing.T) {
	mk := func(side string, mut func(run string)) func(f *fixture) {
		return func(f *fixture) {
			prev := f.Extra
			f.Extra = func(cr, pr string) {
				if prev != nil {
					prev(cr, pr)
				}
				if side == "candidate" {
					mut(cr)
				} else {
					mut(pr)
				}
			}
		}
	}
	link := func(rel, target string) func(run string) {
		return func(run string) {
			p := filepath.Join(run, rel)
			b, err := os.ReadFile(p)
			if err == nil {
				must(t, os.WriteFile(target, b, 0o644))
				must(t, os.Remove(p))
			} else {
				must(t, os.WriteFile(target, []byte(`{"cells":[]}`), 0o644))
			}
			must(t, os.Symlink(target, p))
		}
	}
	elsewhere := func() string { return filepath.Join(t.TempDir(), "elsewhere") }
	for _, tc := range []struct {
		name string
		mut  func(f *fixture)
		rc   int
		msg  string
	}{
		{"results.json is a symlink", mk("peers", func(r string) { link("results.json", elsewhere())(r) }), 64, "symbolic link"},
		{"timeseries sidecar is a symlink", mk("candidate", func(r string) { link("timeseries.json.gz", elsewhere())(r) }), 64, "symbolic link"},
		{"bench-vars.json is a symlink", mk("candidate", func(r string) { link("bench-vars.json", elsewhere())(r) }), 64, "symbolic link"},
		{"a raw file is a symlink (it would be copied into the output)", mk("peers", func(r string) { link("raw/msa2-server.json", elsewhere())(r) }), 64, "symbolic link"},
		{"a column rollup is a symlink", mk("peers", func(r string) { link("20261123T150000-bench-msa2-server/00-gin-h1/results.json", elsewhere())(r) }), 64, "symbolic link"},
		{"the raw directory is a symlink", mk("peers", func(r string) {
			real := elsewhere()
			must(t, os.Rename(filepath.Join(r, "raw"), real))
			must(t, os.Symlink(real, filepath.Join(r, "raw")))
		}), 64, "symbolic link"},
		{"a column directory is a symlink", mk("peers", func(r string) {
			real := elsewhere()
			c := filepath.Join(r, "20261123T150000-bench-msa2-server", "00-gin-h1")
			must(t, os.Rename(c, real))
			must(t, os.Symlink(real, c))
		}), 64, "symbolic link"},
		{"a bench directory is a symlink", mk("candidate", func(r string) {
			real := elsewhere()
			c := filepath.Join(r, "20261122T060000-bench-msa2-server")
			must(t, os.Rename(c, real))
			must(t, os.Symlink(real, c))
		}), 64, "symbolic link"},
		{"the SUT host in a bench directory name is '..' (path traversal in the forensics lookup)", mk("peers", func(r string) {
			must(t, os.Rename(filepath.Join(r, "20261123T150000-bench-msa2-server"), filepath.Join(r, "20261123T150000-bench-..")))
		}), 64, "not a plain"},
		{"a bench directory name with a backslash traversal", mk("peers", func(r string) {
			must(t, os.Rename(filepath.Join(r, "20261123T150000-bench-msa2-server"), filepath.Join(r, `..\..\x-bench-msa2-server`)))
		}), 64, "not a plain"},
		{"a column directory named with a traversal", mk("peers", func(r string) {
			must(t, os.Mkdir(filepath.Join(r, "20261123T150000-bench-msa2-server", `01-..`), 0o755))
		}), 64, "not a plain"},
		{"a raw file named with a traversal", mk("peers", func(r string) {
			must(t, os.WriteFile(filepath.Join(r, "raw", `..x.json`), []byte("{}"), 0o644))
		}), 64, "not a plain"},
		{"a truncated results.json (half of it)", mk("peers", func(r string) {
			p := filepath.Join(r, "results.json")
			b, err := os.ReadFile(p)
			must(t, err)
			must(t, os.WriteFile(p, b[:len(b)/2], 0o644))
		}), 2, "R20"},
		{"an empty results.json", mk("candidate", func(r string) {
			must(t, os.WriteFile(filepath.Join(r, "results.json"), nil, 0o644))
		}), 2, "R20"},
		{"a truncated sidecar", mk("peers", func(r string) {
			p := filepath.Join(r, "timeseries.json.gz")
			b, err := os.ReadFile(p)
			must(t, err)
			must(t, os.WriteFile(p, b[:len(b)/2], 0o644))
		}), 2, "R16"},
		{"results.json missing", mk("peers", func(r string) { must(t, os.Remove(filepath.Join(r, "results.json"))) }), 64, "no results.json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			tc.mut(f)
			parent, out := outDir(t)
			rc, stderr := cli(t, f.args(t, out)...)
			if rc != tc.rc || !strings.Contains(stderr, tc.msg) {
				t.Fatalf("exit %d (want %d), stderr %q (want it to hold %q)", rc, tc.rc, stderr, tc.msg)
			}
			nothingWritten(t, parent, out)
		})
	}
}

// An unknown schema version is refused (R2) even when both halves carry the
// same one: a version newer than the checkout, or not major.minor.
func TestUnknownSchemaVersionRefused(t *testing.T) {
	for _, v := range []string{"9.99", "5.28", "6.0", "five", "5", "5.24.1x", "5.-1", "05.x"} {
		t.Run(v, func(t *testing.T) {
			f := newFixture()
			f.C.SchemaVersion, f.P.SchemaVersion = v, v
			parent, out := outDir(t)
			rc, stderr := cli(t, f.args(t, out)...)
			if rc != 2 || !strings.Contains(stderr, "REFUSE R2: candidate: schema_version") || !strings.Contains(stderr, "REFUSE R2: peers: schema_version") {
				t.Fatalf("exit %d:\n%s", rc, stderr)
			}
			nothingWritten(t, parent, out)
		})
	}
	for _, v := range []string{"5.24", "5.25", "5.26", "5.27"} { // known: the fixture's and the checkout's own
		if why := schemaUnknown(v); why != "" {
			t.Errorf("%s is refused: %s", v, why)
		}
	}
}

// A composition that fails while it is being written leaves --out as it was.
func TestFailedWriteLeavesNothing(t *testing.T) {
	f := newFixture()
	res, err := f.compose(t)
	must(t, err)
	// a raw source that vanished after the load
	must(t, os.Remove(filepath.Join(res.P.Dir, "raw", "msa2-server.json")))
	for _, pre := range []bool{false, true} {
		parent := t.TempDir()
		out := filepath.Join(parent, "out")
		if pre {
			must(t, os.Mkdir(out, 0o755))
		}
		if err := WriteOutput(res, out); err == nil {
			t.Fatal("WriteOutput succeeded without its source file")
		}
		es, err := os.ReadDir(parent)
		must(t, err)
		if pre && (len(es) != 1 || es[0].Name() != "out") || !pre && len(es) != 0 {
			t.Fatalf("a failed write left %d entries (pre-created out: %v)", len(es), pre)
		}
		if pre {
			if oe, _ := os.ReadDir(out); len(oe) != 0 {
				t.Fatalf("a failed write left %d entries inside --out", len(oe))
			}
		}
	}
}

// A good composition still lands in --out (existing empty directory or new) and
// leaves no scratch directory beside it.
func TestWriteOutputRenamesIntoPlace(t *testing.T) {
	for _, pre := range []bool{false, true} {
		f := newFixture()
		res, err := f.compose(t)
		must(t, err)
		parent := t.TempDir()
		out := filepath.Join(parent, "a", "out")
		must(t, os.MkdirAll(filepath.Dir(out), 0o755))
		if pre {
			must(t, os.Mkdir(out, 0o755))
		}
		must(t, WriteOutput(res, out))
		for _, f := range []string{"results.json", "COMPOSITION.json", "timeseries.json.gz"} {
			if _, err := os.Stat(filepath.Join(out, f)); err != nil {
				t.Error(err)
			}
		}
		es, _ := os.ReadDir(filepath.Dir(out))
		if len(es) != 1 {
			t.Errorf("scratch left beside --out: %d entries", len(es))
		}
		if st, _ := os.Stat(out); st.Mode().Perm() != 0o755 {
			t.Errorf("--out mode %v", st.Mode())
		}
	}
}

// Install writes only under <docs>/results/<version>/<date>/<arch>.
func TestInstallRefusesPathComponents(t *testing.T) {
	for _, tc := range []struct{ v, d, a string }{
		{"../../escape", "20261122", "x86_64"},
		{"v1.6.0/../..", "20261122", "x86_64"},
		{"", "20261122", "x86_64"},
		{"v1.6.0", "../../2026", "x86_64"},
		{"v1.6.0", "20261122", "../x86_64"},
		{"v1.6.0", "20261122", "riscv"},
	} {
		if err := checkCellPath(tc.v, tc.d, tc.a); err == nil {
			t.Errorf("%+v accepted", tc)
		}
	}
	if err := checkCellPath("v1.6.0-rc1", "20261122", "arm64"); err != nil {
		t.Error(err)
	}
}
