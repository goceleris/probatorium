package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"log"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func burnCPU(d time.Duration) {
	end := time.Now().Add(d)
	x := 1.0
	for time.Now().Before(end) {
		for i := 0; i < 1e5; i++ {
			x = x*1.0000001 + 1
		}
	}
	_ = x
}

// profFresh isolates a test from the process-wide window state: it swaps the switches, the delays, the log and the profile output for the test's own and
// restores everything; the armed state, the stop request and the done channel are fresh.
func profFresh(t *testing.T, prof, ctr bool, delay, window time.Duration) (logs, out *bytes.Buffer) {
	t.Helper()
	logs, out = &bytes.Buffer{}, &bytes.Buffer{}
	oldLog, oldOut := log.Writer(), profOut
	oldP, oldC, oldD, oldW := profEnabled, ctrEnabled, profDelay, profWindow
	oldReq, oldDone, oldArmed, oldClosed, oldFast := profReq, profDone, profArmed, profClosed, profArmedFast.Load()
	log.SetOutput(logs)
	profOut, profEnabled, ctrEnabled, profDelay, profWindow = out, prof, ctr, delay, window
	profReq, profDone, profArmed, profClosed = make(chan struct{}), make(chan struct{}), false, false
	profArmedFast.Store(false)
	t.Cleanup(func() {
		log.SetOutput(oldLog)
		profOut, profEnabled, ctrEnabled, profDelay, profWindow = oldOut, oldP, oldC, oldD, oldW
		profReq, profDone, profArmed, profClosed = oldReq, oldDone, oldArmed, oldClosed
		profArmedFast.Store(oldFast)
	})
	return logs, out
}

// With both switches off profWrap hands back the very function it got: nothing is armed, nothing is printed.
func TestProfWrapOffIsIdentity(t *testing.T) {
	logs, out := profFresh(t, false, false, time.Hour, time.Hour)
	calls := 0
	h := profWrap(func(int) { calls++ })
	h(1)
	h(2)
	if calls != 2 || profArmed || profArmedFast.Load() {
		t.Fatalf("calls=%d armed=%v", calls, profArmed)
	}
	profileStop() // a no-op when off: must not block or print
	if logs.Len() != 0 || out.Len() != 0 {
		t.Errorf("off printed: log %q out %q", logs.String(), out.String())
	}
}

// The whole on path (profile + counters) with shrunk delays: armed by the first call, started after the delay, stopped by the window, one counters line, one block,
// counts equal to the decoded bytes.
func TestProfRunWritesOneBlock(t *testing.T) {
	logs, out := profFresh(t, true, true, 30*time.Millisecond, 400*time.Millisecond)
	t.Setenv(profColumnEnv, "celeris-test-zq7s1-ap")
	n := 0
	h := profWrap(func(int) { n++ })
	h(1)
	h(2)
	if n != 2 {
		t.Fatalf("handler ran %d times", n)
	}
	time.Sleep(60 * time.Millisecond)
	burnCPU(500 * time.Millisecond)
	select {
	case <-profDone:
	case <-time.After(5 * time.Second):
		t.Fatal("profile did not finish")
	}
	l := logs.String()
	for _, want := range []string{"[prof-probe] armed prof=1 counters=1 column=celeris-test-zq7s1-ap ", "[prof-probe] start prof=1 counters=1 ", "[prof-probe] counters prof=1 reason=timer ",
		"[prof-probe] busypoll ", "[prof-probe] stop prof=1 counters=1 reason=timer "} {
		if !strings.Contains(l, want) {
			t.Errorf("log lacks %q:\n%s", want, l)
		}
	}
	if strings.Count(l, "[prof-probe] armed") != 1 || strings.Count(l, "[prof-probe] counters") != 1 {
		t.Errorf("armed or counters line not exactly once:\n%s", l)
	}
	m := regexp.MustCompile(`samples=(\d+) stacks=(\d+) cpu_ns=(\d+) period_ns=(\d+) gzip_bytes=(\d+)`).FindStringSubmatch(l)
	if m == nil {
		t.Fatalf("no stop counts:\n%s", l)
	}
	samples, _ := strconv.Atoi(m[1])
	period, _ := strconv.Atoi(m[4])
	if samples < 5 || period != 10_000_000 {
		t.Errorf("samples=%d period=%d, want >= 5 at 100 Hz (period 10 ms)", samples, period)
	}
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) < 3 || lines[0] != "PROFILE-BEGIN unknown celeris-test-zq7s1-ap" || lines[len(lines)-1] != "PROFILE-END" {
		t.Fatalf("block framing wrong: first %q last %q (%d lines)", lines[0], lines[len(lines)-1], len(lines))
	}
	var b64 strings.Builder
	for i, ln := range lines[1 : len(lines)-1] {
		if len(ln) > 76 || (i < len(lines)-3 && len(ln) != 76) {
			t.Errorf("line %d has %d characters", i, len(ln))
		}
		b64.WriteString(ln)
	}
	gz, err := base64.StdEncoding.DecodeString(b64.String())
	if err != nil {
		t.Fatal(err)
	}
	tk, _, _, per, err := profCountSamples(gz)
	if err != nil || strconv.FormatInt(tk, 10) != m[1] || per != int64(period) || strconv.Itoa(len(gz)) != m[5] {
		t.Errorf("decoded block: ticks=%d period=%d len=%d err=%v; stop line says %v", tk, per, len(gz), err, m)
	}
	// the counters line is before the stop line and the block: the base64 block is not inside the counters window
	if strings.Index(l, "[prof-probe] counters") > strings.Index(l, "[prof-probe] stop") {
		t.Errorf("counters line after the stop line:\n%s", l)
	}
	profileStop() // after the window ended: returns at once
}

// A counters-only column (no profile): the same window, one counters line, no stop line, nothing on the profile output.
func TestCountersOnlyWindow(t *testing.T) {
	logs, out := profFresh(t, false, true, 20*time.Millisecond, 150*time.Millisecond)
	t.Setenv(profColumnEnv, "celeris-test-zq7s1-a")
	profWrap(func(int) {})(1)
	select {
	case <-profDone:
	case <-time.After(5 * time.Second):
		t.Fatal("window did not finish")
	}
	l := logs.String()
	for _, want := range []string{"[prof-probe] armed prof=0 counters=1 column=celeris-test-zq7s1-a ", "[prof-probe] start prof=0 counters=1 ", "[prof-probe] counters prof=0 reason=timer ", "[prof-probe] busypoll "} {
		if !strings.Contains(l, want) {
			t.Errorf("log lacks %q:\n%s", want, l)
		}
	}
	if strings.Contains(l, "[prof-probe] stop ") || out.Len() != 0 {
		t.Errorf("a counters-only column wrote a stop line or a profile block:\n%s\nout=%d bytes", l, out.Len())
	}
	if m := regexp.MustCompile(`elapsed=(\S+)`).FindStringSubmatch(l); m == nil {
		t.Errorf("no elapsed in:\n%s", l)
	} else if d, err := time.ParseDuration(m[1]); err != nil || d < 100*time.Millisecond || d > 2*time.Second {
		t.Errorf("elapsed %v (%v)", m, err)
	}
}

// SIGTERM inside the window: the counters line is written at once with reason=signal and a short elapsed.
func TestCountersSignalInsideWindow(t *testing.T) {
	logs, _ := profFresh(t, false, true, 10*time.Millisecond, time.Hour)
	profWrap(func(int) {})(1)
	time.Sleep(80 * time.Millisecond)
	profileStop()
	if !strings.Contains(logs.String(), "[prof-probe] counters prof=0 reason=signal ") {
		t.Errorf("no signal counters line:\n%s", logs.String())
	}
}

// SIGTERM before the delay ends: no profile, no counters, a not-started line.
func TestProfSignalBeforeDelay(t *testing.T) {
	logs, out := profFresh(t, true, true, time.Hour, time.Hour)
	profWrap(func(int) {})(1)
	profileStop()
	if out.Len() != 0 || !strings.Contains(logs.String(), "[prof-probe] not-started prof=1 counters=1 ") || strings.Contains(logs.String(), "counters prof=") {
		t.Errorf("out=%d bytes, log:\n%s", out.Len(), logs.String())
	}
}

func TestProfEnvIsReadOnce(t *testing.T) {
	if _, ok := os.LookupEnv(profEnv); ok {
		t.Skip("variable set in the environment")
	}
	if _, ok := os.LookupEnv(ctrEnv); ok {
		t.Skip("variable set in the environment")
	}
	if profEnabled || ctrEnabled {
		t.Fatal("a switch is on without its variable")
	}
}

// CHURN lane: profWrapR (the HTTP route handlers return an error) is the identity when both switches are off, and when on it arms the window on the first call and returns the handler's result.
func TestProfWrapRIdentityAndArm(t *testing.T) {
	logs, out := profFresh(t, false, false, time.Hour, time.Hour)
	calls := 0
	h := profWrapR(func(int) error { calls++; return nil })
	if err := h(1); err != nil || calls != 1 || profArmed || profArmedFast.Load() {
		t.Fatalf("off: err=%v calls=%d armed=%v", err, calls, profArmed)
	}
	if logs.Len() != 0 || out.Len() != 0 {
		t.Errorf("off printed: log %q out %q", logs.String(), out.String())
	}

	logs, _ = profFresh(t, false, true, 20*time.Millisecond, 100*time.Millisecond)
	t.Setenv(profColumnEnv, "celeris-test-churn")
	want := errors.New("handler result")
	h2 := profWrapR(func(int) error { return want })
	if err := h2(1); !errors.Is(err, want) {
		t.Fatalf("on: handler result lost: %v", err)
	}
	if !profArmed || !profArmedFast.Load() {
		t.Fatal("the first call did not arm the window")
	}
	select {
	case <-profDone:
	case <-time.After(5 * time.Second):
		t.Fatal("window did not finish")
	}
	if !strings.Contains(logs.String(), "[prof-probe] armed prof=0 counters=1 column=celeris-test-churn") {
		t.Errorf("no armed line:\n%s", logs.String())
	}
}
