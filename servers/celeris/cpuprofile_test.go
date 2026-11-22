package main

import (
	"bytes"
	"encoding/base64"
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

// With the switch off profWrap hands back the very function it got: nothing is armed, nothing is printed.
func TestProfWrapOffIsIdentity(t *testing.T) {
	if profEnabled {
		t.Skip("PROBATORIUM_CELERIS_CPUPROFILE is set in the environment")
	}
	calls := 0
	h := profWrap(func(int) { calls++ })
	h(1)
	h(2)
	if calls != 2 || profArmed || profArmedFast.Load() {
		t.Fatalf("calls=%d armed=%v", calls, profArmed)
	}
	profileStop() // a no-op when off: must not block or print
}

// The whole on path with shrunk delays: armed by the first call, started after the delay, stopped by the window, one block, counts equal to the decoded bytes.
func TestProfRunWritesOneBlock(t *testing.T) {
	var logs, out bytes.Buffer
	oldLog, oldOut := log.Writer(), profOut
	oldEn, oldD, oldW := profEnabled, profDelay, profWindow
	log.SetOutput(&logs)
	profOut, profEnabled, profDelay, profWindow = &out, true, 30*time.Millisecond, 400*time.Millisecond
	t.Setenv(profEnv, "1")
	t.Setenv(profColumnEnv, "celeris-test-zp6s1-ap")
	defer func() {
		log.SetOutput(oldLog)
		profOut, profEnabled, profDelay, profWindow = oldOut, oldEn, oldD, oldW
	}()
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
	for _, want := range []string{"[prof-probe] armed env=1 column=celeris-test-zp6s1-ap ", "[prof-probe] start env=1 ", "[prof-probe] stop env=1 reason=timer "} {
		if !strings.Contains(l, want) {
			t.Errorf("log lacks %q:\n%s", want, l)
		}
	}
	if strings.Count(l, "[prof-probe] armed") != 1 {
		t.Errorf("armed more than once:\n%s", l)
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
	if len(lines) < 3 || lines[0] != "PROFILE-BEGIN unknown celeris-test-zp6s1-ap" || lines[len(lines)-1] != "PROFILE-END" {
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
	profileStop() // after the profile ended: returns at once
}

// SIGTERM before the delay ends: no profile, a not-started line.
func TestProfSignalBeforeDelay(t *testing.T) {
	var logs, out bytes.Buffer
	oldLog, oldOut := log.Writer(), profOut
	oldEn, oldD, oldW := profEnabled, profDelay, profWindow
	oldReq, oldDone := profReq, profDone
	oldArmed, oldClosed := profArmed, profClosed
	log.SetOutput(&logs)
	profOut, profEnabled, profDelay, profWindow = &out, true, time.Hour, time.Hour
	profReq, profDone, profArmed, profClosed = make(chan struct{}), make(chan struct{}), false, false
	profArmedFast.Store(false)
	defer func() {
		log.SetOutput(oldLog)
		profOut, profEnabled, profDelay, profWindow = oldOut, oldEn, oldD, oldW
		profReq, profDone, profArmed, profClosed = oldReq, oldDone, oldArmed, oldClosed
		profArmedFast.Store(oldArmed)
	}()
	profWrap(func(int) {})(1)
	profileStop()
	if out.Len() != 0 || !strings.Contains(logs.String(), "[prof-probe] not-started ") {
		t.Errorf("out=%d bytes, log:\n%s", out.Len(), logs.String())
	}
}

func TestProfEnvIsReadOnce(t *testing.T) {
	if _, ok := os.LookupEnv(profEnv); ok {
		t.Skip("variable set in the environment")
	}
	if profEnabled {
		t.Fatal("profEnabled without the variable")
	}
}
