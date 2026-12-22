package celeris

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestWAC1766ClusterRun is the cluster's way to run the BenchmarkWAC1766 set
// (celeris#1766 / #1771): the stress workflow's go test takes no -bench (the
// extra input allow-lists -short -failfast -cpu -parallel -skip -tags -shuffle
// and CELERIS_* variables; the T10 report has the file:line), so a test run
// with -run '^TestWAC1766ClusterRun$' re-runs its own test binary with the
// benchmark flags and prints each result line behind the prefix "WAC1766 ".
//
// Knobs (CELERIS_ variables, which the plan accepts): CELERIS_WAC1766_BENCHTIME
// (a -test.benchtime value, default 1s) and CELERIS_WAC1766_REPS (-test.count,
// default 3: results per benchmark per observation). It uses only what main
// has, so the same file runs on every arm.
func TestWAC1766ClusterRun(t *testing.T) {
	benchtime := os.Getenv("CELERIS_WAC1766_BENCHTIME")
	if benchtime == "" {
		benchtime = "1s"
	}
	reps := 3
	if v := os.Getenv("CELERIS_WAC1766_REPS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 50 {
			t.Fatalf("CELERIS_WAC1766_REPS=%q: want 1 to 50", v)
		}
		reps = n
	}
	names := []string{
		"BenchmarkWAC1766PlainGetH1", "BenchmarkWAC1766PlainGetH2",
		"BenchmarkWAC1766StreamCloseH1", "BenchmarkWAC1766StreamCloseH2",
		"BenchmarkWAC1766DetachDoneH1", "BenchmarkHandleStreamFull", "BenchmarkDetachH2836",
		"BenchmarkWAC1766StreamCloseCorsH1", "BenchmarkWAC1766StreamCloseCorsH2",
		"BenchmarkWAC1766StreamWrites1H1", "BenchmarkWAC1766StreamWrites32H1", "BenchmarkWAC1766CloseBeforeHeadH1", "BenchmarkWAC1766DetachStreamCloseH1",
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// The child may not outlive this test: it is killed a margin before the test binary's own deadline (go test -timeout), or after 9 minutes when there is none.
	ctx := context.Background()
	if dl, ok := t.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, dl.Add(-20*time.Second))
		defer cancel()
	} else {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 9*time.Minute)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, exe, "-test.run=^$", "-test.bench=^("+strings.Join(names, "|")+")$",
		"-test.benchtime="+benchtime, "-test.count="+strconv.Itoa(reps), "-test.benchmem", "-test.cpu=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("the benchmark run failed: %v\n%s\n%s", err, out, stderr.String())
	}
	got := 0
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "Benchmark"):
			got++
			fmt.Println("WAC1766 " + line)
		case strings.HasPrefix(line, "goos:"), strings.HasPrefix(line, "goarch:"), strings.HasPrefix(line, "cpu:"):
			fmt.Println("WAC1766 " + line)
		}
	}
	if want := len(names) * reps; got != want {
		t.Fatalf("%d benchmark result lines, want %d:\n%s", got, want, out)
	}
}
