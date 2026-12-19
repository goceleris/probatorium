package main

import (
	"slices"
	"strings"
	"testing"
)

// benchInputs is a base-vs-candidate go test -bench with an A/A floor arm
// (C is the base again): three arms, so shards is a multiple of 6.
func benchInputs() Inputs {
	in := clusterInputs()
	in.Mode = "bench"
	in.CelerisRef = "A=" + testSHA + ",B=" + branchSHA + ",C=" + testSHA
	in.Packages = "./middleware/sse"
	in.Run = "^BenchmarkBrokerPublishNoStore$"
	in.Count, in.Shards, in.Timeout, in.Arches = "1", "18", "2m", "both"
	in.Extra, in.Timing = "-benchtime=1s", "cpus=4"
	return in
}

func TestBenchPlanIsATimingOfBenchmarks(t *testing.T) {
	p, err := planDispatch(benchInputs())
	if err != nil {
		t.Fatal(err)
	}
	if !p.IsTiming() || !p.IsBench() {
		t.Fatalf("IsTiming %v IsBench %v, want both", p.IsTiming(), p.IsBench())
	}
	if len(p.Arms) != 3 || p.Arms[2].Name != "C" || p.Arms[2].Ref != testSHA {
		t.Errorf("arms = %+v", p.Arms)
	}
	hes := p.HostEntries(7)
	if len(hes) != 2 {
		t.Fatalf("%d host entries, want 2 (x86 and arm64)", len(hes))
	}
	for _, h := range hes {
		if h.Mode != "bench" || h.Run != "^BenchmarkBrokerPublishNoStore$" || h.Flags != "-benchtime=1s" || h.CPUs != 4 || h.Count != 1 {
			t.Errorf("host entry %+v", h)
		}
	}
	seq := p.Sequence(7)
	if len(seq) != 3*18 {
		t.Fatalf("%d observations, want 54", len(seq))
	}
	// 18 blocks of 3 arms: the 6 rows of williams(3) three times, so every
	// arm runs first, second and last equally often.
	first := map[string]int{}
	for b := range 18 {
		first[strings.SplitN(seq[3*b], ":", 2)[0]]++
	}
	if first["A"] != 6 || first["B"] != 6 || first["C"] != 6 {
		t.Errorf("first arm counts %v, want 6 each", first)
	}
	if m := hostJobMinutes(p); m > maxClusterJobMinutes {
		t.Errorf("host job bound %d over %d", m, maxClusterJobMinutes)
	}
}

func TestBenchPlanAcceptsASingleTreeAndSpaces(t *testing.T) {
	in := benchInputs()
	in.CelerisRef, in.Shards = "B="+branchSHA, "10"
	p, err := planDispatch(in)
	if err != nil {
		t.Fatalf("one arm: %v", err)
	}
	if len(p.Arms) != 1 || len(p.Sequence(1)) != 10 {
		t.Errorf("arms %d, observations %d", len(p.Arms), len(p.Sequence(1)))
	}
	in = benchInputs()
	in.CelerisRef = "A=" + testSHA + " B=" + branchSHA
	in.Shards = "20"
	if _, err := planDispatch(in); err != nil {
		t.Errorf("space-separated arms, 20 blocks of 2: %v", err)
	}
}

func TestBenchPlanRefuses(t *testing.T) {
	for name, tc := range map[string]struct {
		mod  func(*Inputs)
		want string
	}{
		"github":           {func(in *Inputs) { in.Target = "github" }, "needs target cluster"},
		"no regexp":        {func(in *Inputs) { in.Run = "" }, "-bench regexp"},
		"race":             {func(in *Inputs) { in.Race = "true" }, "race detector"},
		"two packages":     {func(in *Inputs) { in.Packages = "./middleware/sse ./middleware" }, "exactly one package"},
		"dots":             {func(in *Inputs) { in.Packages = "./middleware/..." }, "no ... pattern"},
		"three arms of 20": {func(in *Inputs) { in.Shards = "20" }, "multiple of 6"},
		"six arms":         {func(in *Inputs) { in.CelerisRef += ",D=" + testSHA + ",E=" + testSHA + ",F=" + testSHA }, "1 to 5 arms"},
		"short":            {func(in *Inputs) { in.Extra = "-short" }, "not used by mode bench"},
		"parallel":         {func(in *Inputs) { in.Extra = "-benchtime=1s -parallel=2" }, "not used by mode bench"},
		"memlock":          {func(in *Inputs) { in.Memlock = "8m" }, "own limit"},
		"shuffle":          {func(in *Inputs) { in.Extra = "-shuffle=3" }, "does not apply"},
		"bad benchtime":    {func(in *Inputs) { in.Extra = "-benchtime=0s" }, "not allowed"},
		"benchtime units":  {func(in *Inputs) { in.Extra = "-benchtime=2h" }, "not allowed"},
		"timing options":   {func(in *Inputs) { in.Timing = "cpus=4 foo=1" }, "not allowed"},
		"pull arm":         {func(in *Inputs) { in.CelerisRef = "A=main,B=refs/pull/1/head" }, "pull ref"},
		"bad regexp":       {func(in *Inputs) { in.Run = "^(Bench" }, "run"},
	} {
		t.Run(name, func(t *testing.T) {
			in := benchInputs()
			tc.mod(&in)
			_, err := planDispatch(in)
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not name %q", err, tc.want)
			}
		})
	}
}

// -benchtime is for bench alone: a stress or a timing refuses it by name.
func TestBenchtimeOnlyForBench(t *testing.T) {
	for _, mode := range []string{"stress", "timing"} {
		in := timingInputs()
		in.Mode, in.Extra = mode, "-benchtime=1s"
		if mode == "stress" {
			in = clusterInputs()
			in.Extra = "-benchtime=1s"
		}
		if _, err := planDispatch(in); err == nil || !strings.Contains(err.Error(), "only to mode bench") {
			t.Errorf("mode %s: error %v, want one naming mode bench", mode, err)
		}
	}
}

// A timing keeps refusing a single arm and the comma list is a spelling of
// the space list.
func TestCommaArmsAreTheSpaceList(t *testing.T) {
	a, err1 := planDispatch(benchInputs())
	in := benchInputs()
	in.CelerisRef = strings.ReplaceAll(in.CelerisRef, ",", " ")
	b, err2 := planDispatch(in)
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if !slices.Equal(a.Sequence(3), b.Sequence(3)) || a.CelerisRef != b.CelerisRef {
		t.Errorf("comma and space lists plan differently: %q vs %q", a.CelerisRef, b.CelerisRef)
	}
	tin := timingInputs()
	tin.CelerisRef = "A=" + testSHA
	if _, err := planDispatch(tin); err == nil {
		t.Error("a timing with one arm was accepted")
	}
}
