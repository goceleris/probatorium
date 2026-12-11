package main

// The helper's state machine and dump schedule, with no clock and no OS in them (tested with a fake clock).
//
//	suspect  100 ms without a busy tick, 80 of the 100 ticks up to the last busy one busy, connections open: starts the /proc sampling
//	confirm  300 ms: the event; perf dump D (during the stall)
//	end      the first busy tick after a confirm: perf dump E (end + 200 ms, or confirm + 3 s if that comes first), trace dump at end + 300 ms
//	re-arm   by the suspect rule itself: 80 busy ticks of 100 are needed again
//	short    a suspect that ended before 300 ms: logged, not counted
//	cap      6 events per process; the trace is dumped for the first event only

const (
	scTickMS         = 10
	scLeadTicks      = 100
	scLeadMin        = 80
	scSuspectNS      = int64(100e6)
	scConfirmNS      = int64(300e6)
	scMaxEvents      = 6
	scDumpEAfterEnd  = int64(200e6)
	scDumpEAfterConf = int64(3000e6)
	scTraceAfterEnd  = int64(300e6)
	scKeepAfterEnd   = int64(6000e6)
	scControlAge     = int64(25000e6)
	scControlQuiet   = int64(1000e6)
)

type scKind int

const (
	scSuspect scKind = iota + 1
	scConfirm
	scEnd
	scShort
	scCapped
)

func (k scKind) String() string {
	switch k {
	case scSuspect:
		return "suspect"
	case scConfirm:
		return "confirm"
	case scEnd:
		return "end"
	case scShort:
		return "short"
	case scCapped:
		return "capped"
	}
	return "?"
}

// scOut is one transition.
type scOut struct {
	Kind     scKind
	N        int   // event number (confirm, end)
	LastBusy int64 // the last tick that saw a completed request
	At       int64
	SilentMS int64
	Lead     int
	Conns    int64
}

type scDetector struct {
	ring       [scLeadTicks]bool
	idx, busyN int
	lastBusy   int64
	leadAtLast int
	state      scKind // 0 idle, scSuspect, scConfirm, scCapped
	events     int
}

// busyState reports whether the detector is inside a silence it is following.
func (d *scDetector) busyState() bool { return d.state != 0 }

// tick takes one helper tick: the mono time, whether a request completed since the last busy tick, and the open connections.
func (d *scDetector) tick(now int64, busy bool, conns int64) []scOut {
	if d.ring[d.idx] {
		d.busyN--
	}
	d.ring[d.idx] = busy
	if busy {
		d.busyN++
	}
	d.idx = (d.idx + 1) % scLeadTicks
	mk := func(k scKind) scOut {
		return scOut{Kind: k, N: d.events, LastBusy: d.lastBusy, At: now, SilentMS: (now - d.lastBusy) / 1e6, Lead: d.leadAtLast, Conns: conns}
	}
	if busy {
		var out []scOut
		switch d.state {
		case scConfirm:
			out = append(out, mk(scEnd))
		case scSuspect:
			out = append(out, mk(scShort))
		}
		d.state = 0
		d.lastBusy = now
		d.leadAtLast = d.busyN
		return out
	}
	if d.lastBusy == 0 {
		return nil
	}
	silent := now - d.lastBusy
	var out []scOut
	if d.state == 0 && silent >= scSuspectNS && d.leadAtLast >= scLeadMin && conns > 0 {
		d.state = scSuspect
		out = append(out, mk(scSuspect))
	}
	if d.state == scSuspect && silent >= scConfirmNS {
		switch {
		case conns <= 0: // the load closed its connections: not a stall
			d.state = 0
			d.leadAtLast = 0
			out = append(out, mk(scShort))
		case d.events >= scMaxEvents:
			d.state = scCapped
			out = append(out, mk(scCapped))
		default:
			d.events++
			d.state = scConfirm
			out = append(out, mk(scConfirm))
		}
	}
	return out
}

// scAction is a capture step the schedule says is due.
type scAction struct {
	What  string // "perf-dump", "trace-dump", "keep"
	Label string // D, E, control, event
	Event int
}

type scPending struct {
	due int64
	a   scAction
}

// scSchedule holds what is to be done later.
type scSchedule struct {
	start        int64 // the SUT's start (mono)
	controlTrace bool  // this column takes the control trace dump
	controlDone  bool
	traceUsed    bool // the one event trace dump of this process
	lastNotIdle  int64
	pending      []scPending
}

func (s *scSchedule) onConfirm(n int, now int64) []scAction {
	s.pending = append(s.pending, scPending{now + scDumpEAfterConf, scAction{"perf-dump", "E", n}})
	return []scAction{{"perf-dump", "D", n}}
}

func (s *scSchedule) onEnd(n int, now int64) {
	for i := range s.pending {
		p := &s.pending[i]
		if p.a.What == "perf-dump" && p.a.Label == "E" && p.a.Event == n && now+scDumpEAfterEnd < p.due {
			p.due = now + scDumpEAfterEnd
		}
	}
	if !s.traceUsed {
		s.traceUsed = true
		s.pending = append(s.pending, scPending{now + scTraceAfterEnd, scAction{"trace-dump", "event", n}})
	}
	s.pending = append(s.pending, scPending{now + scKeepAfterEnd, scAction{"keep", "", n}})
}

// pendingKeeps lists the events whose files are still to be linked.
func (s *scSchedule) pendingKeeps() []int {
	var out []int
	for _, p := range s.pending {
		if p.a.What == "keep" && p.a.Event > 0 {
			out = append(out, p.a.Event)
		}
	}
	return out
}

// due returns what is due at now. quiet is true when the detector follows no silence: the control dump waits for 1 s of that.
func (s *scSchedule) due(now int64, quiet bool) []scAction {
	if !quiet {
		s.lastNotIdle = now
	}
	var out []scAction
	rest := s.pending[:0]
	for _, p := range s.pending {
		if now >= p.due {
			out = append(out, p.a)
			continue
		}
		rest = append(rest, p)
	}
	s.pending = rest
	if !s.controlDone && s.start != 0 && now-s.start >= scControlAge && quiet && now-s.lastNotIdle >= scControlQuiet {
		s.controlDone = true
		out = append(out, scAction{"perf-dump", "control", 0})
		// rolling mode: the files that cover the control mark must be linked before rotation drops them (nothing to do in overwrite mode)
		s.pending = append(s.pending, scPending{now + scKeepAfterEnd, scAction{"keep", "", 0}})
		if s.controlTrace {
			out = append(out, scAction{"trace-dump", "control", 0})
		}
	}
	return out
}
