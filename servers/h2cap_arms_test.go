package servers

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// h2capCheckLine: the queue line must be byte-identical to want; the error says what differs first.
func h2capCheckLine(line, want string) error {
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

func TestH2CAPOrder(t *testing.T) {
	o := H2CapOrder
	want := map[string]int{"C": 20, "T": 14, "P": 10}
	for a, n := range want {
		if got := strings.Count(o, a); got != n {
			t.Errorf("%s: %d columns, want %d", a, got, n)
		}
	}
	if len(o) != 44 || strings.Contains(o, "TT") || strings.Contains(o, "PP") || strings.Contains(o, "CCC") {
		t.Fatalf("order %s breaks a rule", o)
	}
	// spread evenly: after any number of columns each arm is within one of its share
	for a, n := range want {
		for i := 1; i <= len(o); i++ {
			d := float64(strings.Count(o[:i], a)) - float64(n*i)/float64(len(o))
			if d > 1 || d < -1 {
				t.Errorf("%s is %.2f off its share after %d columns", a, d, i)
			}
		}
	}
	if H2CapSmokeOrder != "CTC" {
		t.Error("the smoke is capture, twin, capture")
	}
}

func TestH2CAPColumns(t *testing.T) {
	for _, run := range []struct {
		prefix string
		plan   []H2CapCol
		n      int
	}{{"ph2c-", H2CapPlan(), 44}, {"ph2cs-", H2CapSmokePlan(), 3}} {
		var names []string
		captures := 0
		for _, c := range run.plan {
			names = append(names, c.Name)
			r, ok := Registry[c.Name]
			if !ok {
				t.Fatalf("%s not registered", c.Name)
			}
			gb := r.Bin.(GoBinary)
			if !strings.HasPrefix(c.Name, run.prefix) || !strings.HasSuffix(c.Name, "-epoll-l2-"+c.Arm) || gb.ModuleDir != "servers/celeris_j1xpc" ||
				len(gb.BuildTags) != 0 || r.FrameworkVersion != j1PinX || !strings.HasPrefix(r.Engine, "epoll-") || r.Engine != Registry[H2CapBase].Engine {
				t.Fatalf("%s: %+v %+v", c.Name, r, gb)
			}
			want := map[string]string{SFColumnEnv: c.Name, J1IRQEnv: "1", "GODEBUG": "gctrace=1"}
			switch c.Arm {
			case H2CapC:
				captures++
				want["PROBATORIUM_STALLCAP"] = "1"
				want["PROBATORIUM_STALLCAP_FR_MB"] = H2CapFRMB
				if captures <= 2 {
					want["PROBATORIUM_STALLCAP_CONTROL_TRACE"] = "1"
				}
			case H2CapP:
				want["GODEBUG"] = "asyncpreemptoff=1,gctrace=1"
			case H2CapT:
			default:
				t.Fatalf("%s: arm %q", c.Name, c.Arm)
			}
			// unmasked, GOMAXPROCS unset, Workers unset: nothing else
			if !maps.Equal(r.SUTEnv, want) {
				t.Fatalf("%s: env %v, want %v", c.Name, r.SUTEnv, want)
			}
		}
		if !sort.StringsAreSorted(names) || len(names) != run.n {
			t.Fatalf("%s: %d columns, sorted %v", run.prefix, len(names), sort.StringsAreSorted(names))
		}
	}
}

// TestH2CAPModule: celeris_j1xpc is celeris_j1x plus the stallcap files and nothing else: every file of j1x byte-identical except
// server.go (so go.mod and go.sum are: the SAME celeris pin), every extra file is a stallcap file, and server.go equals j1x's once
// the lines that name stallcap are removed and reg.GET / reg.POST read srv.GET / srv.POST.
func TestH2CAPModule(t *testing.T) {
	x, c := "celeris_j1x", H2CapModule
	mod, err := os.ReadFile(filepath.Join(c, "go.mod"))
	if err != nil || !strings.Contains(string(mod), "github.com/goceleris/celeris "+j1PinX) || !strings.Contains(string(mod), "\ngo 1.27.4\n") {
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
		b, err := os.ReadFile(filepath.Join(c, rel))
		if err != nil {
			t.Errorf("%s missing from %s", rel, c)
			return nil
		}
		if rel != "server.go" && !bytes.Equal(a, b) {
			t.Errorf("%s differs between %s and %s", rel, x, c)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var extra []string
	_ = filepath.WalkDir(c, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(c, p)
			if !seen[rel] {
				extra = append(extra, rel)
			}
		}
		return nil
	})
	sort.Strings(extra)
	want := []string{"stallcap_detect.go", "stallcap_detect_test.go", "stallcap_fold.go", "stallcap_fold_test.go", "stallcap_helper.go",
		"stallcap_helper_linux.go", "stallcap_kmap.go", "stallcap_kmap_test.go", "stallcap_main.go", "stallcap_os_linux.go", "stallcap_os_other.go", "stallcap_page.go", "stallcap_page_test.go", "stallcap_sut.go"}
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
			if strings.TrimSpace(ln) == "" || strings.Contains(strings.ToLower(ln), "stallcap") {
				continue
			}
			out = append(out, ln)
		}
		return strings.Join(out, "\n")
	}
	if strip(filepath.Join(x, "server.go"), false) != strip(filepath.Join(c, "server.go"), true) {
		t.Error("server.go differs from celeris_j1x beyond the stallcap lines")
	}
}

// TestH2CAPQueueFiles parses the two queue TSVs (H2CAP_QUEUE_DIR; skipped when unset): byte-identical to the plan's own lines.
func TestH2CAPQueueFiles(t *testing.T) {
	dir := os.Getenv("H2CAP_QUEUE_DIR")
	if dir == "" {
		t.Skip("H2CAP_QUEUE_DIR unset")
	}
	for label, want := range map[string]string{H2CapLabel: H2CapQueueLine(), H2CapSmokeLabel: H2CapSmokeQueueLine()} {
		b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+label+".tsv"))
		if err != nil {
			t.Fatal(err)
		}
		if err := h2capCheckLine(string(b), want); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
	}
}

func TestH2CAPQueueLineShape(t *testing.T) {
	for _, q := range []struct {
		line, label, prefix string
		n                   int
	}{{H2CapQueueLine(), "H2CAParm64-r1", "get-json-h2/ph2c-", 44}, {H2CapSmokeQueueLine(), "H2CAPsmoke", "get-json-h2/ph2cs-", 3}} {
		l := q.line
		if strings.Count(l, "\n") != 1 || strings.Count(l, "\t") != 3 || !strings.HasPrefix(l, q.label+"\tab/h2cap-20261211\tbenchmark-tier.yml\t-f profile=fast -f target=msr1 -f baseline=false -f competitors=all -f deploy_competitors=celeris_j1xpc -f publish=false -f sampler_interval=0.05 -f cells=") {
			t.Fatalf("line %q", l)
		}
		parts := strings.Split(strings.TrimSpace(l[strings.Index(l, "cells=")+6:]), ",")
		if len(parts) != q.n {
			t.Fatalf("%s: %d cells", q.label, len(parts))
		}
		seen := map[string]bool{}
		for _, p := range parts {
			if !strings.HasPrefix(p, q.prefix) || seen[p] {
				t.Fatalf("cell %q", p)
			}
			seen[p] = true
		}
	}
}

// TestH2CAPQueueFilesNegative: the checker rejects wrong lines.
func TestH2CAPQueueFilesNegative(t *testing.T) {
	good := H2CapQueueLine()
	if err := h2capCheckLine(good, good); err != nil {
		t.Fatal(err)
	}
	first := "get-json-h2/ph2c-001-epoll-l2-xpc"
	bads := map[string]string{
		"capture column made a twin": strings.Replace(good, first, "get-json-h2/ph2c-001-epoll-l2-xpt", 1),
		"dropped cell":               strings.Replace(good, ","+"get-json-h2/ph2c-002-epoll-l2-xpt", "", 1),
		"x module":                   strings.Replace(good, "celeris_j1xpc", "celeris_j1x", 1),
		"changed ref":                strings.Replace(good, H2CapRef, "ab/job1cap-20261209", 1),
		"other target":               strings.Replace(good, "target=msr1", "target=msa2-server", 1),
		"no sampler":                 strings.Replace(good, " -f sampler_interval=0.05", "", 1),
		"sampler 1":                  strings.Replace(good, "sampler_interval=0.05", "sampler_interval=1", 1),
		"extra field":                strings.Replace(good, "-f publish=false", "-f publish=false -f arch_exclusive=heavy", 1),
		"publish true":               strings.Replace(good, "publish=false", "publish=true", 1),
		"sut_env":                    strings.Replace(good, "-f publish=false", "-f publish=false -f sut_env=GODEBUG=asyncpreemptoff=1", 1),
		"other workflow":             strings.Replace(good, "benchmark-tier.yml", "celeris-stress.yml", 1),
		"smoke line":                 H2CapSmokeQueueLine(),
	}
	for name, line := range bads {
		if line == good {
			t.Fatalf("%s: the mutation changed nothing", name)
		}
		if err := h2capCheckLine(line, good); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
}
