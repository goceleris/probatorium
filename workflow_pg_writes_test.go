package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/goceleris/probatorium/services"
)

// All columns of a bench share one Postgres on a tmpfs and driver-pg-write only
// inserts (probatorium#589). ansible/files/pg_writes.sh gives every column the
// same empty write table and fails a column whose tmpfs use passes 80%. These
// tests run the script against a stub docker and a stub stat, and pin where the
// playbook calls it.

const pgStubDocker = `#!/bin/bash
echo "docker $*" >> "$PGSTUB/calls"
case "$1" in
inspect) echo 4242 ;;
logs) echo "LOG:  database system is ready to accept connections" ;;
exec)
	case "$*" in
	*TRUNCATE*) [ -e "$PGSTUB/truncate-fails" ] && { echo 'ERROR:  canceling statement due to "lock timeout"'; exit 1; }; echo "TRUNCATE TABLE" ;;
	*"count(*)"*) cat "$PGSTUB/count" 2>/dev/null || echo 0 ;;
	*last_value*) echo 1750000 ;;
	esac ;;
esac
`

// The tmpfs of the stub has 1000 blocks; $PGSTUB/free holds the free ones.
const pgStubStat = `#!/bin/bash
[ -e "$PGSTUB/free" ] || exit 1
echo "1000 $(cat "$PGSTUB/free") 4096"
`

type pgStub struct {
	t         *testing.T
	stub, dir string
	env       []string
}

func newPGStub(t *testing.T, env ...string) *pgStub {
	t.Helper()
	s := &pgStub{t: t, stub: t.TempDir(), dir: t.TempDir()}
	for name, body := range map[string]string{"docker": pgStubDocker, "stat": pgStubStat} {
		if err := os.WriteFile(filepath.Join(s.stub, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s.env = append(os.Environ(), "PGSTUB="+s.stub, "PATH="+s.stub+string(os.PathListSeparator)+os.Getenv("PATH"), "PG_SAMPLE_SECONDS=1")
	s.env = append(s.env, env...)
	return s
}

func (s *pgStub) set(name, value string) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.stub, name), []byte(value+"\n"), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

// used sets the use of the stub tmpfs in tenths of a percent (800 = 80.0%).
func (s *pgStub) used(permille int) { s.set("free", strconv.Itoa(1000-permille)) }

func (s *pgStub) run(args ...string) (string, error) {
	cmd := exec.Command("bash", append([]string{filepath.Join("ansible", "files", "pg_writes.sh")}, args...)...)
	cmd.Env = s.env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// sampler runs the watcher for 0 seconds: it registers itself and exits.
func (s *pgStub) sampler() {
	s.t.Helper()
	if out, err := s.run("watch", s.dir, "0"); err != nil {
		s.t.Fatalf("watch: %v\n%s", err, out)
	}
}

func (s *pgStub) record() map[string]any {
	s.t.Helper()
	data, err := os.ReadFile(filepath.Join(s.dir, "pg-tmpfs-guard.json"))
	if err != nil {
		s.t.Fatalf("read guard record: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		s.t.Fatalf("guard record is not JSON: %v\n%s", err, data)
	}
	return m
}

func (s *pgStub) column(duringPermille int) map[string]any {
	s.t.Helper()
	s.used(20)
	if out, err := s.run("reset", s.dir); err != nil {
		s.t.Fatalf("reset: %v\n%s", err, out)
	}
	s.sampler()
	s.used(duringPermille)
	if out, err := s.run("verdict", s.dir); err != nil {
		s.t.Fatalf("verdict: %v\n%s", err, out)
	}
	return s.record()
}

func TestPGWritesResetEmptiesTheTable(t *testing.T) {
	s := newPGStub(t)
	s.used(20)
	out, err := s.run("reset", s.dir)
	if err != nil {
		t.Fatalf("reset: %v\n%s", err, out)
	}
	calls, err := os.ReadFile(filepath.Join(s.stub, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	last := -1
	for _, q := range services.ResetWritesStatements {
		i := strings.Index(string(calls), q)
		if i <= last {
			t.Fatalf("statement %q not issued in the order of services.ResetWritesStatements:\n%s", q, calls)
		}
		last = i
	}
	if !strings.Contains(out, "bench_writes emptied") || !strings.Contains(out, "2.0%") {
		t.Errorf("reset does not print what the column starts from: %q", out)
	}
	// Until the verdict is written the column counts as failed.
	if r := s.record(); r["tripped"] != true {
		t.Errorf("record after reset alone: tripped = %v, want true", r["tripped"])
	}
}

func TestPGWritesGuardLimit(t *testing.T) {
	for _, tc := range []struct {
		name     string
		permille int
		tripped  bool
	}{
		{"well under", 400, false},
		{"exactly 80%", 800, false},
		{"just past 80%", 801, true},
		{"full", 1000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newPGStub(t).column(tc.permille)
			if r["tripped"] != tc.tripped {
				t.Fatalf("tripped = %v, want %v (record %v)", r["tripped"], tc.tripped, r)
			}
			if r["peak_used_pct"] != float64(tc.permille)/10 || r["start_used_pct"] != 2.0 {
				t.Errorf("start/peak = %v/%v, want 2/%v", r["start_used_pct"], r["peak_used_pct"], float64(tc.permille)/10)
			}
			if r["rows_inserted"] != 1750000.0 || r["rows_after_reset"] != 0.0 {
				t.Errorf("rows: after reset %v, inserted %v", r["rows_after_reset"], r["rows_inserted"])
			}
			first, _ := r["first_over_limit_unix"].(float64)
			under, _ := r["last_under_limit_unix"].(float64)
			if (first > 0) != tc.tripped || (under > 0) != tc.tripped || under > first {
				t.Errorf("first over %v / last under %v with tripped = %v", first, under, tc.tripped)
			}
			if tc.tripped && !strings.Contains(r["reason"].(string), "past the 80% limit") {
				t.Errorf("reason does not name the limit: %q", r["reason"])
			}
		})
	}
}

// A Postgres that runs out of space comes back with its unlogged table empty,
// so the use at the end of the column says nothing: the sampler's peak counts.
func TestPGWritesGuardSeesAPeakDuringTheColumn(t *testing.T) {
	s := newPGStub(t)
	s.used(20)
	if out, err := s.run("reset", s.dir); err != nil {
		t.Fatalf("reset: %v\n%s", err, out)
	}
	s.used(950)
	if out, err := s.run("watch", s.dir, "1"); err != nil {
		t.Fatalf("watch: %v\n%s", err, out)
	}
	s.used(10)
	out, err := s.run("verdict", s.dir)
	if err != nil {
		t.Fatalf("verdict: %v\n%s", err, out)
	}
	if r := s.record(); r["tripped"] != true || r["peak_used_pct"] != 95.0 {
		t.Fatalf("a peak seen only by the sampler did not trip the guard: %v", r)
	}
	if !strings.Contains(out, "pg-tmpfs-guard FAILED") {
		t.Errorf("verdict output does not say FAILED: %q", out)
	}
}

func TestPGWritesGuardFailsAColumnItCannotVouchFor(t *testing.T) {
	check := func(t *testing.T, s *pgStub, wantReason string) {
		t.Helper()
		if out, err := s.run("verdict", s.dir); err != nil {
			t.Fatalf("verdict: %v\n%s", err, out)
		}
		r := s.record()
		if r["tripped"] != true || !strings.Contains(r["reason"].(string), wantReason) {
			t.Fatalf("want tripped with %q, got %v", wantReason, r)
		}
		if r["first_over_limit_unix"] != 0.0 {
			t.Errorf("a whole-column failure must not carry a trip time: %v", r["first_over_limit_unix"])
		}
	}
	t.Run("TRUNCATE failed", func(t *testing.T) {
		s := newPGStub(t)
		s.used(20)
		s.set("truncate-fails", "")
		if out, err := s.run("reset", s.dir); err == nil {
			t.Fatalf("reset reported success on a failed TRUNCATE: %s", out)
		}
		check(t, s, "was not emptied")
	})
	t.Run("rows left", func(t *testing.T) {
		s := newPGStub(t)
		s.used(20)
		s.set("count", "12")
		if _, err := s.run("reset", s.dir); err == nil {
			t.Fatal("reset reported success with rows left in the table")
		}
		check(t, s, "holds 12 rows")
	})
	t.Run("use never read", func(t *testing.T) {
		s := newPGStub(t) // no free file: stat fails
		if out, err := s.run("reset", s.dir); err != nil {
			t.Fatalf("reset: %v\n%s", err, out)
		}
		s.sampler()
		check(t, s, "never read")
	})
	t.Run("sampler never ran", func(t *testing.T) {
		s := newPGStub(t)
		s.used(20)
		if out, err := s.run("reset", s.dir); err != nil {
			t.Fatalf("reset: %v\n%s", err, out)
		}
		check(t, s, "sampler did not run")
	})
}

// bench_db_ephemeral=false keeps the data on disk: nothing to guard.
func TestPGWritesGuardOffWithoutTmpfs(t *testing.T) {
	r := newPGStub(t, "PG_EPHEMERAL=false").column(990)
	if r["tripped"] != false || r["ephemeral"] != false {
		t.Fatalf("durable mode: %v", r)
	}
}

// The playbook empties the table after the previous column's server is gone and
// before this column's server starts, samples while the runner loads it, and
// writes the verdict before the column is torn down.
func TestBenchCellCallsThePGFixtureScript(t *testing.T) {
	read := func(p ...string) string {
		b, err := os.ReadFile(filepath.Join(p...))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	cell := read("ansible", "tasks", "run_bench_cell.yml")
	order := []string{
		"| stop any prior server + wait for bench port free",
		"pg_writes.sh reset {{ cell_dir }}",
		"| start competitor server in background",
		"pg_writes.sh watch {{ cell_dir }} {{ cell_guard_seconds }}",
		"| run runner against bench target",
		"pg_writes.sh verdict {{ cell_dir }}",
		"| stop server\"",
	}
	last := -1
	for _, marker := range order {
		i := strings.Index(cell, marker)
		if i < 0 || i <= last {
			t.Fatalf("run_bench_cell.yml: %q missing or out of order", marker)
		}
		last = i
	}
	tasks := strings.Split(cell, "\n- name: ")
	for _, call := range []string{"pg_writes.sh reset", "pg_writes.sh watch", "pg_writes.sh verdict"} {
		var task string
		for _, tk := range tasks {
			if strings.Contains(tk, call+" {{") {
				task = tk
			}
		}
		for _, want := range []string{"become: true", "failed_when: false", "- inventory_hostname == bench_target", "- bench_needs_dbservices | default(false) | bool"} {
			if !strings.Contains(task, want) {
				t.Errorf("the %q task lacks %q", call, want)
			}
		}
		// Emptying is the same for every column: no condition on which one.
		if call == "pg_writes.sh reset" && (strings.Contains(task, "cell_bound") || strings.Contains(task[strings.Index(task, "\n  when:"):], "cell.1")) {
			t.Errorf("the reset must run for every column:\n%s", task)
		}
	}
	bench := read("ansible", "bench.yml")
	if !strings.Contains(bench, `dest: "{{ bench_root }}/pg_writes.sh"`) {
		t.Error("bench.yml does not stage pg_writes.sh on the bench target")
	}
}
