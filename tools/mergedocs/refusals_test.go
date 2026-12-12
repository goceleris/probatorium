package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/goceleris/probatorium/report"
)

// refusalCases is the mutation table of REFUSALS.md: for every ID, one or more
// mutations of an otherwise valid pair, each of which must produce EXACTLY that
// ID (no other item may fire, and none may be silent).
var refusalCases = map[string]map[string]func(f *fixture){
	"R1": {
		"arch differs (C4)": func(f *fixture) {
			f.P.HostArchPair = "linux/arm64"
			f.PTS.Arch = "arm64"
		},
		"timeseries label differs from the document": func(f *fixture) { f.PTS.Arch = "arm64" },
		"timeseries unlabelled":                      func(f *fixture) { f.CTS.Arch = "" },
		"SUT host differs":                           func(f *fixture) { f.PBench = "20261123T150000-bench-msr1" },
		"--arch says amd64, the documents are arm64": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			f.C.HostArchPair, f.P.HostArchPair = "linux/arm64", "linux/arm64"
		},
	},
	"R2": {"schema differs": func(f *fixture) { f.P.SchemaVersion = "5.23" }},
	"R3": {"harness commit differs": func(f *fixture) { f.PMeta["harness_commit"] = "def456" }},
	"R4": {"loadgen differs": func(f *fixture) { f.P.BenchmarkConfig.LoadgenVer = "v1.4.16" }},
	"R5": {
		"toolchain differs between documents": func(f *fixture) {
			for i := range f.P.Benchmarks {
				f.P.Benchmarks[i].LanguageVersion = "go1.27.4"
			}
		},
		"two toolchains inside one document": func(f *fixture) {
			for i := range f.C.Benchmarks {
				if f.C.Benchmarks[i].Name == "celeris-a" {
					f.C.Benchmarks[i].LanguageVersion = "go1.27.4"
				}
			}
		},
	},
	"R6": {"kernel differs": func(f *fixture) { f.PMeta["kernel"] = "7.0.0-40-generic" }},
	"R7": {
		"reboot, boot command line missing": func(f *fixture) {
			f.PMeta["boot_id"] = "boot-2"
			delete(f.PMeta, "boot_cmdline")
		},
		"reboot, boot command line differs": func(f *fixture) {
			f.PMeta["boot_id"] = "boot-2"
			f.PMeta["boot_cmdline"] = "BOOT_IMAGE=/vmlinuz root=UUID=x ro quiet mitigations=off"
		},
		"reboot, an anchor above the floor on one scenario": func(f *fixture) {
			f.PMeta["boot_id"] = "boot-2"
			for i := range f.P.Benchmarks {
				if f.P.Benchmarks[i].Name == "h2o" {
					f.P.Benchmarks[i].SaturationModeRPS["s2"] *= 0.9
				}
			}
		},
		"reboot, an anchor cell not ok": func(f *fixture) {
			f.PMeta["boot_id"] = "boot-2"
			for i := range f.P.Benchmarks {
				if f.P.Benchmarks[i].Name == "actix" {
					f.P.Benchmarks[i].CellStatuses = map[string]string{"s1": "dnf"}
				}
			}
		},
	},
	"R8": {"profile differs": func(f *fixture) { f.PMeta["profile"] = "headline" }},
	"R9": {
		"duration":         func(f *fixture) { f.P.BenchmarkConfig.Duration = 60 * time.Second },
		"warmup":           func(f *fixture) { f.P.BenchmarkConfig.Warmup = 10 * time.Second },
		"runs":             func(f *fixture) { f.P.BenchmarkConfig.Runs = 3 },
		"scenarios filter": func(f *fixture) { f.P.BenchmarkConfig.ScenariosFilter = "s1" },
	},
	"R10": {"celeris pin differs and the peers carry a celeris column": func(f *fixture) {
		f.P.BenchmarkConfig.CelerisVer = "v1.5.13-y"
		f.P.Benchmarks = append(f.P.Benchmarks, row("celeris-p", "celeris", "celeris", "go", map[string]float64{"s1": 1, "s2": 2}))
		sort1(f.P)
	}},
	"R11": {
		"fabric":        func(f *fixture) { f.P.Environment.Fabric = "loopback" },
		"sut env":       func(f *fixture) { f.P.Environment.SUTEnv = map[string]string{"X": "1"} },
		"nic placement": func(f *fixture) { f.P.Environment.NICIRQPlacement = &report.NICIRQPlacement{Host: "msr1", CPU: 1} },
		"arch policy: heavy and all": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			f.P.Environment.ArchExclusion.Policy = "all"
		},
		"arch policy: all and heavy": func(f *fixture) {
			f.makeBoth("amd64", "all")
			f.P.Environment.ArchExclusion.Policy = "heavy"
			f.Opt.OverlapVerdict = mustVerdict("passed", t0.Add(-48*time.Hour))
			f.Opt.OverlapCriteria = fixtureCriteria
		},
		"arch cell order": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			f.P.Environment.ArchExclusion.CellOrder = "reverse"
		},
		"peer exposure: heavy cells under peer load in one half only": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			f.P.Environment.ArchExclusion.HeavyLightOverlaps = 0
		},
		"peer exposure: light cells under peer load in one half only": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			f.C.Environment.ArchExclusion.LightLightOverlaps = 4
		},
		"arch peer": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			f.P.Environment.ArchExclusion.PeerArch = "amd64"
		},
	},
	"R12": {
		"same run id": func(f *fixture) { f.PMeta["run_id"] = f.CMeta["run_id"] },
		"windows overlap": func(f *fixture) {
			f.P.BenchmarkConfig.StartedAt = t0.Add(10 * time.Minute)
			f.P.BenchmarkConfig.FinishedAt = t0.Add(40 * time.Minute)
		},
		"heavy both-arch halves whose windows overlap": func(f *fixture) {
			f.makeBoth("arm64", "heavy")
			f.P.BenchmarkConfig.StartedAt = t0.Add(10 * time.Minute)
			f.P.BenchmarkConfig.FinishedAt = t0.Add(40 * time.Minute)
		},
	},
	"R13": {"non-anchor column in both (C2/C2b)": func(f *fixture) {
		f.C.Benchmarks = append(f.C.Benchmarks, row("gin-h1", "framework", "gin", "go", map[string]float64{"s1": 1, "s2": 2}))
		sort1(f.C)
	}},
	"R14": {"duplicate inside one document": func(f *fixture) {
		f.P.Benchmarks = append(f.P.Benchmarks, f.P.Benchmarks[0])
	}},
	"R15": {
		"anchor missing from peers": func(f *fixture) {
			var keep []report.ServerResult
			for _, b := range f.P.Benchmarks {
				if b.Name != "stdhttp-h1" {
					keep = append(keep, b)
				}
			}
			f.P.Benchmarks = keep
			var ts []report.ScenarioSeries
			for _, s := range f.PTS.Scenarios {
				if s.Server != "stdhttp-h1" {
					ts = append(ts, s)
				}
			}
			f.PTS.Scenarios = ts
		},
		"anchor is another artifact": func(f *fixture) {
			for i := range f.P.Benchmarks {
				if f.P.Benchmarks[i].Name == "gnet-h1" {
					f.P.Benchmarks[i].FrameworkVersion = "v9.9.9"
				}
			}
		},
		"anchor has no paired ok cell": func(f *fixture) {
			for i := range f.P.Benchmarks {
				if f.P.Benchmarks[i].Name == "fiber-h1" {
					f.P.Benchmarks[i].CellStatuses = map[string]string{"s1": "dnf", "s2": "dnf"}
				}
			}
		},
	},
	"R16": {
		"only one document has a sidecar": func(f *fixture) { f.PTS = nil },
		"duplicate series (C2)":           func(f *fixture) { f.PTS.Scenarios = append(f.PTS.Scenarios, f.PTS.Scenarios[0]) },
		"orphan series":                   func(f *fixture) { f.PTS.Scenarios = append(f.PTS.Scenarios, f.CTS.Scenarios[0]) },
		"sidecar does not decode": func(f *fixture) {
			f.Extra = func(cr, pr string) {
				_ = os.WriteFile(filepath.Join(pr, "timeseries.json.gz"), []byte("not gzip"), 0o644)
			}
		},
	},
	"R17": {
		"validation present": func(f *fixture) { f.C.Validation = &report.ValidationResults{} },
		"soak present":       func(f *fixture) { f.P.Soak = &report.SoakSummary{} },
	},
	"R18": {"same bench dir name": func(f *fixture) { f.PBench = f.CBench }},
	"R19": {
		"profile missing": func(f *fixture) { delete(f.PMeta, "profile") },
		"boot id missing": func(f *fixture) { delete(f.CMeta, "boot_id") },
		"run id missing":  func(f *fixture) { delete(f.PMeta, "run_id"); f.Extra = nil },
		"loadgen missing": func(f *fixture) { f.C.BenchmarkConfig.LoadgenVer = ""; f.P.BenchmarkConfig.LoadgenVer = "" },
		"empty == empty must not pass": func(f *fixture) {
			delete(f.CMeta, "harness_commit")
			delete(f.PMeta, "harness_commit")
		},
		"started_at missing": func(f *fixture) { f.C.BenchmarkConfig.StartedAt = time.Time{} },
	},
	"R20": {"input does not round-trip": func(f *fixture) {
		f.Extra = func(cr, pr string) {
			p := filepath.Join(pr, "results.json")
			b, _ := os.ReadFile(p)
			_ = os.WriteFile(p, append(b, '\n'), 0o644)
		}
	}},
	"R21": {"expected column missing": func(f *fixture) { f.Opt.ExpectColumns = []string{"gin-h1", "no-such-column"} }},
	"R22": {"composed input": func(f *fixture) {
		f.Extra = func(cr, pr string) { _ = os.WriteFile(filepath.Join(cr, "COMPOSITION.json"), []byte("{}"), 0o644) }
	}},
	"R23": {
		"heavy, no verdict given": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			f.Opt.OverlapVerdict, f.Opt.OverlapVerdictErr = nil, nil
		},
		"heavy, the verdict file does not exist": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			f.Opt.OverlapVerdict, f.Opt.OverlapVerdictErr = nil, report.ErrNoOverlapVerdict
		},
		"heavy, the verdict file is malformed": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			f.Opt.OverlapVerdict, f.Opt.OverlapVerdictErr = nil, errors.New("verdict file has no criteria_sha256")
		},
		"heavy, the verdict is bound to other criteria": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			f.Opt.OverlapCriteria = strings.Repeat("0", 64)
		},
		"heavy, no criteria hash given": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			f.Opt.OverlapCriteria = ""
		},
		"heavy, the criteria hash file is malformed": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			f.Opt.OverlapCriteria, f.Opt.OverlapCriteriaErr = "", errors.New("the criteria hash file is not 64 lowercase hex digits and one newline")
		},
		"heavy, the verdict failed": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			f.Opt.OverlapVerdict = mustVerdict("failed", t0.Add(-48*time.Hour))
		},
		"heavy, the verdict is inconclusive": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			f.Opt.OverlapVerdict = mustVerdict("inconclusive", t0.Add(-48*time.Hour))
		},
		"heavy, the documents started before the validation ended": func(f *fixture) {
			f.makeBoth("arm64", "heavy")
			f.Opt.OverlapVerdict = mustVerdict("passed", t0.Add(48*time.Hour)) // both halves started earlier
		},
		"heavy, one half started before the validation ended": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			f.Opt.OverlapVerdict = mustVerdict("passed", t0.Add(time.Hour)) // the candidate half started at t0, the peers half 33 h later
		},
		"heavy, a half has an overlapping window pair": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			f.P.Environment.ArchExclusion.Violations = 2
			f.P.Environment.ArchExclusion.HeavyHeavyOverlaps = 2
		},
		"heavy, a half has a window without a usable time": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			f.C.Environment.ArchExclusion.MissingTimestamps = 1
		},
		"heavy, nothing was compared in a half": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			for _, ae := range []*report.ArchExclusion{f.C.Environment.ArchExclusion, f.P.Environment.ArchExclusion} {
				ae.Checked, ae.PeerChecked, ae.HeavyLightOverlaps = 0, 0, 0 // both halves alike, so only R23 sees it
			}
		},
		"all, a half has an overlapping window pair": func(f *fixture) {
			f.makeBoth("amd64", "all")
			f.P.Environment.ArchExclusion.Violations = 1
		},
		"both-arch documents loaded without --arch (per-arch files renamed to results.json)": func(f *fixture) {
			f.makeBoth("amd64", "heavy")
			f.NoArchFlag = true
			f.Extra = func(cr, pr string) {
				for _, d := range []string{cr, pr} {
					must0(os.Rename(filepath.Join(d, "results-amd64.json"), filepath.Join(d, "results.json")))
					must0(os.Rename(filepath.Join(d, "timeseries-amd64.json.gz"), filepath.Join(d, "timeseries.json.gz")))
				}
			}
		},
		"both-arch documents without --arch, single-arch layout (no foreign host)": func(f *fixture) {
			f.makeBoth("amd64", "all")
			f.Arch, f.NoArchFlag = "", true
		},
		"policy off in both halves": func(f *fixture) { f.makeBoth("amd64", "off") },
		"both-arch documents with no arch_exclusion": func(f *fixture) {
			f.makeBoth("amd64", "all")
			f.C.Environment.ArchExclusion, f.P.Environment.ArchExclusion = nil, nil
		},
	},
}

func TestRefusalCases(t *testing.T) {
	for id, cases := range refusalCases {
		for name, mut := range cases {
			t.Run(id+"/"+name, func(t *testing.T) {
				f := newFixture()
				mut(f)
				res, err := f.compose(t)
				var re *RefusalError
				if !errors.As(err, &re) {
					t.Fatalf("want REFUSE %s, got err=%v res=%v", id, err, res != nil)
				}
				if got := re.IDs(); !reflect.DeepEqual(got, []string{id}) {
					t.Fatalf("want exactly [%s], got %v:\n%v", id, got, re)
				}
			})
		}
	}
}

// Every ID of REFUSALS.md has at least one case, and every case names an ID of
// REFUSALS.md: the list cannot gain or lose an item without a test noticing.
func TestRefusalsFileCoverage(t *testing.T) {
	re := regexp.MustCompile(`(?m)^## (R[0-9]+) `)
	var ids []string
	for _, m := range re.FindAllStringSubmatch(string(refusalsMD), -1) {
		ids = append(ids, m[1])
	}
	if len(ids) == 0 {
		t.Fatal("no IDs parsed from REFUSALS.md")
	}
	var cases []string
	for id := range refusalCases {
		cases = append(cases, id)
	}
	sort.Slice(ids, func(i, j int) bool { return idNum(ids[i]) < idNum(ids[j]) })
	sort.Slice(cases, func(i, j int) bool { return idNum(cases[i]) < idNum(cases[j]) })
	if !reflect.DeepEqual(ids, cases) {
		t.Fatalf("REFUSALS.md IDs %v != tested IDs %v", ids, cases)
	}
	for i, id := range ids {
		if idNum(id) != i+1 {
			t.Fatalf("IDs must be R1..Rn without gaps, got %v", ids)
		}
	}
	// the source never emits an ID the file does not declare
	src, _ := filepath.Glob("*.go")
	emit := regexp.MustCompile(`\.add\("(R[0-9]+)"`)
	declared := map[string]bool{}
	for _, id := range ids {
		declared[id] = true
	}
	for _, p := range src {
		b, _ := os.ReadFile(p)
		for _, m := range emit.FindAllStringSubmatch(string(b), -1) {
			if !declared[m[1]] {
				t.Errorf("%s emits %s, which REFUSALS.md does not declare", p, m[1])
			}
		}
	}
}

// All violated items are reported, not only the first.
func TestAllRefusalsReported(t *testing.T) {
	f := newFixture()
	f.PMeta["kernel"] = "7.0.0-40-generic"
	f.PMeta["profile"] = "headline"
	f.P.SchemaVersion = "5.23"
	_, err := f.compose(t)
	var re *RefusalError
	if !errors.As(err, &re) || !reflect.DeepEqual(re.IDs(), []string{"R2", "R6", "R8"}) {
		t.Fatalf("%v", err)
	}
}

// A refusal writes nothing.
func TestRefusalWritesNothing(t *testing.T) {
	f := newFixture()
	f.PMeta["kernel"] = "7.0.0-40-generic"
	c, p, cr, pr := f.load(t)
	out := filepath.Join(t.TempDir(), "out")
	rc := run([]string{"--candidate", cr, "--peers", pr, "--out", out, "--date", "20261122", "--meta-candidate", filepath.Join(filepath.Dir(cr), "meta.txt"), "--meta-peers", filepath.Join(filepath.Dir(pr), "meta.txt")}, os.Stdout, os.Stderr)
	_ = c
	_ = p
	if rc != 2 {
		t.Fatalf("exit %d", rc)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("a refused composition must not create the output directory")
	}
}

// The same document twice is a refusal of R12 (it also trips R13 by construction).
func TestIdenticalDocumentsRefused(t *testing.T) {
	f := newFixture()
	*f.P = *f.C
	f.PTS = f.CTS
	f.PBench = "20261123T150000-bench-msa2-server"
	_, err := f.compose(t)
	var re *RefusalError
	if !errors.As(err, &re) {
		t.Fatal(err)
	}
	found := false
	for _, it := range re.Items {
		if it.ID == "R12" && strings.Contains(it.Msg, "byte-identical") {
			found = true
		}
	}
	if !found {
		t.Fatal(re)
	}
}

// R3: harness commits may differ only in paths that cannot change a measurement
// (harness_paths_test.go has the path classes); this is the composer wiring.
func TestHarnessScope(t *testing.T) {
	for _, tc := range []struct {
		name string
		hd   func(a, b string) ([]string, error)
		want []string
		warn string // in the warnings of an accepted composition
	}{
		{"pin bump", func(a, b string) ([]string, error) {
			return []string{"servers/celeris/go.mod", "servers/celeris/go.sum"}, nil
		}, nil, "2 celeris pin bump file(s), 0 reader"},
		{"reader fix after the screen", func(a, b string) ([]string, error) {
			return []string{"tools/mergedocs/compose.go", "docs/STRESS.md", "mage_diff.go"}, nil
		}, nil, "0 celeris pin bump file(s), 3 reader"},
		{"adapter", func(a, b string) ([]string, error) { return []string{"servers/gin/main.go", "docs/STRESS.md"}, nil }, []string{"R3"}, ""},
		{"mage runner", func(a, b string) ([]string, error) { return []string{"mage_bench.go"}, nil }, []string{"R3"}, ""},
		{"unknown path", func(a, b string) ([]string, error) { return []string{"newthing/x.go"}, nil }, []string{"R3"}, ""},
		{"identical trees", func(a, b string) ([]string, error) { return nil, nil }, []string{"R3"}, ""},
		{"git fails", func(a, b string) ([]string, error) { return nil, errors.New("bad object") }, []string{"R3"}, ""},
		{"no checkout", nil, []string{"R3"}, ""},
	} {
		f := newFixture()
		f.PMeta["harness_commit"] = "def456abc"
		f.Opt.HarnessDiff = tc.hd
		res, err := f.compose(t)
		var re *RefusalError
		switch {
		case tc.want == nil && err != nil:
			t.Errorf("%s: %v", tc.name, err)
		case tc.want == nil:
			found := false
			for _, w := range res.Comp.Warnings {
				found = found || strings.Contains(w, tc.warn)
			}
			if !found {
				t.Errorf("%s: an accepted difference must be recorded in the warnings (%q): %v", tc.name, tc.warn, res.Comp.Warnings)
			}
			if res.Comp.HarnessDiff == nil || res.Comp.HarnessDiff.FilesChanged == 0 {
				t.Errorf("%s: an accepted difference must be recorded in harness_diff", tc.name)
			}
		case !errors.As(err, &re) || !reflect.DeepEqual(re.IDs(), tc.want):
			t.Errorf("%s: want %v, got %v", tc.name, tc.want, err)
		}
	}
	// the refusal names the offending file
	f := newFixture()
	f.PMeta["harness_commit"] = "def456abc"
	f.Opt.HarnessDiff = func(a, b string) ([]string, error) {
		return []string{"ansible/tasks/run_bench_cell.yml", "tools/mergedocs/compose.go"}, nil
	}
	if _, err := f.compose(t); err == nil || !strings.Contains(err.Error(), "ansible/tasks/run_bench_cell.yml") {
		t.Errorf("the refusal must name the offending file: %v", err)
	}
	// the same commit twice has no harness diff to record
	f = newFixture()
	if res, err := f.compose(t); err != nil || res.Comp.HarnessDiff != nil {
		t.Errorf("equal commits: %v %+v", err, res)
	}
	// abbreviated and full forms of one commit are the same commit
	if !sameCommit("d534a9f", "d534a9fbe181ab6133040594d6c8194aebbd7f0b") || sameCommit("abc", "abcd") || sameCommit("d534a9f", "d534a9e") {
		t.Fatal("sameCommit")
	}
}

// --date is required: both architectures must publish under one date.
func TestDateRequired(t *testing.T) {
	for _, d := range []string{"", "2026-11-22", "261122"} {
		f := newFixture()
		f.Opt.Date = d
		_, err := f.compose(t)
		var re *RefusalError
		if err == nil || errors.As(err, &re) || !strings.Contains(err.Error(), "--date") {
			t.Fatalf("date %q: want a usage error, got %v", d, err)
		}
	}
}

func must0(err error) {
	if err != nil {
		panic(err)
	}
}
