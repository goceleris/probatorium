package checker

import (
	"sort"
	"strings"
	"time"

	"github.com/goceleris/probatorium/report"
	"github.com/goceleris/probatorium/validation/properties"
)

// HistoryCap is the rolling-window length of [properties.Context.History]:
// 3600 samples = 1h at 1 Hz, the longest window any predicate uses.
const HistoryCap = 3600

// Uninstrumented lists the registered predicates that have NO data
// source in the current deployment, keyed by ID with the reason. They
// are still evaluated (and pass vacuously) so plan.json and the tally
// keep listing them, but the tally reports them separately and does
// not count them as passed: a predicate whose input is structurally
// zero has not verified anything.
//
// Instrumented today (refapp /debug/vars + orchestrator /proc + the Tier 1
// wire scraper):
// I-CONN-2, I-MEM-1, I-MEM-3, I-MEM-4 (linux local driver only -- the
// Tally also lists it as not instrumented when RSS was never sampled),
// I-PANIC, I-RFC-1 and I-RFC-2 (validation/rfc_scrape.go
// reads responses off the wire, so they judge what celeris wrote rather
// than what celeris reports), plus the [DeclaredOnly] set below in the
// cells whose refapp declares them.
var Uninstrumented = map[string]string{}

// DeclaredOnly lists the predicates whose data source exists only in the
// refapps that install the matching middleware. Those refapps publish the
// counters on /debug/vars AND name the predicate in
// celeris.instrumented_properties; every other refapp leaves the counters at
// zero, which is indistinguishable from clean. A cell whose refapp never
// declared the ID therefore reports it as not-instrumented instead of
// passing it vacuously.
//
// Without this the fix to probatorium#297 would have replaced one silent
// vacuity with another: eight of the nine matrix refapps do not install
// session middleware, and I-MW-SESSION would have "passed" in all of them.
var DeclaredOnly = map[string]string{
	// Declared by the VALIDATOR once the orchestrator's second idle window
	// begins (validation/propertyloop.go). Only a cell long enough to
	// burst, idle, load and idle again ever gets there; a 150 s nightly
	// cell never idles and must not pass on a predicate that only skipped.
	"I-MEM-2": "judged only in a cell that idled the refapp twice; declared by the property loop when the second idle window begins",
	"I-DRV":   "only the driver refapps read every write back inside the handler and publish the hit/miss tally",
	// Declared by the property loop when the refapp reports a -race build
	// (celeris.race_build); the count comes from the liveness scan's
	// "WARNING: DATA RACE" lines and is structurally zero everywhere else.
	"I-RACE": "judged only in a cell whose refapp is a -race build (the race tier); declared by the property loop on celeris.race_build",
	// Declared by the property loop for an io_uring cell whose refapp
	// reports celeris.validation_build: the SQE check exists only there.
	"I-ENG-IOURING":  "judged only in an io_uring cell whose refapp is a -tags=validation build; declared by the property loop on both facts",
	"I-ENG-ADAPTIVE": "judged only in an adaptive cell; celeris.adaptive_switches is a structural zero on iouring, epoll and std, so the predicate verified nothing there (celeris#580)",
	"I-MW-SESSION":   "only the refapps that install middleware/session keep the id→owner ledger the predicate judges",
	"I-MW-JWT":       "only the refapps that install middleware/jwt mint tokens and re-verify their expiry",
	"I-MW-RATELIMIT": "only the refapps that install the in-process middleware/ratelimit run the shadow token bucket",
	// These two are declared by the VALIDATOR, not the refapp: their data
	// source is the Tier 1 wire scraper (validation/rfc_scrape.go), which
	// only runs at or above streamingWalkerMinConcurrency. A smoke run below
	// that threshold has structurally-zero counters, and reporting those as
	// a pass would be the same vacuity this map was built to stop.
	// Declared once the refapp's last-byte table reports a tracked conn.
	// Every refapp installs it via debugvars.NewServer, so in practice this
	// is every cell -- but an age of 0 from a MISSING table reads identically
	// to an age of 0 with nothing open, and only a positive tracked count
	// tells them apart.
	"I-CONN-1": "declared once the refapp's connection table reports a tracked conn",
	// Declared only by a refapp compiled with -tags=checkptr (paired with
	// -d=checkptr). A normal build has the checker compiled out, so its
	// zero is structural rather than clean. The count itself comes from the
	// liveness stderr scan at cell end, because a checkptr violation is a
	// runtime throw and the process is gone before the next poll.
	"I-CHECKPTR": "declared only by refapps built with -tags=checkptr; fed from the liveness crash scan at cell end",
	"I-RFC-1":    "the Tier 1 response scraper runs only at streamingWalkerMinConcurrency and above",
	"I-RFC-2":    "the Tier 1 response scraper runs only at streamingWalkerMinConcurrency and above",
}

// Violation is one failed predicate evaluation.
type Violation struct {
	ID       string
	Message  string
	Snapshot properties.Snapshot
	// First is true for the first violation of this ID in the run; the
	// orchestrator emits one Incident per ID and counts the rest.
	First bool
}

// Tally is the per-run summary of an Evaluator. JSON tags match the
// tier1_tally.json sidecar.
type Tally struct {
	// Samples is the number of snapshots observed (successful polls).
	Samples int64 `json:"samples"`
	// PollErrors is the number of polls that returned no snapshot
	// (transport error, non-200, unparseable body).
	PollErrors int64 `json:"poll_errors"`
	// Evaluations is the number of predicate evaluations that reached a
	// VERDICT (pass or fail). Skips -- a slope window not yet
	// judgeable, an input never sampled -- are counted in Skips
	// instead, so a 150 s cell that judged nothing but I-CONN-2 and
	// I-PANIC does not report 700 evaluations of five predicates.
	Evaluations int64 `json:"evaluations"`
	// Skips is the number of evaluations that reached no verdict
	// ([properties.Skip]).
	Skips int64 `json:"skips"`
	// Violations is the total number of failed evaluations across all
	// predicates (one per sample per predicate while the violation
	// persists, once its [properties.Spec.Persist] streak is reached),
	// NOT the number of distinct predicates.
	Violations int64 `json:"violations"`
	// ViolationIDs are the distinct predicate IDs that failed at least
	// once, sorted.
	ViolationIDs []string `json:"violation_ids,omitempty"`
	// Predicates are the IDs that were evaluated, sorted.
	Predicates []string `json:"predicates,omitempty"`
	// NotInstrumented are the evaluated IDs listed in Uninstrumented:
	// they passed vacuously and are excluded from Passed.
	NotInstrumented []string `json:"not_instrumented,omitempty"`
	// AdaptiveSwitches is the highest celeris.adaptive_switches value
	// sampled. Only the adaptive engine moves it; the gate's
	// ExpectAdaptiveSwitch reads it to prove an adaptive cell actually
	// promoted (celeris#580) instead of idling on its start engine.
	AdaptiveSwitches int64 `json:"adaptive_switches"`
	// PeakConnsPerWorker is the highest ActiveConns/Workers ratio sampled,
	// and MeanBytesPerReq the cell's average payload bytes per request
	// over the whole observation window. They are the adaptive
	// controller's own two promotion signals, recorded so a cell that
	// reported AdaptiveSwitches == 0 can say which of the three reasons
	// applies: the load never reached the controller's conns/worker
	// threshold, the workload was link-bound and the controller
	// deliberately suppressed the switch, or neither -- which would be a
	// celeris defect. Zero when the refapp published no engine metrics.
	PeakConnsPerWorker float64 `json:"peak_conns_per_worker,omitempty"`
	MeanBytesPerReq    float64 `json:"mean_bytes_per_req,omitempty"`
	// EngineZeroWitness holds the highest value each must-stay-zero
	// engine counter reached. A map and not a struct on purpose: this
	// set grows every time a defect earns a witness, and a field-by-field
	// literal silently drops whatever was added last -- which is exactly
	// how celeris#627 lost ten fields, two of them the celeris#484
	// witnesses, so that detector could never have fired on the adaptive
	// engine. Keys are the debugvars names without their prefix.
	// Absent means the refapp published nothing; present and zero means
	// measured and clean.
	EngineZeroWitness map[string]int64 `json:"engine_zero_witness,omitempty"`
	// Engine-side connection accounting at the end of the cell, against
	// which AcceptedConnTotal / ClosedConnTotal are the hook-side
	// witness. EngineCloseCount running ahead of the hook count means a
	// close skipped its hook; the two agreeing while the live count is
	// short means a connection was detached and never re-adopted
	// (celeris#624).
	EngineAcceptCount        int64 `json:"engine_accept_count,omitempty"`
	EngineCloseCount         int64 `json:"engine_close_count,omitempty"`
	EngineTransplantDetached int64 `json:"engine_transplant_detached,omitempty"`
	EngineTransplantAdopted  int64 `json:"engine_transplant_adopted,omitempty"`
	EngineAsyncPromotedConns int64 `json:"engine_async_promoted_conns,omitempty"`
	// EngineRequestsTotal is the engine's own final request count. The
	// walker's RequestsSent is the independent witness against it.
	EngineRequestsTotal int64 `json:"engine_requests_total,omitempty"`
	// PeakStandbyActiveConns is the most connections the adaptive
	// engine's standby half ever held. Zero on every other engine.
	PeakStandbyActiveConns int64 `json:"peak_standby_active_conns,omitempty"`
	// EngineErrorCount is the engine's final ErrorCount, and
	// EngineErrorClasses the eleven cause buckets celeris#646 derives it
	// from, keyed by their debugvars name. celeris assigns the total from
	// the buckets and keeps no separate running total, so
	// sum(EngineErrorClasses) == EngineErrorCount holds in the artifact
	// and a reader can check the split adds up without trusting it.
	//
	// A map and not named fields for the reason
	// [Tally.EngineZeroWitness] is one: celeris#646 leaves no generic
	// "bump the error count" call, so a new error branch has to name a
	// bucket, and this set will grow. A field-by-field literal is how
	// celeris#627 silently dropped ten fields. Absent means the refapp
	// published no engine metrics; present and zero means measured and
	// clean.
	//
	// Nothing here is gated. See report.ErrorClasses.
	EngineErrorCount   int64            `json:"engine_error_count,omitempty"`
	EngineErrorClasses map[string]int64 `json:"engine_error_classes,omitempty"`
	// EngineStandbyErrorCount is the share of EngineErrorCount the
	// adaptive engine's standby half contributed -- the same split
	// PeakStandbyActiveConns applies to the live gauge. Zero on every
	// other engine. Kept out of EngineErrorClasses on purpose: it cuts
	// the same total along a different axis, so it is not a member of
	// the sum.
	EngineStandbyErrorCount int64 `json:"engine_standby_error_count,omitempty"`
	// EngineCounters is every report.EngineCounters entry, keyed by its
	// debugvars name, reduced over the samples whose document carried the
	// engine block by its declared Kind: the highest reading of a running
	// maximum or a peak gauge, the last reading of every other kind
	// (recordEngineCounters says why). Most of it is what
	// probatorium#386 published and nothing downstream read until
	// probatorium#391: the celeris#647 hand-off outcomes, the celeris#607
	// recv-stall ledger, detach and zero-copy accounting.
	//
	// A map for the reason EngineZeroWitness is one. Absent means no sample
	// carried engine metrics; present and zero means measured.
	//
	// Nothing here is gated.
	EngineCounters map[string]int64 `json:"engine_counters,omitempty"`
	// NotJudged are the instrumented IDs whose every evaluation was a
	// skip -- typically the slope predicates in a cell shorter than
	// warm-up + window (15 min). They verified nothing and are excluded
	// from Passed; exported so a short cell's properties_passed cannot
	// be read as "the leak oracles passed".
	NotJudged []string `json:"not_judged,omitempty"`
	// NotJudgedByDesign is the subset of NotJudged this cell COULD NOT
	// have judged: the predicate declares a
	// [properties.Spec.MinObservation] longer than Observed. A 150 s
	// nightly cell never reaches I-MEM-1's 15 min, so that silence is
	// the tier's own definition, not a defect. The complement -- not
	// judged with the time to judge -- is what the absolute gate
	// reports as a coverage failure (probatorium#299).
	NotJudgedByDesign []string `json:"not_judged_by_design,omitempty"`
	// Observed is the loop's observation window: first to last poll
	// ATTEMPT. Failed polls count on purpose -- a refapp whose
	// /debug/vars dies five minutes into an hour-long cell must not
	// have its silent oracles excused as "the cell was too short".
	Observed time.Duration `json:"observed"`
	// SkippedReason is set when the loop itself never ran (e.g. the ssh
	// driver, whose remote refapp serves /debug/vars to loopback peers
	// only); Samples and Evaluations are 0 and the gate's
	// RequireProperties check is waived for the cell.
	SkippedReason string `json:"skipped_reason,omitempty"`
	// FailureSummaries maps a failed predicate ID to its FIRST violation
	// message.
	FailureSummaries map[string]string `json:"failure_summaries,omitempty"`
	// PerPredicate maps every evaluated ID to its violation count.
	PerPredicate map[string]int64 `json:"per_predicate,omitempty"`
	// Informational holds the informational twin of a predicate
	// ([properties.Spec.Shadow]) that declared a violation at least once,
	// keyed by the predicate's ID. NOT gated: nothing in Violations,
	// ViolationIDs, PerPredicate, Passed or Failed reads it.
	Informational map[string]ShadowTally `json:"informational,omitempty"`

	// IdleWindows is the highest orchestrator idle window observed (0 when
	// the cell never idled) and IdleBaselineGoroutines the goroutine count
	// at the end of the first one: I-MEM-2's reference level.
	IdleWindows            int   `json:"idle_windows"`
	IdleBaselineGoroutines int64 `json:"idle_baseline_goroutines"`

	// Baseline / end-of-run resource points for the soak summary.
	BaselineGoroutines int64 `json:"baseline_goroutines"`
	LastGoroutines     int64 `json:"last_goroutines"`
	FirstHeapInuse     int64 `json:"first_heap_inuse_bytes"`
	LastHeapInuse      int64 `json:"last_heap_inuse_bytes"`
	FirstRSS           int64 `json:"first_rss_bytes"`
	LastRSS            int64 `json:"last_rss_bytes"`
}

// ShadowTally is what an informational twin recorded in one cell.
type ShadowTally struct {
	// Label names the shadow rule.
	Label string `json:"label"`
	// Violations is the number of samples on which the shadow declared a
	// violation (after its Persist streak), counted like Tally.Violations.
	Violations int64 `json:"violations"`
	// AbsolvedEvaluations is the part of Violations on which the real
	// predicate declared none: what the rule change absolved.
	AbsolvedEvaluations int64 `json:"absolved_evaluations"`
	// Absolved is true when the shadow tripped and the real predicate
	// never did in this cell.
	Absolved bool `json:"absolved"`
	// FirstMessage is the shadow's first violation message.
	FirstMessage string `json:"first_message,omitempty"`
}

// Passed is the number of instrumented predicates that reached a
// verdict at least once and never failed. Predicates that only ever
// skipped (NotJudged) or have no data source (NotInstrumented) are not
// passes.
func (t Tally) Passed() int {
	if t.Samples == 0 {
		return 0
	}
	excluded := map[string]bool{}
	for _, id := range t.ViolationIDs {
		excluded[id] = true
	}
	for _, id := range t.NotInstrumented {
		excluded[id] = true
	}
	for _, id := range t.NotJudged {
		excluded[id] = true
	}
	n := 0
	for _, id := range t.Predicates {
		if !excluded[id] {
			n++
		}
	}
	return n
}

// Failed is the number of distinct predicates that failed at least once.
func (t Tally) Failed() int { return len(t.ViolationIDs) }

// Evaluator drives the selected predicates over a stream of snapshots.
// Not safe for concurrent use; the property loop owns one per cell.
type Evaluator struct {
	specs  []properties.Spec
	ctx    properties.Context
	tally  Tally
	per    map[string]int64 // declared violations per ID
	judged map[string]int64 // verdict-reaching evaluations per ID
	streak map[string]int   // consecutive failing evaluations per ID (Persist)
	// Informational twins (properties.Spec.Shadow): their own streaks and
	// counts, never mixed into per, judged, tally.Violations or the
	// gate's inputs.
	shadowStreak map[string]int
	shadow       map[string]*ShadowTally
	first        map[string]string // first violation message per ID
	// declared is the union of the refapp's celeris.instrumented_properties
	// over every sample. A union and not the last sample's value because a
	// poll that failed mid-run must not retract a declaration the refapp
	// already made.
	declared map[string]bool

	// firstPoll / lastPoll bound the observation window
	// (Tally.Observed) over poll ATTEMPTS, not successes.
	firstPoll, lastPoll time.Time

	// Engine-metric deltas behind Tally.MeanBytesPerReq. baseReqs/baseBytes
	// are taken at the first sample that carries a nonzero request count,
	// so the warm-up's zero-request samples cannot divide into the mean.
	haveBase            bool
	baseReqs, baseBytes int64
	lastReqs, lastBytes int64
}

// NewEvaluator returns an Evaluator over specs (typically
// SelectPredicates(tier)).
func NewEvaluator(specs []properties.Spec) *Evaluator {
	e := &Evaluator{
		specs:        specs,
		per:          map[string]int64{},
		judged:       map[string]int64{},
		streak:       map[string]int{},
		shadowStreak: map[string]int{},
		shadow:       map[string]*ShadowTally{},
		first:        map[string]string{},
		declared:     map[string]bool{},
	}
	for _, s := range specs {
		e.per[s.ID] = 0
	}
	return e
}

// RecordPollError counts a poll that produced no snapshot at time at.
// A dead poll still widens the observation window: an endpoint that
// goes away mid-cell must not make the cell look too short to have
// judged anything.
func (e *Evaluator) RecordPollError(at time.Time) {
	e.tally.PollErrors++
	e.attempt(at)
}

// attempt widens the observation window to cover a poll attempt at t.
func (e *Evaluator) attempt(t time.Time) {
	if t.IsZero() {
		return
	}
	if e.firstPoll.IsZero() || t.Before(e.firstPoll) {
		e.firstPoll = t
	}
	if t.After(e.lastPoll) {
		e.lastPoll = t
	}
	e.tally.Observed = e.lastPoll.Sub(e.firstPoll)
}

// Observe appends snap to the rolling History, updates the Context
// (RunStartedAt and BaselineGoroutines come from the FIRST observed
// sample -- the first successful poll after the refapp announced ready)
// and evaluates every spec. Returns the violations for this sample.
//
// A [properties.Skip] result is neither a pass nor a fail: it is
// counted in Tally.Skips, does not mark the predicate judged, and
// leaves its failing streak untouched. A failing result only becomes a
// violation once the predicate has failed on Spec.Persist consecutive
// verdicts (a pass resets the streak).
func (e *Evaluator) Observe(snap properties.Snapshot, now time.Time) []Violation {
	if e.tally.Samples == 0 {
		e.ctx.RunStartedAt = now
		e.ctx.BaselineGoroutines = snap.GoroutineCount
		e.tally.BaselineGoroutines = snap.GoroutineCount
		e.tally.FirstHeapInuse = snap.HeapInuseBytes
		e.tally.FirstRSS = snap.RSSBytes
	}
	e.tally.Samples++
	e.attempt(now)
	e.tally.LastGoroutines = snap.GoroutineCount
	e.tally.LastHeapInuse = snap.HeapInuseBytes
	if snap.RSSBytes > 0 {
		if e.tally.FirstRSS == 0 {
			e.tally.FirstRSS = snap.RSSBytes
		}
		e.tally.LastRSS = snap.RSSBytes
	}
	for _, id := range strings.Split(snap.InstrumentedProperties, ",") {
		if id = strings.TrimSpace(id); id != "" {
			e.declared[id] = true
		}
	}
	// Idle-window bookkeeping. Leaving the FIRST window fixes I-MEM-2's
	// baseline (the window's last sample is its most settled point) and
	// starts the sustained-load clock the slope warm-ups run from.
	if n := len(e.ctx.History); n > 0 {
		prev := e.ctx.History[n-1]
		if prev.IdleWindow == 1 && snap.IdleWindow == 0 && e.ctx.IdleBaselineGoroutines == 0 {
			e.ctx.IdleBaselineGoroutines = prev.GoroutineCount
			e.ctx.LoadStartedAt = now
			e.tally.IdleBaselineGoroutines = prev.GoroutineCount
		}
	}
	e.ctx.IdleWindow = snap.IdleWindow
	e.ctx.IdleMode = snap.IdleWindow > 0
	if snap.IdleWindow > e.tally.IdleWindows {
		e.tally.IdleWindows = snap.IdleWindow
	}
	if snap.AdaptiveSwitches > e.tally.AdaptiveSwitches {
		e.tally.AdaptiveSwitches = snap.AdaptiveSwitches
	}
	if snap.EngineWorkers > 0 {
		if cpw := float64(snap.ActiveConns) / float64(snap.EngineWorkers); cpw > e.tally.PeakConnsPerWorker {
			e.tally.PeakConnsPerWorker = cpw
		}
	}
	// Monotonic engine counters: the last reading is the cell total.
	// Guarded with max() rather than plain assignment so a poll that
	// returned a zero snapshot cannot retract a total already observed.
	e.tally.EngineAcceptCount = max(e.tally.EngineAcceptCount, snap.EngineAcceptCount)
	e.tally.EngineCloseCount = max(e.tally.EngineCloseCount, snap.EngineCloseCount)
	e.tally.EngineTransplantDetached = max(e.tally.EngineTransplantDetached, snap.EngineTransplantDetached)
	e.tally.EngineTransplantAdopted = max(e.tally.EngineTransplantAdopted, snap.EngineTransplantAdopted)
	e.tally.EngineAsyncPromotedConns = max(e.tally.EngineAsyncPromotedConns, snap.EngineAsyncPromotedConns)
	e.tally.EngineRequestsTotal = max(e.tally.EngineRequestsTotal, snap.EngineRequestsTotal)
	e.tally.PeakStandbyActiveConns = max(e.tally.PeakStandbyActiveConns, snap.EngineStandbyActiveConns)
	e.tally.EngineErrorCount = max(e.tally.EngineErrorCount, snap.EngineErrorCount)
	e.tally.EngineStandbyErrorCount = max(e.tally.EngineStandbyErrorCount, snap.EngineStandbyErrorCount)
	e.recordZeroWitnesses(snap)
	e.recordErrorClasses(snap)
	e.recordEngineCounters(snap)
	if snap.EngineRequestsTotal > 0 {
		bytes := snap.EngineBytesRead + snap.EngineBytesWritten
		if !e.haveBase {
			e.haveBase = true
			e.baseReqs, e.baseBytes = snap.EngineRequestsTotal, bytes
		}
		e.lastReqs, e.lastBytes = snap.EngineRequestsTotal, bytes
		if dr := e.lastReqs - e.baseReqs; dr > 0 {
			e.tally.MeanBytesPerReq = float64(e.lastBytes-e.baseBytes) / float64(dr)
		}
	}
	e.ctx.Now = now
	e.ctx.History = append(e.ctx.History, snap)
	if len(e.ctx.History) > HistoryCap {
		e.ctx.History = e.ctx.History[len(e.ctx.History)-HistoryCap:]
	}

	var out []Violation
	for _, s := range e.specs {
		v, declared := e.evalSpec(s, &snap)
		if declared {
			out = append(out, v)
		}
		if s.Shadow != nil {
			e.observeShadow(s, &snap, declared)
		}
	}
	return out
}

// evalSpec runs one predicate over the current context and reports the
// violation it declares on this sample, if any.
func (e *Evaluator) evalSpec(s properties.Spec, snap *properties.Snapshot) (Violation, bool) {
	ok, msg := s.Predicate(snap, e.ctx)
	if properties.IsSkip(ok, msg) {
		e.tally.Skips++
		return Violation{}, false
	}
	e.tally.Evaluations++
	e.judged[s.ID]++
	if ok {
		e.streak[s.ID] = 0
		return Violation{}, false
	}
	e.streak[s.ID]++
	if e.streak[s.ID] < s.Persist {
		return Violation{}, false
	}
	e.tally.Violations++
	first := e.per[s.ID] == 0
	e.per[s.ID]++
	if first {
		e.first[s.ID] = msg
	}
	return Violation{ID: s.ID, Message: msg, Snapshot: *snap, First: first}, true
}

// observeShadow runs the informational twin of s through its own Persist
// streak. declared says whether s itself declared a violation on this
// sample; a sample on which the shadow declares one and s does not is an
// absolved evaluation. Nothing here reaches the gate.
func (e *Evaluator) observeShadow(s properties.Spec, snap *properties.Snapshot, declared bool) {
	ok, msg := s.Shadow.Predicate(snap, e.ctx)
	if properties.IsSkip(ok, msg) {
		return
	}
	if ok {
		e.shadowStreak[s.ID] = 0
		return
	}
	e.shadowStreak[s.ID]++
	if e.shadowStreak[s.ID] < s.Persist {
		return
	}
	t := e.shadow[s.ID]
	if t == nil {
		t = &ShadowTally{Label: s.Shadow.Label, FirstMessage: msg}
		e.shadow[s.ID] = t
	}
	t.Violations++
	if !declared {
		t.AbsolvedEvaluations++
	}
}

// Context returns a copy of the current [properties.Context] (History
// shares the backing array; callers must not mutate it).
// recordZeroWitnesses keeps the highest value each witness reached. The
// counters are cumulative, so the peak is the cell total; max() rather than
// assignment so a failed poll's zero snapshot cannot retract a reading.
func (e *Evaluator) recordZeroWitnesses(snap properties.Snapshot) {
	if e.tally.EngineZeroWitness == nil {
		// Seed every declared witness at zero, so the artifact records
		// the full set the cell was watched against rather than only the
		// ones that fired. An absent key would otherwise be ambiguous
		// between "clean" and "this build has no such counter", which is
		// the exact ambiguity that let celeris#484's witnesses read as a
		// structural zero on the adaptive engine for as long as they did.
		//
		// A zero here still means "the counter read zero", not "the
		// engine published it": a refapp whose engine metrics are absent
		// reads zero for everything. The gate separates the two by
		// requiring the cell to have reported a nonzero worker count
		// before it credits the witnesses as measured.
		e.tally.EngineZeroWitness = make(map[string]int64, len(report.ZeroWitnessMeaning))
		for k := range report.ZeroWitnessMeaning {
			e.tally.EngineZeroWitness[k] = 0
		}
	}
	for k, v := range map[string]int64{
		"engine_transplant_adopt_slot_occupied": snap.EngineTransplantAdoptSlotOccupied,
		"engine_close_missing_conn_state":       snap.EngineCloseMissingConnState,
		"engine_recv_double_armed":              snap.EngineRecvDoubleArmed,
		"engine_recv_cqe_unaccounted":           snap.EngineRecvCQEUnaccounted,
		"engine_recv_sq_full":                   snap.EngineRecvSQFull,
		"engine_recv_stall_episodes":            snap.EngineRecvStallEpisodes,
	} {
		if v > e.tally.EngineZeroWitness[k] {
			e.tally.EngineZeroWitness[k] = v
		}
	}
}

// recordErrorClasses keeps the highest value each celeris#646 cause bucket
// reached. Same shape and same reasoning as recordZeroWitnesses -- the
// counters are cumulative, so the peak is the cell total, and max() rather
// than assignment so a failed poll's zero snapshot cannot retract a reading.
//
// What it is NOT is a judgement. Every bucket here counts something a
// correct engine does under load, so nothing reads these to fail a cell;
// they exist so the next nightly can say WHICH branch produced an adaptive
// cell's 421 errors instead of only that neither sub-engine alone accounts
// for them (celeris#645).
func (e *Evaluator) recordErrorClasses(snap properties.Snapshot) {
	if e.tally.EngineErrorClasses == nil {
		// Seed every declared bucket at zero, so the artifact records the
		// full set the cell was measured against rather than only the
		// ones that moved -- an absent key would otherwise be ambiguous
		// between "clean" and "this build has no such bucket".
		e.tally.EngineErrorClasses = make(map[string]int64, len(report.ErrorClasses))
		for k := range report.ErrorClasses {
			e.tally.EngineErrorClasses[k] = 0
		}
	}
	for k, v := range map[string]int64{
		"engine_error_accept_fd_limit":   snap.EngineErrorAcceptFDLimit,
		"engine_error_accept_cancelled":  snap.EngineErrorAcceptCancelled,
		"engine_error_accept_other":      snap.EngineErrorAcceptOther,
		"engine_error_conn_table_cap":    snap.EngineErrorConnTableCap,
		"engine_error_conn_register":     snap.EngineErrorConnRegister,
		"engine_error_listener_recreate": snap.EngineErrorListenerRecreate,
		"engine_error_transplant_adopt":  snap.EngineErrorTransplantAdopt,
		"engine_error_send_peer_gone":    snap.EngineErrorSendPeerGone,
		"engine_error_send":              snap.EngineErrorSend,
		"engine_error_request_body":      snap.EngineErrorRequestBody,
		"engine_error_handler":           snap.EngineErrorHandler,
	} {
		if v > e.tally.EngineErrorClasses[k] {
			e.tally.EngineErrorClasses[k] = v
		}
	}
}

// recordEngineCounters reduces, for every report.EngineCounters entry, the
// readings of the samples whose document carried the engine block, by the
// Kind the entry declares (reduceEngineCounter).
//
// Never a sum. Every counter here is cumulative, an engine-side running
// maximum, a gauge, a peak gauge or static, so one reading already IS the
// cell's value: summing samples multiplies it by the sample count, and
// summing a *_max_nanos manufactures an episode nothing observed. A running
// maximum keeps its highest reading, the one rule report.CounterRunningMax
// allows, and so does a peak gauge (report.CounterPeakGauge); every other
// kind keeps its last. For the cumulative counters and the running maxima the
// two agree while nothing resets mid-cell (celeris's adaptive engine builds
// each sub-engine at most once and never replaces it), and max is what keeps
// a running maximum right if that ever stops being true. For the gauges,
// last is the reading that keeps a persistent drift visible in either
// direction, where a peak would hide the negative one. The peak gauges,
// which cannot go negative, keep the peak for the opposite reason. For
// celeris#687's residual gauges the question is whether any switch left
// residue standing, and only a zero peak answers it for every switch the cell
// made. For celeris#812's held send-buffer gauges it is whether a hold stood
// at all, and the most heap the holds kept alive.
//
// A sample whose document carried no engine block (EngineName empty) is
// skipped rather than recorded, since every engine key in it was absent and
// an absent key parses as zero -- exactly the reading max() exists to stop
// retracting a total. The map is created at the first sample that does carry
// one, so an absent map means never measured and a present zero means
// measured zero.
func (e *Evaluator) recordEngineCounters(snap properties.Snapshot) {
	if snap.EngineName == "" {
		return
	}
	if e.tally.EngineCounters == nil {
		e.tally.EngineCounters = make(map[string]int64, len(report.EngineCounters))
	}
	for k, v := range map[string]int64{
		"engine_transplant_handoff_refused":       snap.EngineTransplantHandoffRefused,
		"engine_transplant_drain_stopped":         snap.EngineTransplantDrainStopped,
		"engine_transplant_stranded":              snap.EngineTransplantStranded,
		"engine_transplant_adopt_refused":         snap.EngineTransplantAdoptRefused,
		"engine_recv_resume_while_cancel_pending": snap.EngineRecvResumeWhileCancelPending,
		"engine_recv_resume_while_recv_in_flight": snap.EngineRecvResumeWhileRecvInFlight,
		"engine_recv_arm_declined":                snap.EngineRecvArmDeclined,
		"engine_recv_stall_nanos":                 snap.EngineRecvStallNanos,
		"engine_recv_stall_max_nanos":             snap.EngineRecvStallMaxNanos,
		"engine_recv_linked_arms":                 snap.EngineRecvLinkedArms,
		"engine_recv_linked_blocked_nanos":        snap.EngineRecvLinkedBlockedNanos,
		"engine_recv_linked_blocked_max_nanos":    snap.EngineRecvLinkedBlockedMaxNanos,
		"engine_detached_conns":                   snap.EngineDetachedConns,
		"engine_detach_window_closes":             snap.EngineDetachWindowCloses,
		"engine_zc_sends_submitted":               snap.EngineZCSendsSubmitted,
		"engine_zc_notifs":                        snap.EngineZCNotifs,
		"engine_inline_bytes":                     snap.EngineInlineBytes,
		"engine_ring_bytes":                       snap.EngineRingBytes,
		"engine_async_routes":                     snap.EngineAsyncRoutes,
		"engine_standby_close_count":              snap.EngineStandbyCloseCount,
		"engine_workers":                          snap.EngineWorkers,
		"engine_bytes_read":                       snap.EngineBytesRead,
		"engine_bytes_written":                    snap.EngineBytesWritten,
		// The celeris#657 hand-off counters celeris 9f4d89b added.
		"engine_stale_recv_data_closed":        snap.EngineStaleRecvDataClosed,
		"engine_stale_recv_data_transplanted":  snap.EngineStaleRecvDataTransplanted,
		"engine_stale_recv_data_unattributed":  snap.EngineStaleRecvDataUnattributed,
		"engine_transplant_handoff_in_flight":  snap.EngineTransplantHandoffInFlight,
		"engine_transplant_held":               snap.EngineTransplantHeld,
		"engine_transplant_reaps":              snap.EngineTransplantReaps,
		"engine_transplant_reap_misses":        snap.EngineTransplantReapMisses,
		"engine_transplant_hold_rescued":       snap.EngineTransplantHoldRescued,
		"engine_transplant_double_claim":       snap.EngineTransplantDoubleClaim,
		"engine_transplant_claim_deferred":     snap.EngineTransplantClaimDeferred,
		"engine_transplant_reap_failed":        snap.EngineTransplantReapFailed,
		"engine_transplant_reap_unsupported":   snap.EngineTransplantReapUnsupported,
		"engine_transplant_sweep_passes":       snap.EngineTransplantSweepPasses,
		"engine_transplant_residual_detached":  snap.EngineTransplantResidualDetached,
		"engine_transplant_residual_h2":        snap.EngineTransplantResidualH2,
		"engine_transplant_residual_pinned":    snap.EngineTransplantResidualPinned,
		"engine_transplant_residual_unstarted": snap.EngineTransplantResidualUnstarted,
		"engine_transplant_residual_busy":      snap.EngineTransplantResidualBusy,
		// The celeris#685 close-path counters celeris 3e7abba added.
		"engine_close_fd_deferred": snap.EngineCloseFDDeferred,
		"engine_close_fd_forced":   snap.EngineCloseFDForced,
		// The MaxConns rejections celeris 528964e6 added.
		"engine_conn_limit_rejected": snap.EngineConnLimitRejected,
		// The celeris#812 held SEND_ZC send buffers celeris e2508c7 added.
		"engine_close_zc_notif_held":       snap.EngineCloseZCNotifHeld,
		"engine_close_zc_notif_held_now":   snap.EngineCloseZCNotifHeldNow,
		"engine_close_zc_notif_held_bytes": snap.EngineCloseZCNotifHeldBytes,
		"engine_close_zc_notif_forced":     snap.EngineCloseZCNotifForced,
		"engine_shutdown_zc_buf_retained":  snap.EngineShutdownZCBufRetained,
	} {
		held, seen := e.tally.EngineCounters[k]
		e.tally.EngineCounters[k] = reduceEngineCounter(report.EngineCounters[k].Kind, held, seen, v)
	}
}

// reduceEngineCounter folds one engine reading into the value the tally holds
// for a counter of the given kind; the first reading is taken as it is.
// TestEachEngineCounterIsReducedByItsDeclaredKind holds every case to the rule
// its kind declares, over readings where sum, max, first and last all differ.
func reduceEngineCounter(kind report.EngineCounterKind, held int64, seen bool, reading int64) int64 {
	if !seen {
		return reading
	}
	switch kind {
	case report.CounterRunningMax:
		return max(held, reading)
	case report.CounterCumulative:
		return reading
	case report.CounterGauge:
		return reading
	case report.CounterStatic:
		return reading
	case report.CounterPeakGauge:
		return max(held, reading)
	default:
		// Unreachable for a recorded counter: every one is declared with one
		// of the five kinds (TestEachEngineCounterIsDeclaredAndReadsItsOwnKey).
		return reading
	}
}

func (e *Evaluator) Context() properties.Context { return e.ctx }

// Tally returns the current summary.
func (e *Evaluator) Tally() Tally {
	t := e.tally
	t.Predicates = make([]string, 0, len(e.specs))
	t.PerPredicate = make(map[string]int64, len(e.specs))
	for _, s := range e.specs {
		t.Predicates = append(t.Predicates, s.ID)
		t.PerPredicate[s.ID] = e.per[s.ID]
		_, declaredOnly := DeclaredOnly[s.ID]
		if _, ok := Uninstrumented[s.ID]; ok {
			t.NotInstrumented = append(t.NotInstrumented, s.ID)
		} else if declaredOnly && !e.declared[s.ID] {
			// This refapp does not install the middleware, so its
			// counters are structurally zero -- a pass here would mean
			// nothing.
			t.NotInstrumented = append(t.NotInstrumented, s.ID)
		} else if s.ID == properties.IMEM4.ID && e.tally.LastRSS == 0 {
			// RSS was never sampled (no pid, non-linux, remote refapp):
			// I-MEM-4 skipped on every tick and verified nothing.
			t.NotInstrumented = append(t.NotInstrumented, s.ID)
		} else if e.tally.Samples > 0 && e.judged[s.ID] == 0 {
			// Instrumented, but every evaluation was a skip: the cell
			// ended before the predicate's window was judgeable.
			t.NotJudged = append(t.NotJudged, s.ID)
			if s.MinObservation > 0 && t.Observed < s.MinObservation {
				t.NotJudgedByDesign = append(t.NotJudgedByDesign, s.ID)
			}
		}
		if n := e.per[s.ID]; n > 0 {
			t.ViolationIDs = append(t.ViolationIDs, s.ID)
			if t.FailureSummaries == nil {
				t.FailureSummaries = map[string]string{}
			}
			t.FailureSummaries[s.ID] = e.first[s.ID]
		}
	}
	for id, sh := range e.shadow {
		if t.Informational == nil {
			t.Informational = map[string]ShadowTally{}
		}
		c := *sh
		c.Absolved = e.per[id] == 0
		t.Informational[id] = c
	}
	sort.Strings(t.Predicates)
	sort.Strings(t.NotInstrumented)
	sort.Strings(t.NotJudged)
	sort.Strings(t.NotJudgedByDesign)
	sort.Strings(t.ViolationIDs)
	return t
}
