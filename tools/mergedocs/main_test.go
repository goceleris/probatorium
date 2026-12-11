package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// failWriter fails every write, as a closed pipe or a full disk does.
type failWriter struct{ n int }

var errWrite = errors.New("write failed")

func (f *failWriter) Write([]byte) (int, error) { f.n++; return 0, errWrite }

// The first write error of a stream is kept and later lines are not attempted.
func TestSinkKeepsFirstWriteError(t *testing.T) {
	fw := &failWriter{}
	s := &sink{w: fw}
	s.printf("a %d\n", 1)
	s.println("b")
	if !errors.Is(s.err, errWrite) || fw.n != 1 {
		t.Fatalf("err %v after %d writes, want the first error after exactly 1 write", s.err, fw.n)
	}
	var ok bytes.Buffer
	g := &sink{w: &ok}
	g.printf("x %s", "y")
	g.println("z")
	if g.err != nil || ok.String() != "x yz\n" {
		t.Fatalf("err %v out %q", g.err, ok.String())
	}
}

// A summary that cannot be printed is an error to the caller, on either stream.
func TestPrintSummaryReportsWriteFailure(t *testing.T) {
	f := newFixture()
	res, err := f.compose(t)
	if err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if err := printSummary(&out, &errb, res, "OUT"); err != nil {
		t.Fatalf("a printable summary returned %v", err)
	}
	if !strings.Contains(out.String(), "merged ") || !strings.Contains(out.String(), "PUBLISH_RESULTS=OUT/results.json") {
		t.Fatalf("summary lost lines: %q", out.String())
	}
	if err := printSummary(&failWriter{}, &errb, res, "OUT"); !errors.Is(err, errWrite) {
		t.Fatalf("stdout failure not reported: %v", err)
	}
	f2 := newFixture()
	f2.Opt.Anchors = nil
	res2, err := f2.compose(t)
	if err != nil {
		t.Fatal(err)
	}
	res2.Comp.Warnings = append(res2.Comp.Warnings, "w")
	if err := printSummary(&out, &failWriter{}, res2, "OUT"); !errors.Is(err, errWrite) {
		t.Fatalf("stderr failure not reported: %v", err)
	}
}
