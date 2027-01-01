package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/goceleris/probatorium/scenarios"
	"github.com/goceleris/probatorium/servers"
)

// TestCtlColumnsKeepTheirOwnFrameworkVersion: serverMetaFromRegistry stamps the runner's pinned celeris version only on
// a Framework "celeris" column WITHOUT a registry version. The f columns of the CTL control set
// (servers/ctl_columns.go, throwaway branch) run servers/celeris_fixa and keep CtlFixaVersion; the candidate
// columns and the busy-poll columns still take the runner's pin (empty here: the root module does not require celeris).
func TestCtlColumnsKeepTheirOwnFrameworkVersion(t *testing.T) {
	meta := serverMetaFromRegistry("amd64")
	want := modRequireVersion("github.com/goceleris/celeris")
	nf := 0
	for _, n := range servers.CtlColumnNames() {
		m, ok := meta[n]
		if !ok {
			t.Fatalf("%s: no meta", n)
		}
		switch servers.Registry[n].FrameworkVersion {
		case servers.CtlFixaVersion:
			nf++
			if m.Framework != "celeris" || m.FrameworkVersion != servers.CtlFixaVersion {
				t.Errorf("%s: meta %+v, want framework celeris and framework_version %s", n, m, servers.CtlFixaVersion)
			}
		case servers.BaselineCelerisVersion:
			if m.Framework != "celeris-baseline" || m.FrameworkVersion != servers.BaselineCelerisVersion {
				t.Errorf("%s: meta %+v, want the baseline label", n, m)
			}
		default:
			if m.Framework != "celeris" || m.FrameworkVersion != want {
				t.Errorf("%s: meta %+v, want framework celeris and the runner's pin %q", n, m, want)
			}
		}
	}
	if nf != 4 {
		t.Errorf("%d f columns, want 4", nf)
	}
	for _, n := range []string{"celeris-adaptive-h1-async", "celeris-adaptive-h1-async-vmain", "celeris-iouring-h1-async", "celeris-iouring-h1-async-vmain"} {
		if m := meta[n]; m.Framework != "celeris" || m.FrameworkVersion != want {
			t.Errorf("%s: meta %+v, want framework celeris and the runner's pin %q", n, m, want)
		}
	}
}

// The CTL mixed-state cells (one per column: a fresh server start each) and the busy-poll cells are scheduled
// exactly: each named cell is exactly one cell on its column. The lists are the ones of mk-ctl-queues.py.
func TestCtlCellsScheduleExactly(t *testing.T) {
	t.Setenv(servers.BaselineEnvVar, "")
	var cells []string
	for _, slot := range servers.CtlMixedSlots {
		cells = append(cells, "z-sse-beside-gets/celeris-adaptive-h1-async-ctlo-"+slot, "z-sse-beside-gets-256/celeris-adaptive-h1-async-ctll-"+slot)
	}
	for _, c := range []string{"celeris-epoll-h1-async", "celeris-epoll-h1-async-vmain", "celeris-epoll-h1-async-v1511-b1", "celeris-epoll-h1-async-v1511-b2"} {
		cells = append(cells, "z-sse-beside-gets-256/"+c)
	}
	sfx := []string{"", "-bp-a", "-v1511-b1", "-v1511-b2", "-vbp-b", "-vmain"}
	for _, e := range []string{"iouring-h1-async", "epoll-h1-async"} {
		rows := []string{"get-simple", "sw-short", "sw-mw4-echo", "churn-close", "ws-echo", "get-simple-512c"}
		if e == "epoll-h1-async" {
			rows = append(rows, "curve-post-4k-32c")
		}
		for _, r := range rows {
			for _, s := range sfx {
				cells = append(cells, r+"/celeris-"+e+s)
			}
		}
	}
	if len(cells) != 12+4+78 {
		t.Fatalf("%d cells listed, want 94", len(cells))
	}
	for _, c := range cells {
		if got := scheduledCells(t, c); !slices.Equal(got, []string{c}) {
			t.Errorf("%s: schedules %v, want exactly itself", c, got)
		}
	}
}

// The companion of z-sse-beside-gets-256 runs with 256 connections and one worker per connection; the original's
// stays at 64.
func TestBuildCompanionConfig256(t *testing.T) {
	cfg := Config{Duration: 45 * time.Second, Warmup: 10 * time.Second}
	for _, tc := range []struct {
		row  string
		want int
	}{{"z-sse-beside-gets", 64}, {"z-sse-beside-gets-256", 256}} {
		var cs scenarios.Companion
		for _, s := range scenarios.Registry() {
			if s.Name() == tc.row {
				cs = s.(scenarios.Companion)
			}
		}
		if cs == nil {
			t.Fatalf("%s is not registered", tc.row)
		}
		c := buildCompanionConfig(cs, "http://10.0.0.2:8080", cfg)
		if c.URL != "http://10.0.0.2:8080/" || c.Method != "GET" || c.Mode != "" || c.Connections != tc.want || c.Workers != tc.want {
			t.Errorf("%s: companion = %s %s mode %q connections/workers %d/%d, want GET / plain HTTP %d/%d", tc.row, c.Method, c.URL, c.Mode, c.Connections, c.Workers, tc.want, tc.want)
		}
		if err := c.Validate(); err != nil {
			t.Errorf("%s: loadgen rejects the companion config: %v", tc.row, err)
		}
	}
}

// TestCtlQueuesScheduleExactly reads the queue files of mk-ctl-queues.py (CTL_QUEUES_DIR=<the queues folder>; skipped when
// unset, the queues live outside the repo) and checks that every cell of every item is a real registered row on a
// real registered column and schedules exactly itself, with no duplicate cell in an item and the fixed item shape.
func TestCtlQueuesScheduleExactly(t *testing.T) {
	dir := os.Getenv("CTL_QUEUES_DIR")
	if dir == "" {
		t.Skip("CTL_QUEUES_DIR is not set")
	}
	t.Setenv(servers.BaselineEnvVar, "")
	files, err := filepath.Glob(filepath.Join(dir, "V160F-CTL*.tsv"))
	if err != nil || len(files) != 5 {
		t.Fatalf("queue files %v (err %v), want 5", files, err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
		if len(lines) != 1 {
			t.Errorf("%s: %d items, want 1", f, len(lines))
			continue
		}
		fields := strings.Split(lines[0], "\t")
		if len(fields) != 4 || fields[1] != "ab/ctl-20261231" || fields[2] != "benchmark-tier.yml" {
			t.Errorf("%s: item shape %q", f, fields)
			continue
		}
		for _, want := range []string{"-f profile=fast ", "-f target=msa2-server ", "-f baseline=false ", "-f competitors=all ", "-f deploy_competitors=celeris,celeris_v1511,celeris_fixa ", "-f publish=false "} {
			if !strings.Contains(fields[3], want) {
				t.Errorf("%s: dispatch fields lack %q", f, want)
			}
		}
		_, cellsArg, ok := strings.Cut(fields[3], "-f cells=")
		if !ok {
			t.Errorf("%s: no cells field", f)
			continue
		}
		cells := strings.Split(cellsArg, ",")
		seen := map[string]bool{}
		for _, c := range cells {
			if seen[c] {
				t.Errorf("%s: duplicate cell %s", f, c)
			}
			seen[c] = true
			if got := scheduledCells(t, c); !slices.Equal(got, []string{c}) {
				t.Errorf("%s: %s schedules %v, want exactly itself", f, c, got)
			}
		}
		// The real run starts the runner ONCE PER COLUMN (ansible, -server-name <column>): filterCells keeps the scenarios
		// whose "<scenario>/<column>" id matches, so the whole cells field must give each column exactly its own rows
		// (filterCells on a multi-column registry is a scenario-set x server-set product and is not what runs).
		wantRows := map[string][]string{}
		for _, c := range cells {
			row, col, _ := strings.Cut(c, "/")
			wantRows[col] = append(wantRows[col], row)
		}
		for col, rows := range wantRows {
			scs, _, err := filterCells(scenarios.Registry(), []servers.Adapter{{Name: col, Category: "remote"}}, cellsArg)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, sc := range scs {
				got = append(got, sc.Name())
			}
			slices.Sort(got)
			slices.Sort(rows)
			if !slices.Equal(got, rows) {
				t.Errorf("%s: column %s runs %v, want %v", f, col, got, rows)
			}
		}
	}
}
