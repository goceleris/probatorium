package main

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"io"
	"strings"
	"testing"
	"time"
)

// The TRACE window (PROBATORIUM_CELERIS_TRACE=1): one TRACE-BEGIN .. TRACE-END block whose payload is a gzip of runtime/trace bytes, written after the window, and the
// switch off by default prints nothing.
func TestTraceWindowWritesOneBlock(t *testing.T) {
	logs, out := profFresh(t, false, false, 20*time.Millisecond, 300*time.Millisecond)
	oldT, oldD := traceEnabled, traceDur
	traceEnabled, traceDur = true, 100*time.Millisecond
	t.Cleanup(func() { traceEnabled, traceDur = oldT, oldD })
	h := profWrap(func(int) {})
	h(1)
	deadline := time.After(5 * time.Second)
	for !strings.Contains(out.String(), "TRACE-END") {
		select {
		case <-deadline:
			t.Fatalf("no trace block: log %q out %.200q", logs.String(), out.String())
		case <-time.After(20 * time.Millisecond):
		}
	}
	s := out.String()
	if strings.Count(s, "TRACE-BEGIN") != 1 || strings.Contains(s, "PROFILE-BEGIN") {
		t.Fatalf("want exactly one TRACE block and no profile block, got %.200q", s)
	}
	body := s[strings.Index(s, "\n")+1 : strings.Index(s, "TRACE-END")]
	raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(body, "\n", ""))
	if err != nil {
		t.Fatalf("base64: %v", err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("gzip: %v", err)
	}
	tr, err := io.ReadAll(zr)
	if err != nil || !bytes.HasPrefix(tr, []byte("go 1.")) {
		t.Fatalf("not a runtime trace (err %v, head %.16q)", err, tr)
	}
	if !strings.Contains(logs.String(), "[prof-probe] trace ") {
		t.Errorf("no trace log line: %q", logs.String())
	}
}

func TestTraceDurationEnvBounds(t *testing.T) {
	t.Setenv("PROBATORIUM_CELERIS_TRACE_MS", "250")
	if d := traceDuration(); d != 250*time.Millisecond {
		t.Errorf("250 ms: got %s", d)
	}
	t.Setenv("PROBATORIUM_CELERIS_TRACE_MS", "999999")
	if d := traceDuration(); d != 500*time.Millisecond {
		t.Errorf("out of range must fall back to 500 ms: got %s", d)
	}
}
