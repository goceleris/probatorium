// Package checker is the snapshot-driven property evaluator shared by
// the in-process Tier 1 property loop (validation/propertyloop.go) and
// the standalone cmd/validator-checker binary.
//
// It owns three things:
//
//   - Poll / PollValidationSocket: fetch one [properties.Snapshot] from
//     a refapp's /debug/vars document (and, when present, from the
//     validation-build unix socket).
//   - ReadRSS: the /proc/<pid>/status VmRSS sample that feeds I-MEM-4.
//   - Evaluator: the rolling History, the [properties.Context]
//     bookkeeping (RunStartedAt, BaselineGoroutines) and the
//     per-predicate pass/violation tally.
//
// Keeping this in one package means there is exactly one parser and
// one evaluation loop, so the binary and the orchestrator cannot drift.
package checker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/goceleris/probatorium/validation/properties"
)

// DebugVarsKeys documents the /debug/vars JSON keys Poll reads. The
// refapps publish exactly this shape (validation/refapp/internal/
// debugvars); anything else parses as zero.
//
//	{
//	  "goroutines":                  int,     // runtime.NumGoroutine
//	  "celeris.accepted_conn_total": int,     // Config.OnConnect count
//	  "celeris.closed_conn_total":   int,     // Config.OnDisconnect count
//	  "celeris.active_conns":        int,     // EngineMetrics.ActiveConnections
//	  "celeris.panic_count":         int,     // recovered panics
//	  "celeris.adaptive_switches":   int,     // EngineMetrics.AdaptiveSwitches
//	  "memstats": { "HeapInuse": int, "HeapAlloc": int, ... }  // runtime.MemStats
//
//	  // Middleware oracles -- present in every document, but only the
//	  // refapps that install the matching middleware ever move them (and
//	  // only those refapps name the predicate in instrumented_properties).
//	  "celeris.session_owner_mismatches":   int, // id→owner ledger crossings
//	  "celeris.sessions_created_total":     int,
//	  "celeris.sessions_expired_total":     int,
//	  "celeris.session_cookie_drops":       int, // session.DroppedCookies()
//	  "celeris.ratelimit_allowed":          int,
//	  "celeris.ratelimit_rejected":         int,
//	  "celeris.ratelimit_token_violations": int, // shadow token-bucket bound
//	  "celeris.jwt_validated_ok":           int,
//	  "celeris.jwt_validated_fail":         int,
//	  "celeris.jwt_late_admits":            int, // admitted past exp
//	  "celeris.instrumented_properties":    string, // "I-MW-JWT,I-MW-SESSION"
//	}
//
// A missing key parses as zero, which is indistinguishable from a clean
// counter -- that is what made nine predicates read as healthy through two
// soaks (probatorium#297). instrumented_properties is what tells the two
// apart: it is the refapp's own statement of what it can judge, and the
// evaluator reports anything absent from it as not-instrumented rather than
// as passed.
//
// Split on "," and trim: the guards compare it as a SET, because a substring
// test cannot tell celeris.engine_error_send from
// celeris.engine_error_send_peer_gone.
const DebugVarsKeys = "goroutines, celeris.accepted_conn_total, celeris.closed_conn_total, celeris.active_conns, celeris.panic_count, celeris.adaptive_switches, celeris.engine_error_count, celeris.engine, celeris.oldest_open_conn_last_byte_age_ms, celeris.open_conns_tracked, celeris.checkptr_build, memstats.HeapInuse, memstats.HeapAlloc, memstats.HeapObjects, memstats.HeapIdle, memstats.HeapReleased, memstats.StackInuse, celeris.session_owner_mismatches, celeris.sessions_created_total, celeris.sessions_expired_total, celeris.session_cookie_drops, celeris.ratelimit_allowed, celeris.ratelimit_rejected, celeris.ratelimit_token_violations, celeris.jwt_validated_ok, celeris.jwt_validated_fail, celeris.jwt_late_admits, celeris.instrumented_properties, celeris.driver_writes_issued, celeris.driver_reads_issued, celeris.driver_read_hits, celeris.driver_read_misses, celeris.validation_build, celeris.iouring_sqe_corruptions, celeris.race_build, celeris.engine_workers, celeris.engine_requests_total, celeris.engine_bytes_read, celeris.engine_bytes_written, celeris.engine_accept_count, celeris.engine_close_count, celeris.engine_async_promoted_conns, celeris.engine_standby_active_conns, celeris.engine_standby_close_count, celeris.engine_transplant_detached, celeris.engine_transplant_adopted, celeris.engine_transplant_adopt_slot_occupied, celeris.engine_close_missing_conn_state, celeris.engine_recv_double_armed, celeris.engine_recv_cqe_unaccounted, celeris.engine_recv_sq_full, celeris.engine_recv_stall_episodes, celeris.engine_error_accept_fd_limit, celeris.engine_error_accept_cancelled, celeris.engine_error_accept_other, celeris.engine_error_conn_table_cap, celeris.engine_error_conn_register, celeris.engine_error_listener_recreate, celeris.engine_error_transplant_adopt, celeris.engine_error_send_peer_gone, celeris.engine_error_send, celeris.engine_error_request_body, celeris.engine_error_handler, celeris.engine_standby_error_count, celeris.engine_transplant_handoff_refused, celeris.engine_transplant_drain_stopped, celeris.engine_transplant_stranded, celeris.engine_transplant_adopt_refused, celeris.engine_recv_resume_while_cancel_pending, celeris.engine_recv_resume_while_recv_in_flight, celeris.engine_recv_arm_declined, celeris.engine_recv_stall_nanos, celeris.engine_recv_stall_max_nanos, celeris.engine_recv_linked_arms, celeris.engine_recv_linked_blocked_nanos, celeris.engine_recv_linked_blocked_max_nanos, celeris.engine_detached_conns, celeris.engine_detach_window_closes, celeris.engine_zc_sends_submitted, celeris.engine_zc_notifs, celeris.engine_inline_bytes, celeris.engine_ring_bytes, celeris.engine_async_routes, celeris.engine_stale_recv_data_closed, celeris.engine_stale_recv_data_transplanted, celeris.engine_stale_recv_data_unattributed, celeris.engine_transplant_handoff_in_flight, celeris.engine_transplant_held, celeris.engine_transplant_reaps, celeris.engine_transplant_reap_misses, celeris.engine_transplant_hold_rescued, celeris.engine_transplant_double_claim, celeris.engine_transplant_claim_deferred, celeris.engine_transplant_reap_failed, celeris.engine_transplant_reap_unsupported, celeris.engine_transplant_sweep_passes, celeris.engine_transplant_residual_detached, celeris.engine_transplant_residual_h2, celeris.engine_transplant_residual_pinned, celeris.engine_transplant_residual_unstarted, celeris.engine_transplant_residual_busy, celeris.engine_close_fd_deferred, celeris.engine_close_fd_forced, celeris.engine_conn_limit_rejected, celeris.engine_close_zc_notif_held, celeris.engine_close_zc_notif_held_now, celeris.engine_close_zc_notif_held_bytes, celeris.engine_close_zc_notif_forced, celeris.engine_shutdown_zc_buf_retained"

// EngineKeysNotParsed names the published engine.EngineMetrics keys
// ParseDebugVars deliberately does not read, each with its reason.
//
// The published set is validation/internal/enginekeys, generated from the
// struct at the celeris the refapps pin. TestParseDebugVarsReadsEveryPublishedEngineKey
// fails on any key that is neither parsed into a Snapshot field of its own
// nor listed here, and on any entry here that names a key no longer
// published, so an excuse cannot outlive its field.
//
// EMPTY: every published key is parsed. Its one entry was
// celeris.engine_throughput, the float Throughput no engine ever assigned
// (celeris#653); celeris removed the field before v1.6.0 (celeris#830,
// celeris#894), and the refapps stopped publishing the key with it
// (probatorium#480). A request rate is the delta of engine_requests_total
// between adjacent series rows.
var EngineKeysNotParsed = map[string]string{}

// Poll fetches url and projects the /debug/vars document into a
// [properties.Snapshot] stamped with t. Missing keys default to zero.
// A transport, HTTP-status, read or parse failure returns the stamped
// zero snapshot AND a non-nil error so callers can count dead polls
// instead of mistaking them for a healthy all-zero process.
func Poll(ctx context.Context, hc *http.Client, url string, t time.Time) (properties.Snapshot, error) {
	snap := properties.Snapshot{TS: t.Unix()}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return snap, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return snap, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, resp.Body)
		return snap, fmt.Errorf("%s: status %d", url, resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return snap, err
	}
	if err := ParseDebugVars(body, &snap); err != nil {
		return snap, err
	}
	return snap, nil
}

// ParseDebugVars decodes one /debug/vars document into snap (TS and any
// field the document does not carry are left untouched).
func ParseDebugVars(body []byte, snap *properties.Snapshot) error {
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		return fmt.Errorf("parse /debug/vars: %w", err)
	}
	snap.GoroutineCount = readInt64(doc, "goroutines")
	snap.AcceptedConnTotal = readInt64(doc, "celeris.accepted_conn_total")
	snap.ClosedConnTotal = readInt64(doc, "celeris.closed_conn_total")
	snap.ActiveConns = readInt64(doc, "celeris.active_conns")
	snap.PanicCount = readInt64(doc, "celeris.panic_count")
	snap.AdaptiveSwitches = readInt64(doc, "celeris.adaptive_switches")
	snap.EngineErrorCount = readInt64(doc, "celeris.engine_error_count")
	// The eleven cause buckets EngineErrorCount is the sum of, plus the
	// adaptive engine's share-by-sub-engine split (celeris#646). Read on
	// every engine: a bucket that is structurally zero on one engine and
	// nonzero on another is exactly the asymmetry celeris#645 is about,
	// and it is only visible if both are parsed.
	snap.EngineErrorAcceptFDLimit = readInt64(doc, "celeris.engine_error_accept_fd_limit")
	snap.EngineErrorAcceptCancelled = readInt64(doc, "celeris.engine_error_accept_cancelled")
	snap.EngineErrorAcceptOther = readInt64(doc, "celeris.engine_error_accept_other")
	snap.EngineErrorConnTableCap = readInt64(doc, "celeris.engine_error_conn_table_cap")
	snap.EngineErrorConnRegister = readInt64(doc, "celeris.engine_error_conn_register")
	snap.EngineErrorListenerRecreate = readInt64(doc, "celeris.engine_error_listener_recreate")
	snap.EngineErrorTransplantAdopt = readInt64(doc, "celeris.engine_error_transplant_adopt")
	snap.EngineErrorSendPeerGone = readInt64(doc, "celeris.engine_error_send_peer_gone")
	snap.EngineErrorSend = readInt64(doc, "celeris.engine_error_send")
	snap.EngineErrorRequestBody = readInt64(doc, "celeris.engine_error_request_body")
	snap.EngineErrorHandler = readInt64(doc, "celeris.engine_error_handler")
	snap.EngineStandbyErrorCount = readInt64(doc, "celeris.engine_standby_error_count")
	snap.EngineWorkers = readInt64(doc, "celeris.engine_workers")
	snap.EngineRequestsTotal = readInt64(doc, "celeris.engine_requests_total")
	snap.EngineBytesRead = readInt64(doc, "celeris.engine_bytes_read")
	snap.EngineBytesWritten = readInt64(doc, "celeris.engine_bytes_written")
	snap.EngineAcceptCount = readInt64(doc, "celeris.engine_accept_count")
	snap.EngineCloseCount = readInt64(doc, "celeris.engine_close_count")
	snap.EngineAsyncPromotedConns = readInt64(doc, "celeris.engine_async_promoted_conns")
	snap.EngineStandbyActiveConns = readInt64(doc, "celeris.engine_standby_active_conns")
	snap.EngineStandbyCloseCount = readInt64(doc, "celeris.engine_standby_close_count")
	snap.EngineTransplantDetached = readInt64(doc, "celeris.engine_transplant_detached")
	snap.EngineTransplantAdopted = readInt64(doc, "celeris.engine_transplant_adopted")
	snap.EngineTransplantAdoptSlotOccupied = readInt64(doc, "celeris.engine_transplant_adopt_slot_occupied")
	snap.EngineCloseMissingConnState = readInt64(doc, "celeris.engine_close_missing_conn_state")
	snap.EngineRecvDoubleArmed = readInt64(doc, "celeris.engine_recv_double_armed")
	snap.EngineRecvCQEUnaccounted = readInt64(doc, "celeris.engine_recv_cqe_unaccounted")
	snap.EngineRecvSQFull = readInt64(doc, "celeris.engine_recv_sq_full")
	snap.EngineRecvStallEpisodes = readInt64(doc, "celeris.engine_recv_stall_episodes")
	// The keys probatorium#386 published and nothing parsed until
	// probatorium#391. Every published key is read (EngineKeysNotParsed is
	// empty), and TestParseDebugVarsReadsEveryPublishedEngineKey holds this
	// block to the published set rather than to this list.
	snap.EngineTransplantHandoffRefused = readInt64(doc, "celeris.engine_transplant_handoff_refused")
	snap.EngineTransplantDrainStopped = readInt64(doc, "celeris.engine_transplant_drain_stopped")
	snap.EngineTransplantStranded = readInt64(doc, "celeris.engine_transplant_stranded")
	snap.EngineTransplantAdoptRefused = readInt64(doc, "celeris.engine_transplant_adopt_refused")
	snap.EngineRecvResumeWhileCancelPending = readInt64(doc, "celeris.engine_recv_resume_while_cancel_pending")
	snap.EngineRecvResumeWhileRecvInFlight = readInt64(doc, "celeris.engine_recv_resume_while_recv_in_flight")
	snap.EngineRecvArmDeclined = readInt64(doc, "celeris.engine_recv_arm_declined")
	snap.EngineRecvStallNanos = readInt64(doc, "celeris.engine_recv_stall_nanos")
	snap.EngineRecvStallMaxNanos = readInt64(doc, "celeris.engine_recv_stall_max_nanos")
	snap.EngineRecvLinkedArms = readInt64(doc, "celeris.engine_recv_linked_arms")
	snap.EngineRecvLinkedBlockedNanos = readInt64(doc, "celeris.engine_recv_linked_blocked_nanos")
	snap.EngineRecvLinkedBlockedMaxNanos = readInt64(doc, "celeris.engine_recv_linked_blocked_max_nanos")
	snap.EngineDetachedConns = readInt64(doc, "celeris.engine_detached_conns")
	snap.EngineDetachWindowCloses = readInt64(doc, "celeris.engine_detach_window_closes")
	snap.EngineZCSendsSubmitted = readInt64(doc, "celeris.engine_zc_sends_submitted")
	snap.EngineZCNotifs = readInt64(doc, "celeris.engine_zc_notifs")
	snap.EngineInlineBytes = readInt64(doc, "celeris.engine_inline_bytes")
	snap.EngineRingBytes = readInt64(doc, "celeris.engine_ring_bytes")
	snap.EngineAsyncRoutes = readInt64(doc, "celeris.engine_async_routes")
	// The celeris#657 hand-off counters celeris 9f4d89b added (celeris#676,
	// #681, #687), under the same guard.
	snap.EngineStaleRecvDataClosed = readInt64(doc, "celeris.engine_stale_recv_data_closed")
	snap.EngineStaleRecvDataTransplanted = readInt64(doc, "celeris.engine_stale_recv_data_transplanted")
	snap.EngineStaleRecvDataUnattributed = readInt64(doc, "celeris.engine_stale_recv_data_unattributed")
	snap.EngineTransplantHandoffInFlight = readInt64(doc, "celeris.engine_transplant_handoff_in_flight")
	snap.EngineTransplantHeld = readInt64(doc, "celeris.engine_transplant_held")
	snap.EngineTransplantReaps = readInt64(doc, "celeris.engine_transplant_reaps")
	snap.EngineTransplantReapMisses = readInt64(doc, "celeris.engine_transplant_reap_misses")
	snap.EngineTransplantHoldRescued = readInt64(doc, "celeris.engine_transplant_hold_rescued")
	snap.EngineTransplantDoubleClaim = readInt64(doc, "celeris.engine_transplant_double_claim")
	snap.EngineTransplantClaimDeferred = readInt64(doc, "celeris.engine_transplant_claim_deferred")
	snap.EngineTransplantReapFailed = readInt64(doc, "celeris.engine_transplant_reap_failed")
	snap.EngineTransplantReapUnsupported = readInt64(doc, "celeris.engine_transplant_reap_unsupported")
	// The celeris#685 close-path counters celeris 3e7abba added.
	snap.EngineCloseFDDeferred = readInt64(doc, "celeris.engine_close_fd_deferred")
	snap.EngineCloseFDForced = readInt64(doc, "celeris.engine_close_fd_forced")
	// The MaxConns rejections celeris 528964e6 added.
	snap.EngineConnLimitRejected = readInt64(doc, "celeris.engine_conn_limit_rejected")
	// The held SEND_ZC send buffers of closed connections (celeris#812,
	// celeris e2508c7). HeldNow and HeldBytes are gauges.
	snap.EngineCloseZCNotifHeld = readInt64(doc, "celeris.engine_close_zc_notif_held")
	snap.EngineCloseZCNotifHeldNow = readInt64(doc, "celeris.engine_close_zc_notif_held_now")
	snap.EngineCloseZCNotifHeldBytes = readInt64(doc, "celeris.engine_close_zc_notif_held_bytes")
	snap.EngineCloseZCNotifForced = readInt64(doc, "celeris.engine_close_zc_notif_forced")
	snap.EngineShutdownZCBufRetained = readInt64(doc, "celeris.engine_shutdown_zc_buf_retained")
	snap.EngineTransplantSweepPasses = readInt64(doc, "celeris.engine_transplant_sweep_passes")
	snap.EngineTransplantResidualDetached = readInt64(doc, "celeris.engine_transplant_residual_detached")
	snap.EngineTransplantResidualH2 = readInt64(doc, "celeris.engine_transplant_residual_h2")
	snap.EngineTransplantResidualPinned = readInt64(doc, "celeris.engine_transplant_residual_pinned")
	snap.EngineTransplantResidualUnstarted = readInt64(doc, "celeris.engine_transplant_residual_unstarted")
	snap.EngineTransplantResidualBusy = readInt64(doc, "celeris.engine_transplant_residual_busy")
	snap.OldestOpenConnLastByteAgeMs = readInt64(doc, "celeris.oldest_open_conn_last_byte_age_ms")
	snap.OpenConnsTracked = readInt64(doc, "celeris.open_conns_tracked")
	if b, ok := doc["celeris.checkptr_build"].(bool); ok {
		snap.CheckptrBuild = b
	}
	if b, ok := doc["celeris.validation_build"].(bool); ok {
		snap.ValidationBuild = b
	}
	if b, ok := doc["celeris.race_build"].(bool); ok {
		snap.RaceBuild = b
	}
	// celeris's own io_uring SQE check (I-ENG-IOURING), folded into the
	// document by debugvars from validation.Snapshot(); zero in a plain
	// build. The unix-socket poll below may raise it, never lower it.
	snap.IouringSQECorruptions = max(snap.IouringSQECorruptions, readInt64(doc, "celeris.iouring_sqe_corruptions"))
	if e, ok := doc["celeris.engine"].(string); ok {
		snap.EngineName = e
	}
	// Middleware oracles. See DebugVarsKeys: the refapps that install the
	// middleware publish these, everything else leaves them at zero and
	// omits the predicate from instrumented_properties.
	snap.SessionOwnerMismatches = readInt64(doc, "celeris.session_owner_mismatches")
	snap.SessionsCreatedTotal = readInt64(doc, "celeris.sessions_created_total")
	snap.SessionsExpiredTotal = readInt64(doc, "celeris.sessions_expired_total")
	snap.SessionCookieDrops = readInt64(doc, "celeris.session_cookie_drops")
	snap.RateLimitAllowed = readInt64(doc, "celeris.ratelimit_allowed")
	snap.RateLimitRejected = readInt64(doc, "celeris.ratelimit_rejected")
	snap.RatelimitTokenViolations = readInt64(doc, "celeris.ratelimit_token_violations")
	snap.JWTValidatedOK = readInt64(doc, "celeris.jwt_validated_ok")
	snap.JWTValidatedFail = readInt64(doc, "celeris.jwt_validated_fail")
	snap.JWTLateAdmits = readInt64(doc, "celeris.jwt_late_admits")
	// Driver read-after-write oracle (I-DRV). Published by every refapp,
	// declared only by the driver refapps, which read every write back.
	snap.DriverWritesIssued = readInt64(doc, "celeris.driver_writes_issued")
	snap.DriverReadsIssued = readInt64(doc, "celeris.driver_reads_issued")
	snap.DriverReadHits = readInt64(doc, "celeris.driver_read_hits")
	snap.DriverReadMisses = readInt64(doc, "celeris.driver_read_misses")
	if s, ok := doc["celeris.instrumented_properties"].(string); ok {
		snap.InstrumentedProperties = s
	}
	if ms, ok := doc["memstats"].(map[string]any); ok {
		snap.HeapInuseBytes = readInt64(ms, "HeapInuse")
		snap.HeapAllocBytes = readInt64(ms, "HeapAlloc")
		snap.HeapObjects = readInt64(ms, "HeapObjects")
		snap.HeapIdleBytes = readInt64(ms, "HeapIdle")
		snap.HeapReleasedBytes = readInt64(ms, "HeapReleased")
		snap.StackInuseBytes = readInt64(ms, "StackInuse")
	}
	return nil
}

func readInt64(m map[string]any, key string) int64 {
	switch v := m[key].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	case json.Number:
		n, _ := v.Int64()
		return n
	default:
		return 0
	}
}

// NewSocketClient returns an http.Client that dials the unix-domain
// socket at path for every request (net/http does not speak unix://
// URLs natively). An empty path yields a client whose dials fail, so
// PollValidationSocket becomes a no-op.
func NewSocketClient(path string, timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
				if path == "" {
					return nil, errors.New("validation socket disabled")
				}
				return net.Dial("unix", path)
			},
		},
	}
}

// PollValidationSocket fetches the in-process assertion counters from
// celeris's validation-build unix-domain endpoint and copies them onto
// snap. Schema matches `celeris/validation.Counters` (v1.4.3+):
//
//	{
//	  "panic_count":                  uint64,
//	  "ratelimit_token_violations":   uint64,
//	  "session_owner_mismatches":     uint64,
//	  "jwt_late_admits":              uint64,
//	  "iouring_sqe_corruptions":      uint64
//	}
//
// A connection failure (production build, socket missing, ECONNREFUSED)
// is non-fatal and leaves snap untouched. Every counter takes the LARGER of
// the socket value and whatever /debug/vars already put on snap: the refapps
// now raise the same middleware counters from outside celeris, and a
// validation build reporting its own zero must not be able to erase them.
func PollValidationSocket(ctx context.Context, hc *http.Client, snap *properties.Snapshot) {
	// The URL host is ignored because DialContext routes to the unix
	// socket regardless. The path "/snapshot" matches the canonical
	// route in celeris/validation/endpoint.go.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://unix/snapshot", nil)
	if err != nil {
		return
	}
	resp, err := hc.Do(req)
	if err != nil {
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return
	}
	var c struct {
		PanicCount               int64 `json:"panic_count"`
		RatelimitTokenViolations int64 `json:"ratelimit_token_violations"`
		SessionOwnerMismatches   int64 `json:"session_owner_mismatches"`
		JWTLateAdmits            int64 `json:"jwt_late_admits"`
		IouringSQECorruptions    int64 `json:"iouring_sqe_corruptions"`
	}
	if err := json.Unmarshal(body, &c); err != nil {
		return
	}
	snap.PanicCount = max(snap.PanicCount, c.PanicCount)
	snap.RatelimitTokenViolations = max(snap.RatelimitTokenViolations, c.RatelimitTokenViolations)
	snap.SessionOwnerMismatches = max(snap.SessionOwnerMismatches, c.SessionOwnerMismatches)
	snap.JWTLateAdmits = max(snap.JWTLateAdmits, c.JWTLateAdmits)
	snap.IouringSQECorruptions = max(snap.IouringSQECorruptions, c.IouringSQECorruptions)
}

// SelectPredicates resolves a comma-separated tier filter into the
// snapshot-driven specs to evaluate. Empty means every registered
// predicate. The tier-1-walker specs are always excluded: their
// Predicate is a no-op (the orchestrator's TallyCallback emits them),
// so counting them here would inflate properties_passed.
func SelectPredicates(tier string) []properties.Spec {
	var pool []properties.Spec
	if tier == "" {
		pool = properties.All()
	} else {
		seen := map[string]bool{}
		for _, t := range strings.Split(tier, ",") {
			t = strings.TrimSpace(t)
			if t == "" {
				continue
			}
			for _, p := range properties.ByTier(t) {
				if !seen[p.ID] {
					pool = append(pool, p)
					seen[p.ID] = true
				}
			}
		}
	}
	out := make([]properties.Spec, 0, len(pool))
	for _, p := range pool {
		if p.Tier == "tier-1-walker" {
			continue
		}
		out = append(out, p)
	}
	return out
}
