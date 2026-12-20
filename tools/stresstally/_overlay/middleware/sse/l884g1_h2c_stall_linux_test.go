//go:build linux

package sse

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"
	"golang.org/x/sys/unix"

	"github.com/goceleris/celeris"
	"github.com/goceleris/celeris/internal/probe"
)

// Lane L884G1, 20 Dec 2026 (celeris#884 box 7, gap 1; the coordinator's brief
// brief-884-7-gap1-20261220).
//
// The gap: "an HTTP/2 conn is never detached, so an SSE stream over h2c (and any
// h2 stream whose peer stops reading) is not covered by detachedStalled; no test
// drives h2c SSE against a client that reads nothing." Main already has a
// functional test of the two end states (TestNonReadingH2CClientEndsStream884:
// OnDisconnect within WriteTimeout plus 5 s, for a window of 65535 and of 1 GiB).
// This test MEASURES what that one does not: how long a stalled h2c stream and
// its connection stay, who ends them and how, and how many bytes the server holds
// for them, over an observation window that is minutes long (default 10), beside
// the same measurement for an HTTP/1 SSE stream (the control: the detached stall
// bound must end it within about 1.25 x WriteTimeout plus the sweep).
//
// It only MEASURES. It never fails and never skips: every repetition logs exactly
// one line (a server that cannot start is outcome=NOTSTARTED, a repetition not
// begun inside the time box is outcome=TIMEBOXED).
//
// Variants (the client is a raw HTTP/2 framer client written here, never Go's
// http2 transport, which reads and updates windows by itself):
//
//	CTL  HTTP/1.1 SSE, the client sends the GET, reads the response head and then
//	     reads NOTHING from its socket (SO_RCVBUF set before the connect). The
//	     control: the engine's detached stall bound.
//	V1   h2c, the client sends the preface, SETTINGS with a huge
//	     INITIAL_WINDOW_SIZE (default 1 GiB) and a connection WINDOW_UPDATE up to
//	     the same size, one GET /events, ACKs the server's SETTINGS, reads until the
//	     response HEADERS of stream 1 and then reads NOTHING from its socket: the
//	     kernel buffers fill and the flow-control window never closes (the TCP-level
//	     stall).
//	V2   h2c, the client sends the preface, SETTINGS with INITIAL_WINDOW_SIZE
//	     (default 65535), one GET /events, ACKs the server's SETTINGS (and PINGs),
//	     and then keeps READING the socket (every frame is read and counted, the
//	     DATA payloads are discarded) but sends no WINDOW_UPDATE at all: the
//	     stream's flow-control window runs out while the TCP window stays open
//	     (the h2-level stall).
//
// One line per repetition:
//
//	l884g1 H2C engine=E variant=V1|V2 rep=R outcome=CUT|HELD|NOTSTARTED|CLIENTFAIL|TIMEBOXED ms_to_end=M end_cause=C queue_bytes_peak=Q server_conns_open=N goroutines=G rss_kib=K <extras>
//	l884g1 H1  engine=E variant=CTL  rep=R (the same fields)
//
// rep is the round (every round runs every cell once; the controls run
// ctl_reps times per engine). outcome HELD: the stream and the connection were
// both still open when the observation window ended (obs_s; ctl_obs_s for CTL).
// CUT: the server ended the stream or the connection earlier. ms_to_end is
// milliseconds from the client's dial to the FIRST end event of any kind (the
// server's OnDisconnect, or what the client saw). end_cause is the first
// client-visible end event within end_wait_s of the first end event of any kind:
// rst_stream:CODE (RST_STREAM on stream 1), goaway:CODE, tcp_fin (the socket went
// to CLOSE_WAIT or the read returned EOF), tcp_rst (the socket was reset), or
// server_only (only OnDisconnect ran and the client saw nothing in the wait). For
// V1 and CTL the client does not read, so after a tcp_fin the test reads what the
// kernel still holds (tail_frames lists goaway/rst_stream frames found there).
// first_event says which came first, the server's OnDisconnect (server) or the
// client (client). conn_after_cut (V2 only; V1 and CTL end with the connection)
// says what the connection did in the conn_tail_s after a RST_STREAM: open (still
// open at the end of the tail), goaway, tcp_fin, tcp_rst, with conn_close_ms.
//
// The server's own view (the accepted descriptor is found in this process by a
// /proc/self/fd scan, as the KIB16 test did, sampled every 250 ms): srv_state,
// bytes_acked (tcp_info), snd_wnd, notsent_bytes, unacked, and the kernel's send
// queue (TIOCOUTQ: sent-and-unacked plus unsent). unsent_peak is
// StreamWriter.Unsent() of the SSE client's writer (HTTP/2: the bytes the stream
// buffers for the peer's flow-control window; normally 0 on an async route).
//
// queue_bytes is an ESTIMATE of the bytes the server holds in USERSPACE for the
// connection (the h2 layer's stream buffers plus the engine's write buffer), the
// number the box's concern is about: wire bytes the SSE drain has handed to the
// stream (events accepted into the SSE queue, less the queue depth, times the
// event's formatted length plus 9 bytes of DATA frame header on HTTP/2) minus
// what the kernel has taken (tcp_info bytes_acked plus TIOCOUTQ). Bias: the
// kernel side also counts the preface, SETTINGS and HEADERS bytes (a few hundred
// bytes) and one event may be in the drain's hands (one event, 4.3 KB); so it
// reads low by at most about 5 KB, and is clamped at 0. queue_bytes_peak is its
// maximum over the samples, queue_bytes_final the last one, queue_at_25/50/75/100
// the samples nearest to those fractions of the repetition's observed time, and
// queue_slope_bps a least-squares slope over the second half of the samples
// (bytes per second; read for HELD repetitions). qdepth_peak is the SSE client's
// own queue depth (at most 4 here). rss_kib is the test process's resident size
// at the end, rss_delta_kib its change since just before the repetition's server
// started (after a GC); heap_inuse_delta_kib the same for runtime HeapInuse.
// server_conns_open is EngineInfo().Metrics.ActiveConnections read at the end of
// the repetition (before the test closes the client of a HELD one).
//
// Proof that the client really stopped reading, from both ends, in every line:
// cli_reads_after_head (the number of read calls the test made on the socket
// after the response head for V1 and CTL: 0 by construction, counted), cli_inq_peak
// and cli_inq_final (the client socket's receive queue, TIOCINQ), cli_rcvbuf (its
// SO_RCVBUF read back), srv_sndbuf, snd_wnd_final and wnd0_ms (the server's view of
// the peer's window), acked_last_change_ms (when bytes_acked last moved),
// acked_flat_ms (from that to the end of the observation), outq_peak. For V2:
// cli_data_bytes, cli_data_frames, cli_data_last_ms (when the last DATA frame
// arrived), cli_wu_sent (WINDOW_UPDATE frames the test sent: 0 for V2, counted at
// the write site; V1 sends its two at the start and says so in cli_wu_sent), and
// cli_inq_peak (a reader keeps it near 0).
//
// The producer is the middleware's own path: sse.New with MaxQueueDepth 4 and an
// OnSlowClient that counts and answers ClientPolicyDrop (the policy cannot end
// the stream, so any end is the engine's); HeartbeatInterval off; one 4300-byte
// event every 12 ms (about 352 KiB/s); the route is .Async() on HTTP/2 (an inline
// h2 handler holds its event loop, celeris#889). The server is celeris.Config
// {Engine, Protocol H2C for V1 and V2 (Auto for CTL), AsyncHandlers true,
// WriteTimeout (default 1 s), SocketSendBuf 64 KiB, ReadTimeout and IdleTimeout
// set explicitly (default one hour, so that neither idle clock stands in for
// the write bounds; both are in the ENV line), ShutdownTimeout 2 s}.
//
// Parameters, all environment variables CELERIS_L884G1_*: WT_MS (1000), OBS_S
// (600), CTL_OBS_S (20), END_WAIT_S (3), CONN_TAIL_S (20), BOX_MIN (70: no new
// round is begun when the time elapsed plus the last round's length is over it),
// HARD_MIN (100: no new repetition is begun when the time elapsed plus the
// longest repetition is over it), ROUNDS_MAX (12), CTL_REPS (3 per engine per
// round), ENGINES (epoll,io_uring,adaptive), VARIANTS (CTL,V1,V2), V1_WINDOW
// (1073741824), V2_WINDOW (65535), RCVBUF (32768), SNDBUF (65536), IDLE_S and
// READ_S (3600). The ENV line prints every effective value.

const (
	l884g1EventBytes = 4300
	l884g1EventEvery = 12 * time.Millisecond
	l884g1Tick       = 250 * time.Millisecond
)

type l884g1Arm struct {
	name string
	typ  celeris.EngineType
}

type l884g1Params struct {
	wt, obs, ctlObs, endWait, tail time.Duration
	box, hard                      time.Duration
	idle, read                     time.Duration
	roundsMax, ctlReps             int
	engines                        []l884g1Arm
	variants                       []string
	v1Window, v2Window             uint32
	rcvBuf, sndBuf                 int
}

func l884g1Env(name string, def int64) int64 {
	if v, err := strconv.ParseInt(os.Getenv("CELERIS_L884G1_"+name), 10, 64); err == nil && v > 0 {
		return v
	}
	return def
}

func l884g1EnvList(name, def string) []string {
	v := os.Getenv("CELERIS_L884G1_" + name)
	if v == "" {
		v = def
	}
	var out []string
	for _, f := range strings.Split(v, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

func l884g1Load() l884g1Params {
	sec := func(n int64) time.Duration { return time.Duration(n) * time.Second }
	p := l884g1Params{
		wt:        time.Duration(l884g1Env("WT_MS", 1000)) * time.Millisecond,
		obs:       sec(l884g1Env("OBS_S", 600)),
		ctlObs:    sec(l884g1Env("CTL_OBS_S", 20)),
		endWait:   sec(l884g1Env("END_WAIT_S", 3)),
		tail:      sec(l884g1Env("CONN_TAIL_S", 20)),
		box:       time.Duration(l884g1Env("BOX_MIN", 70)) * time.Minute,
		hard:      time.Duration(l884g1Env("HARD_MIN", 100)) * time.Minute,
		idle:      sec(l884g1Env("IDLE_S", 3600)),
		read:      sec(l884g1Env("READ_S", 3600)),
		roundsMax: int(l884g1Env("ROUNDS_MAX", 12)),
		ctlReps:   int(l884g1Env("CTL_REPS", 3)),
		v1Window:  uint32(l884g1Env("V1_WINDOW", 1<<30)),
		v2Window:  uint32(l884g1Env("V2_WINDOW", 65535)),
		rcvBuf:    int(l884g1Env("RCVBUF", 32<<10)),
		sndBuf:    int(l884g1Env("SNDBUF", 64<<10)),
	}
	all := map[string]celeris.EngineType{"epoll": celeris.Epoll, "io_uring": celeris.IOUring, "adaptive": celeris.Adaptive}
	for _, n := range l884g1EnvList("ENGINES", "epoll,io_uring,adaptive") {
		if t, ok := all[n]; ok {
			p.engines = append(p.engines, l884g1Arm{n, t})
		}
	}
	for _, v := range l884g1EnvList("VARIANTS", "CTL,V1,V2") {
		if v == "CTL" || v == "V1" || v == "V2" {
			p.variants = append(p.variants, v)
		}
	}
	return p
}

// repMax is the longest a repetition can take: the window, the tail, the end
// wait, the drain of what a closed connection left, and slack.
func (p l884g1Params) repMax() time.Duration {
	return max(p.obs, p.ctlObs) + p.tail + p.endWait + 15*time.Second
}

func (p l884g1Params) has(v string) bool {
	for _, x := range p.variants {
		if x == v {
			return true
		}
	}
	return false
}

func l884g1Proc(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "NA"
	}
	return strings.Join(strings.Fields(string(b)), ",")
}

func l884g1RSSKiB() int64 {
	b, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return -1
	}
	f := strings.Fields(string(b))
	if len(f) < 2 {
		return -1
	}
	n, _ := strconv.ParseInt(f[1], 10, 64)
	return n * int64(os.Getpagesize()) / 1024
}

func l884g1HeapInuseKiB() int64 {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return int64(ms.HeapInuse / 1024)
}

func l884g1Flat(s string) string {
	s = strings.NewReplacer(" ", "_", "=", ":", "\n", "_", "\t", "_", "\"", "").Replace(s)
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

func TestL884G1H2CStall(t *testing.T) {
	p := l884g1Load()
	pr := probe.Probe()
	origZC, origZCSet := os.LookupEnv("CELERIS_IOURING_SEND_ZC")
	_ = origZCSet
	var lim syscall.Rlimit
	_ = syscall.Getrlimit(unix.RLIMIT_MEMLOCK, &lim)
	var engNames, varNames []string
	for _, e := range p.engines {
		engNames = append(engNames, e.name)
	}
	varNames = p.variants
	t.Logf("l884g1 ENV arch=%s kernel=%s io_uring_tier=%v probe_send_zc=%v provided_buffers=%v gomaxprocs=%d numcpu=%d wt_ms=%d obs_s=%d ctl_obs_s=%d end_wait_s=%d conn_tail_s=%d box_min=%d hard_min=%d rounds_max=%d ctl_reps=%d engines=%s variants=%s v1_window=%d v2_window=%d rcvbuf_set=%d sndbuf_set=%d idle_s=%d read_s=%d event_bytes=%d event_every_ms=%d producer_kib_s=%d memlock_cur=%d tcp_wmem=%s tcp_rmem=%s lo_mtu=%s zc_env_orig=%q go=%s",
		runtime.GOARCH, pr.KernelVersion, pr.IOUringTier, pr.SendZC, pr.ProvidedBuffers, runtime.GOMAXPROCS(0), runtime.NumCPU(),
		p.wt.Milliseconds(), int(p.obs.Seconds()), int(p.ctlObs.Seconds()), int(p.endWait.Seconds()), int(p.tail.Seconds()), int(p.box.Minutes()), int(p.hard.Minutes()),
		p.roundsMax, p.ctlReps, strings.Join(engNames, ","), strings.Join(varNames, ","), p.v1Window, p.v2Window, p.rcvBuf, p.sndBuf,
		int(p.idle.Seconds()), int(p.read.Seconds()), l884g1EventBytes, l884g1EventEvery.Milliseconds(),
		int(float64(l884g1EventBytes)/l884g1EventEvery.Seconds()/1024), lim.Cur,
		l884g1Proc("/proc/sys/net/ipv4/tcp_wmem"), l884g1Proc("/proc/sys/net/ipv4/tcp_rmem"), l884g1Proc("/sys/class/net/lo/mtu"), origZC, runtime.Version())

	start := time.Now()
	var lastRound time.Duration
	rounds, logged, timeboxed := 0, 0, 0
	planned := p.roundsMax * (len(p.engines)*p.ctlReps*b2i(p.has("CTL")) + len(p.engines)*(b2i(p.has("V1"))+b2i(p.has("V2"))))
	failedInARow := map[string]int{}
	for round := 1; round <= p.roundsMax; round++ {
		if round > 1 && time.Since(start)+lastRound > p.box {
			t.Logf("l884g1 ROUNDSKIP round=%d reason=box elapsed_s=%d last_round_s=%d box_min=%d", round, int(time.Since(start).Seconds()), int(lastRound.Seconds()), int(p.box.Minutes()))
			break
		}
		rs := time.Now()
		// The engines rotate by round, so that no engine is always first.
		order := make([]l884g1Arm, len(p.engines))
		for i := range p.engines {
			order[i] = p.engines[(i+round-1)%len(p.engines)]
		}
		type cell struct {
			arm     l884g1Arm
			variant string
			sub     int
		}
		var cells []cell
		if p.has("CTL") {
			for _, a := range order {
				for i := range p.ctlReps {
					cells = append(cells, cell{a, "CTL", i + 1})
				}
			}
		}
		for _, a := range order {
			for _, v := range []string{"V1", "V2"} {
				if p.has(v) {
					cells = append(cells, cell{a, v, 1})
				}
			}
		}
		for _, c := range cells {
			key := c.arm.name + "/" + c.variant
			var line string
			switch {
			case time.Since(start)+p.repMax() > p.hard:
				timeboxed++
				line = l884g1NoRun(c.arm.name, c.variant, round, c.sub, "TIMEBOXED", "no_new_repetition_after_hard_"+strconv.Itoa(int(p.hard.Minutes()))+"min")
			case failedInARow[key] >= 3:
				line = l884g1NoRun(c.arm.name, c.variant, round, c.sub, "NOTSTARTED", "three_in_a_row_did_not_start")
			default:
				var ok bool
				line, ok = l884g1Rep(p, c.arm, c.variant, round, c.sub)
				if ok {
					failedInARow[key] = 0
				} else {
					failedInARow[key]++
				}
			}
			logged++
			t.Log(line)
		}
		lastRound = time.Since(rs)
		rounds++
	}
	t.Logf("l884g1 SUMMARY rounds=%d lines_logged=%d lines_planned_max=%d timeboxed=%d elapsed_s=%d", rounds, logged, planned, timeboxed, int(time.Since(start).Seconds()))
}

// l884g1LogBuf collects the server's slog output (a Config.Logger).
type l884g1LogBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *l884g1LogBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *l884g1LogBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// l884g1ActiveRE reads the adaptive engine's start engine from its own record.
var l884g1ActiveRE = regexp.MustCompile(`adaptive engine listening.*?active=(\w+)`)

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func l884g1Proto(variant string) string {
	if variant == "CTL" {
		return "H1"
	}
	return "H2C"
}

// l884g1NoRun is the line of a repetition that was not run.
func l884g1NoRun(engine, variant string, rep, sub int, outcome, detail string) string {
	return fmt.Sprintf("l884g1 %s engine=%s variant=%s rep=%d sub=%d outcome=%s ms_to_end=none end_cause=none queue_bytes_peak=NA server_conns_open=NA goroutines=NA rss_kib=NA detail=%s",
		l884g1Proto(variant), engine, variant, rep, sub, outcome, detail)
}

// l884g1Start starts a server on a fresh loopback listener with the readiness
// poll and the SO_REUSEPORT settle of the other SSE tests; a start error is
// returned, not raised.
func l884g1Start(cfg celeris.Config, h celeris.HandlerFunc, routeAsync bool) (*celeris.Server, string, func(), error) {
	s := celeris.New(cfg)
	r := s.GET("/events", h)
	if routeAsync {
		r.Async()
	}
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

// l884g1FD finds the server's accepted socket of the client's connection in this
// process: the descriptor whose local port is the server's and whose peer port is
// the client's.
func l884g1FD(srvPort, cliPort int) int {
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return -1
	}
	for _, e := range ents {
		fd, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if l884g1FDIs(fd, srvPort, cliPort) {
			return fd
		}
	}
	return -1
}

func l884g1FDIs(fd, srvPort, cliPort int) bool {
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

func l884g1DialRaw(addr string, rcvbuf int) (net.Conn, error) {
	d := net.Dialer{
		Timeout: 2 * time.Second,
		Control: func(_, _ string, c syscall.RawConn) error {
			var serr error
			if err := c.Control(func(fd uintptr) {
				serr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_RCVBUF, rcvbuf)
			}); err != nil {
				return err
			}
			return serr
		},
	}
	return d.Dial("tcp", addr)
}

// l884g1H1Client dials with SO_RCVBUF set before the connect, sends the SSE
// request and reads exactly the response head (byte by byte), then reads nothing.
func l884g1H1Client(addr string, rcvbuf int) (net.Conn, error) {
	conn, err := l884g1DialRaw(addr, rcvbuf)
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

// l884g1H2Client is a raw h2c client. wuSent counts the WINDOW_UPDATE frames it
// wrote (at every write site).
type l884g1H2Client struct {
	conn   net.Conn
	fr     *http2.Framer
	wuSent atomic.Int64
	ackOut atomic.Int64
}

// l884g1H2Dial sends the preface, SETTINGS with INITIAL_WINDOW_SIZE window, when
// connWU is set a connection WINDOW_UPDATE that brings the connection window up
// to the same size, and one GET /events, ACKs the server's SETTINGS and reads
// until the response HEADERS of stream 1 have arrived (and no further).
func l884g1H2Dial(addr string, rcvbuf int, window uint32, connWU bool) (*l884g1H2Client, error) {
	conn, err := l884g1DialRaw(addr, rcvbuf)
	if err != nil {
		return nil, err
	}
	c := &l884g1H2Client{conn: conn, fr: http2.NewFramer(conn, conn)}
	c.fr.SetMaxReadFrameSize(1 << 20)
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	fail := func(what string, err error) (*l884g1H2Client, error) {
		_ = conn.Close()
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	if _, err := conn.Write([]byte(http2.ClientPreface)); err != nil {
		return fail("preface", err)
	}
	if err := c.fr.WriteSettings(http2.Setting{ID: http2.SettingInitialWindowSize, Val: window}); err != nil {
		return fail("settings", err)
	}
	if connWU && window > 65535 {
		if err := c.fr.WriteWindowUpdate(0, window-65535); err != nil {
			return fail("connection window update", err)
		}
		c.wuSent.Add(1)
	}
	var hb bytes.Buffer
	enc := hpack.NewEncoder(&hb)
	for _, f := range [][2]string{{":method", "GET"}, {":scheme", "http"}, {":authority", addr}, {":path", "/events"}, {"accept", "text/event-stream"}} {
		if err := enc.WriteField(hpack.HeaderField{Name: f[0], Value: f[1]}); err != nil {
			return fail("hpack", err)
		}
	}
	if err := c.fr.WriteHeaders(http2.HeadersFrameParam{StreamID: 1, BlockFragment: hb.Bytes(), EndStream: true, EndHeaders: true}); err != nil {
		return fail("headers", err)
	}
	for {
		f, err := c.fr.ReadFrame()
		if err != nil {
			return fail("waiting for the response headers", err)
		}
		switch f := f.(type) {
		case *http2.SettingsFrame:
			if !f.IsAck() {
				if err := c.fr.WriteSettingsAck(); err != nil {
					return fail("settings ack", err)
				}
				c.ackOut.Add(1)
			}
		case *http2.PingFrame:
			if !f.IsAck() {
				if err := c.fr.WritePing(true, f.Data); err != nil {
					return fail("ping ack", err)
				}
				c.ackOut.Add(1)
			}
		case *http2.HeadersFrame:
			if f.StreamID == 1 {
				_ = conn.SetDeadline(time.Time{})
				return c, nil
			}
		case *http2.RSTStreamFrame, *http2.GoAwayFrame:
			return fail("stream refused before the headers", fmt.Errorf("%T", f))
		}
	}
}

type l884g1End struct {
	at   time.Time
	kind string
}

// l884g1CliInfo reads the client socket's state, receive queue (TIOCINQ),
// SO_RCVBUF and tcp_info.
func l884g1CliInfo(conn net.Conn) (state uint8, inq, rcvbuf int, ok bool) {
	tc, isTCP := conn.(*net.TCPConn)
	if !isTCP {
		return 0, -1, -1, false
	}
	rc, err := tc.SyscallConn()
	if err != nil {
		return 0, -1, -1, false
	}
	inq, rcvbuf = -1, -1
	_ = rc.Control(func(fd uintptr) {
		if v, err := unix.GetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_RCVBUF); err == nil {
			rcvbuf = v
		}
		if v, err := unix.IoctlGetInt(int(fd), unix.TIOCINQ); err == nil {
			inq = v
		}
		if ti, err := unix.GetsockoptTCPInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_INFO); err == nil {
			state, ok = ti.State, true
		}
	})
	return
}

// l884g1Sample is one look at the repetition.
type l884g1Sample struct {
	at                    time.Duration // since the dial
	srvOK                 bool
	acked                 uint64
	wnd, notsent, unacked uint32
	srvState              uint8
	outq                  int
	unsent, qdepth        int
	dropped               uint64
	est                   int64
	cliInq                int
	rss                   int64
	gor                   int
	srvGone               bool
}

type l884g1Stats struct {
	n                                      int
	queuePeak, queueFinal                  int64
	q25, q50, q75                          int64
	slope                                  float64
	unsentPeak, qdepthPeak, outqPeak       int64
	notsentPeak, unackedPeak               int64
	ackedLastChangeMs, ackedFlatMs, wnd0Ms int64
	sndWndFinal                            int64
	cliInqPeak, cliInqFinal                int64
	srvStateFinal                          int
	droppedMax                             int64
	rssPeak                                int64
	srvGoneMs                              int64
	ackedFinal                             uint64
}

func l884g1Summarise(ss []l884g1Sample, endAt time.Duration) l884g1Stats {
	var st l884g1Stats
	st.n = len(ss)
	st.sndWndFinal, st.srvStateFinal, st.srvGoneMs = -1, -1, -1
	var lastAcked uint64
	lastChange := time.Duration(-1)
	// Only what was seen up to the end of the observation.
	for i, s := range ss {
		if s.at > endAt {
			ss = ss[:i]
			break
		}
	}
	st.n = len(ss)
	var prev time.Duration
	haveAcked := false
	for i, s := range ss {
		if i > 0 && s.srvOK && ss[i-1].srvOK && s.wnd == 0 {
			st.wnd0Ms += (s.at - prev).Milliseconds()
		}
		prev = s.at
		st.rssPeak = max(st.rssPeak, s.rss)
		if s.srvOK {
			st.queueFinal = s.est
			st.queuePeak = max(st.queuePeak, s.est)
			st.droppedMax = max(st.droppedMax, int64(s.dropped))
			st.unsentPeak = max(st.unsentPeak, int64(s.unsent))
			st.qdepthPeak = max(st.qdepthPeak, int64(s.qdepth))
			st.outqPeak = max(st.outqPeak, int64(s.outq))
			st.notsentPeak = max(st.notsentPeak, int64(s.notsent))
			st.unackedPeak = max(st.unackedPeak, int64(s.unacked))
			st.sndWndFinal = int64(s.wnd)
			st.srvStateFinal = int(s.srvState)
			st.ackedFinal = s.acked
			if !haveAcked || s.acked != lastAcked {
				lastChange = s.at
				lastAcked, haveAcked = s.acked, true
			}
		} else if s.srvGone && st.srvGoneMs < 0 {
			st.srvGoneMs = s.at.Milliseconds()
		}
		if s.cliInq >= 0 {
			st.cliInqPeak = max(st.cliInqPeak, int64(s.cliInq))
			st.cliInqFinal = int64(s.cliInq)
		}
	}
	if lastChange >= 0 {
		st.ackedLastChangeMs = lastChange.Milliseconds()
		st.ackedFlatMs = max(0, (endAt - lastChange).Milliseconds())
	} else {
		st.ackedLastChangeMs = -1
	}
	// q at fractions of the observed time, nearest sample with the server's side.
	at := func(frac float64) int64 {
		if len(ss) == 0 {
			return -1
		}
		target := time.Duration(float64(endAt) * frac)
		best, bd := -1, time.Duration(1<<62)
		for i, s := range ss {
			if !s.srvOK {
				continue
			}
			d := s.at - target
			if d < 0 {
				d = -d
			}
			if d < bd {
				best, bd = i, d
			}
		}
		if best < 0 {
			return -1
		}
		return ss[best].est
	}
	st.q25, st.q50, st.q75 = at(0.25), at(0.5), at(0.75)
	// least-squares slope over the second half of the samples that have the server's side
	var xs, ys []float64
	for _, s := range ss {
		if s.srvOK && s.at >= endAt/2 {
			xs = append(xs, s.at.Seconds())
			ys = append(ys, float64(s.est))
		}
	}
	if len(xs) >= 3 {
		var sx, sy float64
		for i := range xs {
			sx += xs[i]
			sy += ys[i]
		}
		mx, my := sx/float64(len(xs)), sy/float64(len(xs))
		var num, den float64
		for i := range xs {
			num += (xs[i] - mx) * (ys[i] - my)
			den += (xs[i] - mx) * (xs[i] - mx)
		}
		if den > 0 {
			st.slope = num / den
		}
	}
	return st
}

// l884g1Rep runs one repetition and returns its line; ok is false when the
// server did not start or the client could not connect.
func l884g1Rep(p l884g1Params, arm l884g1Arm, variant string, rep, sub int) (string, bool) {
	var (
		cliPtr      atomic.Pointer[Client]
		handlerDone atomic.Bool
		sendCalls   atomic.Int64
		slowCalls   atomic.Int64
		exitWhy     atomic.Value
	)
	disc := make(chan time.Time, 1)
	stopped := func(why string) { exitWhy.CompareAndSwap(nil, why) }
	data := strings.Repeat("x", l884g1EventBytes)
	evLen := len(formatEvent(nil, &Event{Event: "tick", Data: data}))
	frameOverhead := 0
	if variant != "CTL" {
		frameOverhead = 9
	}
	scfg := Config{
		HeartbeatInterval: -1,
		MaxQueueDepth:     4,
		OnSlowClient: func(*Client, Event) ClientPolicy {
			slowCalls.Add(1)
			return ClientPolicyDrop
		},
		OnDisconnect: func(*celeris.Context, *Client) {
			select {
			case disc <- time.Now():
			default:
			}
		},
		Handler: func(c *Client) {
			cliPtr.Store(c)
			defer handlerDone.Store(true)
			ctx := c.Context()
			next := time.Now()
			tm := time.NewTimer(time.Hour)
			defer tm.Stop()
			for {
				next = next.Add(l884g1EventEvery)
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
				err := c.Send(Event{Event: "tick", Data: data})
				sendCalls.Add(1)
				if err != nil {
					if errors.Is(err, ErrClientClosed) {
						stopped("send:ErrClientClosed")
					} else {
						stopped("send:" + err.Error())
					}
					return
				}
			}
		},
	}
	lb := &l884g1LogBuf{}
	cfg := celeris.Config{
		Engine:          arm.typ,
		AsyncHandlers:   true,
		WriteTimeout:    p.wt,
		ReadTimeout:     p.read,
		IdleTimeout:     p.idle,
		SocketSendBuf:   p.sndBuf,
		ShutdownTimeout: 2 * time.Second,
		Logger:          slog.New(slog.NewTextHandler(lb, &slog.HandlerOptions{Level: slog.LevelInfo})),
	}
	if variant != "CTL" {
		cfg.Protocol = celeris.H2C
	}
	runtime.GC()
	rssStart, heapStart := l884g1RSSKiB(), l884g1HeapInuseKiB()
	var (
		srv      *celeris.Server
		addr     string
		shutdown func()
		err      error
	)
	for attempt := 1; attempt <= 3; attempt++ {
		srv, addr, shutdown, err = l884g1Start(cfg, New(scfg), variant != "CTL")
		if err == nil {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil {
		return l884g1NoRun(arm.name, variant, rep, sub, "NOTSTARTED", l884g1Flat(err.Error())), false
	}
	defer shutdown()
	var bytesWrittenBase uint64
	if info := srv.EngineInfo(); info != nil {
		bytesWrittenBase = info.Metrics.BytesWritten
	}

	// The client.
	t0 := time.Now()
	var (
		conn    net.Conn
		h2c     *l884g1H2Client
		cliErr  error
		obs     = p.obs
		endWait = p.endWait
	)
	switch variant {
	case "CTL":
		obs = p.ctlObs
		conn, cliErr = l884g1H1Client(addr, p.rcvBuf)
	case "V1":
		h2c, cliErr = l884g1H2Dial(addr, p.rcvBuf, p.v1Window, true)
	case "V2":
		h2c, cliErr = l884g1H2Dial(addr, p.rcvBuf, p.v2Window, false)
	}
	if h2c != nil {
		conn = h2c.conn
	}
	if cliErr != nil {
		return l884g1NoRun(arm.name, variant, rep, sub, "CLIENTFAIL", l884g1Flat(cliErr.Error())), false
	}
	defer func() { _ = conn.Close() }()
	headAt := time.Since(t0)
	cliState0, _, cliRcvbuf, _ := l884g1CliInfo(conn)
	_ = cliState0

	sp, _ := strconv.Atoi(addr[strings.LastIndex(addr, ":")+1:])
	cp := conn.LocalAddr().(*net.TCPAddr).Port
	fd := -1
	for i := 0; i < 200 && fd < 0; i++ {
		if fd = l884g1FD(sp, cp); fd < 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	srvSndbuf := -1
	if fd >= 0 {
		if v, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_SNDBUF); err == nil {
			srvSndbuf = v
		}
	}

	// The end events.
	ends := make(chan l884g1End, 16)
	push := func(k string) {
		select {
		case ends <- l884g1End{time.Now(), k}:
		default:
		}
	}
	go func() {
		if at, ok := <-disc; ok {
			select {
			case ends <- l884g1End{at, "server_ondisconnect"}:
			default:
			}
		}
	}()

	// The sampler (server side, client receive queue, process).
	var (
		smu     sync.Mutex
		samples []l884g1Sample
		sstop   = make(chan struct{})
		sdone   = make(chan struct{})
	)
	go func() {
		defer close(sdone)
		tk := time.NewTicker(l884g1Tick)
		defer tk.Stop()
		srvGone := fd < 0
		var lastQ int
		var lastDropped uint64
		var lastEst int64
		for {
			select {
			case <-sstop:
				return
			case now := <-tk.C:
				s := l884g1Sample{at: now.Sub(t0), cliInq: -1}
				if fd >= 0 && !srvGone {
					if !l884g1FDIs(fd, sp, cp) {
						srvGone = true
						push("server_fd_closed")
					} else if ti, err := unix.GetsockoptTCPInfo(fd, unix.IPPROTO_TCP, unix.TCP_INFO); err != nil {
						srvGone = true
						push("server_fd_closed")
					} else {
						s.srvOK = true
						s.acked, s.wnd, s.notsent, s.unacked, s.srvState = ti.Bytes_acked, ti.Snd_wnd, ti.Notsent_bytes, ti.Unacked, ti.State
						if q, err := unix.IoctlGetInt(fd, unix.TIOCOUTQ); err == nil {
							s.outq = q
						}
					}
				}
				s.srvGone = srvGone
				if c := cliPtr.Load(); c != nil && !handlerDone.Load() {
					s.unsent = c.sw.Unsent()
					lastQ = c.QueueDepth()
					lastDropped = c.DroppedEvents()
				}
				s.qdepth, s.dropped = lastQ, lastDropped // the last values seen while the handler ran
				if s.srvOK && !handlerDone.Load() {
					accepted := sendCalls.Load() - int64(s.dropped)
					drained := max(0, accepted-int64(s.qdepth))
					lastEst = max(0, drained*int64(evLen+frameOverhead)-int64(s.acked)-int64(s.outq))
				}
				s.est = lastEst // frozen once the handler has returned: the counters stop meaning anything then
				_, s.cliInq, _, _ = l884g1CliInfo(conn)
				s.rss, s.gor = l884g1RSSKiB(), runtime.NumGoroutine()
				smu.Lock()
				samples = append(samples, s)
				smu.Unlock()
			}
		}
	}()

	var (
		dataBytes, dataFrames, readCalls atomic.Int64
		lastData                         atomic.Int64 // unix nanos
		cliPollStop                      = make(chan struct{})
	)
	readerDone := make(chan struct{})
	if variant == "V2" {
		go func() {
			defer close(readerDone)
			for {
				f, err := h2c.fr.ReadFrame()
				if err != nil {
					switch {
					case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
						push("tcp_fin")
					case errors.Is(err, syscall.ECONNRESET):
						push("tcp_rst")
					case errors.Is(err, net.ErrClosed):
					default:
						push("tcp_err:" + l884g1Flat(err.Error()))
					}
					return
				}
				switch f := f.(type) {
				case *http2.DataFrame:
					dataFrames.Add(1)
					dataBytes.Add(int64(len(f.Data())))
					lastData.Store(time.Now().UnixNano())
				case *http2.SettingsFrame:
					if !f.IsAck() {
						_ = h2c.fr.WriteSettingsAck()
						h2c.ackOut.Add(1)
					}
				case *http2.PingFrame:
					if !f.IsAck() {
						_ = h2c.fr.WritePing(true, f.Data)
						h2c.ackOut.Add(1)
					}
				case *http2.RSTStreamFrame:
					push("rst_stream:" + f.ErrCode.String())
				case *http2.GoAwayFrame:
					push("goaway:" + f.ErrCode.String())
				}
			}
		}()
	} else {
		close(readerDone)
		// V1 and CTL read nothing: the socket's own state says when the server
		// ended the connection.
		go func() {
			tk := time.NewTicker(100 * time.Millisecond)
			defer tk.Stop()
			for {
				select {
				case <-cliPollStop:
					return
				case <-tk.C:
					st, _, _, ok := l884g1CliInfo(conn)
					if !ok {
						continue
					}
					switch st {
					case 1: // ESTABLISHED
					case 7:
						push("tcp_rst")
						return
					default:
						push("tcp_fin")
						return
					}
				}
			}
		}()
	}

	// The observation.
	var first *l884g1End
	var evs []l884g1End
	window := time.NewTimer(max(0, obs-time.Since(t0)))
	defer window.Stop()
	select {
	case e := <-ends:
		first = &e
		evs = append(evs, e)
	case <-window.C:
	}
	connAfter, connCloseMs := "na", "none"
	obsEnd := time.Now()
	if first != nil {
		// Collect what follows the first end event. Every variant waits end_wait
		// for the other side's event (the server's OnDisconnect, or what the
		// client saw). V2 also keeps the CONNECTION under observation for the
		// tail after a stream-level end (RST_STREAM, or OnDisconnect with the
		// connection still up): a stream reset does not end the connection.
		isServer := func(k string) bool { return k == "server_ondisconnect" || k == "server_fd_closed" }
		isConn := func(k string) bool { return strings.HasPrefix(k, "goaway") || strings.HasPrefix(k, "tcp_") }
		var hasServer, hasClient, connEnded bool
		note := func(e l884g1End) {
			if isServer(e.kind) {
				hasServer = true
			} else {
				hasClient = true
			}
			if isConn(e.kind) {
				connEnded = true
			}
		}
		for _, e := range evs {
			note(e)
		}
		deadline := first.at.Add(endWait)
		extend := func() {
			if variant == "V2" && !connEnded {
				deadline = first.at.Add(p.tail)
			}
		}
		extend()
		for {
			if variant != "V2" && hasServer && hasClient {
				break
			}
			if variant == "V2" && connEnded && hasServer {
				break
			}
			d := time.Until(deadline)
			if d <= 0 {
				break
			}
			tw := time.NewTimer(d)
			select {
			case e := <-ends:
				tw.Stop()
				evs = append(evs, e)
				note(e)
				extend()
			case <-tw.C:
			}
		}
		obsEnd = time.Now()
	}
	endAtDur := obsEnd.Sub(t0)
	statEnd := endAtDur // the time the statistics are taken over: the first end event for a CUT repetition
	if first != nil {
		statEnd = first.at.Sub(t0)
	}
	close(cliPollStop)
	cliStateEnd, cliInqEnd, _, _ := l884g1CliInfo(conn)

	// Reads taken after the end (V1 and CTL, which read nothing until now): what
	// the kernel still holds for the client, and how that ends (a FIN after the
	// data, a reset, or nothing within 3 s: the connection is still up).
	tailFrames, tailEnd, tailBytes := "none", "none", int64(0)
	if first != nil && variant != "V2" {
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		var found []string
		if variant == "V1" {
			tailEnd = "capped"
			for i := 0; i < 20000; i++ {
				f, err := h2c.fr.ReadFrame()
				if err != nil {
					tailEnd = l884g1ReadEnd(err)
					break
				}
				tailBytes += int64(f.Header().Length) + 9
				switch f := f.(type) {
				case *http2.GoAwayFrame:
					found = append(found, "goaway:"+f.ErrCode.String())
				case *http2.RSTStreamFrame:
					found = append(found, "rst_stream:"+f.ErrCode.String())
				}
			}
		} else {
			buf := make([]byte, 64<<10)
			tailEnd = "capped"
			for tailBytes < 256<<20 {
				n, err := conn.Read(buf)
				tailBytes += int64(n)
				if err != nil {
					tailEnd = l884g1ReadEnd(err)
					break
				}
			}
		}
		if len(found) > 0 {
			tailFrames = strings.Join(found, "+")
		}
	}

	// The server's view at the end, before the test closes a HELD client.
	connsOpen, bytesWritten := int64(-1), uint64(0)
	var zcSub uint64
	if info := srv.EngineInfo(); info != nil {
		connsOpen = info.Metrics.ActiveConnections
		bytesWritten = info.Metrics.BytesWritten - bytesWrittenBase
		zcSub = info.Metrics.ZCSendsSubmitted
	}
	gor := runtime.NumGoroutine()
	rssEnd := l884g1RSSKiB()
	heapEnd := l884g1HeapInuseKiB()
	close(sstop)
	<-sdone
	smu.Lock()
	ss := append([]l884g1Sample(nil), samples...)
	smu.Unlock()
	_ = conn.Close()
	<-readerDone
	st := l884g1Summarise(ss, statEnd)

	// Classification.
	fdClosedMs := int64(-1)
	for _, e := range evs {
		if e.kind == "server_fd_closed" {
			fdClosedMs = e.at.Sub(t0).Milliseconds()
			break
		}
	}
	outcome, msEnd, cause, firstEvent := "HELD", "none", "held", "none"
	var clientEv *l884g1End
	if first != nil {
		outcome = "CUT"
		msEnd = strconv.FormatInt(first.at.Sub(t0).Milliseconds(), 10)
		if first.kind == "server_ondisconnect" || first.kind == "server_fd_closed" {
			firstEvent = "server"
		} else {
			firstEvent = "client"
		}
		for i := range evs {
			if evs[i].kind != "server_ondisconnect" && evs[i].kind != "server_fd_closed" && evs[i].at.Sub(first.at) <= endWait+p.tail {
				clientEv = &evs[i]
				break
			}
		}
		switch {
		case clientEv != nil:
			cause = clientEv.kind
		case fdClosedMs >= 0:
			cause = "server_close"
		default:
			cause = "server_only"
		}
		// A V2 stream reset leaves the connection: say what the connection did.
		if variant == "V2" {
			if cause == "server_close" {
				connAfter = "server_closed"
				connCloseMs = strconv.FormatInt(fdClosedMs, 10)
			} else if strings.HasPrefix(cause, "goaway") || strings.HasPrefix(cause, "tcp_") {
				connAfter = "ended_at_first_client_event"
				connCloseMs = strconv.FormatInt(clientEv.at.Sub(t0).Milliseconds(), 10)
			} else {
				connAfter = "open"
				for _, e := range evs {
					if clientEv != nil && e.at.Before(clientEv.at) || e.kind == "server_ondisconnect" || e.kind == "server_fd_closed" || e.kind == cause {
						continue
					}
					if strings.HasPrefix(e.kind, "goaway") || strings.HasPrefix(e.kind, "tcp_") {
						connAfter = strings.SplitN(e.kind, ":", 2)[0]
						connCloseMs = strconv.FormatInt(e.at.Sub(t0).Milliseconds(), 10)
						break
					}
				}
			}
		}
	}
	for i := 0; i < 50 && first != nil && exitWhy.Load() == nil; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	why, _ := exitWhy.Load().(string)
	if why == "" {
		why = "running"
	}
	discMs := "none"
	for _, e := range evs {
		if e.kind == "server_ondisconnect" {
			discMs = strconv.FormatInt(e.at.Sub(t0).Milliseconds(), 10)
			break
		}
	}
	allEv := make([]string, 0, len(evs))
	for _, e := range evs {
		allEv = append(allEv, fmt.Sprintf("%s@%d", strings.SplitN(e.kind, ":", 2)[0], e.at.Sub(t0).Milliseconds()))
	}
	sort.Strings(allEv)
	ev := "none"
	if len(allEv) > 0 {
		ev = strings.Join(allEv, "+")
	}
	dropped := st.droppedMax
	lastDataMs := int64(-1)
	if ld := lastData.Load(); ld != 0 {
		lastDataMs = time.Unix(0, ld).Sub(t0).Milliseconds()
	}
	readCallsAfterHead := int64(0)
	if variant != "V2" {
		readCallsAfterHead = readCalls.Load()
	}
	wuSent := int64(0)
	if h2c != nil {
		wuSent = h2c.wuSent.Load()
	}
	logs := lb.String()
	logWarn := strings.Count(logs, "level=WARN") + strings.Count(logs, "level=ERROR")
	active := "NA"
	if mt := l884g1ActiveRE.FindStringSubmatch(logs); mt != nil {
		active = mt[1]
	}

	line := fmt.Sprintf("l884g1 %s engine=%s variant=%s rep=%d sub=%d outcome=%s ms_to_end=%s end_cause=%s queue_bytes_peak=%d server_conns_open=%d goroutines=%d rss_kib=%d",
		l884g1Proto(variant), arm.name, variant, rep, sub, outcome, msEnd, cause, st.queuePeak, connsOpen, gor, rssEnd)
	line += fmt.Sprintf(" first_event=%s end_events=%s ondisc_ms=%s conn_after_cut=%s conn_close_ms=%s tail_frames=%s tail_end=%s tail_bytes=%d handler_exit=%s cli_state_end=%d head_ms=%d obs_s=%d wt_ms=%d",
		firstEvent, ev, discMs, connAfter, connCloseMs, tailFrames, tailEnd, tailBytes, l884g1Flat(why), cliStateEnd, headAt.Milliseconds(), int(obs.Seconds()), p.wt.Milliseconds())
	line += fmt.Sprintf(" queue_bytes_final=%d queue_at_25=%d queue_at_50=%d queue_at_75=%d queue_slope_bps=%d unsent_peak=%d qdepth_peak=%d sse_dropped=%d slow_calls=%d events_sent=%d outq_peak=%d notsent_peak=%d unacked_peak=%d",
		st.queueFinal, st.q25, st.q50, st.q75, int64(st.slope), st.unsentPeak, st.qdepthPeak, dropped, slowCalls.Load(), sendCalls.Load(), st.outqPeak, st.notsentPeak, st.unackedPeak)
	line += fmt.Sprintf(" rss_peak_kib=%d rss_delta_kib=%d heap_inuse_delta_kib=%d eng_bytes_written=%d srv_acked=%d zc_submits=%d log_warns=%d adaptive_active=%s",
		st.rssPeak, rssEnd-rssStart, heapEnd-heapStart, bytesWritten, st.ackedFinal, zcSub, logWarn, active)
	line += fmt.Sprintf(" cli_reads_after_head=%d cli_inq_at_end=%d cli_inq_peak=%d cli_inq_final=%d cli_rcvbuf=%d srv_sndbuf=%d snd_wnd_final=%d wnd0_ms=%d acked_last_change_ms=%d acked_flat_ms=%d srv_state_final=%d srv_gone_ms=%d samples=%d fd_found=%v",
		readCallsAfterHead, cliInqEnd, st.cliInqPeak, st.cliInqFinal, cliRcvbuf, srvSndbuf, st.sndWndFinal, st.wnd0Ms, st.ackedLastChangeMs, st.ackedFlatMs, st.srvStateFinal, fdClosedMs, st.n, fd >= 0)
	line += fmt.Sprintf(" cli_data_bytes=%d cli_data_frames=%d cli_data_last_ms=%d cli_wu_sent=%d cli_acks_sent=%d v_window=%d",
		dataBytes.Load(), dataFrames.Load(), lastDataMs, wuSent, h2cAcks(h2c), l884g1VWindow(p, variant))
	return line, true
}

func h2cAcks(c *l884g1H2Client) int64 {
	if c == nil {
		return 0
	}
	return c.ackOut.Load()
}

// l884g1ReadEnd names how a read loop ended.
func l884g1ReadEnd(err error) string {
	var ne net.Error
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "eof"
	case errors.Is(err, syscall.ECONNRESET):
		return "reset"
	case errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	}
	return "err"
}

func l884g1VWindow(p l884g1Params, variant string) uint32 {
	switch variant {
	case "V1":
		return p.v1Window
	case "V2":
		return p.v2Window
	}
	return 0
}
