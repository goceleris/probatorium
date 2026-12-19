//go:build linux

package sse_test

import (
	"fmt"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/goceleris/celeris"
	"github.com/goceleris/celeris/internal/probe"
	"github.com/goceleris/celeris/middleware/sse"
)

// Lane SMALLJOB 19 Dec 2026, job J2 (celeris#884 box 6).
//
// The box: the stream of a client that reads nothing ends (OnDisconnect runs)
// 57 to 92 ms after connect, on epoll (adaptive over epoll: 57 ms) and io_uring
// (92 ms), not at WriteTimeout, when the handler sends one 8 MiB event and then
// 1 KB events every 5 ms with MaxQueueDepth 4 and ClientPolicyClose. The rule
// for the box: run it once with OnSlowClient counting; if the policy fired
// (OnSlowClient was called) before the stream ended, the end is by design (the
// full 4-slot queue answered ClientPolicyClose); if OnSlowClient was never
// called, it is a finding.
//
// This is the rig of sse_nonreading_888_linux_test.go with the differences the
// box needs: no settle between the 8 MiB event and the 1 KB events, a full
// queue is never dropped early (OnSlowClient always answers
// ClientPolicyClose), the event is a fixed 8 MiB (not sized from tcp_wmem),
// every engine is tried (the io_uring probe tier is logged, never a reason to
// leave a cell out), and nothing here skips: a server that does not start is a
// logged line. WriteTimeout is 1 s, so a stream ended by the stall bound ends
// after about 1 s and one ended by a full queue ends at tens of ms.
//
// One line per repetition:
//
//	celeris884 SLOWCLIENT engine=E arch=A rep=N slowclient_calls=C first_call_ms=F disconnect_ms=D policy=close client=K wt_ms=W handler_exit=X
//
// engine is kind/async or kind/sync (adaptive is async only); slowclient_calls
// is OnSlowClient's call count when OnDisconnect ran; first_call_ms and
// disconnect_ms are milliseconds after the client began to connect, or "none"
// (OnSlowClient never called; OnDisconnect did not run within WriteTimeout plus
// 5 s); client is "head" (a 4 KiB receive buffer set before the connect, the
// response head read, nothing after) or "none" (a default socket that sent the
// request and reads nothing at all). A server that cannot start logs
// outcome=NOTSTARTED with its error in place of the numbers.

const (
	sj884SlowReps    = 30
	sj884SlowEvent   = 8 << 20
	sj884SlowTick    = 5 * time.Millisecond
	sj884SlowTrickle = 1000
	sj884SlowWT      = time.Second
	sj884SlowSlack   = 5 * time.Second
	// sj884SlowBudget is the time after process start at which no new repetition
	// is begun (the lane runs go test with -timeout 45m, and a timeout kills the
	// binary and loses every line it printed after the last flush of the run):
	// the repetitions not run are logged as outcome=TIMEBOXED, never dropped.
	sj884SlowBudget = 25 * time.Minute
)

var sj884SlowProcStart = time.Now()

type sj884SlowCell struct {
	name   string
	engine celeris.EngineType
	async  bool
}

func TestSlowClientPolicyFiresBeforeTheStreamEnds884Box6(t *testing.T) {
	p := probe.Probe()
	t.Logf("celeris884 SLOWCLIENT-ENV arch=%s kernel=%s io_uring_tier=%v provided_buffers=%v gomaxprocs=%d",
		runtime.GOARCH, p.KernelVersion, p.IOUringTier, p.ProvidedBuffers, runtime.GOMAXPROCS(0))
	reps := sj884SlowReps
	if v, err := strconv.Atoi(os.Getenv("CELERIS_SMALLJOB_REPS")); err == nil && v > 0 {
		reps = v
	}
	cells := []sj884SlowCell{
		{"epoll/async", celeris.Epoll, true},
		{"epoll/sync", celeris.Epoll, false},
		{"io_uring/async", celeris.IOUring, true},
		{"io_uring/sync", celeris.IOUring, false},
		{"adaptive/async", celeris.Adaptive, true},
	}
	for _, cell := range cells {
		for _, client := range []string{"head", "none"} {
			t.Run(cell.name+"/"+client, func(t *testing.T) {
				failed := 0
				for rep := 1; rep <= reps; rep++ {
					if time.Since(sj884SlowProcStart) > sj884SlowBudget {
						t.Logf("celeris884 SLOWCLIENT engine=%s arch=%s rep=%d outcome=TIMEBOXED client=%s detail=no_new_repetition_after_%s_reps_done_%d_of_%d",
							cell.name, runtime.GOARCH, rep, client, sj884SlowBudget, rep-1, reps)
						return
					}
					if !sj884SlowRep(t, cell, client, rep) {
						failed++
						if failed >= 3 {
							t.Logf("celeris884 SLOWCLIENT engine=%s arch=%s rep=%d outcome=CELL-ABANDONED client=%s detail=three_servers_in_a_row_did_not_start", cell.name, runtime.GOARCH, rep, client)
							return
						}
					} else {
						failed = 0
					}
				}
			})
		}
	}
}

// sj884SlowRep runs one repetition and logs its line. It reports false when
// the server did not start or the client could not connect.
func sj884SlowRep(t *testing.T, cell sj884SlowCell, client string, rep int) bool {
	t.Helper()
	var (
		calls     atomic.Int64
		firstCall atomic.Int64 // unix nanos of OnSlowClient's first call
		exitWhy   atomic.Value // string: how the handler's loop ended (first time only)
	)
	type ended struct {
		at    time.Time
		calls int64
	}
	done := make(chan ended, 1)
	burst := strings.Repeat("x", sj884SlowEvent)
	trickle := strings.Repeat("y", sj884SlowTrickle)
	stopped := func(why string) { exitWhy.CompareAndSwap(nil, why) }
	handler := sse.New(sse.Config{
		HeartbeatInterval: -1,
		MaxQueueDepth:     4,
		OnSlowClient: func(*sse.Client, sse.Event) sse.ClientPolicy {
			calls.Add(1)
			firstCall.CompareAndSwap(0, time.Now().UnixNano())
			return sse.ClientPolicyClose
		},
		OnDisconnect: func(*celeris.Context, *sse.Client) {
			select {
			case done <- ended{at: time.Now(), calls: calls.Load()}:
			default:
			}
		},
		Handler: func(c *sse.Client) {
			ctx := c.Context()
			if err := c.Send(sse.Event{Event: "burst", Data: burst}); err != nil {
				stopped("send-burst:" + err.Error())
				return
			}
			tk := time.NewTicker(sj884SlowTick)
			defer tk.Stop()
			for {
				select {
				case <-ctx.Done():
					stopped("ctx-done")
					return
				case <-tk.C:
					if err := c.Send(sse.Event{Event: "tick", Data: trickle}); err != nil {
						stopped("send:" + err.Error())
						return
					}
				}
			}
		},
	})
	cfg := celeris.Config{
		Engine:          cell.engine,
		AsyncHandlers:   cell.async,
		WriteTimeout:    sj884SlowWT,
		ShutdownTimeout: 2 * time.Second,
	}
	addr, shutdown, err := trySSEServer(t, cfg, false, handler)
	if err != nil {
		t.Logf("celeris884 SLOWCLIENT engine=%s arch=%s rep=%d outcome=NOTSTARTED client=%s detail=%s",
			cell.name, runtime.GOARCH, rep, client, sj884SlowFlat(err.Error()))
		return false
	}
	defer shutdown()

	t0 := time.Now()
	conn, err := sj884SlowDial(addr, client)
	if err != nil {
		t.Logf("celeris884 SLOWCLIENT engine=%s arch=%s rep=%d outcome=CLIENTFAIL client=%s detail=%s",
			cell.name, runtime.GOARCH, rep, client, sj884SlowFlat(err.Error()))
		return false
	}
	defer func() { _ = conn.Close() }()

	first, disc, n := "none", "none", int64(0)
	select {
	case e := <-done:
		disc = strconv.FormatInt(e.at.Sub(t0).Milliseconds(), 10)
		n = e.calls
	case <-time.After(sj884SlowWT + sj884SlowSlack):
		n = calls.Load()
	}
	if f := firstCall.Load(); f != 0 {
		first = strconv.FormatInt(time.Unix(0, f).Sub(t0).Milliseconds(), 10)
	}
	why, _ := exitWhy.Load().(string)
	if why == "" {
		why = "running"
	}
	t.Logf("celeris884 SLOWCLIENT engine=%s arch=%s rep=%d slowclient_calls=%d first_call_ms=%s disconnect_ms=%s policy=close client=%s wt_ms=%d handler_exit=%s",
		cell.name, runtime.GOARCH, rep, n, first, disc, client, sj884SlowWT.Milliseconds(), sj884SlowFlat(why))
	return true
}

func sj884SlowFlat(s string) string {
	return strings.NewReplacer(" ", "_", "=", ":", "\n", "_", "\t", "_").Replace(s)
}

// sj884SlowDial connects and sends the SSE request. client "head" sets a 4 KiB
// receive buffer before the connect and reads exactly the response head;
// client "none" is a default socket that reads nothing at all.
func sj884SlowDial(addr, client string) (net.Conn, error) {
	d := net.Dialer{Timeout: 2 * time.Second}
	if client == "head" {
		d.Control = func(_, _ string, c syscall.RawConn) error {
			var serr error
			if err := c.Control(func(fd uintptr) {
				serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF, 4096)
			}); err != nil {
				return err
			}
			return serr
		}
	}
	conn, err := d.Dial("tcp", addr)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	req := "GET /events HTTP/1.1\r\nHost: " + addr + "\r\nAccept: text/event-stream\r\nConnection: keep-alive\r\n\r\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("write request: %w", err)
	}
	if client == "head" {
		var head []byte
		one := make([]byte, 1)
		for !strings.HasSuffix(string(head), "\r\n\r\n") {
			if _, err := conn.Read(one); err != nil {
				_ = conn.Close()
				return nil, fmt.Errorf("read head after %d bytes: %w", len(head), err)
			}
			head = append(head, one[0])
		}
		if !strings.HasPrefix(string(head), "HTTP/1.1 200") {
			_ = conn.Close()
			return nil, fmt.Errorf("response head %q, want 200", head)
		}
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}
