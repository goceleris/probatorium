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
)

// Lane KIB16RAW 19 Dec 2026 (coordinator msg_1432544e7322): the docs worker's own
// stall probe, rebuilt inside this lane so that it runs on the cluster with
// server-side tcp_info beside it. It is NOT the SSE shape of stallbound_16kib_linux_test.go:
//
//   - the handler is a raw Async route: c.StreamWriter(), done := c.Detach(), then a
//     goroutine writes WriteHeader(200) and 32 KiB chunks with a 20 ms sleep between
//     them for 12 s (about 1.6 MB/s, never paced to the reader); the stream ends when
//     sw.Write returns an error, which the goroutine reports (ended_err);
//   - the client dials first, and for rcvbuf_when=after calls SetReadBuffer(32 KiB)
//     AFTER the connect (the docs shape: the window scale was negotiated from the
//     default buffer), for rcvbuf_when=before sets SO_RCVBUF 32 KiB BEFORE the
//     connect (the shape of the first lane); it sends a plain GET, reads ONCE
//     (max(size, 1024) bytes) for the head, then on every WriteTimeout/4 tick reads
//     `size` bytes with a single conn.Read (size 0 reads nothing) for a window of 4 s;
//   - Config: Engine, WriteTimeout 1 s, SocketSendBuf 64 KiB, Addr 127.0.0.1:0,
//     started with StartWithContext (the docs harness's way).
//
// This test only MEASURES: it never fails and never skips. One line per repetition:
//
//	celeris16raw CUT engine=E zc=Z arch=A read_kib=N rep=R outcome=O ms_to_end=M end_cause=C longest_ack_gap_ms=G acked_samples=S sndbuf=B rcvbuf=V shape=raw rcvbuf_when=W ended_err=X <extras>
//
// outcome CUT: the stream ended inside the 4 s window (sw.Write returned an error,
// or the client's read failed); HELD: still open at 4 s from the start of the
// client (the docs' "held 4.0 s"), after which the client closes, as in the probe.
// ms_to_end is from the client's start (before the request is written). end_cause:
// stream_error (sw.Write returned an error: the engine's close, a stall close
// included, reaches the handler this way), client_read_error (the client's read
// failed and no write error was seen within 500 ms), held, none. read_kib is the
// read size in KiB (0 reads nothing). The ack-gap fields (longest_ack_gap_ms,
// closed_gap_max_ms, closed_gaps, trailing_gap_ms, max_poll_gap_ms) are those of
// stallbound_16kib_linux_test.go: the SERVER-side socket's bytes_acked polled every
// 10 ms. longest_ack_gap_ms and trailing_gap_ms are censored by the close on a CUT.

const (
	kibrawWT        = time.Second
	kibrawSndBuf    = 64 << 10
	kibrawRcvBuf    = 32 << 10
	kibrawWindow    = 4 * time.Second
	kibrawProduce   = 12 * time.Second
	kibrawReadEvery = kibrawWT / 4
	kibrawPoll      = 10 * time.Millisecond
	kibrawChunk     = 32 << 10
	kibrawChunkGap  = 20 * time.Millisecond
	// kibrawBudget is the time after process start at which no new repetition is
	// begun (the lane runs go test with -timeout 45m).
	kibrawBudget = 25 * time.Minute
)

var kibrawProcStart = time.Now()

type kibrawArm struct {
	engine string // epoll, io_uring
	zc     string // on, off, na
	typ    celeris.EngineType
}

var (
	kibrawEpoll    = kibrawArm{"epoll", "na", celeris.Epoll}
	kibrawUringOn  = kibrawArm{"io_uring", "on", celeris.IOUring}
	kibrawUringOff = kibrawArm{"io_uring", "off", celeris.IOUring}
)

type kibrawPhase struct {
	when string // after, before
	read int    // KiB per tick, 0 reads nothing
	reps int
}

func kibrawPlan() []kibrawPhase {
	var p []kibrawPhase
	p = append(p, kibrawPhase{"after", 16, 10}, kibrawPhase{"before", 16, 10})
	for _, w := range []string{"after", "before"} {
		for _, r := range []int{0, 1, 4, 8, 24, 32, 64} {
			p = append(p, kibrawPhase{w, r, 5})
		}
	}
	return p
}

func TestStallBoundRaw16KiB(t *testing.T) {
	pr := probe.Probe()
	_, ssErr := exec.LookPath("ss")
	origZC, origZCSet := os.LookupEnv("CELERIS_IOURING_SEND_ZC")
	t.Cleanup(func() {
		if origZCSet {
			_ = os.Setenv("CELERIS_IOURING_SEND_ZC", origZC)
		} else {
			_ = os.Unsetenv("CELERIS_IOURING_SEND_ZC")
		}
	})
	t.Logf("celeris16raw ENV arch=%s kernel=%s io_uring_tier=%v probe_send_zc=%v provided_buffers=%v gomaxprocs=%d numcpu=%d wt_ms=%d sndbuf_set=%d rcvbuf_set=%d window_s=%d produce_s=%d chunk_bytes=%d chunk_gap_ms=%d read_every_ms=%d poll_ms=%d budget_min=%d ss=%v zc_env_orig=%q wmem_max=%s rmem_max=%s tcp_rmem=%s tcp_wmem=%s lo_mtu=%s",
		runtime.GOARCH, pr.KernelVersion, pr.IOUringTier, pr.SendZC, pr.ProvidedBuffers, runtime.GOMAXPROCS(0), runtime.NumCPU(),
		kibrawWT.Milliseconds(), kibrawSndBuf, kibrawRcvBuf, int(kibrawWindow.Seconds()), int(kibrawProduce.Seconds()), kibrawChunk, kibrawChunkGap.Milliseconds(),
		kibrawReadEvery.Milliseconds(), kibrawPoll.Milliseconds(), int(kibrawBudget.Minutes()), ssErr == nil, origZC,
		kibrawProc("/proc/sys/net/core/wmem_max"), kibrawProc("/proc/sys/net/core/rmem_max"),
		kibrawProc("/proc/sys/net/ipv4/tcp_rmem"), kibrawProc("/proc/sys/net/ipv4/tcp_wmem"), kibrawLoMTU())

	arms := []kibrawArm{kibrawEpoll, kibrawUringOn, kibrawUringOff}
	repCap := 0
	if v, err := strconv.Atoi(os.Getenv("CELERIS_KIB16RAW_REPS")); err == nil && v > 0 {
		repCap = v
	}
	planned, timeboxed := 0, 0
	failedInARow := map[string]int{}
	for _, ph := range kibrawPlan() {
		t.Run(fmt.Sprintf("%s/read%d", ph.when, ph.read), func(t *testing.T) {
			reps := ph.reps
			if repCap > 0 && repCap < reps {
				reps = repCap
			}
			for rep := 1; rep <= reps; rep++ {
				for _, arm := range arms {
					planned++
					key := arm.engine + "/" + arm.zc
					var line string
					switch {
					case time.Since(kibrawProcStart) > kibrawBudget:
						timeboxed++
						line = kibrawNoData(arm, ph.when, ph.read, rep, "TIMEBOXED", "no_new_repetition_after_"+kibrawBudget.String())
					case failedInARow[key] >= 3:
						line = kibrawNoData(arm, ph.when, ph.read, rep, "NOTSTARTED", "three_servers_in_a_row_did_not_start")
					default:
						var ok bool
						line, ok = kibrawRep(arm, ph.when, ph.read, rep)
						if ok {
							failedInARow[key] = 0
						} else {
							failedInARow[key]++
						}
					}
					t.Log(line)
				}
			}
		})
	}
	t.Logf("celeris16raw SUMMARY lines_planned=%d lines_logged=%d timeboxed=%d elapsed_s=%d", planned, planned, timeboxed, int(time.Since(kibrawProcStart).Seconds()))
}

// kibrawNoData is the line of a repetition that produced no measurement.
func kibrawNoData(a kibrawArm, when string, read, rep int, outcome, detail string) string {
	return fmt.Sprintf("celeris16raw CUT engine=%s zc=%s arch=%s read_kib=%d rep=%d outcome=%s ms_to_end=none end_cause=none longest_ack_gap_ms=NA acked_samples=NA sndbuf=NA rcvbuf=NA shape=raw rcvbuf_when=%s ended_err=none detail=%s",
		a.engine, a.zc, runtime.GOARCH, read, rep, outcome, when, kibrawFlat(detail))
}

// kibrawStart starts a server the docs harness's way (Config.Addr 127.0.0.1:0,
// StartWithContext, a readiness dial) and returns the *celeris.Server for EngineInfo.
func kibrawStart(cfg celeris.Config, register func(*celeris.Server)) (*celeris.Server, string, func(), error) {
	s := celeris.New(cfg)
	register(s)
	failed := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := s.StartWithContext(ctx); err != nil {
			failed <- err
		}
	}()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
		}
	}
	for range 500 {
		select {
		case err := <-failed:
			cancel()
			return nil, "", nil, err
		default:
		}
		if a := s.Addr(); a != nil {
			if c, err := net.DialTimeout("tcp", a.String(), time.Second); err == nil {
				_ = c.Close()
				return s, a.String(), stop, nil
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	stop()
	return nil, "", nil, errors.New("no listener after 5s")
}

type kibrawEnded struct {
	at  time.Time
	err error
}

type kibrawClientEnd struct {
	at   time.Time
	kind string
}

// kibrawRep runs one repetition and returns its line; ok is false when the
// server did not start or the client could not connect.
func kibrawRep(arm kibrawArm, when string, readKiB, rep int) (string, bool) {
	size := readKiB << 10 // bytes per read; 0 reads nothing
	ended := make(chan kibrawEnded, 1)
	var chunks atomic.Int64
	lb := &kibrawLogBuf{}
	cfg := celeris.Config{
		Engine:          arm.typ,
		Addr:            "127.0.0.1:0",
		WriteTimeout:    kibrawWT,
		SocketSendBuf:   kibrawSndBuf,
		ShutdownTimeout: 2 * time.Second,
		Logger:          slog.New(slog.NewTextHandler(lb, &slog.HandlerOptions{Level: slog.LevelInfo})),
	}
	switch arm.zc {
	case "off":
		_ = os.Setenv("CELERIS_IOURING_SEND_ZC", "off")
	default:
		_ = os.Unsetenv("CELERIS_IOURING_SEND_ZC")
	}
	register := func(s *celeris.Server) {
		s.GET("/s", func(c *celeris.Context) error {
			sw := c.StreamWriter()
			done := c.Detach()
			go func() {
				var err error
				defer func() { done(); ended <- kibrawEnded{time.Now(), err} }()
				if err = sw.WriteHeader(200, nil); err != nil {
					return
				}
				chunk := make([]byte, kibrawChunk)
				for end := time.Now().Add(kibrawProduce); time.Now().Before(end); {
					if _, err = sw.Write(chunk); err != nil {
						return
					}
					chunks.Add(1)
					time.Sleep(kibrawChunkGap)
				}
			}()
			return nil
		}).Async()
	}
	var (
		srv  *celeris.Server
		addr string
		stop func()
		err  error
	)
	for attempt := 1; attempt <= 3; attempt++ {
		srv, addr, stop, err = kibrawStart(cfg, register)
		if err == nil {
			break
		}
		if strings.Contains(err.Error(), "cannot allocate memory") {
			time.Sleep(2 * time.Second)
		} else {
			time.Sleep(200 * time.Millisecond)
		}
	}
	if err != nil {
		return kibrawNoData(arm, when, readKiB, rep, "NOTSTARTED", err.Error()), false
	}
	defer stop()

	// The client: the docs probe's sequence.
	var conn net.Conn
	if when == "before" {
		d := net.Dialer{Timeout: 2 * time.Second, Control: func(_, _ string, c syscall.RawConn) error {
			var serr error
			if err := c.Control(func(fd uintptr) { serr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_RCVBUF, kibrawRcvBuf) }); err != nil {
				return err
			}
			return serr
		}}
		conn, err = d.Dial("tcp", addr)
	} else {
		conn, err = net.Dial("tcp", addr)
		if err == nil {
			_ = conn.(*net.TCPConn).SetReadBuffer(kibrawRcvBuf)
		}
	}
	if err != nil {
		return kibrawNoData(arm, when, readKiB, rep, "CLIENTFAIL", "dial:"+err.Error()), false
	}
	closed := false
	closeConn := func() {
		if !closed {
			closed = true
			_ = conn.Close()
		}
	}
	defer closeConn()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	start := time.Now()
	_, _ = io.WriteString(conn, "GET /s HTTP/1.1\r\nHost: x\r\n\r\n")
	buf := make([]byte, max(size, 1024))
	if _, err := conn.Read(buf); err != nil {
		return kibrawNoData(arm, when, readKiB, rep, "CLIENTFAIL", "head:"+err.Error()), false
	}
	rcvbuf, _ := kibrawClientInfo(conn)
	sp, _ := strconv.Atoi(addr[strings.LastIndex(addr, ":")+1:])
	cp := conn.LocalAddr().(*net.TCPAddr).Port
	smp := &kibrawSampler{stop: make(chan struct{}), done: make(chan struct{})}
	sndbuf, fd := -1, -1
	for i := 0; i < 200 && fd < 0; i++ {
		if fd = kibrawFD(sp, cp); fd < 0 {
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
			if !kibrawFDIs(fd, sp, cp) {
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
			smp.sample = kibrawSSSample(sp, cp)
		} else {
			smp.src = "NOSS-client"
			smp.sample = func() (uint64, uint32, uint32, uint32, uint8, bool) {
				_, ti := kibrawClientInfo(conn)
				if ti == nil {
					return 0, 0, 0, 0, 0, false
				}
				return ti.Bytes_received, 1, 0, ti.Rcv_mss, ti.State, true
			}
		}
	}
	go smp.run()

	// The reads: one conn.Read of up to size bytes on every WriteTimeout/4 tick,
	// the first at once (the probe's loop runs its body before it waits for a tick).
	var got atomic.Int64
	var stopping atomic.Bool
	clientEnd := make(chan kibrawClientEnd, 1)
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		tick := time.NewTicker(kibrawReadEvery)
		defer tick.Stop()
		for {
			if size > 0 {
				n, rerr := conn.Read(buf[:size])
				got.Add(int64(n))
				if rerr != nil {
					if !stopping.Load() {
						kind := "err"
						switch {
						case errors.Is(rerr, syscall.ECONNRESET):
							kind = "reset"
						case errors.Is(rerr, io.EOF):
							kind = "eof"
						}
						clientEnd <- kibrawClientEnd{time.Now(), kind}
					}
					return
				}
			}
			<-tick.C
			if stopping.Load() {
				return
			}
		}
	}()

	var (
		cut       bool
		endedAt   time.Time
		endedErr  error
		haveEnded bool
		clientAt  time.Time
		clientHow = "none"
	)
	hold := time.NewTimer(kibrawWindow - time.Since(start))
	defer hold.Stop()
	select {
	case ev := <-ended:
		cut, haveEnded, endedAt, endedErr = true, true, ev.at, ev.err
	case ce := <-clientEnd:
		cut, clientAt, clientHow = true, ce.at, ce.kind
		select {
		case ev := <-ended:
			haveEnded, endedAt, endedErr = true, ev.at, ev.err
		case <-time.After(500 * time.Millisecond):
		}
	case <-hold.C:
	}
	stopAt := time.Now()
	close(smp.stop)
	<-smp.done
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
	_, cti := kibrawClientInfo(conn)
	// As the probe does: close the connection, then wait for the writer to end.
	stopping.Store(true)
	closeConn()
	select {
	case <-readDone:
	case <-time.After(2 * time.Second):
	}
	if !haveEnded && !cut {
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
		}
	}
	logs := lb.String()

	outcome, msEnd, cause := "HELD", "none", "held"
	endErr := "none"
	if cut {
		outcome = "CUT"
		at := endedAt
		cause = "stream_error"
		if !haveEnded {
			at, cause = clientAt, "client_read_error"
		}
		msEnd = strconv.FormatInt(at.Sub(start).Milliseconds(), 10)
		if endedErr != nil {
			endErr = kibrawFlat(endedErr.Error())
		} else if haveEnded {
			endErr = "nil"
		}
	}
	ms := func(at time.Time) string {
		if at.IsZero() {
			return "none"
		}
		return strconv.FormatInt(at.Sub(start).Milliseconds(), 10)
	}
	zcProbe := "NA"
	if mt := kibrawZCProbeRE.FindStringSubmatch(logs); mt != nil {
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
	line := fmt.Sprintf("celeris16raw CUT engine=%s zc=%s arch=%s read_kib=%d rep=%d outcome=%s ms_to_end=%s end_cause=%s longest_ack_gap_ms=%d acked_samples=%d sndbuf=%d rcvbuf=%d shape=raw rcvbuf_when=%s ended_err=%s",
		arm.engine, arm.zc, runtime.GOARCH, readKiB, rep, outcome, msEnd, cause, r.longest.Milliseconds(), r.changes, sndbuf, rcvbuf, when, endErr)
	line += fmt.Sprintf(" ended_ms=%s client_end=%s client_end_ms=%s chunks_written=%d client_read_bytes=%d",
		ms(endedAt), clientHow, ms(clientAt), chunks.Load(), got.Load())
	line += fmt.Sprintf(" ack_src=%s polls=%d max_poll_gap_ms=%d trailing_gap_ms=%d closed_gap_max_ms=%d closed_gaps=%d/%d/%d/%d/%d/%d gaps_ge500=%d gaps_ge750=%d wnd0_ms=%d max_notsent=%d acked_bytes=%d snd_mss=%d cli_rcv_mss=%d cli_rcv_space=%d end_state=%d stop_ms=%s",
		r.src, r.polls, r.maxPollGap.Milliseconds(), r.trailing.Milliseconds(), r.closedMax.Milliseconds(),
		r.bands[0], r.bands[1], r.bands[2], r.bands[3], r.bands[4], r.bands[5], r.ge500, r.ge750, r.wnd0.Milliseconds(), r.maxNotsent, r.ackedBytes, r.sndMSS, cliRcvMSS, cliRcvSpace, r.endState, ms(stopAt))
	if m.have {
		line += fmt.Sprintf(" zc_submits=%d zc_notifs=%d inline_bytes=%d ring_bytes=%d err_count=%d err_send=%d err_peergone=%d close_count=%d",
			m.zcSub, m.zcNotif, m.inlineB, m.ringB, m.errs, m.errSend, m.errGone, m.closes)
	} else {
		line += " zc_submits=NA"
	}
	line += fmt.Sprintf(" zc_probe=%s log_warns=%d log_stall=%s", zcProbe, warns, stallLog)
	return line, true
}

func kibrawFlat(s string) string {
	s = strings.NewReplacer(" ", "_", "=", ":", "\n", "_", "\t", "_", "\"", "").Replace(s)
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

func kibrawProc(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "NA"
	}
	return strings.Join(strings.Fields(string(b)), ",")
}

func kibrawLoMTU() string {
	b, err := os.ReadFile("/sys/class/net/lo/mtu")
	if err != nil {
		return "NA"
	}
	return strings.TrimSpace(string(b))
}

// kibrawLogBuf collects the server's slog output (a Config.Logger), so that the
// adaptive engine's start engine and any stall-looking line can be reported.
type kibrawLogBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *kibrawLogBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *kibrawLogBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// kibrawAcks is what the 10 ms poll of the server-side socket saw.
type kibrawAcks struct {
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

type kibrawSampler struct {
	src    string
	sample func() (acked uint64, wnd, notsent, mss uint32, state uint8, ok bool)
	stop   chan struct{}
	done   chan struct{}
	res    kibrawAcks
}

func (s *kibrawSampler) run() {
	defer close(s.done)
	tk := time.NewTicker(kibrawPoll)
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

// kibrawFD finds the server's accepted socket of the client's connection in this
// process: the descriptor whose local port is the server's and whose peer port
// is the client's. The engines run in this process, and fixed files are off, so
// it is a real descriptor. A closed descriptor fails getpeername (or, once its
// number is reused, fails the port match), which ends the sampling.
func kibrawFD(srvPort, cliPort int) int {
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return -1
	}
	for _, e := range ents {
		fd, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if kibrawFDIs(fd, srvPort, cliPort) {
			return fd
		}
	}
	return -1
}

func kibrawFDIs(fd, srvPort, cliPort int) bool {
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

// kibrawZCProbeRE reads the engine's "SEND_ZC probe result" record (one per
// engine New): functional=true with loopback "true zero-copy" or "copy-fallback
// (expected)", or functional=false.
var kibrawZCProbeRE = regexp.MustCompile(`msg="SEND_ZC probe result" functional=(true|false)(?: loopback="([^"]*)")?`)

var kibrawAckedRE = regexp.MustCompile(`bytes_acked:(\d+)`)

// kibrawSSSample reads the server-side socket through ss (the fallback when the
// descriptor cannot be found).
func kibrawSSSample(srvPort, cliPort int) func() (uint64, uint32, uint32, uint32, uint8, bool) {
	return func() (uint64, uint32, uint32, uint32, uint8, bool) {
		out, err := exec.Command("ss", "-tin", "sport", "=", ":"+strconv.Itoa(srvPort), "and", "dport", "=", ":"+strconv.Itoa(cliPort)).Output()
		if err != nil {
			return 0, 0, 0, 0, 0, false
		}
		m := kibrawAckedRE.FindSubmatch(out)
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

func kibrawClientInfo(conn net.Conn) (rcvbuf int, ti *unix.TCPInfo) {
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
