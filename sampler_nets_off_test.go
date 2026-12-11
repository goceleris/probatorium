package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// The NIC counters of the fine host sampler (SAMPLER_FINE_NETS / sampler_nets /
// sampler_fine_nets) are an explicit option of the benchmark tier's dispatch. These
// tests prove every other tier, every other workflow and every runner path leaves
// them off, and that the one workflow that can turn them on has them off by default.

var netsNames = regexp.MustCompile(`SAMPLER_FINE_NETS|sampler_nets|sampler_fine_nets|IN_SAMPLER_NETS`)

// every workflow file of the repository, by what it is. A new workflow fails
// TestSamplerNetsEveryWorkflowIsListed until it is placed here.
var workflowTiers = map[string]string{
	"benchmark-tier.yml":              "benchmark (the only one with the input)",
	"matrix-pr-tier.yml":              "PR tier (the screen runs are benchmark-tier dispatches)",
	"matrix-nightly-tier.yml":         "nightly",
	"matrix-checkptr-tier.yml":        "checkptr",
	"matrix-race-tier.yml":            "race",
	"matrix-weekend-tier.yml":         "soak (weekend)",
	"harsh-matrix-final.yml":          "harsh",
	"harsh-matrix-final-cluster.yml":  "harsh (cluster)",
	"celeris-stress.yml":              "stress",
	"celeris-stress-cluster.yml":      "stress (cluster)",
	"cluster-os-upgrade.yml":          "survey",
	"cluster-reboot.yml":              "reboot",
	"idle-cell-baremetal.yml":         "idle cell",
	"idle-cell-baremetal-cluster.yml": "idle cell (cluster)",
	"publish-results.yml":             "publish",
	"coverage.yml":                    "CI",
	"lint.yml":                        "CI",
	"test.yml":                        "CI",
}

func TestSamplerNetsEveryWorkflowIsListed(t *testing.T) {
	files, err := filepath.Glob(".github/workflows/*.yml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no workflows found: %v", err)
	}
	var unlisted []string
	for _, f := range files {
		if _, ok := workflowTiers[filepath.Base(f)]; !ok {
			unlisted = append(unlisted, filepath.Base(f))
		}
	}
	if len(unlisted) > 0 {
		t.Errorf("workflows not placed in workflowTiers (decide whether they may start the NIC counters; the answer is no): %v", unlisted)
	}
	for name := range workflowTiers {
		if _, err := os.Stat(filepath.Join(".github/workflows", name)); err != nil {
			t.Errorf("listed workflow %s is gone: %v", name, err)
		}
	}
}

func TestSamplerNetsAreOffInEveryTierButTheBenchmarkInput(t *testing.T) {
	for name, tier := range workflowTiers {
		b, err := os.ReadFile(filepath.Join(".github/workflows", name))
		if err != nil {
			t.Fatal(err)
		}
		hit := netsNames.FindAllString(string(b), -1)
		if name == "benchmark-tier.yml" {
			continue
		}
		if len(hit) > 0 {
			t.Errorf("%s (%s) mentions %v: no tier but the benchmark tier may set the NIC counters", name, tier, hit)
		}
	}
	// composite actions too (the teardown fetches the forensics, it starts nothing)
	err := filepath.WalkDir(".github/actions", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, rerr := os.ReadFile(p)
		if rerr == nil && netsNames.Match(b) {
			t.Errorf("%s mentions the NIC counters", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBenchmarkTierSamplerNetsIsOptInAndOffByDefault(t *testing.T) {
	b, err := os.ReadFile(".github/workflows/benchmark-tier.yml")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	in := regexp.MustCompile(`(?s)\n      sampler_nets:\n(.*?)\n      governor:`).FindStringSubmatch(src)
	if in == nil {
		t.Fatal("no sampler_nets input before governor")
	}
	for _, want := range []string{"required: false", "type: string", `default: ""`} {
		if !strings.Contains(in[1], want) {
			t.Errorf("the sampler_nets input lacks %q", want)
		}
	}
	// the only place it reaches a process: the Start step, from the input, never from a literal or a fallback
	env := regexp.MustCompile(`SAMPLER_FINE_NETS: (.*)`).FindAllStringSubmatch(src, -1)
	if len(env) != 1 || strings.TrimSpace(env[0][1]) != "${{ github.event.inputs.sampler_nets }}" {
		t.Errorf("SAMPLER_FINE_NETS must be set once, to exactly the input (a scheduled run has no inputs, so it is empty): %v", env)
	}
	if !strings.Contains(src, `check sampler_nets "$IN_SAMPLER_NETS" bond`) {
		t.Error("the setup job does not validate sampler_nets (empty or bond)")
	}
	if strings.Contains(src, "sampler_nets ||") || strings.Contains(src, "inputs.sampler_nets ||") {
		t.Error("a fallback value for sampler_nets would switch it on by default")
	}
}

func TestSamplerNetsOnlyTheSamplerPlumbingMentionsIt(t *testing.T) {
	allowed := map[string]bool{
		"mage_sampler.go": true, "mage_sampler_test.go": true, "sampler_nets_off_test.go": true,
		"ansible/host-sampler.yml": true, "ansible/tests/test_host_sampler_play.sh": true, ".github/workflows/benchmark-tier.yml": true,
		"ops/host-sampler/celeris-host-sampler-fine": true, "ops/host-sampler/test_fine_sampler.py": true,
	}
	var stray []string
	skip := map[string]bool{".git": true, "node_modules": true, "target": true}
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if skip[d.Name()] || strings.HasPrefix(p, "servers/") && strings.Count(p, "/") > 1 {
				return fs.SkipDir
			}
			return nil
		}
		switch filepath.Ext(p) {
		case ".go", ".yml", ".yaml", ".sh", ".py", "":
		default:
			return nil
		}
		fi, ierr := d.Info()
		if ierr != nil || fi.Size() > 4<<20 {
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return nil
		}
		if netsNames.Match(b) && !allowed[filepath.ToSlash(p)] {
			stray = append(stray, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(stray)
	if len(stray) > 0 {
		t.Errorf("files outside the sampler plumbing mention the NIC counters (the runner and every other path must not): %v", stray)
	}
}

func TestSamplerNetsPlaybookDefaultsOffAndPassesOnlyItsVariable(t *testing.T) {
	b, err := os.ReadFile("ansible/host-sampler.yml")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, want := range []string{
		`sampler_fine_nets: ""`,
		`- sampler_fine_nets | string in ['', 'bond']`,
		`SAMPLER_FINE_NETS: "{{ sampler_fine_nets }}"`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("host-sampler.yml lacks %q", want)
		}
	}
	if n := strings.Count(src, "SAMPLER_FINE_NETS:"); n != 1 {
		t.Errorf("host-sampler.yml sets SAMPLER_FINE_NETS %d times, want 1 (the launch environment)", n)
	}
	// the script itself: unset means off
	sb, err := os.ReadFile("ops/host-sampler/celeris-host-sampler-fine")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sb), `raw = env.get("SAMPLER_FINE_NETS", "")`) {
		t.Error("the sampler does not default SAMPLER_FINE_NETS to empty")
	}
	// the runner reads no sampler file at all
	err = filepath.WalkDir("cmd", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".go" {
			return err
		}
		b, _ := os.ReadFile(p)
		if strings.Contains(string(b), "host-sampler") || strings.Contains(string(b), "SAMPLER_FINE") {
			t.Errorf("%s refers to the host sampler: the runner paths must not start it", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
