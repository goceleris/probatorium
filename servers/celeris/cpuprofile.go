package main

// CPU PROFILE and WINDOW COUNTERS of the measured window (throwaway lane ab/prof2-ws-*, not for merge; evidence CUT/PROF2-LANE-BUILD-20261202.md).
//
// This file is byte-identical in servers/celeris and servers/celeris_v1511 (servers/prof_arms_test.go pins it), so the two binaries profile and count themselves
// with the very same code and a difference between their profiles or counters is not a difference of the profiler.
//
// Two independent switches, each evaluated once at process start (the column's own SUTEnv, set by servers/prof_arms.go):
//   - PROBATORIUM_CELERIS_CPUPROFILE=1 (the "ap", "vp" and "bp" columns): the CPU profile below; profEnabled.
//   - PROBATORIUM_CELERIS_COUNTERS=1 (every column of the lane): the two snapshots of counters.go over the same window; ctrEnabled.
//
// When both are off, profWrap returns the handler it was given: no hook, no atomic, no goroutine, no output. When either is on, the first /ws upgrade arms ONE window
// (profDelay, profWindow below) in which the profile and/or the counters run.
//
// When the profile is on, the process writes ONE CPU profile of the benchmark window:
//   - armed at the FIRST WebSocket upgrade of the process. The loadgen (saturation mode) dials and upgrades all connections when the cell's warm-up begins and
//     keeps them across the warm-up -> measure handoff, so the first upgrade marks the start of the warm-up; the server cannot see the handoff itself.
//   - started profDelay (10 s = the warm-up of profile=fast, 35 s measured / 10 s warm-up) after that upgrade, i.e. when the measured window opens;
//   - stopped profWindow (25 s) later (inside the 35 s measured window), or when the adapter's shutdown path calls profileStop (SIGTERM), whichever is first.
//   - sampled at 100 Hz, which is runtime/pprof.StartCPUProfile's own rate: calling runtime.SetCPUProfileRate(100) first is not done because the runtime
//     answers the second call (the one inside StartCPUProfile) with "cannot set cpu profile rate until previous profile has finished" on stderr.
//
// The counters snapshot is taken immediately before StartCPUProfile and immediately before StopCPUProfile (counters.go), so the counters window and the profile window
// are the same 25 s; a counters-only column has the same window without a profile.
//
// Output (server.log takes stdout and stderr through one redirect): [prof-probe] lines (log.Printf), then ONE block written with a single Write so that no log
// line of another goroutine can land inside it:
//
//	PROFILE-BEGIN <engine> <column>
//	<the gzip pprof protobuf as base64, 76 characters per line>
//	PROFILE-END
//
// The sample counts in the stop line are read back from the profile bytes themselves with a small protobuf walker (the standard library only: the frozen
// v1.5.11 module's go.mod/go.sum must not move), so the reader can check that the block it extracts is the profile the process counted (sha256 and sizes too).

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	rtrace "runtime/trace"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	profEnv = "PROBATORIUM_CELERIS_CPUPROFILE"
	// profColumnEnv carries the column's own name on EVERY column of the lane (the probe lines print it; the reader cross-checks it against the column dir).
	profColumnEnv = "PROBATORIUM_CELERIS_PROBE_COLUMN"
	// traceEnv switches the scheduler trace (runtime/trace) of the first traceDur of the measured window (TRACE lane, 4 Dec 2026, throwaway: evidence CUT/WS-ECHO-TRACE-*.md).
	traceEnv = "PROBATORIUM_CELERIS_TRACE"
)

var (
	profEnabled            = os.Getenv(profEnv) == "1"
	traceEnabled           = os.Getenv(traceEnv) == "1"
	traceDur               = traceDuration()
	profDelay              = 10 * time.Second
	profWindow             = 25 * time.Second
	profOut      io.Writer = os.Stderr

	profArmedFast atomic.Bool
	profMu        sync.Mutex
	profArmed     bool
	profClosed    bool
	profReq       = make(chan struct{})
	profDone      = make(chan struct{})
)

// profWrap returns h itself when the profile and the counters are both off; otherwise the first call arms the window (see above).
func profWrap[C any](h func(C)) func(C) {
	if !profEnabled && !ctrEnabled && !traceEnabled {
		return h
	}
	return func(c C) {
		if !profArmedFast.Load() {
			profArm()
		}
		h(c)
	}
}

func profArm() {
	profMu.Lock()
	if profArmed || profClosed {
		profMu.Unlock()
		return
	}
	profArmed = true
	profArmedFast.Store(true)
	profMu.Unlock()
	go profRun(time.Now())
}

// profileStop is called by the adapter's shutdown path (the SIGTERM goroutine of server.go), before anything is torn down: it ends a running profile and
// returns after the block has been written (at most 8 s), so main cannot return in the middle of the write.
func profileStop() {
	if !profEnabled && !ctrEnabled && !traceEnabled {
		return
	}
	profMu.Lock()
	armed := profArmed
	if !profClosed {
		profClosed = true
		close(profReq)
	}
	profMu.Unlock()
	if !armed {
		log.Printf("[prof-probe] not-armed %s reason=signal-before-first-ws-upgrade", profFlags())
		return
	}
	select {
	case <-profDone:
	case <-time.After(8 * time.Second):
		log.Printf("[prof-probe] stop-wait-timeout 8s")
	}
}

func profEngineName() string {
	for i, a := range os.Args {
		if (a == "-engine" || a == "--engine") && i+1 < len(os.Args) {
			return os.Args[i+1]
		}
		if v, ok := strings.CutPrefix(a, "-engine="); ok {
			return v
		}
	}
	return "unknown"
}

func profCelerisVersion() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	for _, d := range bi.Deps {
		if d.Path == "github.com/goceleris/celeris" {
			return d.Version
		}
	}
	return "unknown"
}

// profFlags is "prof=<0|1> counters=<0|1>", the two switches as the process read them.
func profFlags() string {
	p, c := 0, 0
	if profEnabled {
		p = 1
	}
	if ctrEnabled {
		c = 1
	}
	return fmt.Sprintf("prof=%d counters=%d", p, c)
}

func profRun(armedAt time.Time) {
	defer close(profDone)
	engine, column := profEngineName(), os.Getenv(profColumnEnv)
	if column == "" {
		column = "unknown"
	}
	log.Printf("[prof-probe] armed %s column=%s engine=%s celeris=%s go=%s pid=%d first_upgrade_unixnano=%d start_after=%s window=%s",
		profFlags(), column, engine, profCelerisVersion(), runtime.Version(), os.Getpid(), armedAt.UnixNano(), profDelay, profWindow)
	t := time.NewTimer(profDelay)
	select {
	case <-t.C:
	case <-profReq:
		t.Stop()
		log.Printf("[prof-probe] not-started %s reason=signal-before-delay after=%s", profFlags(), time.Since(armedAt).Round(time.Millisecond))
		return
	}
	// The window opens: counters first (so the profiler's own start is inside the counters, as it is inside the profile), then the profile.
	var c0, c1 ctrSnap
	if ctrEnabled {
		c0 = ctrTake()
	}
	var buf bytes.Buffer
	profiling := false
	if profEnabled {
		if err := pprof.StartCPUProfile(&buf); err != nil {
			log.Printf("[prof-probe] start-FAILED: %v", err)
		} else {
			profiling = true
		}
	}
	// The scheduler trace of the first traceDur of the window (TRACE lane): started right after the counters snapshot, stopped by its own timer, written after the window.
	var tbuf bytes.Buffer
	tracing := false
	traceStopped := make(chan struct{})
	if traceEnabled {
		if err := rtrace.Start(&tbuf); err != nil {
			log.Printf("[prof-probe] trace-start-FAILED: %v", err)
		} else {
			tracing = true
			go func() {
				time.Sleep(traceDur)
				rtrace.Stop()
				close(traceStopped)
			}()
		}
	}
	start := time.Now()
	log.Printf("[prof-probe] start %s start_unixnano=%d offset_from_first_upgrade=%s", profFlags(), start.UnixNano(), start.Sub(armedAt).Round(time.Millisecond))
	reason := "timer"
	t2 := time.NewTimer(profWindow)
	select {
	case <-t2.C:
	case <-profReq:
		t2.Stop()
		reason = "signal"
	}
	// The window closes: the end snapshot before anything is written or stopped.
	if ctrEnabled {
		c1 = ctrTake()
	}
	if profiling {
		pprof.StopCPUProfile()
	}
	stop := time.Now()
	if ctrEnabled {
		log.Print(ctrLine(profEnabled, reason, c0, c1))
		log.Printf("[prof-probe] busypoll %s", ctrBusyPollReadback())
	}
	if tracing {
		<-traceStopped
		var zb bytes.Buffer
		zw := gzip.NewWriter(&zb)
		_, _ = zw.Write(tbuf.Bytes())
		_ = zw.Close()
		tgz := zb.Bytes()
		tsum := sha256.Sum256(tgz)
		log.Printf("[prof-probe] trace %s trace_duration=%s raw_bytes=%d gzip_bytes=%d sha256=%x", profFlags(), traceDur, tbuf.Len(), len(tgz), tsum)
		_, _ = profOut.Write(traceBlock(engine, column, tgz))
	}
	if !profiling {
		return
	}
	gz := buf.Bytes()
	sum := sha256.Sum256(gz)
	ticks, stacks, cpuNS, period, perr := profCountSamples(gz)
	if perr != nil {
		log.Printf("[prof-probe] stop-count-FAILED: %v", perr)
	}
	log.Printf("[prof-probe] stop %s reason=%s stop_unixnano=%d elapsed=%s samples=%d stacks=%d cpu_ns=%d period_ns=%d gzip_bytes=%d sha256=%x",
		profFlags(), reason, stop.UnixNano(), stop.Sub(start).Round(time.Millisecond), ticks, stacks, cpuNS, period, len(gz), sum)
	_, _ = profOut.Write(profBlock(engine, column, gz))
}

// traceBlock is the TRACE-BEGIN .. TRACE-END block (the gzip of the runtime/trace bytes as base64, 76 characters per line), built in memory for one Write.
func traceBlock(engine, column string, gz []byte) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "TRACE-BEGIN %s %s\n", engine, column)
	enc := base64.StdEncoding.EncodeToString(gz)
	for len(enc) > 0 {
		n := min(76, len(enc))
		b.WriteString(enc[:n])
		b.WriteByte('\n')
		enc = enc[n:]
	}
	b.WriteString("TRACE-END\n")
	return b.Bytes()
}

// traceDuration is the length of the trace window: PROBATORIUM_CELERIS_TRACE_MS (default 500 ms, at most 5000 ms: a saturated ws-echo makes tens of MB of trace a second).
func traceDuration() time.Duration {
	ms := 500
	if v := os.Getenv("PROBATORIUM_CELERIS_TRACE_MS"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 && n <= 5000 {
			ms = n
		}
	}
	return time.Duration(ms) * time.Millisecond
}

// profBlock is the whole PROFILE-BEGIN .. PROFILE-END block, newline terminated, built in memory for one Write.
func profBlock(engine, column string, gz []byte) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "PROFILE-BEGIN %s %s\n", engine, column)
	enc := base64.StdEncoding.EncodeToString(gz)
	for len(enc) > 0 {
		n := min(76, len(enc))
		b.WriteString(enc[:n])
		b.WriteByte('\n')
		enc = enc[n:]
	}
	b.WriteString("PROFILE-END\n")
	return b.Bytes()
}

// profCountSamples reads a gzip pprof protobuf (profile.proto) with the standard library only: ticks = the sum of the first sample value (the "samples"
// count), stacks = the number of distinct Sample messages, cpuNS = the sum of the second value (cpu nanoseconds), period = Profile.period (ns).
func profCountSamples(gz []byte) (ticks, stacks, cpuNS, period int64, err error) {
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return 0, 0, 0, 0, err
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	for len(raw) > 0 {
		tag, n := profVarint(raw)
		if n <= 0 {
			return ticks, stacks, cpuNS, period, errors.New("bad tag varint")
		}
		raw = raw[n:]
		field, wire := tag>>3, tag&7
		switch wire {
		case 0:
			v, n := profVarint(raw)
			if n <= 0 {
				return ticks, stacks, cpuNS, period, errors.New("bad varint")
			}
			raw = raw[n:]
			if field == 12 { // period
				period = int64(v)
			}
		case 1:
			if len(raw) < 8 {
				return ticks, stacks, cpuNS, period, errors.New("short fixed64")
			}
			raw = raw[8:]
		case 5:
			if len(raw) < 4 {
				return ticks, stacks, cpuNS, period, errors.New("short fixed32")
			}
			raw = raw[4:]
		case 2:
			l, n := profVarint(raw)
			if n <= 0 || uint64(len(raw)-n) < l {
				return ticks, stacks, cpuNS, period, errors.New("bad length")
			}
			msg := raw[n : n+int(l)]
			raw = raw[n+int(l):]
			if field == 2 { // sample
				stacks++
				v0, v1 := profSampleValues(msg)
				ticks += v0
				cpuNS += v1
			}
		default:
			return ticks, stacks, cpuNS, period, fmt.Errorf("unsupported wire type %d", wire)
		}
	}
	return ticks, stacks, cpuNS, period, nil
}

// profSampleValues returns the first two entries of Sample.value (field 2, packed or not).
func profSampleValues(msg []byte) (v0, v1 int64) {
	var vals []int64
	for len(msg) > 0 {
		tag, n := profVarint(msg)
		if n <= 0 {
			break
		}
		msg = msg[n:]
		field, wire := tag>>3, tag&7
		switch wire {
		case 0:
			v, n := profVarint(msg)
			if n <= 0 {
				return
			}
			msg = msg[n:]
			if field == 2 {
				vals = append(vals, int64(v))
			}
		case 1:
			if len(msg) < 8 {
				return
			}
			msg = msg[8:]
		case 5:
			if len(msg) < 4 {
				return
			}
			msg = msg[4:]
		case 2:
			l, n := profVarint(msg)
			if n <= 0 || uint64(len(msg)-n) < l {
				return
			}
			body := msg[n : n+int(l)]
			msg = msg[n+int(l):]
			if field == 2 { // packed values
				for len(body) > 0 {
					v, n := profVarint(body)
					if n <= 0 {
						break
					}
					body = body[n:]
					vals = append(vals, int64(v))
				}
			}
		default:
			return
		}
	}
	if len(vals) > 0 {
		v0 = vals[0]
	}
	if len(vals) > 1 {
		v1 = vals[1]
	}
	return
}

// profVarint decodes a protobuf varint: the value and the bytes used (0 or less on error).
func profVarint(b []byte) (uint64, int) {
	var x uint64
	for i := 0; i < len(b) && i < 10; i++ {
		x |= uint64(b[i]&0x7f) << (7 * uint(i))
		if b[i] < 0x80 {
			return x, i + 1
		}
	}
	return 0, 0
}
