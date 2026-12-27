package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// prune-clean-stalldiag.sh deletes the runtime traces of a process whose log
// shows a clean run (both oracles done, no failure) and of nothing else. These
// tests run it for real on made-up log directories in the layout of the
// closing run: logs at the top, stalldiag/<dir>/ below, one directory per
// oracle named by the "dir=" of its done line.

const (
	seqOracle   = "TestBackpressureInboundSequenceIntegrity/epoll"
	pauseOracle = "TestBackpressurePauseDoesNotCancelInflightSend/epoll"
)

func doneLine(oracle string, failures int, failed bool, dir string) string {
	return fmt.Sprintf("    stalldiag_linux_test.go:473: rec633: done oracle=%s armed=true triggers=1 maxAgeMs watcher=10 ticker=10 loop=10 watcherProcSelfGap=1 failures=%d traceDumps=1 testFailed=%v dir=%s",
		oracle, failures, failed, dir)
}

// pruneProc writes one shard's log and the two oracle directories it names,
// each with two trace files and a snapshot text file. extra lines go into the
// log after the done lines.
func pruneProc(t *testing.T, logdir, name string, done []string, extra ...string) (dirs []string) {
	t.Helper()
	sd := filepath.Join(logdir, "stalldiag")
	var lines []string
	for i, d := range []string{name + "-seq", name + "-pause"} {
		dir := filepath.Join(sd, d)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, f := range []string{"trace-trigger1.out", "trace-end.out", "meta.txt"} {
			if err := os.WriteFile(filepath.Join(dir, f), []byte(strings.Repeat("x", 100*(i+1))), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		dirs = append(dirs, dir)
	}
	lines = append(lines, done...)
	lines = append(lines, extra...)
	for i := range lines {
		lines[i] = strings.ReplaceAll(lines[i], "@SEQ@", dirs[0])
		lines[i] = strings.ReplaceAll(lines[i], "@PAUSE@", dirs[1])
	}
	if err := os.WriteFile(filepath.Join(logdir, name+".log"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dirs
}

func traceFiles(t *testing.T, dir string) int {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(dir, "trace-*.out"))
	if err != nil {
		t.Fatal(err)
	}
	return len(m)
}

func TestPruneCleanStalldiag(t *testing.T) {
	linuxOnly(t)
	prune := script(t, "prune-clean-stalldiag.sh")
	clean := []string{doneLine(seqOracle, 0, false, "@SEQ@"), doneLine(pauseOracle, 0, false, "@PAUSE@")}
	cases := []struct {
		name  string
		done  []string
		extra []string
		prune bool
	}{
		{"clean", clean, nil, true},
		{"a failed dial", []string{doneLine(seqOracle, 2, false, "@SEQ@"), doneLine(pauseOracle, 0, false, "@PAUSE@")}, nil, false},
		{"a failed subtest", []string{doneLine(seqOracle, 0, true, "@SEQ@"), doneLine(pauseOracle, 0, false, "@PAUSE@")}, nil, false},
		{"one done line", clean[:1], nil, false},
		{"no done line (not armed or crashed)", nil, []string{"=== RUN   TestBackpressureInboundSequenceIntegrity"}, false},
		{"the same oracle twice", []string{clean[0], clean[0]}, nil, false},
		{"a failure record", clean, []string{"    stalldiag_linux_test.go:217: rec633: fail oracle=" + seqOracle + " kind=dial conn=1 elapsedNs=1 timeoutNs=1 err=x"}, false},
		{"a fault", clean, []string{"    stalldiag_linux_test.go:235: rec633: fault: SIGSTOP of the process for 7s"}, false},
		{"a data race", clean, []string{"WARNING: DATA RACE"}, false},
		{"a panic", clean, []string{"panic: boom"}, false},
		{"a failed test line", clean, []string{"--- FAIL: TestBackpressurePauseDoesNotCancelInflightSend (1.00s)"}, false},
		{"a shutdown that did not complete", clean, []string{"engine shutdown did not complete"}, false},
	}
	logdir := t.TempDir()
	want := map[string][]string{}
	pruned := 0
	for i, c := range cases {
		name := fmt.Sprintf("stress__x86__%d", i+1)
		dirs := pruneProc(t, logdir, name, c.done, c.extra...)
		want[c.name] = dirs
		if c.prune {
			pruned++
		}
	}
	out, err := exec.Command("bash", prune, logdir).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, c := range cases {
		for _, d := range want[c.name] {
			got := traceFiles(t, d)
			if c.prune && got != 0 || !c.prune && got != 2 {
				t.Errorf("%s: %s holds %d trace files after the prune (pruned process: %v)\n%s", c.name, d, got, c.prune, out)
			}
			if _, err := os.Stat(filepath.Join(d, "meta.txt")); err != nil {
				t.Errorf("%s: the snapshot file of %s is gone: %v", c.name, d, err)
			}
		}
	}
	summary := fmt.Sprintf("processes pruned=%d kept=%d;", pruned, len(cases)-pruned)
	if !strings.Contains(string(out), summary) {
		t.Errorf("the job log lacks %q:\n%s", summary, out)
	}
	for i := range cases {
		if !strings.Contains(string(out), fmt.Sprintf("stress__x86__%d.log: ", i+1)) {
			t.Errorf("no line for log %d:\n%s", i+1, out)
		}
	}
}

func TestPruneCleanStalldiagNoDirectory(t *testing.T) {
	linuxOnly(t)
	prune := script(t, "prune-clean-stalldiag.sh")
	out, err := exec.Command("bash", prune, filepath.Join(t.TempDir(), "missing")).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "nothing pruned") {
		t.Fatalf("a missing log directory must be a no-op, got %v\n%s", err, out)
	}
	if out, err := exec.Command("bash", prune, t.TempDir()).CombinedOutput(); err != nil || !strings.Contains(string(out), "processes pruned=0 kept=0") {
		t.Fatalf("an empty log directory must be a no-op, got %v\n%s", err, out)
	}
}

// The workflow runs the prune between the host step and the upload, and a
// failed prune never fails the job.
func TestPruneStepBeforeUpload(t *testing.T) {
	b, err := os.ReadFile(filepath.FromSlash(stressClusterWorkflow))
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	host := strings.Index(text, "- name: "+hostStepName)
	prune := strings.Index(text, "- name: Prune the traces of clean processes")
	upload := strings.Index(text, "- name: Upload the logs")
	if host < 0 || prune < host || upload < prune {
		t.Fatalf("the steps are not in the order host (%d), prune (%d), upload (%d)", host, prune, upload)
	}
	step := text[prune:upload]
	for _, want := range []string{"if: ${{ always() }}", "continue-on-error: true", "prune-clean-stalldiag.sh"} {
		if !strings.Contains(step, want) {
			t.Errorf("the prune step lacks %q:\n%s", want, step)
		}
	}
}
