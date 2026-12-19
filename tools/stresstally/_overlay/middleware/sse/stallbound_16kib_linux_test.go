//go:build linux

package sse_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/goceleris/celeris"
	"github.com/goceleris/celeris/internal/probe"
	"github.com/goceleris/celeris/middleware/sse"
)

// Lane KIB16 19 Dec 2026 (coordinator msg_06171d1b70d2 item 2).
//
// The question: the detached stall bound (WriteTimeout) restarts its clock when
// the peer's TCP stack acknowledges bytes (tcp_info bytes_acked, sampled every
// WriteTimeout/4; on io_uring a SEND completion that took bytes restarts it as
// well). A docs worker's container test (server send buffer 64 KiB, WriteTimeout
// 1 s, client receive buffer 32 KiB, the client reads N KiB every 250 ms) found
// N = 1 and 4 cut within 4 s on both engines, N = 16 HELD on epoll and CUT on
// io_uring, N = 32 and 64 held on both. Three hypotheses the code cannot
// separate: H1 zero-copy sends (SEND_ZC), H2 sample phase at the edge of the
// bound (an ack gap of 0.75 to 1.0 s against a 1 s bound), H3 another close path
// (the SSE queue-overflow policy, or a write error) and not the stall bound.
//
// This test only MEASURES. It never fails and never skips: every planned
// repetition logs exactly one line (an engine that cannot start is
// outcome=NOTSTARTED, a repetition not begun inside the time box is
// outcome=TIMEBOXED). One line per repetition:
//
//	celeris16 CUT engine=E zc=Z arch=A read_kib=N rep=R outcome=O ms_to_end=M end_cause=C longest_ack_gap_ms=G acked_samples=S sndbuf=B rcvbuf=V <extras>
//
// engine is epoll, io_uring or adaptive; zc is on (io_uring, the default
// CELERIS_IOURING_SEND_ZC unset: on where the kernel's functional probe passes),
// off (CELERIS_IOURING_SEND_ZC=off), auto (adaptive) or na (epoll). outcome is
// CUT (the stream ended before the hold time), HELD (still open after 12 s),
// NOTSTARTED, CLIENTFAIL or TIMEBOXED. ms_to_end is milliseconds from the
// client's dial. end_cause is policy_close (OnSlowClient answered
// ClientPolicyClose before the end), write_error (the handler's Send failed with
// an error that is not sse.ErrClientClosed), engine_close (no policy close, no
// other write error: the stall close or another engine close; no engine writes a
// log or a counter for a stall close, so the two are not told apart here),
// unknown (the end was seen by the client only), held or none.
// longest_ack_gap_ms is the longest interval in which the SERVER-side socket's
// bytes_acked did not change, polled every 10 ms (the trailing open interval,
// from the last change to the end or to the 12 s mark, is counted; on a CUT
// repetition that interval ends at the close, about one bound after the last
// restamp, so it is censored: closed_gap_max_ms is the longest COMPLETED
// interval and closed_gaps its histogram, <250/250-500/500-750/750-1000/
// 1000-1250/>=1250 ms, and those are what regime comparisons use). acked_samples
// is the number of polls that saw bytes_acked move. sndbuf and rcvbuf are the
// SO_SNDBUF of the server's accepted socket and the SO_RCVBUF of the client
// socket, read back with getsockopt (the kernel doubles what was set).
//
// Policy arms (pol): drop = MaxQueueDepth 4 and OnSlowClient counting and
// answering ClientPolicyDrop (the default's answer; the policy cannot end the
// stream); close = the same answering ClientPolicyClose (the policy can);
// none = MaxQueueDepth 0 and no OnSlowClient (the legacy blocking Send).
//
// A line is built from the numbers of that repetition only (a fresh server per
// repetition, so the engine counters are absolute).

const (
	kib16WT         = time.Second
	kib16SndBuf     = 64 << 10
	kib16RcvBuf     = 32 << 10
	kib16Hold       = 12 * time.Second
	kib16ReadEvery  = 250 * time.Millisecond
	kib16Poll       = 10 * time.Millisecond
	kib16EventBytes = 4300
	kib16EventEvery = 12 * time.Millisecond
	// kib16Budget is the time after process start at which no new repetition is
	// begun (the lane runs go test with -timeout 45m; a timeout kills the binary).
	kib16Budget = 25 * time.Minute
)

var kib16ProcStart = time.Now()

type kib16Arm struct {
	engine string // epoll, io_uring, adaptive
	zc     string // on, off, auto, na
	typ    celeris.EngineType
}

var (
	kib16Epoll    = kib16Arm{"epoll", "na", celeris.Epoll}
	kib16UringOn  = kib16Arm{"io_uring", "on", celeris.IOUring}
	kib16UringOff = kib16Arm{"io_uring", "off", celeris.IOUring}
	kib16Adaptive = kib16Arm{"adaptive", "auto", celeris.Adaptive}
)

type kib16Phase struct {
	read int // KiB per 250 ms
	pol  string
	arms []kib16Arm
	reps int
}

func kib16Plan() []kib16Phase {
	all := []kib16Arm{kib16Epoll, kib16UringOn, kib16UringOff, kib16Adaptive}
	three := []kib16Arm{kib16Epoll, kib16UringOn, kib16UringOff}
	return []kib16Phase{
		{16, "drop", all, 10},
		{1, "drop", all, 5},
		{4, "drop", all, 5},
		{32, "drop", all, 5},
		{64, "drop", all, 5},
		// The two policy arms are additions to the question's cells (they make H3
		// observable) and run last: a time box that bites takes them first.
		{16, "close", three, 5},
		{16, "none", three, 5},
	}
}

func TestStallBound16KiB(t *testing.T) {
	p := probe.Probe()
	_, ssErr := exec.LookPath("ss")
	origZC, origZCSet := os.LookupEnv("CELERIS_IOURING_SEND_ZC")
	t.Cleanup(func() {
		if origZCSet {
			_ = os.Setenv("CELERIS_IOURING_SEND_ZC", origZC)
		} else {
			_ = os.Unsetenv("CELERIS_IOURING_SEND_ZC")
		}
	})
	t.Logf("celeris16 ENV arch=%s kernel=%s io_uring_tier=%v probe_send_zc=%v provided_buffers=%v gomaxprocs=%d numcpu=%d wt_ms=%d sndbuf_set=%d rcvbuf_set=%d hold_s=%d read_every_ms=%d poll_ms=%d event_bytes=%d event_every_ms=%d producer_kib_s=%d async_handlers=true budget_min=%d ss=%v zc_env_orig=%q wmem_max=%s rmem_max=%s tcp_rmem=%s tcp_wmem=%s lo_mtu=%s",
		runtime.GOARCH, p.KernelVersion, p.IOUringTier, p.SendZC, p.ProvidedBuffers, runtime.GOMAXPROCS(0), runtime.NumCPU(),
		kib16WT.Milliseconds(), kib16SndBuf, kib16RcvBuf, int(kib16Hold.Seconds()), kib16ReadEvery.Milliseconds(), kib16Poll.Milliseconds(),
		kib16EventBytes, kib16EventEvery.Milliseconds(), int(float64(kib16EventBytes)/kib16EventEvery.Seconds()/1024),
		int(kib16Budget.Minutes()), ssErr == nil, origZC,
		kib16Proc("/proc/sys/net/core/wmem_max"), kib16Proc("/proc/sys/net/core/rmem_max"),
		kib16Proc("/proc/sys/net/ipv4/tcp_rmem"), kib16Proc("/proc/sys/net/ipv4/tcp_wmem"), kib16LoMTU())

	// CELERIS_KIB16_REPS caps the repetitions of every cell (a smoke run); the
	// lane never sets it.
	repCap := 0
	if v, err := strconv.Atoi(os.Getenv("CELERIS_KIB16_REPS")); err == nil && v > 0 {
		repCap = v
	}
	planned, logged, timeboxed := 0, 0, 0
	failedInARow := map[string]int{}
	for _, ph := range kib16Plan() {
		t.Run(fmt.Sprintf("read%d/%s", ph.read, ph.pol), func(t *testing.T) {
			// Repetition-major across the engine arms, so a time box that bites
			// takes the same number of repetitions from every arm.
			reps := ph.reps
			if repCap > 0 && repCap < reps {
				reps = repCap
			}
			for rep := 1; rep <= reps; rep++ {
				for _, arm := range ph.arms {
					planned++
					key := arm.engine + "/" + arm.zc
					var line string
					switch {
					case time.Since(kib16ProcStart) > kib16Budget:
						timeboxed++
						line = kib16Line(arm, ph.read, rep, "TIMEBOXED", map[string]string{"detail": "no_new_repetition_after_" + kib16Budget.String()}, ph.pol)
					case failedInARow[key] >= 3:
						line = kib16Line(arm, ph.read, rep, "NOTSTARTED", map[string]string{"detail": "three_servers_in_a_row_did_not_start"}, ph.pol)
					default:
						var ok bool
						line, ok = kib16Rep(t, arm, ph.read, ph.pol, rep)
						if ok {
							failedInARow[key] = 0
						} else {
							failedInARow[key]++
						}
					}
					logged++
					t.Log(line)
				}
			}
		})
	}
	t.Logf("celeris16 SUMMARY lines_planned=%d lines_logged=%d timeboxed=%d elapsed_s=%d", planned, logged, timeboxed, int(time.Since(kib16ProcStart).Seconds()))
}

// kib16Line builds a line for a repetition that did not produce measurements.
func kib16Line(a kib16Arm, read, rep int, outcome string, f map[string]string, pol string) string {
	s := fmt.Sprintf("celeris16 CUT engine=%s zc=%s arch=%s read_kib=%d rep=%d outcome=%s ms_to_end=none end_cause=none longest_ack_gap_ms=NA acked_samples=NA sndbuf=NA rcvbuf=NA pol=%s",
		a.engine, a.zc, runtime.GOARCH, read, rep, outcome, pol)
	for _, k := range []string{"detail"} {
		if v, ok := f[k]; ok {
			s += " " + k + "=" + kib16Flat(v)
		}
	}
	return s
}

func kib16Flat(s string) string {
	s = strings.NewReplacer(" ", "_", "=", ":", "\n", "_", "\t", "_", "\"", "").Replace(s)
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

func kib16Proc(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "NA"
	}
	return strings.Join(strings.Fields(string(b)), ",")
}

func kib16LoMTU() string {
	b, err := os.ReadFile("/sys/class/net/lo/mtu")
	if err != nil {
		return "NA"
	}
	return strings.TrimSpace(string(b))
}

// kib16LogBuf collects the server's slog output (a Config.Logger), so that the
// adaptive engine's start engine and any stall-looking line can be reported.
type kib16LogBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *kib16LogBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *kib16LogBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// kib16Start is trySSEServer with the *celeris.Server returned (for EngineInfo)
// and no t.Fatal on a start error. The same readiness poll and the same
// SO_REUSEPORT settle as trySSEServer.
func kib16Start(cfg celeris.Config, h celeris.HandlerFunc) (*celeris.Server, string, func(), error) {
	s := celeris.New(cfg)
	s.GET("/events", h)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.StartWithListenerAndContext(ctx, ln) }()
	deadline := time.Now().Add(30 * time.Second)
	var addr string
	for addr == "" {
		select {
		case err := <-done:
			_ = ln.Close()
			cancel()
			if err != nil {
				return nil, "", nil, err
			}
			return nil, "", nil, errors.New("server start returned nil before the server was ready")
		default:
		}
		if time.Now().After(deadline) {
			cancel()
			_ = ln.Close()
			return nil, "", nil, errors.New("server not ready within 30s, and Start has not returned")
		}
		if a := s.Addr(); a != nil {
			c, err := net.DialTimeout("tcp", a.String(), 100*time.Millisecond)
			if err == nil {
				_ = c.Close()
				addr = a.String()
			}
		}
		if addr == "" {
			time.Sleep(20 * time.Millisecond)
		}
	}
	time.Sleep(300 * time.Millisecond)
	return s, addr, func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
		}
	}, nil
}

// kib16Acks is what the 10 ms poll of the server-side socket saw.
type kib16Acks struct {
	src          string // fd, ss, client, none
	polls        int
	changes      int
	longest      time.Duration // the longest interval of all, the trailing open one included
	closedMax    time.Duration // the longest COMPLETED interval (bytes_acked moved at its end)
	trailing     time.Duration // from the last change to the last poll: ends at the close, so it is censored on a CUT repetition
	ge500, ge750 int           // completed intervals of at least 500 and 750 ms
	bands        [6]int        // completed intervals by length: <250, 250-500, 500-750, 750-1000, 1000-1250, >=1250 ms
	maxPollGap   time.Duration
	wnd0         time.Duration
	maxNotsent   uint32
	sndMSS       uint32
	ackedBytes   uint64
	endState     uint8
}

type kib16Sampler struct {
	src    string
	sample func() (acked uint64, wnd, notsent, mss uint32, state uint8, ok bool)
	stop   chan struct{}
	done   chan struct{}
	res    kib16Acks
}

func (s *kib16Sampler) run() {
	defer close(s.done)
	tk := time.NewTicker(kib16Poll)
	defer tk.Stop()
	var prevPoll, lastChange, lastOK time.Time
	var firstAcked, lastAcked uint64
	started := false
	account := func(g time.Duration) { // a completed interval
		if g > s.res.closedMax {
			s.res.closedMax = g
		}
		if g >= 500*time.Millisecond {
			s.res.ge500++
		}
		if g >= 750*time.Millisecond {
			s.res.ge750++
		}
		b := 0
		for _, edge := range []time.Duration{250, 500, 750, 1000, 1250} {
			if g >= edge*time.Millisecond {
				b++
			}
		}
		s.res.bands[b]++
	}
	finish := func() {
		if started {
			s.res.trailing = lastOK.Sub(lastChange)
			s.res.longest = max(s.res.closedMax, s.res.trailing)
			s.res.ackedBytes = lastAcked - firstAcked
		}
	}
	for {
		select {
		case <-s.stop:
			finish()
			return
		case now := <-tk.C:
			acked, wnd, ns, mss, st, ok := s.sample()
			if !ok || (st != 1 && st != 8) {
				s.res.endState = st
				finish()
				return
			}
			s.res.polls++
			if !started {
				started = true
				firstAcked, lastAcked = acked, acked
				lastChange, prevPoll, lastOK = now, now, now
				s.res.sndMSS = mss
				continue
			}
			if g := now.Sub(prevPoll); g > s.res.maxPollGap {
				s.res.maxPollGap = g
			}
			if wnd == 0 {
				s.res.wnd0 += now.Sub(prevPoll)
			}
			if ns > s.res.maxNotsent {
				s.res.maxNotsent = ns
			}
			if acked != lastAcked {
				account(now.Sub(lastChange))
				lastChange, lastAcked = now, acked
				s.res.changes++
			}
			prevPoll, lastOK = now, now
		}
	}
}

// kib16FD finds the server's accepted socket of the client's connection in this
// process: the descriptor whose local port is the server's and whose peer port
// is the client's. The engines run in this process, and fixed files are off, so
// it is a real descriptor. A closed descriptor fails getpeername (or, once its
// number is reused, fails the port match), which ends the sampling.
func kib16FD(srvPort, cliPort int) int {
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return -1
	}
	for _, e := range ents {
		fd, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if kib16FDIs(fd, srvPort, cliPort) {
			return fd
		}
	}
	return -1
}

func kib16FDIs(fd, srvPort, cliPort int) bool {
	pn, err := unix.Getpeername(fd)
	if err != nil {
		return false
	}
	p4, ok := pn.(*unix.SockaddrInet4)
	if !ok || p4.Port != cliPort {
		return false
	}
	sn, err := unix.Getsockname(fd)
	if err != nil {
		return false
	}
	s4, ok := sn.(*unix.SockaddrInet4)
	return ok && s4.Port == srvPort
}

// kib16ZCProbeRE reads the engine's "SEND_ZC probe result" record (one per
// engine New): functional=true with loopback "true zero-copy" or "copy-fallback
// (expected)", or functional=false.
var kib16ZCProbeRE = regexp.MustCompile(`msg="SEND_ZC probe result" functional=(true|false)(?: loopback="([^"]*)")?`)

var kib16AckedRE = regexp.MustCompile(`bytes_acked:(\d+)`)

// kib16SSSample reads the server-side socket through ss (the fallback when the
// descriptor cannot be found).
func kib16SSSample(srvPort, cliPort int) func() (uint64, uint32, uint32, uint32, uint8, bool) {
	return func() (uint64, uint32, uint32, uint32, uint8, bool) {
		out, err := exec.Command("ss", "-tin", "sport", "=", ":"+strconv.Itoa(srvPort), "and", "dport", "=", ":"+strconv.Itoa(cliPort)).Output()
		if err != nil {
			return 0, 0, 0, 0, 0, false
		}
		m := kib16AckedRE.FindSubmatch(out)
		if m == nil {
			return 0, 0, 0, 0, 0, false
		}
		n, _ := strconv.ParseUint(string(m[1]), 10, 64)
		st := uint8(0)
		switch {
		case bytes.Contains(out, []byte("ESTAB")):
			st = 1
		case bytes.Contains(out, []byte("CLOSE-WAIT")):
			st = 8
		}
		return n, 1, 0, 0, st, true
	}
}

// kib16Client dials with SO_RCVBUF set before the connect (dialSmallRcvBuf888's
// way), sends the SSE request and reads exactly the response head.
func kib16Client(addr string) (net.Conn, error) {
	d := net.Dialer{
		Timeout: 2 * time.Second,
		Control: func(_, _ string, c syscall.RawConn) error {
			var serr error
			if err := c.Control(func(fd uintptr) {
				serr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_RCVBUF, kib16RcvBuf)
			}); err != nil {
				return err
			}
			return serr
		},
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
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}

func kib16ClientInfo(conn net.Conn) (rcvbuf int, ti *unix.TCPInfo) {
	rcvbuf = -1
	tc, ok := conn.(*net.TCPConn)
	if !ok {
		return
	}
	rc, err := tc.SyscallConn()
	if err != nil {
		return
	}
	_ = rc.Control(func(fd uintptr) {
		if v, err := unix.GetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_RCVBUF); err == nil {
			rcvbuf = v
		}
		if x, err := unix.GetsockoptTCPInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_INFO); err == nil {
			ti = x
		}
	})
	return
}

type kib16End struct {
	at   time.Time
	kind string
}

// kib16Rep runs one repetition and returns its line. ok is false when the
// server did not start or the client could not connect.
func kib16Rep(t *testing.T, arm kib16Arm, readKiB int, pol string, rep int) (string, bool) {
	t.Helper()
	var (
		slowCalls    atomic.Int64
		closeAnswers atomic.Int64
		firstClose   atomic.Int64 // unix nanos of the first ClientPolicyClose answer
		events       atomic.Int64
		exitWhy      atomic.Value // string
	)
	disc := make(chan time.Time, 1)
	stopped := func(why string) { exitWhy.CompareAndSwap(nil, why) }
	data := strings.Repeat("x", kib16EventBytes)
	scfg := sse.Config{
		HeartbeatInterval: -1,
		OnDisconnect: func(*celeris.Context, *sse.Client) {
			select {
			case disc <- time.Now():
			default:
			}
		},
		Handler: func(c *sse.Client) {
			ctx := c.Context()
			next := time.Now()
			tm := time.NewTimer(time.Hour)
			defer tm.Stop()
			for {
				next = next.Add(kib16EventEvery)
				d := time.Until(next)
				if d < -100*time.Millisecond {
					next = time.Now() // no unbounded catch-up burst
					d = 0
				}
				if !tm.Stop() {
					select {
					case <-tm.C:
					default:
					}
				}
				tm.Reset(max(d, 0))
				select {
				case <-ctx.Done():
					stopped("ctx-done")
					return
				case <-tm.C:
				}
				if err := c.Send(sse.Event{Event: "tick", Data: data}); err != nil {
					if errors.Is(err, sse.ErrClientClosed) {
						stopped("send:ErrClientClosed")
					} else {
						stopped("send:" + err.Error())
					}
					return
				}
				events.Add(1)
			}
		},
	}
	switch pol {
	case "drop", "close":
		scfg.MaxQueueDepth = 4
		scfg.OnSlowClient = func(*sse.Client, sse.Event) sse.ClientPolicy {
			slowCalls.Add(1)
			if pol == "close" {
				closeAnswers.Add(1)
				firstClose.CompareAndSwap(0, time.Now().UnixNano())
				return sse.ClientPolicyClose
			}
			return sse.ClientPolicyDrop
		}
	}
	lb := &kib16LogBuf{}
	cfg := celeris.Config{
		Engine:          arm.typ,
		AsyncHandlers:   true,
		WriteTimeout:    kib16WT,
		SocketSendBuf:   kib16SndBuf,
		ShutdownTimeout: 2 * time.Second,
		Logger:          slog.New(slog.NewTextHandler(lb, &slog.HandlerOptions{Level: slog.LevelInfo})),
	}
	switch arm.zc {
	case "off":
		_ = os.Setenv("CELERIS_IOURING_SEND_ZC", "off")
	default:
		_ = os.Unsetenv("CELERIS_IOURING_SEND_ZC")
	}

	var (
		srv      *celeris.Server
		addr     string
		shutdown func()
		err      error
	)
	for attempt := 1; attempt <= 3; attempt++ {
		srv, addr, shutdown, err = kib16Start(cfg, sse.New(scfg))
		if err == nil {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil {
		return kib16Line(arm, readKiB, rep, "NOTSTARTED", map[string]string{"detail": err.Error()}, pol), false
	}
	defer shutdown()

	t0 := time.Now()
	conn, err := kib16Client(addr)
	if err != nil {
		return kib16Line(arm, readKiB, rep, "CLIENTFAIL", map[string]string{"detail": err.Error()}, pol), false
	}
	defer func() { _ = conn.Close() }()
	rcvbuf, _ := kib16ClientInfo(conn)

	srvPort := addr[strings.LastIndex(addr, ":")+1:]
	sp, _ := strconv.Atoi(srvPort)
	cp := conn.LocalAddr().(*net.TCPAddr).Port
	smp := &kib16Sampler{stop: make(chan struct{}), done: make(chan struct{})}
	sndbuf := -1
	fd := -1
	for i := 0; i < 200 && fd < 0; i++ { // up to 2 s for the server's side to show
		if fd = kib16FD(sp, cp); fd < 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	switch {
	case fd >= 0:
		smp.src = "fd"
		if v, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_SNDBUF); err == nil {
			sndbuf = v
		}
		smp.sample = func() (uint64, uint32, uint32, uint32, uint8, bool) {
			if !kib16FDIs(fd, sp, cp) {
				return 0, 0, 0, 0, 0, false
			}
			ti, err := unix.GetsockoptTCPInfo(fd, unix.IPPROTO_TCP, unix.TCP_INFO)
			if err != nil {
				return 0, 0, 0, 0, 0, false
			}
			return ti.Bytes_acked, ti.Snd_wnd, ti.Notsent_bytes, ti.Snd_mss, ti.State, true
		}
	default:
		if _, lerr := exec.LookPath("ss"); lerr == nil {
			smp.src = "ss"
			smp.sample = kib16SSSample(sp, cp)
		} else {
			// NOSS: the client side's view of the bytes it has received.
			smp.src = "NOSS-client"
			smp.sample = func() (uint64, uint32, uint32, uint32, uint8, bool) {
				_, ti := kib16ClientInfo(conn)
				if ti == nil {
					return 0, 0, 0, 0, 0, false
				}
				return ti.Bytes_received, 1, 0, ti.Rcv_mss, ti.State, true
			}
		}
	}
	go smp.run()

	// The client: read readKiB KiB every 250 ms, never more.
	var bytesRead atomic.Int64
	clientEnd := make(chan kib16End, 1)
	stopRead := make(chan struct{})
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, readKiB<<10)
		tk := time.NewTicker(kib16ReadEvery)
		defer tk.Stop()
		for {
			select {
			case <-stopRead:
				return
			case <-tk.C:
			}
			_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
			n := 0
			for n < len(buf) {
				m, rerr := conn.Read(buf[n:])
				n += m
				bytesRead.Add(int64(m))
				if rerr != nil {
					var ne net.Error
					if errors.As(rerr, &ne) && ne.Timeout() {
						break
					}
					kind := "err"
					switch {
					case errors.Is(rerr, syscall.ECONNRESET):
						kind = "reset"
					case errors.Is(rerr, io.EOF):
						kind = "eof"
					}
					clientEnd <- kib16End{time.Now(), kind}
					return
				}
			}
		}
	}()

	var (
		endAt     time.Time
		discAt    time.Time
		clientAt  time.Time
		clientHow = "none"
		cut       bool
	)
	hold := time.NewTimer(kib16Hold - time.Since(t0))
	defer hold.Stop()
	select {
	case at := <-disc:
		discAt, endAt, cut = at, at, true
	case ce := <-clientEnd:
		clientAt, clientHow, endAt, cut = ce.at, ce.kind, ce.at, true
		select {
		case at := <-disc:
			discAt, endAt = at, at
		case <-time.After(2 * time.Second):
		}
	case <-hold.C:
	}
	stopAt := time.Now()
	close(smp.stop)
	<-smp.done
	close(stopRead)
	<-readDone
	if clientAt.IsZero() {
		select {
		case ce := <-clientEnd:
			clientAt, clientHow = ce.at, ce.kind
		default:
		}
	}
	// Give a handler that is still leaving a moment to say why.
	for i := 0; i < 50 && cut && exitWhy.Load() == nil; i++ {
		time.Sleep(10 * time.Millisecond)
	}

	var m struct {
		zcSub, zcNotif, inlineB, ringB, errs, errSend, errGone, closes uint64
		have                                                           bool
	}
	if info := srv.EngineInfo(); info != nil {
		mm := info.Metrics
		m.zcSub, m.zcNotif, m.inlineB, m.ringB = mm.ZCSendsSubmitted, mm.ZCNotifs, mm.InlineBytes, mm.RingBytes
		m.errs, m.errSend, m.errGone, m.closes = mm.ErrorCount, mm.ErrorSend, mm.ErrorSendPeerGone, mm.CloseCount
		m.have = true
	}
	_, cti := kib16ClientInfo(conn)
	logs := lb.String()
	why, _ := exitWhy.Load().(string)
	if why == "" {
		why = "running"
	}

	outcome, msEnd, cause := "HELD", "none", "held"
	if cut {
		outcome = "CUT"
		msEnd = strconv.FormatInt(endAt.Sub(t0).Milliseconds(), 10)
		switch {
		case closeAnswers.Load() > 0:
			cause = "policy_close"
		case strings.HasPrefix(why, "send:") && why != "send:ErrClientClosed":
			cause = "write_error"
		case discAt.IsZero():
			cause = "unknown"
		default:
			cause = "engine_close"
		}
	}
	ms := func(at time.Time) string {
		if at.IsZero() {
			return "none"
		}
		return strconv.FormatInt(at.Sub(t0).Milliseconds(), 10)
	}
	polClose := "none"
	if f := firstClose.Load(); f != 0 {
		polClose = strconv.FormatInt(time.Unix(0, f).Sub(t0).Milliseconds(), 10)
	}
	active := "NA"
	if mt := regexp.MustCompile(`adaptive engine listening.*?active=(\w+)`).FindStringSubmatch(logs); mt != nil {
		active = mt[1]
	}
	zcProbe := "NA"
	if mt := kib16ZCProbeRE.FindStringSubmatch(logs); mt != nil {
		switch {
		case mt[1] == "false":
			zcProbe = "not-functional"
		case strings.Contains(mt[2], "true zero-copy"):
			zcProbe = "true-zc"
		case strings.Contains(mt[2], "copy-fallback"):
			zcProbe = "copy-fallback"
		default:
			zcProbe = "functional-other"
		}
	}
	warns := strings.Count(logs, "level=WARN") + strings.Count(logs, "level=ERROR")
	stallLog := "no"
	if strings.Contains(strings.ToLower(logs), "stall") {
		stallLog = "yes"
	}
	var cliRcvMSS, cliRcvSpace uint32
	if cti != nil {
		cliRcvMSS, cliRcvSpace = cti.Rcv_mss, cti.Rcv_space
	}
	r := smp.res
	line := fmt.Sprintf("celeris16 CUT engine=%s zc=%s arch=%s read_kib=%d rep=%d outcome=%s ms_to_end=%s end_cause=%s longest_ack_gap_ms=%d acked_samples=%d sndbuf=%d rcvbuf=%d",
		arm.engine, arm.zc, runtime.GOARCH, readKiB, rep, outcome, msEnd, cause, r.longest.Milliseconds(), r.changes, sndbuf, rcvbuf)
	line += fmt.Sprintf(" pol=%s ondisc_ms=%s client_end=%s client_end_ms=%s slow_calls=%d close_answers=%d policy_close_ms=%s handler_exit=%s events_sent=%d client_read_bytes=%d",
		pol, ms(discAt), clientHow, ms(clientAt), slowCalls.Load(), closeAnswers.Load(), polClose, kib16Flat(why), events.Load(), bytesRead.Load())
	line += fmt.Sprintf(" ack_src=%s polls=%d max_poll_gap_ms=%d trailing_gap_ms=%d closed_gap_max_ms=%d closed_gaps=%d/%d/%d/%d/%d/%d gaps_ge500=%d gaps_ge750=%d wnd0_ms=%d max_notsent=%d acked_bytes=%d snd_mss=%d cli_rcv_mss=%d cli_rcv_space=%d end_state=%d stop_ms=%s",
		r.src, r.polls, r.maxPollGap.Milliseconds(), r.trailing.Milliseconds(), r.closedMax.Milliseconds(),
		r.bands[0], r.bands[1], r.bands[2], r.bands[3], r.bands[4], r.bands[5], r.ge500, r.ge750, r.wnd0.Milliseconds(), r.maxNotsent, r.ackedBytes, r.sndMSS, cliRcvMSS, cliRcvSpace, r.endState, ms(stopAt))
	if m.have {
		line += fmt.Sprintf(" zc_submits=%d zc_notifs=%d inline_bytes=%d ring_bytes=%d err_count=%d err_send=%d err_peergone=%d close_count=%d",
			m.zcSub, m.zcNotif, m.inlineB, m.ringB, m.errs, m.errSend, m.errGone, m.closes)
	} else {
		line += " zc_submits=NA"
	}
	line += fmt.Sprintf(" zc_probe=%s adaptive_active=%s log_warns=%d log_stall=%s", zcProbe, active, warns, stallLog)
	return line, true
}
