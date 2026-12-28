package main

import (
	"encoding/json"
	"errors"
	"github.com/goceleris/probatorium/report"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

// The composer takes the two halves of ONE architecture from two BENCH_TARGET=both
// dispatches (the plan of the overlap re-validation: half 1 = celeris + twin +
// anchors, half 2 = the other frameworks, both under arch_exclusive=heavy). A
// both-arch dispatch writes one document per arch, so the tool runs once per arch
// with --arch. These tests pin what is accepted and what is still refused.

// TestBothArchHeavyHalvesCompose: heavy and heavy, each half the document of one
// arch of its dispatch, composes under a passed verdict, for both architectures;
// nothing of the other arch's host reaches the composition, the composed
// document's arch_exclusion is the sum of the two halves, and the composition
// says which policy and which verdict it was composed under.
func TestBothArchHeavyHalvesCompose(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			f := newFixture()
			f.makeBoth(arch, "heavy")
			res, err := f.compose(t)
			if err != nil {
				t.Fatalf("heavy/heavy both-arch halves must compose: %v", err)
			}
			ae := res.Doc.Environment.ArchExclusion
			if ae == nil || ae.Policy != "heavy" || ae.Checked != 124 || ae.PeerChecked != 124 || ae.HeavyLightOverlaps != 189 ||
				ae.Violations != 0 || ae.MissingTimestamps != 0 || ae.LockWaitSeconds != 601.75 {
				t.Errorf("composed arch_exclusion = %+v, want the two halves added (checked 63+61, heavy_light 102+87, lock wait 321.5+280.25)", ae)
			}
			if c := f.C.Environment.ArchExclusion; c.Checked != 63 {
				t.Errorf("composing changed the candidate's own record: %+v", c)
			}
			rec := res.Comp.ArchExclusion
			if rec == nil || rec.Policy != "heavy" || rec.Verdict == nil || !reflect.DeepEqual(rec.Verdict.ValidationRuns, []string{"39600000001", "39600000002", "39600000003", "39600000004", "39600000005", "39600000006"}) ||
				rec.Verdict.CriteriaSHA256 != "76c14e3e28b4531b22b4e2ce34576d31eeb894f3dace9eb659078c827f6b6e21" {
				t.Errorf("composition arch_exclusion = %+v", rec)
			}
			if got := res.Comp.Public().ArchExclusion; got != rec {
				t.Errorf("the published composition does not carry the arch policy: %+v", got)
			}
			// the other arch's host: no bench dir, no raw file in the output.
			out := filepath.Join(t.TempDir(), "out")
			if err := WriteOutput(res, out); err != nil {
				t.Fatal(err)
			}
			host, other := archSUTHost[arch], archSUTHost["arm64"]
			if arch == "arm64" {
				other = archSUTHost["amd64"]
			}
			var seen []string
			must(t, filepath.Walk(out, func(p string, info os.FileInfo, err error) error {
				if err == nil {
					seen = append(seen, strings.TrimPrefix(p, out))
				}
				return err
			}))
			sort.Strings(seen)
			all := strings.Join(seen, "\n")
			if strings.Contains(all, "-bench-"+other) || strings.Contains(all, "foreign") || strings.Contains(all, other+".json") {
				t.Errorf("the other arch's host %s reached the composition:\n%s", other, all)
			}
			if !strings.Contains(all, "-bench-"+host) || !strings.Contains(all, "d1-"+host+".json") || !strings.Contains(all, "d2-"+host+".json") {
				t.Errorf("this arch's host %s is missing from the composition:\n%s", host, all)
			}
			if res.Comp.Dispatches["candidate"].SUTHost != host {
				t.Errorf("SUT host = %q, want %q", res.Comp.Dispatches["candidate"].SUTHost, host)
			}
		})
	}
}

// TestBothArchAllHalvesCompose: policy all needs no verdict.
func TestBothArchAllHalvesCompose(t *testing.T) {
	f := newFixture()
	f.makeBoth("amd64", "all")
	res, err := f.compose(t)
	if err != nil {
		t.Fatalf("all/all both-arch halves must compose without a verdict: %v", err)
	}
	if rec := res.Comp.ArchExclusion; rec == nil || rec.Policy != "all" || rec.Verdict != nil {
		t.Errorf("composition arch_exclusion = %+v, want policy all and no verdict", rec)
	}
}

// TestSingleArchDispatchesAreUnchanged: documents with no arch_exclusion (a
// single-arch dispatch has none) compose as before and the composition has no
// arch_exclusion record.
func TestSingleArchDispatchesAreUnchanged(t *testing.T) {
	res, err := newFixture().compose(t)
	if err != nil {
		t.Fatal(err)
	}
	if res.Comp.ArchExclusion != nil || res.Doc.Environment.ArchExclusion != nil {
		t.Error("a single-arch composition grew an arch_exclusion")
	}
	b, _ := json.Marshal(res.Comp.Public())
	if strings.Contains(string(b), "arch_exclusion") {
		t.Errorf("the published composition of a single-arch run mentions arch_exclusion: %s", b)
	}
}

// TestMixedPoliciesAreRefused: the policy of the two halves must be the same.
func TestMixedPoliciesAreRefused(t *testing.T) {
	for _, c := range [][2]string{{"heavy", "all"}, {"all", "heavy"}, {"heavy", "off"}, {"off", "heavy"}, {"all", "off"}} {
		f := newFixture()
		f.makeBoth("amd64", c[0])
		f.P.Environment.ArchExclusion.Policy = c[1]
		f.Opt.OverlapVerdict = mustVerdict("passed", t0.Add(-48*time.Hour)) // a verdict is not what refuses a mixed pair
		f.Opt.OverlapCriteria = fixtureCriteria
		_, err := f.compose(t)
		var re *RefusalError
		if !errors.As(err, &re) || !contains(re.IDs(), "R11") {
			t.Errorf("%s/%s: want R11, got %v", c[0], c[1], err)
		}
	}
	// one half with the verdict and one without.
	f := newFixture()
	f.makeBoth("amd64", "heavy")
	f.P.Environment.ArchExclusion = nil
	_, err := f.compose(t)
	var re *RefusalError
	if !errors.As(err, &re) || !reflect.DeepEqual(re.IDs(), []string{"R11", "R23"}) {
		t.Errorf("a half with no arch_exclusion: %v", err)
	}
}

// TestBothArchNeedsTheArchFlagAndItsFiles: a both-arch run directory has no
// results.json; without --arch the tool cannot read it, and --arch on a
// single-arch directory finds nothing. Neither falls back to the other layout.
func TestBothArchNeedsTheArchFlagAndItsFiles(t *testing.T) {
	f := newFixture()
	f.makeBoth("amd64", "heavy")
	root := t.TempDir()
	cr := writeDispatchArch(t, filepath.Join(root, "c"), f.C, f.CTS, f.CMeta, f.CBench, "amd64")
	if _, err := LoadDispatch("candidate", cr, ""); err == nil || !strings.Contains(err.Error(), "no results.json") {
		t.Errorf("both-arch directory without --arch: %v", err)
	}
	if _, err := LoadDispatchArch("candidate", cr, "", "arm64"); err == nil || !strings.Contains(err.Error(), "results-arm64.json") {
		t.Errorf("--arch arm64 on a directory with only the amd64 document: %v", err)
	}
	if _, err := LoadDispatchArch("candidate", cr, "", "sparc"); err == nil || !strings.Contains(err.Error(), "--arch") {
		t.Errorf("--arch sparc: %v", err)
	}
	single := writeDispatch(t, filepath.Join(root, "s"), newFixture().C, newFixture().CTS, nil, "20261122T060000-bench-msa2-server")
	if _, err := LoadDispatchArch("candidate", single, "", "amd64"); err == nil {
		t.Error("--arch amd64 on a single-arch directory must not fall back to results.json")
	}
	if d, err := LoadDispatchArch("candidate", cr, "", "x86_64"); err != nil || d.Arch != "amd64" {
		t.Errorf("x86_64 is amd64: %v %v", d, err)
	}
}

// TestCLIHeavyBothArch drives the command: --arch and --overlap-verdict.
func TestCLIHeavyBothArch(t *testing.T) {
	f := newFixture()
	f.makeBoth("arm64", "heavy")
	f.Opt.OverlapVerdict = nil
	root := t.TempDir()
	cdir, pdir := filepath.Join(root, "c"), filepath.Join(root, "p")
	cr := writeDispatchArch(t, cdir, f.C, f.CTS, f.CMeta, f.CBench, "arm64")
	pr := writeDispatchArch(t, pdir, f.P, f.PTS, f.PMeta, f.PBench, "arm64")
	devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	must(t, err)
	defer func() { _ = devnull.Close() }()
	verdict := func(name, body string) string {
		p := filepath.Join(root, name)
		must(t, os.WriteFile(p, []byte(body), 0o644))
		return p
	}
	good := "verdict=passed\nvalidation_runs=" + verdictRuns + "\ncriteria_sha256=" + fixtureCriteria + "\nvalidation_finished_at=2026-11-20T00:00:00Z\n"
	critOK := verdict("crit.sha256", fixtureCriteria+"\n")
	args := func(out string, extra ...string) []string {
		return append([]string{"--candidate", cr, "--peers", pr, "--out", out, "--date", "20261122", "--arch", "arm64",
			"--meta-candidate", filepath.Join(cdir, "meta.txt"), "--meta-peers", filepath.Join(pdir, "meta.txt")}, extra...)
	}
	other := verdict("other.sha256", strings.Repeat("0", 64)+"\n")
	upper := verdict("upper.sha256", strings.ToUpper(fixtureCriteria)+"\n")
	for name, c := range map[string]struct {
		extra []string
		rc    int
	}{
		"no --overlap-verdict":            {nil, 2},
		"verdict file does not exist":     {[]string{"--overlap-verdict", filepath.Join(root, "absent.env"), "--overlap-criteria", critOK}, 2},
		"verdict failed":                  {[]string{"--overlap-verdict", verdict("failed.env", strings.Replace(good, "passed", "failed", 1)), "--overlap-criteria", critOK}, 2},
		"verdict malformed":               {[]string{"--overlap-verdict", verdict("bad.env", "verdict=passed\n"), "--overlap-criteria", critOK}, 2},
		"verdict with five runs":          {[]string{"--overlap-verdict", verdict("five.env", strings.Replace(good, ",V160F-L09b-ovrv1-B:39600000006", "", 1)), "--overlap-criteria", critOK}, 2},
		"no --overlap-criteria":           {[]string{"--overlap-verdict", verdict("ok0.env", good)}, 2},
		"criteria file does not exist":    {[]string{"--overlap-verdict", verdict("ok1.env", good), "--overlap-criteria", filepath.Join(root, "absent.sha256")}, 2},
		"criteria hash of other criteria": {[]string{"--overlap-verdict", verdict("ok3.env", good), "--overlap-criteria", other}, 2},
		"criteria hash in upper case":     {[]string{"--overlap-verdict", verdict("ok4.env", good), "--overlap-criteria", upper}, 2},
		"verdict passed and bound":        {[]string{"--overlap-verdict", verdict("ok.env", good), "--overlap-criteria", critOK}, 0},
	} {
		out := filepath.Join(t.TempDir(), "out")
		if rc := run(args(out, c.extra...), devnull, devnull); rc != c.rc {
			t.Errorf("%s: exit %d, want %d", name, rc, c.rc)
		}
		if _, err := os.Stat(out); (err == nil) != (c.rc == 0) {
			t.Errorf("%s: output exists = %v, want %v", name, err == nil, c.rc == 0)
		}
	}
	// the written composition says the policy and the verdict.
	out := filepath.Join(t.TempDir(), "out")
	if rc := run(args(out, "--overlap-verdict", verdict("ok2.env", good), "--overlap-criteria", critOK), devnull, devnull); rc != 0 {
		t.Fatalf("exit %d", rc)
	}
	b, err := os.ReadFile(filepath.Join(out, "publish-extras", "composition.json"))
	must(t, err)
	var pc PublicComposition
	must(t, json.Unmarshal(b, &pc))
	if pc.Arch != "arm64" || pc.ArchExclusion == nil || pc.ArchExclusion.Policy != "heavy" || pc.ArchExclusion.CellOrder != "reverse" ||
		pc.ArchExclusion.Verdict == nil || pc.ArchExclusion.Verdict.ValidationFinishedAt != "2026-11-20T00:00:00Z" {
		t.Errorf("published composition: %s", b)
	}
}

// TestDarkPeerHalfIsNotComposedWithALoadedOne: a half measured while the peer arch
// drove no load (peer_checked 0: the survivor of a run whose peer did not run) is
// not comparable with a half measured under peer load, and the counters R11 no
// longer compares are the only place that shows it. Two dark halves compose (they
// are comparable) and the composition says the peer was dark.
func TestDarkPeerHalfIsNotComposedWithALoadedOne(t *testing.T) {
	dark := func(ae *report.ArchExclusion) {
		ae.PeerChecked, ae.HeavyLightOverlaps, ae.LightLightOverlaps, ae.HeavyHeavyOverlaps, ae.LockWaitSeconds = 0, 0, 0, 0, 0
	}
	f := newFixture()
	f.makeBoth("amd64", "heavy")
	dark(f.P.Environment.ArchExclusion)
	_, err := f.compose(t)
	var re *RefusalError
	if !errors.As(err, &re) || !contains(re.IDs(), "R11") {
		t.Fatalf("a dark-peer half with a loaded-peer half must be refused by R11: %v", err)
	}
	if !strings.Contains(err.Error(), "peer_loaded=no") || !strings.Contains(err.Error(), "peer_loaded=yes") {
		t.Errorf("the refusal must show the two exposure classes: %v", err)
	}
	f = newFixture()
	f.makeBoth("amd64", "heavy")
	dark(f.C.Environment.ArchExclusion)
	dark(f.P.Environment.ArchExclusion)
	res, err := f.compose(t)
	if err != nil {
		t.Fatalf("two halves with the same (dark) exposure are comparable: %v", err)
	}
	if rec := res.Comp.ArchExclusion; rec == nil || !strings.Contains(rec.PeerExposure, "peer_loaded=no") {
		t.Errorf("the composition must say the peer was dark: %+v", rec)
	}
}

// TestBothArchDocumentWithoutArchFlagWritesNothing: the reviewer's pair. The
// per-arch files of two both-arch run directories renamed to results.json compose
// on a composer that only compares the arch_exclusion class (both hosts' raw files
// and bench directories get loaded); with R23 on the record they are refused by
// the command with exit 2 and nothing written, and the same directories are read
// with --arch (the intended path) when the files keep their names.
func TestBothArchDocumentWithoutArchFlagWritesNothing(t *testing.T) {
	f := newFixture()
	f.makeBoth("amd64", "heavy")
	root := t.TempDir()
	cdir, pdir := filepath.Join(root, "c"), filepath.Join(root, "p")
	cr := writeDispatchArch(t, cdir, f.C, f.CTS, f.CMeta, f.CBench, "amd64")
	pr := writeDispatchArch(t, pdir, f.P, f.PTS, f.PMeta, f.PBench, "amd64")
	devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	must(t, err)
	defer func() { _ = devnull.Close() }()
	critOK := filepath.Join(root, "crit.sha256")
	must(t, os.WriteFile(critOK, []byte(fixtureCriteria+"\n"), 0o644))
	good := filepath.Join(root, "ok.env")
	must(t, os.WriteFile(good, []byte("verdict=passed\nvalidation_runs="+verdictRuns+"\ncriteria_sha256="+fixtureCriteria+"\nvalidation_finished_at=2026-11-20T00:00:00Z\n"), 0o644))
	args := func(out string, arch ...string) []string {
		a := []string{"--candidate", cr, "--peers", pr, "--out", out, "--date", "20261122", "--overlap-verdict", good, "--overlap-criteria", critOK,
			"--meta-candidate", filepath.Join(cdir, "meta.txt"), "--meta-peers", filepath.Join(pdir, "meta.txt")}
		return append(a, arch...)
	}
	// with --arch: composes.
	if rc := run(args(filepath.Join(t.TempDir(), "out"), "--arch", "amd64"), devnull, devnull); rc != 0 {
		t.Fatalf("with --arch: exit %d", rc)
	}
	// without it the directories hold no results.json at all: a load stop.
	out := filepath.Join(t.TempDir(), "out")
	if rc := run(args(out), devnull, devnull); rc != 64 {
		t.Errorf("without --arch on the per-arch names: exit %d, want 64", rc)
	}
	// renamed to results.json: refused by R23, nothing written.
	for _, d := range []string{cr, pr} {
		must(t, os.Rename(filepath.Join(d, "results-amd64.json"), filepath.Join(d, "results.json")))
		must(t, os.Rename(filepath.Join(d, "timeseries-amd64.json.gz"), filepath.Join(d, "timeseries.json.gz")))
	}
	out = filepath.Join(t.TempDir(), "out")
	if rc := run(args(out), devnull, devnull); rc != 2 {
		t.Errorf("renamed pair without --arch: exit %d, want 2", rc)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a refused pair must not create the output directory")
	}
	// single-arch layout as on main: a document without arch_exclusion is not touched.
	if res, err := newFixture().compose(t); err != nil || res.Comp.ArchExclusion != nil {
		t.Errorf("legacy single-arch pair: %v", err)
	}
}
