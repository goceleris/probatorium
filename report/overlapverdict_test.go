package report

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	testSHA = "76c14e3e28b4531b22b4e2ce34576d31eeb894f3dace9eb659078c827f6b6e21"
	testAt  = "2026-12-13T04:00:00Z"
)

func verdictFile(verdict string) string {
	return "# overlap validation verdict\nverdict=" + verdict + "\nvalidation_runs=123456789,123456790\ncriteria_sha256=" + testSHA + "\nvalidation_finished_at=" + testAt + "\n"
}

// verdictCases are the files of testdata/overlapverdict: pass-*.env open the
// gate, fail-*.env do not. The same files are read by the workflow's setup
// script and the Go gates of the root package (TestOverlapVerdictGatesAgree)
// and by the composer (tools/mergedocs), so one table holds every reader.
func verdictCases(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("testdata", "overlapverdict", "*.env"))
	if err != nil || len(files) < 30 {
		t.Fatalf("verdict cases: %d files, %v", len(files), err)
	}
	m := map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		m[filepath.Base(f)] = string(b)
	}
	return m
}

func TestParseOverlapVerdict(t *testing.T) {
	for name, body := range verdictCases(t) {
		v, err := ParseOverlapVerdict([]byte(body))
		if err == nil {
			err = v.Passed()
		}
		want := strings.HasPrefix(name, "pass-")
		if !want && !strings.HasPrefix(name, "fail-") {
			t.Fatalf("%s: a case file starts with pass- or fail-", name)
		}
		if (err == nil) != want {
			t.Errorf("%s: opens the gate = %v (err %v), want %v", name, err == nil, err, want)
		}
	}
	// a recorded verdict that is not passed is a parsed verdict with a reason.
	v, err := ParseOverlapVerdict([]byte(verdictFile("failed")))
	if err != nil {
		t.Fatalf("a well formed failed verdict must parse: %v", err)
	}
	if err := v.Passed(); err == nil || !strings.Contains(err.Error(), `"failed"`) || !strings.Contains(err.Error(), "123456789,123456790") {
		t.Errorf("Passed() on a failed verdict = %v, want the verdict and the runs named", err)
	}
	var none *OverlapVerdict
	if err := none.Passed(); !errors.Is(err, ErrNoOverlapVerdict) {
		t.Errorf("Passed() on no verdict = %v, want ErrNoOverlapVerdict", err)
	}
	p, _ := ParseOverlapVerdict([]byte(verdictFile("passed")))
	if p.CriteriaSHA256 != testSHA || len(p.ValidationRuns) != 2 || !p.ValidationFinishedAt.Equal(time.Date(2026, 12, 13, 4, 0, 0, 0, time.UTC)) {
		t.Errorf("parsed fields: %+v", p)
	}
}

// TestParseOverlapVerdictRefusesAnImpossibleTime: the form check passes, the
// time does not parse (the one case the workflow's bash cannot see).
func TestParseOverlapVerdictRefusesAnImpossibleTime(t *testing.T) {
	b := "verdict=passed\nvalidation_runs=1\ncriteria_sha256=" + testSHA + "\nvalidation_finished_at=2026-13-45T25:61:61Z\n"
	if _, err := ParseOverlapVerdict([]byte(b)); err == nil {
		t.Error("an impossible validation_finished_at must be refused")
	}
}

// TestOverlapVerdictCovers: a document that started before the validation
// ended, or has no start, is not covered even by a passed verdict; a failed or
// absent verdict covers nothing.
func TestOverlapVerdictCovers(t *testing.T) {
	end := time.Date(2026, 12, 13, 4, 0, 0, 0, time.UTC)
	p, _ := ParseOverlapVerdict([]byte(verdictFile("passed")))
	for name, c := range map[string]struct {
		at time.Time
		ok bool
	}{
		"after":      {end.Add(time.Hour), true},
		"at the end": {end, true},
		"before":     {end.Add(-time.Second), false},
		"21 Oct":     {time.Date(2026, 10, 21, 2, 27, 20, 0, time.UTC), false},
		"zero":       {time.Time{}, false},
	} {
		if err := p.Covers(c.at); (err == nil) != c.ok {
			t.Errorf("%s: Covers = %v, want ok=%v", name, err, c.ok)
		}
	}
	f, _ := ParseOverlapVerdict([]byte(verdictFile("failed")))
	if err := f.Covers(end.Add(time.Hour)); err == nil {
		t.Error("a failed verdict covers nothing")
	}
	var none *OverlapVerdict
	if err := none.Covers(end.Add(time.Hour)); !errors.Is(err, ErrNoOverlapVerdict) {
		t.Errorf("no verdict: %v", err)
	}
}
