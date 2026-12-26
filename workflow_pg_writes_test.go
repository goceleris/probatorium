package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/goceleris/probatorium/services"
)

// All columns of a bench share one Postgres on a tmpfs and driver-pg-write only
// inserts (probatorium#589). ansible/files/pg_writes.sh gives every column the
// same empty write table, fails a column whose tmpfs use passes 80% and one
// during which MemAvailable of the host falls under 8 GiB. These tests run the
// script against a stub docker, a stub stat and a stub meminfo, and pin where
// the playbook calls it.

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
	s.env = append(os.Environ(), "PGSTUB="+s.stub, "PATH="+s.stub+string(os.PathListSeparator)+os.Getenv("PATH"), "PG_SAMPLE_SECONDS=1",
		"PG_PROC_ROOT="+s.stub)
	s.env = append(s.env, env...)
	s.mem(32 * gibKB)
	return s
}

// gibKB is one GiB in the kB of /proc/meminfo.
const gibKB = 1 << 20

// mem sets MemAvailable of the stub host.
func (s *pgStub) mem(kb int) {
	s.set("meminfo", "MemTotal:       62416708 kB\nMemFree:         1000000 kB\nMemAvailable:   "+strconv.Itoa(kb)+" kB")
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
		if r := s.record(); r["mem_tripped"] != true || !strings.Contains(r["mem_reason"].(string), "sampler did not run") {
			t.Errorf("memory was not watched either: %v", r)
		}
	})
}

// bench_db_ephemeral=false keeps the data on disk: there is no tmpfs to guard.
// The memory guard does not depend on it.
func TestPGWritesGuardOffWithoutTmpfs(t *testing.T) {
	r := newPGStub(t, "PG_EPHEMERAL=false").column(990)
	if r["tripped"] != false || r["ephemeral"] != false || r["mem_tripped"] != false {
		t.Fatalf("durable mode: %v", r)
	}
	s := newPGStub(t, "PG_EPHEMERAL=false")
	s.used(20)
	if out, err := s.run("reset", s.dir); err != nil {
		t.Fatalf("reset: %v\n%s", err, out)
	}
	s.sampler()
	s.mem(2 * gibKB)
	if out, err := s.run("verdict", s.dir); err != nil {
		t.Fatalf("verdict: %v\n%s", err, out)
	}
	if r := s.record(); r["mem_tripped"] != true {
		t.Fatalf("durable mode, 2 GiB available: %v", r)
	}
}

func TestPGWritesMemoryFloor(t *testing.T) {
	for _, tc := range []struct {
		name    string
		kb      int
		tripped bool
	}{
		{"plenty", 20 * gibKB, false},
		{"exactly 8 GiB", 8 * gibKB, false},
		{"1 kB under 8 GiB", 8*gibKB - 1, true},
		{"2 GiB", 2 * gibKB, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newPGStub(t)
			s.used(20)
			if out, err := s.run("reset", s.dir); err != nil {
				t.Fatalf("reset: %v\n%s", err, out)
			}
			s.sampler()
			s.used(300)
			s.mem(tc.kb)
			out, err := s.run("verdict", s.dir)
			if err != nil {
				t.Fatalf("verdict: %v\n%s", err, out)
			}
			r := s.record()
			if r["mem_tripped"] != tc.tripped || r["tripped"] != false {
				t.Fatalf("mem_tripped = %v (want %v), tmpfs tripped = %v (want false): %v", r["mem_tripped"], tc.tripped, r["tripped"], r)
			}
			if r["mem_min_available_bytes"] != float64(tc.kb)*1024 || r["mem_floor_bytes"] != float64(8<<30) {
				t.Errorf("minimum %v, floor %v", r["mem_min_available_bytes"], r["mem_floor_bytes"])
			}
			// 300 of 1000 blocks of 4096 bytes were in use at the minimum.
			if tc.kb < 32*gibKB && r["tmpfs_used_at_mem_min_bytes"] != float64(300*4096) {
				t.Errorf("tmpfs use at the minimum = %v", r["tmpfs_used_at_mem_min_bytes"])
			}
			from, _ := r["mem_low_from_unix"].(float64)
			if (from > 0) != tc.tripped || r["mem_low_to_unix"] != 0.0 {
				t.Errorf("low from %v to %v with mem_tripped = %v (still low at the end)", from, r["mem_low_to_unix"], tc.tripped)
			}
			want := "pg-memavail-guard ok"
			if tc.tripped {
				want = "pg-memavail-guard FAILED"
				if !strings.Contains(r["mem_reason"].(string), "under the 8.0 GiB floor") {
					t.Errorf("reason does not name the floor: %q", r["mem_reason"])
				}
			}
			if !strings.Contains(out, want) {
				t.Errorf("verdict output lacks %q: %q", want, out)
			}
		})
	}
}

// A dip that is over by the end of the column is seen by the sampler, and the
// record says when it began and ended.
func TestPGWritesMemoryGuardSeesADipDuringTheColumn(t *testing.T) {
	s := newPGStub(t)
	s.used(20)
	if out, err := s.run("reset", s.dir); err != nil {
		t.Fatalf("reset: %v\n%s", err, out)
	}
	s.mem(3 * gibKB)
	if out, err := s.run("watch", s.dir, "1"); err != nil {
		t.Fatalf("watch: %v\n%s", err, out)
	}
	s.mem(32 * gibKB)
	if out, err := s.run("verdict", s.dir); err != nil {
		t.Fatalf("verdict: %v\n%s", err, out)
	}
	r := s.record()
	from, _ := r["mem_low_from_unix"].(float64)
	to, _ := r["mem_low_to_unix"].(float64)
	if r["mem_tripped"] != true || r["mem_min_available_bytes"] != float64(3<<30) || from <= 0 || to < from {
		t.Fatalf("dip: %v", r)
	}
}

// Each reading stands on its own: losing one does not lose the other.
func TestPGWritesReadingsAreIndependent(t *testing.T) {
	column := func(t *testing.T, s *pgStub) map[string]any {
		t.Helper()
		if out, err := s.run("reset", s.dir); err != nil {
			t.Fatalf("reset: %v\n%s", err, out)
		}
		s.sampler()
		if out, err := s.run("verdict", s.dir); err != nil {
			t.Fatalf("verdict: %v\n%s", err, out)
		}
		return s.record()
	}
	t.Run("no meminfo", func(t *testing.T) {
		s := newPGStub(t)
		s.used(20)
		if err := os.Remove(filepath.Join(s.stub, "meminfo")); err != nil {
			t.Fatal(err)
		}
		r := column(t, s)
		if r["tripped"] != false || r["mem_tripped"] != true || !strings.Contains(r["mem_reason"].(string), "never read") ||
			r["mem_samples"] != 0.0 || r["mem_unreadable_samples"] != 2.0 || r["samples"] != 2.0 {
			t.Fatalf("%v", r)
		}
	})
	t.Run("no statfs", func(t *testing.T) {
		r := column(t, newPGStub(t)) // no free file: stat fails
		if r["tripped"] != true || r["mem_tripped"] != false || r["samples"] != 0.0 ||
			r["tmpfs_unreadable_samples"] != 2.0 || r["mem_samples"] != 2.0 {
			t.Fatalf("%v", r)
		}
	})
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
	// 4g did not hold one column's rows (probatorium#589).
	if !strings.Contains(bench, "--tmpfs /var/lib/postgresql/data:rw,size=16g -e PGDATA=/var/lib/postgresql/data/pgdata") {
		t.Error("bench.yml: the bench Postgres data tmpfs is not 16g")
	}
}

// A reading that could not be taken may have been the one over the limit: a
// column with ANY unreadable reading fails, as a whole, never passes silently.
func TestPGWritesPartlyUnreadableReadingsTrip(t *testing.T) {
	// column: reset and one sampler pass with everything readable, then `break`
	// takes one reading away for the verdict's final sample.
	column := func(t *testing.T, s *pgStub, breakIt func()) map[string]any {
		t.Helper()
		s.used(20)
		if out, err := s.run("reset", s.dir); err != nil {
			t.Fatalf("reset: %v\n%s", err, out)
		}
		if out, err := s.run("watch", s.dir, "1"); err != nil {
			t.Fatalf("watch: %v\n%s", err, out)
		}
		breakIt()
		if out, err := s.run("verdict", s.dir); err != nil {
			t.Fatalf("verdict: %v\n%s", err, out)
		}
		return s.record()
	}
	t.Run("one tmpfs reading", func(t *testing.T) {
		s := newPGStub(t)
		r := column(t, s, func() { _ = os.Remove(filepath.Join(s.stub, "free")) })
		if r["tripped"] != true || !strings.Contains(r["reason"].(string), "tmpfs readings could not be read") ||
			r["tmpfs_unreadable_samples"] != 1.0 || r["first_over_limit_unix"] != 0.0 || r["mem_tripped"] != false {
			t.Fatalf("a partly unreadable tmpfs series passed: %v", r)
		}
	})
	t.Run("one tmpfs reading in durable mode", func(t *testing.T) {
		s := newPGStub(t, "PG_EPHEMERAL=false")
		r := column(t, s, func() { _ = os.Remove(filepath.Join(s.stub, "free")) })
		if r["tripped"] != false {
			t.Fatalf("the tmpfs guard is off without a tmpfs: %v", r)
		}
	})
	t.Run("one memory reading", func(t *testing.T) {
		s := newPGStub(t)
		r := column(t, s, func() { _ = os.Remove(filepath.Join(s.stub, "meminfo")) })
		if r["mem_tripped"] != true || !strings.Contains(r["mem_reason"].(string), "MemAvailable readings could not be read") ||
			r["mem_unreadable_samples"] != 1.0 || r["mem_low_from_unix"] != 0.0 || r["mem_low_to_unix"] != 0.0 || r["tripped"] != false {
			t.Fatalf("a partly unreadable memory series passed: %v", r)
		}
	})
	t.Run("a dip and an unreadable memory reading", func(t *testing.T) {
		s := newPGStub(t)
		s.used(20)
		if out, err := s.run("reset", s.dir); err != nil {
			t.Fatalf("reset: %v\n%s", err, out)
		}
		s.mem(3 * gibKB)
		if out, err := s.run("watch", s.dir, "1"); err != nil {
			t.Fatalf("watch: %v\n%s", err, out)
		}
		_ = os.Remove(filepath.Join(s.stub, "meminfo"))
		if out, err := s.run("verdict", s.dir); err != nil {
			t.Fatalf("verdict: %v\n%s", err, out)
		}
		r := s.record()
		reason, _ := r["mem_reason"].(string)
		if r["mem_tripped"] != true || !strings.Contains(reason, "could not be read") || !strings.Contains(reason, "fell to 3.0 GiB") || r["mem_low_from_unix"] != 0.0 {
			t.Fatalf("%v", r)
		}
	})
}

// cleanupShell returns the shell block of the cleanup task that stops a sampler
// left by a cancelled run, with the results root filled in.
func cleanupShell(t *testing.T, resultsRoot string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("ansible", "cleanup.yml"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	start := -1
	for i, l := range lines {
		if strings.Contains(l, "name: Stop a pg fixture sampler left by a cancelled run") {
			start = i
		}
	}
	if start < 0 {
		t.Fatal("cleanup.yml has no task that stops a left-over pg fixture sampler")
	}
	var body []string
	shellAt := -1
	for i := start; i < len(lines); i++ {
		if strings.HasSuffix(strings.TrimSpace(lines[i]), "ansible.builtin.shell: |") {
			shellAt = i
			break
		}
	}
	if shellAt < 0 {
		t.Fatal("the cleanup task has no shell block")
	}
	indent := len(lines[shellAt]) - len(strings.TrimLeft(lines[shellAt], " "))
	for _, l := range lines[shellAt+1:] {
		if strings.TrimSpace(l) != "" && len(l)-len(strings.TrimLeft(l, " ")) <= indent {
			break
		}
		if len(l) > indent+2 {
			body = append(body, l[indent+2:])
		} else {
			body = append(body, "")
		}
	}
	return strings.ReplaceAll(strings.Join(body, "\n"), "{{ results_root }}", resultsRoot)
}

// After a cancelled run, cleanup.yml stops a sampler it finds through its own
// pid file, and nothing else: not a process a pid file points at by mistake,
// not a sampler of another directory.
func TestCleanupStopsAStaleSamplerByItsPidFileOnly(t *testing.T) {
	s := newPGStub(t)
	s.used(20)
	root := t.TempDir()
	cell := func(name string) string {
		d := filepath.Join(root, "20261212T000000-bench-test", name)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		return d
	}
	script := filepath.Join("ansible", "files", "pg_writes.sh")
	start := func(dir string, argv ...string) *exec.Cmd {
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Env = s.env
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		// Only kill here: wait() below owns the one Wait on this command.
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		return cmd
	}
	waitFile := func(p string) {
		t.Helper()
		for i := 0; i < 100; i++ {
			if st, err := os.Stat(p); err == nil && st.Size() > 0 {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("%s never appeared", p)
	}
	alive := func(c *exec.Cmd, done chan struct{}) bool {
		select {
		case <-done:
			return false
		default:
			return true
		}
	}
	wait := func(c *exec.Cmd) chan struct{} {
		ch := make(chan struct{})
		go func() { _ = c.Wait(); close(ch) }()
		return ch
	}

	// A: a real stale sampler of its own directory, found by its own pid file.
	dirA := cell("00-a")
	a := start(dirA, "bash", script, "watch", dirA, "60")
	waitFile(filepath.Join(dirA, "pg-watch.pid"))
	doneA := wait(a)

	// B: its pid file names an unrelated process.
	dirB := cell("00-b")
	b := start(dirB, "sleep", "60")
	if err := os.WriteFile(filepath.Join(dirB, "pg-watch.pid"), []byte(strconv.Itoa(b.Process.Pid)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	doneB := wait(b)

	// C: a real sampler of directory C, named by the pid file of directory D.
	dirC, dirD := cell("00-c"), cell("00-d")
	c := start(dirC, "bash", script, "watch", dirC, "60")
	waitFile(filepath.Join(dirC, "pg-watch.pid"))
	if err := os.Remove(filepath.Join(dirC, "pg-watch.pid")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirD, "pg-watch.pid"), []byte(strconv.Itoa(c.Process.Pid)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	doneC := wait(c)

	// E: a pid file with garbage in it.
	if err := os.WriteFile(filepath.Join(cell("00-e"), "pg-watch.pid"), []byte("not a pid\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := exec.Command("bash", "-c", cleanupShell(t, root)).CombinedOutput()
	if err != nil {
		t.Fatalf("cleanup block: %v\n%s", err, out)
	}
	select {
	case <-doneA:
	case <-time.After(5 * time.Second):
		t.Fatal("the stale sampler of its own directory was not stopped")
	}
	time.Sleep(300 * time.Millisecond)
	if !alive(b, doneB) {
		t.Error("an unrelated process named by a pid file was killed")
	}
	if !alive(c, doneC) {
		t.Error("a sampler of another directory was killed through a pid file that is not its own")
	}
	if strings.Contains(strings.ToLower(cleanupShell(t, root)), "pkill") {
		t.Error("the cleanup block matches by name")
	}
}
