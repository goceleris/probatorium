// Y1517 lane (celeris #1517, declaration DECLARATION-1517-20261211.md); throwaway branch ab/y1517-*, not for merge.
// This file states the plan a second time, by hand: y17_arms.go and the queue files are generated, and these tests hold both to it.

package servers

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const y17GoVersion = "1.27.5"

type y17Config struct {
	windows int
	churn   int
	rows    []string // the runner's own (alphabetical) order inside a column
}

var y17Plan = map[string][]string{"M": {"mix"}, "F": {"idle", "churn64", "churn256", "churn512", "lad"}, "L": {"large"}}

var y17Configs = map[string]y17Config{
	"mix":      {3, 0, []string{"ws-echo", "ymix-ws-echo+driver-pg-read", "ymix-ws-echo+get-simple"}},
	"idle":     {3, 0, []string{"ws-echo", "ws-echo-32"}},
	"churn64":  {3, 64, []string{"ws-echo", "ws-echo-32"}},
	"churn256": {3, 256, []string{"ws-echo", "ws-echo-32"}},
	"churn512": {5, 512, []string{"ws-echo", "ws-echo-32"}},
	"lad":      {3, 0, []string{"ws-echo"}},
	"large":    {3, 0, []string{"driver-pg-read", "get-json", "get-simple", "post-4k", "ws-large-echo"}},
}

var y17Targets = map[string]string{"amd64": "msa2-server", "arm64": "msr1"}

// y17CellCounts: cells per queue (per arch): M = 2 engines x 3 windows x 4 arms x 3 rows; F = 2 x (3x4x2 x3 configs + 5x4x2 + 3x4x1); L = 2 x 3 x 4 x 5.
var y17CellCounts = map[string]int{"M": 72, "F": 248, "L": 120}

func y17Cols(queue string) []Y17Col {
	var out []Y17Col
	for _, c := range Y17Cols {
		if c.Queue == queue {
			out = append(out, c)
		}
	}
	return out
}

func y17WantCells(queue string) []string {
	var out []string
	for _, c := range y17Cols(queue) {
		for _, r := range y17Configs[c.Config].rows {
			out = append(out, r+"/"+c.Name)
		}
	}
	return out
}

func TestY17Columns(t *testing.T) {
	total := 0
	for kind := range y17Plan {
		for arch := range y17Targets {
			queue := "Y17" + kind + arch + "-r1"
			cols := y17Cols(queue)
			total += len(cols)
			if got := len(y17WantCells(queue)); got != y17CellCounts[kind] {
				t.Errorf("%s: %d cells, want %d", queue, got, y17CellCounts[kind])
			}
			var names []string
			for _, c := range cols {
				names = append(names, c.Name)
				col, ok := Registry[c.Name]
				if !ok {
					t.Fatalf("column %s not registered", c.Name)
				}
				arm := Y17Arms[c.Arm]
				gb, _ := col.Bin.(GoBinary)
				if gb.ModuleDir != arm.Module || !slices.Equal(gb.BuildTags, arm.Tags) || col.FrameworkVersion != arm.Version {
					t.Errorf("%s: module %q tags %v version %q", c.Name, gb.ModuleDir, gb.BuildTags, col.FrameworkVersion)
				}
				if col.Framework != "celeris-y17-"+c.Arm || col.Engine != c.Engine || col.Baseline || col.Category != "celeris" {
					t.Errorf("%s: framework %q engine %q", c.Name, col.Framework, col.Engine)
				}
				if c.Engine != "epoll-h1-async" && c.Engine != "iouring-h1-async" {
					t.Errorf("%s: engine %q", c.Name, c.Engine)
				}
				// GOMAXPROCS=16 on amd64 except the ladder; no override on arm64 on any row (the declaration).
				wantGMP := 0
				if arch == "amd64" && c.Config != "lad" {
					wantGMP = 16
				}
				if c.GOMAXPROCS != wantGMP || c.Churn != y17Configs[c.Config].churn {
					t.Errorf("%s: GOMAXPROCS %d churn %d", c.Name, c.GOMAXPROCS, c.Churn)
				}
				want := map[string]string{Y17ColumnEnv: c.Name}
				if wantGMP > 0 {
					want["GOMAXPROCS"] = strconv.Itoa(wantGMP)
				}
				if c.Churn > 0 {
					want[Y17ChurnEnv] = strconv.Itoa(c.Churn)
				}
				if len(col.SUTEnv) != len(want) {
					t.Errorf("%s: env %v, want %v", c.Name, col.SUTEnv, want)
				}
				for k, v := range want {
					if col.SUTEnv[k] != v {
						t.Errorf("%s: %s=%q, want %q", c.Name, k, col.SUTEnv[k], v)
					}
				}
				if !col.Capabilities.WS || !col.Capabilities.Drivers || !col.Capabilities.Static {
					t.Errorf("%s: capabilities %+v lack WS / Drivers / Static", c.Name, col.Capabilities)
				}
			}
			if !sort.StringsAreSorted(names) {
				t.Errorf("%s: names are not in run order", queue)
			}
		}
	}
	if total != len(Y17Cols) {
		t.Errorf("%d columns in the six queues, %d in Y17Cols", total, len(Y17Cols))
	}
}

// Every window holds the four arms once, adjacent, and the orders rotate.
func TestY17Windows(t *testing.T) {
	for kind, configs := range y17Plan {
		for arch := range y17Targets {
			queue := "Y17" + kind + arch + "-r1"
			cols := y17Cols(queue)
			i := 0
			for _, engine := range []string{"epoll-h1-async", "iouring-h1-async"} {
				for _, config := range configs {
					orders := map[string]bool{}
					for w := 1; w <= y17Configs[config].windows; w++ {
						if i+4 > len(cols) {
							t.Fatalf("%s: ran out of columns at %s %s window %d", queue, engine, config, w)
						}
						var arms []string
						for _, c := range cols[i : i+4] {
							if c.Engine != engine || c.Config != config || c.Window != w {
								t.Fatalf("%s: column %s is not in %s %s window %d", queue, c.Name, engine, config, w)
							}
							arms = append(arms, c.Arm)
						}
						orders[strings.Join(arms, " ")] = true
						sort.Strings(arms)
						if !slices.Equal(arms, []string{"main", "main2", "off", "on"}) {
							t.Errorf("%s %s %s window %d: arms %v", queue, engine, config, w, arms)
						}
						i += 4
					}
					if len(orders) != y17Configs[config].windows {
						t.Errorf("%s %s %s: only %d distinct orders", queue, engine, config, len(orders))
					}
				}
			}
			if i != len(cols) {
				t.Errorf("%s: %d columns beyond the plan", queue, len(cols)-i)
			}
		}
	}
}

func y17Files(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		out[rel] = b
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// main = main2 and off = on, byte for byte; all four modules declare go 1.27.5 and log the toolchain and the tags.
func TestY17Modules(t *testing.T) {
	for _, pair := range [][2]string{{"celeris_y17ma", "celeris_y17mb"}, {"celeris_y17of", "celeris_y17on"}} {
		a, b := y17Files(t, pair[0]), y17Files(t, pair[1])
		if len(a) != len(b) || len(a) == 0 {
			t.Fatalf("%v: %d and %d files", pair, len(a), len(b))
		}
		for name, body := range a {
			if !bytes.Equal(body, b[name]) {
				t.Errorf("%v: %s differs", pair, name)
			}
		}
	}
	for arm, a := range Y17Arms {
		dir := strings.TrimPrefix(a.Module, "servers/")
		mod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(mod), "\ngo "+y17GoVersion+"\n") || strings.Contains(string(mod), "\ntoolchain ") {
			t.Errorf("%s: go.mod does not say exactly go %s", arm, y17GoVersion)
		}
		if !strings.Contains(string(mod), "github.com/goceleris/celeris "+a.Version+"\n") {
			t.Errorf("%s: go.mod does not pin %s", arm, a.Version)
		}
		bi, err := os.ReadFile(filepath.Join(dir, "buildinfo.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`"celeris: built with %s %s/%s", runtime.Version()`, `"celeris: build -tags=%s"`} {
			if !strings.Contains(string(bi), want) {
				t.Errorf("%s: buildinfo.go lacks %s", arm, want)
			}
		}
		tags, err := ModuleBuildTags(dir)
		if err != nil || !slices.Equal(tags, a.Tags) {
			t.Errorf("%s: ModuleBuildTags(%s) = %v, %v, want %v", arm, dir, tags, err, a.Tags)
		}
	}
	if Y17Arms["main"].Version != Y17Arms["main2"].Version || Y17Arms["off"].Version != Y17Arms["on"].Version || Y17Arms["main"].Version == Y17Arms["on"].Version {
		t.Error("pins: main = main2, off = on, main != on")
	}
}

// The conductor builds every binary (mage Deploy cross-compiles there) with the toolchain setup-go installs.
func TestY17WorkflowGoVersion(t *testing.T) {
	b, err := os.ReadFile("../.github/workflows/benchmark-tier.yml")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), "go-version:"); n != 1 || !strings.Contains(string(b), `go-version: "`+y17GoVersion+`"`) {
		t.Errorf("benchmark-tier.yml: %d go-version lines, want the one %q", n, y17GoVersion)
	}
}

func y17CheckQueue(dir, queue, kind, arch string) error {
	b, err := os.ReadFile(filepath.Join(dir, "PAIRED-queue-"+queue+".tsv"))
	if err != nil {
		return err
	}
	line := strings.TrimSuffix(string(b), "\n")
	f := strings.Split(line, "\t")
	if strings.Contains(line, "\n") || len(f) != 4 || f[0] != queue || f[1] != "ab/y1517-20261211" || f[2] != "benchmark-tier.yml" {
		return fmt.Errorf("%s: not one line of label, ref, workflow, args", queue)
	}
	prefix := "-f profile=fast -f target=" + y17Targets[arch] + " -f baseline=false -f competitors=all -f deploy_competitors=celeris_y17ma,celeris_y17mb,celeris_y17of,celeris_y17on -f publish=false -f cells="
	cells, ok := strings.CutPrefix(f[3], prefix)
	if !ok {
		return fmt.Errorf("%s: args do not start with %q", queue, prefix)
	}
	got, want := strings.Split(cells, ","), y17WantCells(queue)
	if len(got) != len(want) || len(want) != y17CellCounts[kind] {
		return fmt.Errorf("%s: %d cells, want %d", queue, len(got), y17CellCounts[kind])
	}
	for i := range want {
		if got[i] != want[i] {
			return fmt.Errorf("%s: cell %d is %q, want %q", queue, i, got[i], want[i])
		}
	}
	return nil
}

// TestY17QueueFiles: the queue files named by Y17_QUEUE_DIR hold exactly the planned cells. Y17_QUEUES (comma list of tags) restricts it; default all six.
func TestY17QueueFiles(t *testing.T) {
	dir := os.Getenv("Y17_QUEUE_DIR")
	if dir == "" {
		t.Skip("Y17_QUEUE_DIR unset")
	}
	only := os.Getenv("Y17_QUEUES")
	n := 0
	for kind := range y17Plan {
		for arch := range y17Targets {
			queue := "Y17" + kind + arch + "-r1"
			if only != "" && !slices.Contains(strings.Split(only, ","), queue) {
				continue
			}
			n++
			if err := y17CheckQueue(dir, queue, kind, arch); err != nil {
				t.Error(err)
			}
		}
	}
	if n == 0 {
		t.Fatalf("Y17_QUEUES=%q matches no queue", only)
	}
	t.Logf("%d queue files checked", n)
}
