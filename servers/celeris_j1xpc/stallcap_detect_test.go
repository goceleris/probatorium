package main

import (
	"slices"
	"testing"
)

const scMS = int64(1e6)

// scSim drives the detector with a 10 ms tick over [0, total) ms. silent says whether no request completes at t; conns is the open count.
func scSim(d *scDetector, total int, silent func(ms int) bool, conns func(ms int) int64) []scOut {
	var out []scOut
	for ms := 10; ms < total; ms += 10 {
		out = append(out, d.tick(int64(ms)*scMS, !silent(ms), conns(ms))...)
	}
	return out
}

func scKinds(o []scOut) []string {
	var s []string
	for _, x := range o {
		s = append(s, x.Kind.String())
	}
	return s
}

func scBetween(from, to int) func(int) bool {
	return func(ms int) bool { return ms >= from && ms < to }
}

func scOpen(int) int64 { return 32 }

func TestStallcapOneEventPerStall(t *testing.T) {
	out := scSim(&scDetector{}, 8000, scBetween(3000, 6000), scOpen)
	if !slices.Equal(scKinds(out), []string{"suspect", "confirm", "end"}) {
		t.Fatalf("a 3 s stall gave %v", scKinds(out))
	}
	s, c, e := out[0], out[1], out[2]
	if s.LastBusy != 2990*scMS || s.At-s.LastBusy != 100*scMS || c.At-c.LastBusy != 300*scMS || c.N != 1 || e.N != 1 || e.At != 6000*scMS {
		t.Fatalf("times: suspect %+v confirm %+v end %+v", s, c, e)
	}
}

func TestStallcapTwoStallsThreeSecondsApart(t *testing.T) {
	out := scSim(&scDetector{}, 12000, func(ms int) bool { return scBetween(3000, 3500)(ms) || scBetween(6500, 7000)(ms) }, scOpen)
	if !slices.Equal(scKinds(out), []string{"suspect", "confirm", "end", "suspect", "confirm", "end"}) || out[4].N != 2 {
		t.Fatalf("got %v", scKinds(out))
	}
}

func TestStallcapReArmNeedsTraffic(t *testing.T) {
	// 300 ms of traffic between two stalls: the second is not an event.
	out := scSim(&scDetector{}, 8000, func(ms int) bool { return scBetween(3000, 3500)(ms) || scBetween(3800, 4500)(ms) }, scOpen)
	if !slices.Equal(scKinds(out), []string{"suspect", "confirm", "end"}) {
		t.Fatalf("got %v", scKinds(out))
	}
}

func TestStallcapShort(t *testing.T) {
	out := scSim(&scDetector{}, 6000, scBetween(3000, 3200), scOpen)
	if !slices.Equal(scKinds(out), []string{"suspect", "short"}) || out[1].SilentMS < 200 || out[1].SilentMS > 220 {
		t.Fatalf("got %v %+v", scKinds(out), out)
	}
	if o := scSim(&scDetector{}, 6000, scBetween(3000, 3080), scOpen); len(o) != 0 {
		t.Fatalf("80 ms gave %v", scKinds(o))
	}
}

func TestStallcapNotAnEvent(t *testing.T) {
	// silence before any traffic (the helper starts before the load)
	if o := scSim(&scDetector{}, 5000, func(ms int) bool { return ms < 4000 }, scOpen); len(o) != 0 {
		t.Fatalf("before traffic: %v", scKinds(o))
	}
	// no connections
	if o := scSim(&scDetector{}, 6000, scBetween(3000, 4000), func(int) int64 { return 0 }); len(o) != 0 {
		t.Fatalf("no conns: %v", scKinds(o))
	}
	// the load ends: connections close within 100 ms of the last request
	o := scSim(&scDetector{}, 6000, func(ms int) bool { return ms >= 3000 }, func(ms int) int64 {
		if ms >= 3150 {
			return 0
		}
		return 32
	})
	if !slices.Equal(scKinds(o), []string{"suspect", "short"}) {
		t.Fatalf("end of load: %v", scKinds(o))
	}
	// less than 80 busy ticks of 100 before the silence
	if o := scSim(&scDetector{}, 6000, func(ms int) bool { return ms%40 == 0 || ms%30 == 0 || ms >= 3000 }, scOpen); len(o) != 0 {
		t.Fatalf("thin traffic: %v", scKinds(o))
	}
}

func TestStallcapLateHelperInventsNothing(t *testing.T) {
	d := &scDetector{}
	var now int64
	for i := 0; i < 200; i++ {
		now += 10 * scMS
		if o := d.tick(now, true, 32); len(o) != 0 {
			t.Fatal(o)
		}
	}
	// the helper itself is not run for 900 ms; the handlers had all of it to stamp, so the late tick reads busy
	now += 900 * scMS
	if o := d.tick(now, true, 32); len(o) != 0 {
		t.Fatalf("late helper: %v", scKinds(o))
	}
}

func TestStallcapCap(t *testing.T) {
	d := &scDetector{}
	out := scSim(d, 40000, func(ms int) bool { return ms > 2000 && ms%3000 < 500 }, scOpen)
	n, capped := 0, 0
	for _, o := range out {
		switch o.Kind {
		case scConfirm:
			n++
		case scCapped:
			capped++
		}
	}
	if n != scMaxEvents || d.events != scMaxEvents || capped == 0 {
		t.Fatalf("confirms %d capped %d", n, capped)
	}
}

func TestStallcapSchedule(t *testing.T) {
	s := &scSchedule{}
	at := func(ms int) int64 { return int64(ms) * scMS }
	what := func(a []scAction) []string {
		var o []string
		for _, x := range a {
			o = append(o, x.What+":"+x.Label)
		}
		return o
	}
	if got := what(s.onConfirm(1, at(1000))); !slices.Equal(got, []string{"perf-dump:D"}) {
		t.Fatal(got)
	}
	s.onEnd(1, at(1500))
	if k := s.pendingKeeps(); !slices.Equal(k, []int{1}) {
		t.Fatal("pending keeps", k)
	}
	if got := what(s.due(at(1690), true)); len(got) != 0 {
		t.Fatal("early", got)
	}
	if got := what(s.due(at(1700), true)); !slices.Equal(got, []string{"perf-dump:E"}) {
		t.Fatal("E at end+200", got)
	}
	if got := what(s.due(at(1800), true)); !slices.Equal(got, []string{"trace-dump:event"}) {
		t.Fatal("trace at end+300", got)
	}
	if got := what(s.due(at(7500), true)); !slices.Equal(got, []string{"keep:"}) {
		t.Fatal("keep at end+6s", got)
	}
	// a long stall: E at confirm + 3 s, while it lasts; the second event takes no trace
	s.onConfirm(2, at(10000))
	if got := what(s.due(at(13000), false)); !slices.Equal(got, []string{"perf-dump:E"}) {
		t.Fatal("E at confirm+3s", got)
	}
	s.onEnd(2, at(14000))
	if got := what(s.due(at(30000), true)); !slices.Equal(got, []string{"keep:"}) {
		t.Fatal("second event", got)
	}
}

func TestStallcapControlWaitsForQuiet(t *testing.T) {
	at := func(ms int) int64 { return int64(ms) * scMS }
	for _, trace := range []bool{false, true} {
		s := &scSchedule{start: at(1000), controlTrace: trace}
		if a := s.due(at(25990), true); len(a) != 0 {
			t.Fatal("before age 25 s", a)
		}
		if a := s.due(at(26000), false); len(a) != 0 {
			t.Fatal("inside a silence", a)
		}
		if a := s.due(at(26500), true); len(a) != 0 {
			t.Fatal("half a second after a silence", a)
		}
		a := s.due(at(27100), true)
		want := 1
		if trace {
			want = 2
		}
		if len(a) != want || a[0].Label != "control" {
			t.Fatal(trace, a)
		}
		// 6 s later the files around the control mark are linked (rolling mode), and that keep belongs to no event
		if k := s.pendingKeeps(); len(k) != 0 {
			t.Fatal("pending event keeps", k)
		}
		if a := s.due(at(33100), true); len(a) != 1 || a[0].What != "keep" || a[0].Event != 0 {
			t.Fatal("control keep", a)
		}
		if a := s.due(at(40000), true); len(a) != 0 {
			t.Fatal("twice", a)
		}
	}
}
