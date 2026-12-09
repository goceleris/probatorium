package servers

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// j1capCheckLine: the queue line must be byte-identical to J1CapQueueLine; the error says what differs first.
func j1capCheckLine(line string) error {
	want := J1CapQueueLine()
	if line == want {
		return nil
	}
	f, w := strings.Split(strings.TrimRight(line, "\n"), "\t"), strings.Split(strings.TrimRight(want, "\n"), "\t")
	if len(f) != 4 || f[0] != w[0] || f[1] != w[1] || f[2] != w[2] {
		return errors.New("label, ref or workflow differ")
	}
	kv := func(s string) map[string]string {
		m := map[string]string{}
		t := strings.Fields(s)
		for i := 0; i+1 < len(t); i += 2 {
			k, v, _ := strings.Cut(t[i+1], "=")
			m[k] = v
		}
		return m
	}
	a, b := kv(f[3]), kv(w[3])
	for k, v := range b {
		if a[k] != v {
			return errors.New("field " + k + " differs")
		}
	}
	return errors.New("fields differ (extra field or spacing)")
}

func TestJ1CAPColumns(t *testing.T) {
	plan := J1CapPlan()
	var names []string
	perEngine := map[string]int{}
	for i, c := range plan {
		names = append(names, c.Name)
		perEngine[c.Engine]++
		r, ok := Registry[c.Name]
		if !ok {
			t.Fatalf("%s not registered", c.Name)
		}
		gb := r.Bin.(GoBinary)
		if c.Arm != "xcap" || r.FrameworkVersion != j1PinX || gb.ModuleDir != "servers/celeris_j1xcap" || len(gb.BuildTags) != 0 {
			t.Fatalf("%s: arm %s version %q bin %+v", c.Name, c.Arm, r.FrameworkVersion, gb)
		}
		wantEngine := J1CapEngines[i%2] // alternating, epoll first
		if c.Engine != wantEngine || c.Part != "l2" || !strings.HasPrefix(r.Engine, wantEngine+"-") || !strings.HasSuffix(c.Base, "-auto+upg-async") {
			t.Fatalf("%s: engine %s part %s base %s registry engine %s", c.Name, c.Engine, c.Part, c.Base, r.Engine)
		}
		// unmasked, GOMAXPROCS unset, Workers unset, the interrupt map on (as J1CTL's l2 part): exactly two variables
		env := r.SUTEnv
		if env["PROBATORIUM_SUT_CPUS"] != "" || env["GOMAXPROCS"] != "" || env["PROBATORIUM_CELERIS_WORKERS"] != "" || env[J1IRQEnv] != "1" ||
			env[SFColumnEnv] != c.Name || len(env) != 2 {
			t.Fatalf("%s: env %v", c.Name, env)
		}
		for k, v := range env {
			if !j1EnvValueRE.MatchString(v) {
				t.Fatalf("%s: env %s=%q outside the SUT env charset", c.Name, k, v)
			}
		}
		if !slices.Equal(c.Cells, []string{"get-json-h2"}) {
			t.Fatalf("%s: cells %v", c.Name, c.Cells)
		}
	}
	if !sort.StringsAreSorted(names) || len(plan) != 40 || perEngine["epoll"] != 20 || perEngine["iouring"] != 20 {
		t.Fatalf("%d columns %v, sorted %v", len(plan), perEngine, sort.StringsAreSorted(names))
	}
	if J1CapArms["xcap"].Pin != J1Arms["x"].Pin || len(J1CapArms) != 1 {
		t.Fatal("xcap is not the x pin, or the table has another arm")
	}
}

// TestJ1CAPModule: celeris_j1xcap is celeris_j1x plus the watchdog and nothing else: go.mod and go.sum equal (the SAME celeris pin), every file of j1x
// byte-identical except server.go, the extra files exactly the watchdog's, and server.go equal to j1x's once the watchdog's own lines are removed.
func TestJ1CAPModule(t *testing.T) {
	x, cap := "celeris_j1x", "celeris_j1xcap"
	mod, err := os.ReadFile(filepath.Join(cap, "go.mod"))
	if err != nil || !strings.Contains(string(mod), "github.com/goceleris/celeris "+j1PinX) {
		t.Fatalf("go.mod: %v", err)
	}
	seen := map[string]bool{}
	err = filepath.WalkDir(x, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(x, p)
		seen[rel] = true
		a, _ := os.ReadFile(p)
		b, err := os.ReadFile(filepath.Join(cap, rel))
		if err != nil {
			t.Errorf("%s missing from %s", rel, cap)
			return nil
		}
		if rel != "server.go" && !bytes.Equal(a, b) {
			t.Errorf("%s differs between %s and %s", rel, x, cap)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var extra []string
	_ = filepath.WalkDir(cap, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(cap, p)
			if !seen[rel] {
				extra = append(extra, rel)
			}
		}
		return nil
	})
	sort.Strings(extra)
	want := []string{"stallwatch.go", "stallwatch_linux.go", "stallwatch_linux_test.go", "stallwatch_other.go", "stallwatch_proc.go", "stallwatch_proc_test.go", "stallwatch_test.go"}
	if !slices.Equal(extra, want) {
		t.Errorf("extra files %v, want %v", extra, want)
	}
	strip := func(path string, undo bool) string {
		b, _ := os.ReadFile(path)
		s := string(b)
		if undo {
			s = strings.ReplaceAll(strings.ReplaceAll(s, "reg.GET(", "srv.GET("), "reg.POST(", "srv.POST(")
		}
		var out []string
		for _, ln := range strings.Split(s, "\n") {
			if strings.TrimSpace(ln) == "" || strings.Contains(strings.ToLower(ln), "stall") {
				continue
			}
			out = append(out, ln)
		}
		return strings.Join(out, "\n")
	}
	if strip(filepath.Join(x, "server.go"), false) != strip(filepath.Join(cap, "server.go"), true) {
		t.Error("server.go differs from celeris_j1x beyond the watchdog's own lines")
	}
}

// TestJ1QueueFilesCap parses the capture queue's TSV (J1CAP_QUEUE_DIR; skipped when unset): byte-identical to the plan's line, with
// sampler_interval=0.05 and deploy_competitors=celeris_j1xcap only.
func TestJ1QueueFilesCap(t *testing.T) {
	dir := os.Getenv("J1CAP_QUEUE_DIR")
	if dir == "" {
		t.Skip("J1CAP_QUEUE_DIR unset")
	}
	b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+J1CapLabel+".tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := j1capCheckLine(string(b)); err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, " -f sampler_interval=0.05 ") || !strings.Contains(s, " -f deploy_competitors=celeris_j1xcap ") || strings.Count(s, "\n") != 1 {
		t.Fatal("sampler_interval, deploy_competitors or line count")
	}
}

// TestJ1CAPQueueLineShape holds without the file: the plan's own line has the five fixed inputs and 40 cells, each name once.
func TestJ1CAPQueueLineShape(t *testing.T) {
	l := J1CapQueueLine()
	if strings.Count(l, "\n") != 1 || !strings.HasPrefix(l, "J1CTLH2CAParm64-r1\tab/job1cap-20261209\tbenchmark-tier.yml\t-f profile=fast -f target=msr1 -f baseline=false -f competitors=all ") {
		t.Fatalf("line %q", l[:120])
	}
	cells := l[strings.Index(l, "cells=")+6:]
	cells = strings.TrimSpace(cells)
	parts := strings.Split(cells, ",")
	if len(parts) != 40 {
		t.Fatalf("%d cells", len(parts))
	}
	seen := map[string]bool{}
	for _, p := range parts {
		if !strings.HasPrefix(p, "get-json-h2/pj1cp-") || seen[p] {
			t.Fatalf("cell %q", p)
		}
		seen[p] = true
	}
}

// TestJ1QueueFilesCapNegative: the checker rejects a swapped column, a dropped cell, another arm's module, a changed ref, a missing or changed sampler,
// an extra field, and a baseline arm.
func TestJ1QueueFilesCapNegative(t *testing.T) {
	good := J1CapQueueLine()
	if err := j1capCheckLine(good); err != nil {
		t.Fatal(err)
	}
	bads := map[string]string{
		"swapped column": strings.Replace(good, "get-json-h2/pj1cp-001-epoll-l2-xcap", "get-json-h2/pj1cp-001-iouring-l2-xcap", 1),
		"dropped cell":   strings.Replace(good, "get-json-h2/pj1cp-040-iouring-l2-xcap", "", 1),
		"x module":       strings.Replace(good, "celeris_j1xcap", "celeris_j1x", 1),
		"baseline arm":   strings.Replace(good, "deploy_competitors=celeris_j1xcap", "deploy_competitors=celeris_j1base,celeris_j1xcap", 1),
		"changed ref":    strings.Replace(good, J1CapRef, "ab/job1ctl-20261209", 1),
		"no sampler":     strings.Replace(good, " -f sampler_interval=0.05", "", 1),
		"sampler 1":      strings.Replace(good, "sampler_interval=0.05", "sampler_interval=1", 1),
		"extra field":    strings.Replace(good, "-f publish=false", "-f publish=false -f arch_exclusive=heavy", 1),
		"publish true":   strings.Replace(good, "publish=false", "publish=true", 1),
		"column renamed": strings.Replace(good, "pj1cp-002-iouring-l2-xcap", "pj1cp-002-iouring-l2-x", 1),
	}
	for name, line := range bads {
		if line == good {
			t.Fatalf("%s: the mutation changed nothing", name)
		}
		if err := j1capCheckLine(line); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
}
