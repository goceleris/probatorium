//go:build linux

package websocket

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/sys/unix"
)

// TestL888Witness is the witness of the celeris#888 box 1 lane (19-20 Dec
// 2026). It does NOT judge anything and it never fails or skips: it prints,
// from inside the test binary that also runs the two backpressure oracles
// (TestBackpressureInboundSequenceIntegrity, TestBackpressurePauseDoesNotCancelInflightSend),
// what none of their lines print:
//
//   - the RLIMIT_MEMLOCK in force in this process (getrlimit, not the shell's
//     figure) and the CPU counts the engines size themselves from;
//   - for each engine kind the oracles use, the number of loops a server with
//     the oracles' own configuration (celeris.Config{Engine: kind}, Workers
//     unset, which is what startNativeServerWithHandle builds) really starts
//     (Metrics.Workers), read from the running engine.
//
// The lane's reader marks a run whose io_uring server started fewer than two
// loops INVALID (the box asks for multi-worker io_uring), and a run with no
// witness line INVALID. This test starts no client and reads no frame; a
// start failure is printed as start=failed and ends only this test's
// goroutine for that kind (the oracles' own subtests are what fail on a host
// that cannot start the engine).
//
// Every identifier of this file starts with l888.

// l888TB turns a Fatal of the start helper into a record, so a failed start
// is a line and not a red test.
type l888TB struct {
	testing.TB
	failed atomic.Bool
	why    atomic.Value
}

func (b *l888TB) Fatal(args ...any) {
	b.why.Store(fmt.Sprint(args...))
	b.failed.Store(true)
	runtime.Goexit()
}

func (b *l888TB) Fatalf(format string, args ...any) {
	b.why.Store(fmt.Sprintf(format, args...))
	b.failed.Store(true)
	runtime.Goexit()
}

func (b *l888TB) FailNow() {
	b.failed.Store(true)
	runtime.Goexit()
}

// l888Kernel is uname -r, "n/a" when it cannot be read.
func l888Kernel() string {
	var u unix.Utsname
	if err := unix.Uname(&u); err != nil {
		return "n/a"
	}
	return strings.TrimRight(string(u.Release[:]), "\x00")
}

func l888Memlock(v uint64) string {
	if v == ^uint64(0) {
		return "unlimited"
	}
	return fmt.Sprintf("%d", v)
}

func TestL888Witness(t *testing.T) {
	var rl unix.Rlimit
	rlErr := unix.Getrlimit(unix.RLIMIT_MEMLOCK, &rl)
	host, _ := os.Hostname()
	if rlErr != nil {
		t.Logf("L888 ENV memlock_cur=n/a memlock_max=n/a getrlimit_err=%v", rlErr)
	}
	t.Logf("L888 ENV memlock_cur=%s memlock_max=%s gomaxprocs=%d numcpu=%d goarch=%s race=%t kernel=%s host=%s",
		l888Memlock(rl.Cur), l888Memlock(rl.Max), runtime.GOMAXPROCS(0), runtime.NumCPU(), runtime.GOARCH, raceEnabled, l888Kernel(), host)

	for _, kind := range engineKinds(t) {
		var (
			workers = -1
			etype   = "n/a"
			started bool
			why     string
		)
		done := make(chan struct{})
		tb := &l888TB{TB: t}
		go func() {
			defer close(done)
			_, shutdown, srv := startNativeServerWithHandle(tb, kind, Config{Handler: func(*Conn) {}})
			defer shutdown()
			started = true
			if info := srv.EngineInfo(); info != nil {
				workers = info.Metrics.Workers
				etype = info.Type.String()
			}
		}()
		<-done
		if tb.failed.Load() {
			if w, ok := tb.why.Load().(string); ok {
				why = strings.ReplaceAll(strings.ReplaceAll(w, "\n", " "), " ", "_")
			}
		}
		if started {
			t.Logf("L888 WITNESS kind=%s start=ok engine_type=%s workers=%d", kind, etype, workers)
		} else {
			t.Logf("L888 WITNESS kind=%s start=failed workers=-1 why=%s", kind, why)
		}
	}
	t.Logf("L888 WITNESS-END")
}
