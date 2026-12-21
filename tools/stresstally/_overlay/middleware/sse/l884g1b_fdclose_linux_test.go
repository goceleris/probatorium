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

// Lane L884G1B, 21 Dec 2026 (celeris#884 box 7, gap 1, the descriptor question;
// the coordinator's option 2: "a connection the engine has forgotten but never
// closed is a leaked descriptor: a HARD class"; builder brief
// brief-g1b-fdclose-20261221).
//
// It is an OVERLAY OF l884g1_h2c_stall_linux_test.go (sha256 d021725a...), a
// new file beside it that shares no identifier with it (every identifier is
// prefixed l884g1b, the environment names CELERIS_L884G1B_*, the test is
// TestL884G1BFDClose), so both compile into the package together. The original
// stays as it is; every change is in the unified diff that goes with this file.
//
// The fact it follows up (the three-window result of the L884G1 lane): on
// io_uring, an h2c SSE client that stops reading the socket (variant V1 of the
// original: a 1 GiB window, the response HEADERS read, then nothing) has its
// stream ended at about 1,115 ms (OnDisconnect), and the original's 3 s end wait
// then saw no end of the connection (end_cause=server_only). On epoll the
// connection is closed at about 1,580 ms (server_close). THE QUESTION: when does
// the server's descriptor close, who closes it (the engine, the client, the
// kernel), or is it never closed while the process holds the fd?
//
// What it adds to the original's V1 repetition (nothing else changes: the
// server, the producer, the raw client and every field of the line keep their
// place and meaning):
//
//  1. Only variant V1, engines io_uring and epoll (epoll is the control: the
//     probes must show a close there), two configurations (arms):
//     LONG: IdleTimeout and ReadTimeout one hour, as the original ran;
//     SHORT: IdleTimeout and ReadTimeout S seconds (default 20), the same
//     otherwise. One round runs epoll SHORT, epoll LONG, io_uring SHORT (twice)
//     and io_uring LONG, rotated by round.
//  2. After the stream's end (the first end event, in practice OnDisconnect) the
//     repetition does NOT end at end_wait_s: it waits W seconds counted from
//     that event (w_s: epoll 30, SHORT 90, LONG 120 by default) with the client
//     reading NOTHING, while a probe goroutine takes a sample every 100 ms of:
//     the server socket's row in /proc/net/tcp (found by the 4-tuple, because
//     an orphan has inode 0 and a lookup by inode would call it gone): state,
//     inode, tx and rx queue, timer and retransmit count, or `gone` when no
//     row exists; whether THIS PROCESS still holds the server socket (the
//     server runs in the test process; its inode is read from
//     /proc/self/fd/<fd> once, when the accepted descriptor is found, and each
//     sample scans /proc/self/fd by readlink for socket:[inode]); the engine's
//     ActiveConnections (server_conns_open) and its CloseFDDeferred,
//     CloseFDForced and ZCNotifs counters; the client socket's tcp_info state
//     and TIOCINQ, WITHOUT reading from it; and the host's TcpExt
//     TCPAbortOnTimeout, TCPAbortOnClose, TCPAbortOnData, TCPTimeouts and Tcp
//     EstabResets (host wide: the reader uses them only by the order in which
//     they move).
//  3. After W the original's tail read runs as before (tail_end, tail_bytes),
//     then the probes go on for post_s seconds, the client is closed, and they
//     go on for post_s more: the tuples pt= (after the tail read) and pc=
//     (after the client's close) say whether what the sampling saw changes when
//     the client reads or goes away.
//
// The line (existing fields first, in the original's order, then the new ones):
//
//	l884g1b H2C engine=E variant=V1 rep=R sub=S outcome=... [the original's fields] ... v_window=N
//	  arm=LONG|SHORT idle_s=I read_s=D w_s=W post_s=P s_s=S stream_end_ms=M srv_inode=N inode_check=y|n|na
//	  srv_state_left_established_ms=A fd_released_ms=B conns_open_zero_ms=C cli_state_change_ms=D
//	  end_t_ms=.. end_srv_state=.. end_fd_held=y|n|? end_conns=.. end_cli_state=.. end_srv_inode=.. end_srv_txq=..
//	  end_srv_rxq=.. end_srv_timer=.. end_srv_retr=.. ctr_d_end=ato:a/aoc:b/aod:c/tmo:d/estr:e
//	  ctr_first_ms=ato:../aoc:../aod:../tmo:../estr:.. eng_end=def:..;forced:..;zcn:..;zcsub:.. eng_at_fd_release=...
//	  probe_points=N probe_bad=B probe_max_gap_ms=G t=P:state/fd/conns/cli,... pt=... pc=...
//
// Clocks. stream_end_ms and every *_ms field are milliseconds from the client's
// dial (the clock of ms_to_end, ondisc_ms and srv_gone_ms of the original). The
// t= points are seconds from the stream end (stream_end_ms): each is the last
// probe sample dated at or before stream_end_ms + P (a sample is dated when its
// reads are done, so the point W never holds a read made after the tail read
// began). The original's own fields keep
// their old meaning: end_cause and end_events are read over the original's
// end_wait_s (3 s) after the first end event, srv_state_final is the last
// sample at or before the first end event (the statistics are cut there),
// server_conns_open and tail_* are read AFTER the tail read.
//
// It only MEASURES. It never fails and never skips: every repetition logs
// exactly one line (a server that cannot start is outcome=NOTSTARTED, a
// repetition not begun inside the time box is outcome=TIMEBOXED).
//
// Parameters (environment, CELERIS_L884G1B_*): SMOKE (1 selects the smoke
// plan: the other defaults below become the smoke's), WT_MS (1000), OBS_S (30:
// the longest the stream may live), END_WAIT_S (3), BOX_MIN (65; smoke 20),
// HARD_MIN (100; smoke 30), ROUNDS_MAX (12; smoke 2), ENGINES (epoll,io_uring),
// IDLE_S and READ_S (3600: the LONG arm), S_S (20; smoke 10: the SHORT arm's
// idle and read), W_EPOLL_S (30; smoke 15), W_SHORT_S (90; smoke 40), W_LONG_S
// (120; smoke 40), POST_S (5; smoke 3), V1_WINDOW (1073741824), RCVBUF (32768),
// SNDBUF (65536). The ENV line prints every effective value and the host's
// TCP sysctls.

const (
	l884g1bEventBytes = 4300
	l884g1bEventEvery = 12 * time.Millisecond
	l884g1bTick       = 250 * time.Millisecond
	l884g1bProbeTick  = 100 * time.Millisecond
)

// l884g1bPoints are the fixed sampling points, in seconds from the stream end;
// the repetition's own W is added as the last one.
var l884g1bPoints = []float64{0.25, 0.5, 1, 2, 3, 4, 5, 6, 7, 8, 10, 12, 15, 18, 20, 22, 25, 30, 45, 60, 75, 90, 105, 120}

// l884g1bPostPoints are the points of the pt= and pc= tuples, in seconds from
// the end of the tail read and from the client's close.
var l884g1bPostPoints = []float64{0.5, 2, 5}

type l884g1bArm struct {
	name string
	typ  celeris.EngineType
}

// l884g1bPlanCell is one cell of a round: an engine, a configuration and the
// number of the repetition of that cell within the round.
type l884g1bPlanCell struct {
	engine string
	cfg    string
	sub    int
}

var l884g1bPlan = []l884g1bPlanCell{
	{"epoll", "SHORT", 1},
	{"epoll", "LONG", 1},
	{"io_uring", "SHORT", 1},
	{"io_uring", "SHORT", 2},
	{"io_uring", "LONG", 1},
}

// l884g1bCell is a repetition's configuration: the arm, the idle and read
// timeouts, the wait W after the stream's end, and the probe time after the tail
// read and after the client's close.
type l884g1bCell struct {
	name       string
	idle, read time.Duration
	wait, post time.Duration
}

type l884g1bParams struct {
	wt, obs, ctlObs, endWait, tail time.Duration
	box, hard                      time.Duration
	idleLong, readLong, sShort     time.Duration
	wEpoll, wShort, wLong, post    time.Duration
	roundsMax                      int
	engines                        []l884g1bArm
	v1Window, v2Window             uint32
	rcvBuf, sndBuf                 int
	smoke                          bool
}

func l884g1bEnv(name string, def int64) int64 {
	if v, err := strconv.ParseInt(os.Getenv("CELERIS_L884G1B_"+name), 10, 64); err == nil && v > 0 {
		return v
	}
	return def
}

func l884g1bEnvList(name, def string) []string {
	v := os.Getenv("CELERIS_L884G1B_" + name)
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

func l884g1bLoad() l884g1bParams {
	sec := func(n int64) time.Duration { return time.Duration(n) * time.Second }
	smoke := os.Getenv("CELERIS_L884G1B_SMOKE") == "1"
	d := func(full, sm int64) int64 {
		if smoke {
			return sm
		}
		return full
	}
	p := l884g1bParams{
		smoke:     smoke,
		wt:        time.Duration(l884g1bEnv("WT_MS", 1000)) * time.Millisecond,
		obs:       sec(l884g1bEnv("OBS_S", 30)),
		ctlObs:    20 * time.Second,
		endWait:   sec(l884g1bEnv("END_WAIT_S", 3)),
		tail:      20 * time.Second,
		box:       time.Duration(l884g1bEnv("BOX_MIN", d(65, 20))) * time.Minute,
		hard:      time.Duration(l884g1bEnv("HARD_MIN", d(100, 30))) * time.Minute,
		idleLong:  sec(l884g1bEnv("IDLE_S", 3600)),
		readLong:  sec(l884g1bEnv("READ_S", 3600)),
		sShort:    sec(l884g1bEnv("S_S", d(20, 10))),
		wEpoll:    sec(l884g1bEnv("W_EPOLL_S", d(30, 15))),
		wShort:    sec(l884g1bEnv("W_SHORT_S", d(90, 40))),
		wLong:     sec(l884g1bEnv("W_LONG_S", d(120, 40))),
		post:      sec(l884g1bEnv("POST_S", d(5, 3))),
		roundsMax: int(l884g1bEnv("ROUNDS_MAX", d(12, 2))),
		v1Window:  uint32(l884g1bEnv("V1_WINDOW", 1<<30)),
		v2Window:  65535,
		rcvBuf:    int(l884g1bEnv("RCVBUF", 32<<10)),
		sndBuf:    int(l884g1bEnv("SNDBUF", 64<<10)),
	}
	all := map[string]celeris.EngineType{"epoll": celeris.Epoll, "io_uring": celeris.IOUring}
	for _, n := range l884g1bEnvList("ENGINES", "epoll,io_uring") {
		if t, ok := all[n]; ok {
			p.engines = append(p.engines, l884g1bArm{n, t})
		}
	}
	return p
}

// repMax is the longest a repetition can take: the observation window for the
// stream's end, the longest wait, the tail read, the two post phases, and slack.
func (p l884g1bParams) repMax() time.Duration {
	return p.obs + max(p.wLong, p.wShort, p.wEpoll) + 3*time.Second + 2*p.post + 30*time.Second
}

// cell is the configuration of one plan cell.
func (p l884g1bParams) cell(pc l884g1bPlanCell) l884g1bCell {
	c := l884g1bCell{name: pc.cfg, idle: p.idleLong, read: p.readLong, wait: p.wLong, post: p.post}
	if pc.cfg == "SHORT" {
		c.idle, c.read, c.wait = p.sShort, p.sShort, p.wShort
	}
	if pc.engine == "epoll" {
		c.wait = p.wEpoll
	}
	return c
}

func (p l884g1bParams) engineOn(name string) (l884g1bArm, bool) {
	for _, e := range p.engines {
		if e.name == name {
			return e, true
		}
	}
	return l884g1bArm{}, false
}

func l884g1bProc(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "NA"
	}
	return strings.Join(strings.Fields(string(b)), ",")
}

func l884g1bRSSKiB() int64 {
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

func l884g1bHeapInuseKiB() int64 {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return int64(ms.HeapInuse / 1024)
}

func l884g1bFlat(s string) string {
	s = strings.NewReplacer(" ", "_", "=", ":", "\n", "_", "\t", "_", "\"", "").Replace(s)
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

func TestL884G1BFDClose(t *testing.T) {
	p := l884g1bLoad()
	pr := probe.Probe()
	origZC, _ := os.LookupEnv("CELERIS_IOURING_SEND_ZC")
	var lim syscall.Rlimit
	_ = syscall.Getrlimit(unix.RLIMIT_MEMLOCK, &lim)
	var engNames []string
	for _, e := range p.engines {
		engNames = append(engNames, e.name)
	}
	var plan []l884g1bPlanCell
	for _, pc := range l884g1bPlan {
		if _, ok := p.engineOn(pc.engine); ok {
			plan = append(plan, pc)
		}
	}
	var planNames []string
	for _, pc := range plan {
		planNames = append(planNames, fmt.Sprintf("%s:%s:%d", pc.engine, pc.cfg, pc.sub))
	}
	var pts []string
	for _, x := range l884g1bPoints {
		pts = append(pts, strconv.FormatFloat(x, 'g', -1, 64))
	}
	t.Logf("l884g1b ENV arch=%s kernel=%s io_uring_tier=%v probe_send_zc=%v provided_buffers=%v gomaxprocs=%d numcpu=%d smoke=%v wt_ms=%d obs_s=%d end_wait_s=%d box_min=%d hard_min=%d rounds_max=%d engines=%s v1_window=%d rcvbuf_set=%d sndbuf_set=%d idle_long_s=%d read_long_s=%d s_short_s=%d w_epoll_s=%d w_short_s=%d w_long_s=%d post_s=%d probe_tick_ms=%d points=%s plan=%s event_bytes=%d event_every_ms=%d memlock_cur=%d tcp_wmem=%s tcp_rmem=%s tcp_orphan_retries=%s tcp_fin_timeout=%s tcp_retries2=%s tcp_keepalive_time=%s tcp_keepalive_intvl=%s tcp_keepalive_probes=%s tcp_max_orphans=%s lo_mtu=%s zc_env_orig=%q go=%s",
		runtime.GOARCH, pr.KernelVersion, pr.IOUringTier, pr.SendZC, pr.ProvidedBuffers, runtime.GOMAXPROCS(0), runtime.NumCPU(), p.smoke,
		p.wt.Milliseconds(), int(p.obs.Seconds()), int(p.endWait.Seconds()), int(p.box.Minutes()), int(p.hard.Minutes()),
		p.roundsMax, strings.Join(engNames, ","), p.v1Window, p.rcvBuf, p.sndBuf,
		int(p.idleLong.Seconds()), int(p.readLong.Seconds()), int(p.sShort.Seconds()), int(p.wEpoll.Seconds()), int(p.wShort.Seconds()), int(p.wLong.Seconds()), int(p.post.Seconds()),
		l884g1bProbeTick.Milliseconds(), strings.Join(pts, ","), strings.Join(planNames, ","), l884g1bEventBytes, l884g1bEventEvery.Milliseconds(), lim.Cur,
		l884g1bProc("/proc/sys/net/ipv4/tcp_wmem"), l884g1bProc("/proc/sys/net/ipv4/tcp_rmem"),
		l884g1bProc("/proc/sys/net/ipv4/tcp_orphan_retries"), l884g1bProc("/proc/sys/net/ipv4/tcp_fin_timeout"), l884g1bProc("/proc/sys/net/ipv4/tcp_retries2"),
		l884g1bProc("/proc/sys/net/ipv4/tcp_keepalive_time"), l884g1bProc("/proc/sys/net/ipv4/tcp_keepalive_intvl"), l884g1bProc("/proc/sys/net/ipv4/tcp_keepalive_probes"),
		l884g1bProc("/proc/sys/net/ipv4/tcp_max_orphans"), l884g1bProc("/sys/class/net/lo/mtu"), origZC, runtime.Version())

	start := time.Now()
	var lastRound time.Duration
	rounds, logged, timeboxed := 0, 0, 0
	planned := p.roundsMax * len(plan)
	failedInARow := map[string]int{}
	for round := 1; round <= p.roundsMax && len(plan) > 0; round++ {
		if round > 1 && time.Since(start)+lastRound > p.box {
			t.Logf("l884g1b ROUNDSKIP round=%d reason=box elapsed_s=%d last_round_s=%d box_min=%d", round, int(time.Since(start).Seconds()), int(lastRound.Seconds()), int(p.box.Minutes()))
			break
		}
		rs := time.Now()
		// The cells rotate by round, so that no cell is always first.
		order := make([]l884g1bPlanCell, len(plan))
		for i := range plan {
			order[i] = plan[(i+round-1)%len(plan)]
		}
		for _, pc := range order {
			arm, _ := p.engineOn(pc.engine)
			cell := p.cell(pc)
			key := pc.engine + "/" + pc.cfg
			var line string
			switch {
			case time.Since(start)+p.repMax() > p.hard:
				timeboxed++
				line = l884g1bNoRun(arm.name, "V1", cell.name, round, pc.sub, "TIMEBOXED", "no_new_repetition_after_hard_"+strconv.Itoa(int(p.hard.Minutes()))+"min")
			case failedInARow[key] >= 3:
				line = l884g1bNoRun(arm.name, "V1", cell.name, round, pc.sub, "NOTSTARTED", "three_in_a_row_did_not_start")
			default:
				var ok bool
				line, ok = l884g1bRep(p, arm, cell, round, pc.sub)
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
	t.Logf("l884g1b SUMMARY rounds=%d lines_logged=%d lines_planned_max=%d timeboxed=%d elapsed_s=%d", rounds, logged, planned, timeboxed, int(time.Since(start).Seconds()))
}

// l884g1bNoRun is the line of a repetition that was not run.
func l884g1bNoRun(engine, variant, arm string, rep, sub int, outcome, detail string) string {
	return fmt.Sprintf("l884g1b H2C engine=%s variant=%s rep=%d sub=%d outcome=%s ms_to_end=none end_cause=none queue_bytes_peak=NA server_conns_open=NA goroutines=NA rss_kib=NA detail=%s arm=%s",
		engine, variant, rep, sub, outcome, detail, arm)
}

// l884g1bLogBuf collects the server's slog output (a Config.Logger).
type l884g1bLogBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *l884g1bLogBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *l884g1bLogBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// l884g1bActiveRE reads the adaptive engine's start engine from its own record.
var l884g1bActiveRE = regexp.MustCompile(`adaptive engine listening.*?active=(\w+)`)

func l884g1bProto(variant string) string {
	if variant == "CTL" {
		return "H1"
	}
	return "H2C"
}

// l884g1bStart starts a server on a fresh loopback listener with the readiness
// poll and the SO_REUSEPORT settle of the other SSE tests; a start error is
// returned, not raised.
func l884g1bStart(cfg celeris.Config, h celeris.HandlerFunc, routeAsync bool) (*celeris.Server, string, func(), error) {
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

// l884g1bFD finds the server's accepted socket of the client's connection in this
// process: the descriptor whose local port is the server's and whose peer port is
// the client's.
func l884g1bFD(srvPort, cliPort int) int {
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return -1
	}
	for _, e := range ents {
		fd, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if l884g1bFDIs(fd, srvPort, cliPort) {
			return fd
		}
	}
	return -1
}

func l884g1bFDIs(fd, srvPort, cliPort int) bool {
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

func l884g1bDialRaw(addr string, rcvbuf int) (net.Conn, error) {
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

// l884g1bH1Client dials with SO_RCVBUF set before the connect, sends the SSE
// request and reads exactly the response head (byte by byte), then reads nothing.
func l884g1bH1Client(addr string, rcvbuf int) (net.Conn, error) {
	conn, err := l884g1bDialRaw(addr, rcvbuf)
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

// l884g1bH2Client is a raw h2c client. wuSent counts the WINDOW_UPDATE frames it
// wrote (at every write site).
type l884g1bH2Client struct {
	conn   net.Conn
	fr     *http2.Framer
	wuSent atomic.Int64
	ackOut atomic.Int64
}

// l884g1bH2Dial sends the preface, SETTINGS with INITIAL_WINDOW_SIZE window, when
// connWU is set a connection WINDOW_UPDATE that brings the connection window up
// to the same size, and one GET /events, ACKs the server's SETTINGS and reads
// until the response HEADERS of stream 1 have arrived (and no further).
func l884g1bH2Dial(addr string, rcvbuf int, window uint32, connWU bool) (*l884g1bH2Client, error) {
	conn, err := l884g1bDialRaw(addr, rcvbuf)
	if err != nil {
		return nil, err
	}
	c := &l884g1bH2Client{conn: conn, fr: http2.NewFramer(conn, conn)}
	c.fr.SetMaxReadFrameSize(1 << 20)
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	fail := func(what string, err error) (*l884g1bH2Client, error) {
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

type l884g1bEnd struct {
	at   time.Time
	kind string
}

// l884g1bCliInfo reads the client socket's state, receive queue (TIOCINQ),
// SO_RCVBUF and tcp_info.
func l884g1bCliInfo(conn net.Conn) (state uint8, inq, rcvbuf int, ok bool) {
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

// l884g1bSample is one look at the repetition.
type l884g1bSample struct {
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

type l884g1bStats struct {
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

func l884g1bSummarise(ss []l884g1bSample, endAt time.Duration) l884g1bStats {
	var st l884g1bStats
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

// l884g1bRep runs one repetition and returns its line; ok is false when the
// server did not start or the client could not connect.
func l884g1bRep(p l884g1bParams, arm l884g1bArm, cell l884g1bCell, rep, sub int) (string, bool) {
	// Lane L884G1B runs variant V1 only; the branches of the other variants below
	// are the original's text and are not reached.
	const variant = "V1"
	var (
		cliPtr      atomic.Pointer[Client]
		handlerDone atomic.Bool
		sendCalls   atomic.Int64
		slowCalls   atomic.Int64
		exitWhy     atomic.Value
	)
	disc := make(chan time.Time, 1)
	stopped := func(why string) { exitWhy.CompareAndSwap(nil, why) }
	data := strings.Repeat("x", l884g1bEventBytes)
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
				next = next.Add(l884g1bEventEvery)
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
	lb := &l884g1bLogBuf{}
	cfg := celeris.Config{
		Engine:          arm.typ,
		AsyncHandlers:   true,
		WriteTimeout:    p.wt,
		ReadTimeout:     cell.read,
		IdleTimeout:     cell.idle,
		SocketSendBuf:   p.sndBuf,
		ShutdownTimeout: 2 * time.Second,
		Logger:          slog.New(slog.NewTextHandler(lb, &slog.HandlerOptions{Level: slog.LevelInfo})),
	}
	if variant != "CTL" {
		cfg.Protocol = celeris.H2C
	}
	runtime.GC()
	rssStart, heapStart := l884g1bRSSKiB(), l884g1bHeapInuseKiB()
	var (
		srv      *celeris.Server
		addr     string
		shutdown func()
		err      error
	)
	for attempt := 1; attempt <= 3; attempt++ {
		srv, addr, shutdown, err = l884g1bStart(cfg, New(scfg), variant != "CTL")
		if err == nil {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil {
		return l884g1bNoRun(arm.name, variant, cell.name, rep, sub, "NOTSTARTED", l884g1bFlat(err.Error())), false
	}
	defer shutdown()
	var bytesWrittenBase uint64
	if info := srv.EngineInfo(); info != nil {
		bytesWrittenBase = info.Metrics.BytesWritten
	}

	// The client.
	ctr0 := l884g1bCtrRead() // the host's TCP counters before the dial
	t0 := time.Now()
	var (
		conn    net.Conn
		h2c     *l884g1bH2Client
		cliErr  error
		obs     = p.obs
		endWait = p.endWait
	)
	switch variant {
	case "CTL":
		obs = p.ctlObs
		conn, cliErr = l884g1bH1Client(addr, p.rcvBuf)
	case "V1":
		h2c, cliErr = l884g1bH2Dial(addr, p.rcvBuf, p.v1Window, true)
	case "V2":
		h2c, cliErr = l884g1bH2Dial(addr, p.rcvBuf, p.v2Window, false)
	}
	if h2c != nil {
		conn = h2c.conn
	}
	if cliErr != nil {
		return l884g1bNoRun(arm.name, variant, cell.name, rep, sub, "CLIENTFAIL", l884g1bFlat(cliErr.Error())), false
	}
	defer func() { _ = conn.Close() }()
	headAt := time.Since(t0)
	cliState0, _, cliRcvbuf, _ := l884g1bCliInfo(conn)
	_ = cliState0

	sp, _ := strconv.Atoi(addr[strings.LastIndex(addr, ":")+1:])
	cp := conn.LocalAddr().(*net.TCPAddr).Port
	fd := -1
	for i := 0; i < 200 && fd < 0; i++ {
		if fd = l884g1bFD(sp, cp); fd < 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	srvSndbuf := -1
	if fd >= 0 {
		if v, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_SNDBUF); err == nil {
			srvSndbuf = v
		}
	}

	// L884G1B: the server socket's inode (this process runs the server, so the
	// accepted descriptor is in its own table), and the probe goroutine.
	srvInode := l884g1bSockInodeOf(fd)
	var (
		prb   = &l884g1bProbe{}
		pstop = make(chan struct{})
		pdone = make(chan struct{})
	)
	go prb.run(t0, srv, conn, sp, cp, srvInode, pstop, pdone)

	// The end events.
	ends := make(chan l884g1bEnd, 16)
	push := func(k string) {
		select {
		case ends <- l884g1bEnd{time.Now(), k}:
		default:
		}
	}
	go func() {
		if at, ok := <-disc; ok {
			select {
			case ends <- l884g1bEnd{at, "server_ondisconnect"}:
			default:
			}
		}
	}()

	// The sampler (server side, client receive queue, process).
	var (
		smu     sync.Mutex
		samples []l884g1bSample
		sstop   = make(chan struct{})
		sdone   = make(chan struct{})
	)
	go func() {
		defer close(sdone)
		tk := time.NewTicker(l884g1bTick)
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
				s := l884g1bSample{at: now.Sub(t0), cliInq: -1}
				if fd >= 0 && !srvGone {
					if !l884g1bFDIs(fd, sp, cp) {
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
				_, s.cliInq, _, _ = l884g1bCliInfo(conn)
				s.rss, s.gor = l884g1bRSSKiB(), runtime.NumGoroutine()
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
						push("tcp_err:" + l884g1bFlat(err.Error()))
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
					st, _, _, ok := l884g1bCliInfo(conn)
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
	var first *l884g1bEnd
	var evs []l884g1bEnd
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
		// L884G1B: the original's end wait (end_wait_s) is replaced by a wait of
		// cell.wait from the first end event, the client reading nothing, while the
		// probe goroutine samples. What the original's fields say about the end
		// events is read over its end_wait_s only (l884g1bWithin).
		wEnd := first.at.Add(cell.wait)
		for {
			d := time.Until(wEnd)
			if d <= 0 {
				break
			}
			tw := time.NewTimer(d)
			select {
			case e := <-ends:
				tw.Stop()
				evs = append(evs, e)
			case <-tw.C:
			}
		}
		obsEnd = time.Now()
		evs = l884g1bWithin(evs, first.at, endWait)
	}
	endAtDur := obsEnd.Sub(t0)
	statEnd := endAtDur // the time the statistics are taken over: the first end event for a CUT repetition
	if first != nil {
		statEnd = first.at.Sub(t0)
	}
	close(cliPollStop)
	cliStateEnd, cliInqEnd, _, _ := l884g1bCliInfo(conn)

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
					tailEnd = l884g1bReadEnd(err)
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
					tailEnd = l884g1bReadEnd(err)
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
	rssEnd := l884g1bRSSKiB()
	heapEnd := l884g1bHeapInuseKiB()
	// L884G1B: the probes go on after the tail read, then after the client's close.
	var tailDoneAt, cliCloseAt time.Duration
	if first != nil {
		tailDoneAt = time.Since(t0)
		time.Sleep(cell.post)
		_ = conn.Close()
		cliCloseAt = time.Since(t0)
		time.Sleep(cell.post)
	}
	close(pstop)
	<-pdone
	probePts := prb.snapshot()
	close(sstop)
	<-sdone
	smu.Lock()
	ss := append([]l884g1bSample(nil), samples...)
	smu.Unlock()
	_ = conn.Close()
	<-readerDone
	st := l884g1bSummarise(ss, statEnd)

	// Classification.
	fdClosedMs := int64(-1)
	for _, e := range evs {
		if e.kind == "server_fd_closed" {
			fdClosedMs = e.at.Sub(t0).Milliseconds()
			break
		}
	}
	outcome, msEnd, cause, firstEvent := "HELD", "none", "held", "none"
	var clientEv *l884g1bEnd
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
	if mt := l884g1bActiveRE.FindStringSubmatch(logs); mt != nil {
		active = mt[1]
	}

	line := fmt.Sprintf("l884g1b %s engine=%s variant=%s rep=%d sub=%d outcome=%s ms_to_end=%s end_cause=%s queue_bytes_peak=%d server_conns_open=%d goroutines=%d rss_kib=%d",
		l884g1bProto(variant), arm.name, variant, rep, sub, outcome, msEnd, cause, st.queuePeak, connsOpen, gor, rssEnd)
	line += fmt.Sprintf(" first_event=%s end_events=%s ondisc_ms=%s conn_after_cut=%s conn_close_ms=%s tail_frames=%s tail_end=%s tail_bytes=%d handler_exit=%s cli_state_end=%d head_ms=%d obs_s=%d wt_ms=%d",
		firstEvent, ev, discMs, connAfter, connCloseMs, tailFrames, tailEnd, tailBytes, l884g1bFlat(why), cliStateEnd, headAt.Milliseconds(), int(obs.Seconds()), p.wt.Milliseconds())
	line += fmt.Sprintf(" queue_bytes_final=%d queue_at_25=%d queue_at_50=%d queue_at_75=%d queue_slope_bps=%d unsent_peak=%d qdepth_peak=%d sse_dropped=%d slow_calls=%d events_sent=%d outq_peak=%d notsent_peak=%d unacked_peak=%d",
		st.queueFinal, st.q25, st.q50, st.q75, int64(st.slope), st.unsentPeak, st.qdepthPeak, dropped, slowCalls.Load(), sendCalls.Load(), st.outqPeak, st.notsentPeak, st.unackedPeak)
	line += fmt.Sprintf(" rss_peak_kib=%d rss_delta_kib=%d heap_inuse_delta_kib=%d eng_bytes_written=%d srv_acked=%d zc_submits=%d log_warns=%d adaptive_active=%s",
		st.rssPeak, rssEnd-rssStart, heapEnd-heapStart, bytesWritten, st.ackedFinal, zcSub, logWarn, active)
	line += fmt.Sprintf(" cli_reads_after_head=%d cli_inq_at_end=%d cli_inq_peak=%d cli_inq_final=%d cli_rcvbuf=%d srv_sndbuf=%d snd_wnd_final=%d wnd0_ms=%d acked_last_change_ms=%d acked_flat_ms=%d srv_state_final=%d srv_gone_ms=%d samples=%d fd_found=%v",
		readCallsAfterHead, cliInqEnd, st.cliInqPeak, st.cliInqFinal, cliRcvbuf, srvSndbuf, st.sndWndFinal, st.wnd0Ms, st.ackedLastChangeMs, st.ackedFlatMs, st.srvStateFinal, fdClosedMs, st.n, fd >= 0)
	line += fmt.Sprintf(" cli_data_bytes=%d cli_data_frames=%d cli_data_last_ms=%d cli_wu_sent=%d cli_acks_sent=%d v_window=%d",
		dataBytes.Load(), dataFrames.Load(), lastDataMs, wuSent, l884g1bH2cAcks(h2c), l884g1bVWindow(p, variant))
	streamEnd := time.Duration(0)
	if first != nil {
		streamEnd = first.at.Sub(t0)
	}
	line += fmt.Sprintf(" arm=%s idle_s=%d read_s=%d w_s=%d post_s=%d s_s=%d", cell.name, int(cell.idle.Seconds()), int(cell.read.Seconds()), int(cell.wait.Seconds()), int(cell.post.Seconds()), int(p.sShort.Seconds()))
	line += l884g1bNewFields(probePts, ctr0, first != nil, streamEnd, cell.wait, cell.post, tailDoneAt, cliCloseAt, srvInode)
	return line, true
}

func l884g1bH2cAcks(c *l884g1bH2Client) int64 {
	if c == nil {
		return 0
	}
	return c.ackOut.Load()
}

// l884g1bReadEnd names how a read loop ended.
func l884g1bReadEnd(err error) string {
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

func l884g1bVWindow(p l884g1bParams, variant string) uint32 {
	switch variant {
	case "V1":
		return p.v1Window
	case "V2":
		return p.v2Window
	}
	return 0
}

// ---- the probes of lane L884G1B (new in this file; nothing of the above reads them) ----

var l884g1bStateNames = map[int]string{0: "gone", -1: "err", 1: "est", 2: "synsent", 3: "synrecv", 4: "fw1", 5: "fw2", 6: "tw", 7: "close", 8: "cw", 9: "lastack", 10: "listen", 11: "closing"}

func l884g1bSN(s int) string {
	if n, ok := l884g1bStateNames[s]; ok {
		return n
	}
	return "s" + strconv.Itoa(s)
}

// l884g1bPoint is one probe sample. at is since the dial.
type l884g1bPoint struct {
	at           time.Duration
	srvState     int // /proc/net/tcp st of the server's row; 0 gone (no row); -1 the read failed
	srvInode     uint64
	srvTx, srvRx int64
	srvTimer     int
	srvRetr      int
	fdHeld       int   // 1 this process holds a descriptor on the server socket's inode, 0 none, -1 the scan failed
	conns        int64 // EngineInfo ActiveConnections; -1 no info
	cliState     int   // the client socket's tcp_info state; -1 unknown
	cliInq       int
	fdDef, fdFrc uint64
	zcNotif      uint64
	zcSub        uint64
	ctr          [5]int64 // TCPAbortOnTimeout, TCPAbortOnClose, TCPAbortOnData, TCPTimeouts, EstabResets; -1 unread
}

var l884g1bCtrKeys = [5]string{"ato", "aoc", "aod", "tmo", "estr"}
var l884g1bCtrNames = [4]string{"TCPAbortOnTimeout", "TCPAbortOnClose", "TCPAbortOnData", "TCPTimeouts"}

// l884g1bPairs reads the header and value lines of a /proc/net/{netstat,snmp}
// table whose lines start with prefix.
func l884g1bPairs(s, prefix string) map[string]int64 {
	lines := strings.Split(s, "\n")
	for i := 0; i+1 < len(lines); i++ {
		if !strings.HasPrefix(lines[i], prefix) || !strings.HasPrefix(lines[i+1], prefix) {
			continue
		}
		h, v := strings.Fields(lines[i]), strings.Fields(lines[i+1])
		if len(h) != len(v) {
			continue
		}
		m := map[string]int64{}
		for j := 1; j < len(h); j++ {
			if n, err := strconv.ParseInt(v[j], 10, 64); err == nil {
				m[h[j]] = n
			}
		}
		return m
	}
	return nil
}

func l884g1bCtrRead() (v [5]int64) {
	for i := range v {
		v[i] = -1
	}
	if b, err := os.ReadFile("/proc/net/netstat"); err == nil {
		m := l884g1bPairs(string(b), "TcpExt:")
		for i, n := range l884g1bCtrNames {
			if x, ok := m[n]; ok {
				v[i] = x
			}
		}
	}
	if b, err := os.ReadFile("/proc/net/snmp"); err == nil {
		if x, ok := l884g1bPairs(string(b), "Tcp:")["EstabResets"]; ok {
			v[4] = x
		}
	}
	return v
}

// l884g1bSockInode reads the inode of the socket behind descriptor fd from
// /proc/self/fd (a link socket:[N]); 0 when it is not a socket link.
func l884g1bSockInode(fd int) uint64 {
	l, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(fd))
	if err != nil || !strings.HasPrefix(l, "socket:[") || !strings.HasSuffix(l, "]") {
		return 0
	}
	n, err := strconv.ParseUint(l[len("socket:["):len(l)-1], 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// l884g1bFDHeld reports whether this process holds a descriptor on the socket
// with the given inode: 1 yes, 0 no, -1 the scan could not run.
func l884g1bFDHeld(inode uint64) int {
	if inode == 0 {
		return -1
	}
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return -1
	}
	want := "socket:[" + strconv.FormatUint(inode, 10) + "]"
	for _, e := range ents {
		if l, err := os.Readlink("/proc/self/fd/" + e.Name()); err == nil && l == want {
			return 1
		}
	}
	return 0
}

type l884g1bRow struct {
	found        bool
	state        int
	inode        uint64
	tx, rx       int64
	timer, retrs int
}

// l884g1bTCPRow finds the server's row in /proc/net/tcp by its 4-tuple (local
// port srvPort, remote port cliPort): by inode would call an orphan (inode 0)
// gone. ok is false when the table could not be read.
func l884g1bTCPRow(srvPort, cliPort int) (row l884g1bRow, ok bool) {
	b, err := os.ReadFile("/proc/net/tcp")
	if err != nil {
		return row, false
	}
	lp, rp := fmt.Sprintf(":%04X", srvPort), fmt.Sprintf(":%04X", cliPort)
	for i, ln := range strings.Split(string(b), "\n") {
		if i == 0 {
			continue
		}
		f := strings.Fields(ln)
		if len(f) < 10 || !strings.HasSuffix(f[1], lp) || !strings.HasSuffix(f[2], rp) {
			continue
		}
		st, err := strconv.ParseInt(f[3], 16, 32)
		if err != nil {
			return row, false
		}
		row.found, row.state = true, int(st)
		if q := strings.SplitN(f[4], ":", 2); len(q) == 2 {
			row.tx, _ = strconv.ParseInt(q[0], 16, 64)
			row.rx, _ = strconv.ParseInt(q[1], 16, 64)
		}
		if q := strings.SplitN(f[5], ":", 2); len(q) == 2 {
			tr, _ := strconv.ParseInt(q[0], 16, 32)
			row.timer = int(tr)
		}
		r, _ := strconv.ParseInt(f[6], 16, 32)
		row.retrs = int(r)
		row.inode, _ = strconv.ParseUint(f[9], 10, 64)
		return row, true
	}
	return row, true
}

type l884g1bProbe struct {
	mu  sync.Mutex
	pts []l884g1bPoint
}

func (pr *l884g1bProbe) snapshot() []l884g1bPoint {
	pr.mu.Lock()
	defer pr.mu.Unlock()
	return append([]l884g1bPoint(nil), pr.pts...)
}

// run takes a sample now and then every l884g1bProbeTick until stop is closed.
func (pr *l884g1bProbe) run(t0 time.Time, srv *celeris.Server, conn net.Conn, sp, cp int, inode uint64, stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	take := func(time.Time) {
		pt := l884g1bPoint{srvState: -1, fdHeld: l884g1bFDHeld(inode), conns: -1, cliState: -1, cliInq: -1}
		if row, ok := l884g1bTCPRow(sp, cp); ok {
			if row.found {
				pt.srvState, pt.srvInode, pt.srvTx, pt.srvRx, pt.srvTimer, pt.srvRetr = row.state, row.inode, row.tx, row.rx, row.timer, row.retrs
			} else {
				pt.srvState = 0
			}
		}
		if info := srv.EngineInfo(); info != nil {
			m := info.Metrics
			pt.conns, pt.fdDef, pt.fdFrc, pt.zcNotif, pt.zcSub = m.ActiveConnections, m.CloseFDDeferred, m.CloseFDForced, m.ZCNotifs, m.ZCSendsSubmitted
		}
		if st, inq, _, ok := l884g1bCliInfo(conn); ok {
			pt.cliState, pt.cliInq = int(st), inq
		}
		pt.ctr = l884g1bCtrRead()
		// The sample is dated when its reads are done, so that a sample dated at or
		// before an instant took no read after it.
		pt.at = time.Since(t0)
		pr.mu.Lock()
		pr.pts = append(pr.pts, pt)
		pr.mu.Unlock()
	}
	take(time.Now())
	tk := time.NewTicker(l884g1bProbeTick)
	defer tk.Stop()
	for {
		select {
		case <-stop:
			return
		case now := <-tk.C:
			take(now)
		}
	}
}

// l884g1bWithin keeps the events at most d after first.
func l884g1bWithin(evs []l884g1bEnd, first time.Time, d time.Duration) []l884g1bEnd {
	var out []l884g1bEnd
	for _, e := range evs {
		if e.at.Sub(first) <= d {
			out = append(out, e)
		}
	}
	return out
}

func l884g1bYN(v int) string {
	switch v {
	case 1:
		return "y"
	case 0:
		return "n"
	}
	return "?"
}

func l884g1bSec(x float64) string { return strconv.FormatFloat(x, 'g', -1, 64) }

// l884g1bAt is the last point dated at or before target; nil when there is none.
func l884g1bAt(pts []l884g1bPoint, target time.Duration) *l884g1bPoint {
	var out *l884g1bPoint
	for i := range pts {
		if pts[i].at <= target {
			out = &pts[i]
		}
	}
	return out
}

func l884g1bTuple(pt *l884g1bPoint, secs float64) string {
	if pt == nil {
		return l884g1bSec(secs) + ":na"
	}
	return fmt.Sprintf("%s:%s/%s/%d/%s", l884g1bSec(secs), l884g1bSN(pt.srvState), l884g1bYN(pt.fdHeld), pt.conns, l884g1bSN(pt.cliState))
}

// l884g1bNewFields is the new tail of the line: the first times, the end state
// and the tuples. streamEnd, tailDone and cliClose are since the dial (0 when
// the phase did not run); wait and post are the repetition's own.
func l884g1bNewFields(pts []l884g1bPoint, ctr0 [5]int64, haveEnd bool, streamEnd, wait, post, tailDone, cliClose time.Duration, inode uint64) string {
	ms := func(d time.Duration) int64 { return d.Milliseconds() }
	first := func(pred func(i int) bool) int64 {
		for i := range pts {
			if pred(i) {
				return ms(pts[i].at)
			}
		}
		return -1
	}
	var sb strings.Builder
	heldBefore, connsBefore := false, false
	leftEst := first(func(i int) bool { return pts[i].srvState != 1 && pts[i].srvState != -1 })
	fdRel := first(func(i int) bool {
		if pts[i].fdHeld == 1 {
			heldBefore = true
		}
		return heldBefore && pts[i].fdHeld == 0
	})
	connsZero := first(func(i int) bool {
		if pts[i].conns >= 1 {
			connsBefore = true
		}
		return connsBefore && pts[i].conns == 0
	})
	cliChange := first(func(i int) bool { return pts[i].cliState != 1 && pts[i].cliState != -1 })
	inodeCheck := "na"
	for i := range pts {
		if pts[i].srvState > 0 && pts[i].srvInode != 0 {
			inodeCheck = "n"
			if pts[i].srvInode == inode {
				inodeCheck = "y"
			}
			break
		}
	}
	fmt.Fprintf(&sb, " stream_end_ms=%d srv_inode=%d inode_check=%s srv_state_left_established_ms=%d fd_released_ms=%d conns_open_zero_ms=%d cli_state_change_ms=%d",
		ms(streamEnd), inode, inodeCheck, leftEst, fdRel, connsZero, cliChange)
	if !haveEnd {
		sb.WriteString(" end_t_ms=-1 t=none pt=none pc=none")
		return sb.String()
	}
	wEnd := streamEnd + wait
	// The last sample dated at or before the end of the wait: no read of it came
	// after the tail read began.
	end := l884g1bAt(pts, wEnd)
	if end == nil {
		sb.WriteString(" end_t_ms=-1 t=none pt=none pc=none")
		return sb.String()
	}
	fmt.Fprintf(&sb, " end_t_ms=%d end_srv_state=%s end_fd_held=%s end_conns=%d end_cli_state=%s end_srv_inode=%d end_srv_txq=%d end_srv_rxq=%d end_srv_timer=%d end_srv_retr=%d",
		ms(end.at), l884g1bSN(end.srvState), l884g1bYN(end.fdHeld), end.conns, l884g1bSN(end.cliState), end.srvInode, end.srvTx, end.srvRx, end.srvTimer, end.srvRetr)
	var d, f []string
	for i, k := range l884g1bCtrKeys {
		dv := int64(-1)
		if end.ctr[i] >= 0 && ctr0[i] >= 0 {
			dv = end.ctr[i] - ctr0[i]
		}
		d = append(d, fmt.Sprintf("%s:%d", k, dv))
		fm := int64(-1)
		for j := range pts {
			if pts[j].ctr[i] >= 0 && ctr0[i] >= 0 && pts[j].ctr[i] > ctr0[i] {
				fm = ms(pts[j].at)
				break
			}
		}
		f = append(f, fmt.Sprintf("%s:%d", k, fm))
	}
	fmt.Fprintf(&sb, " ctr_d_end=%s ctr_first_ms=%s", strings.Join(d, "/"), strings.Join(f, "/"))
	fmt.Fprintf(&sb, " eng_end=def:%d;forced:%d;zcn:%d;zcsub:%d", end.fdDef, end.fdFrc, end.zcNotif, end.zcSub)
	rel := "na"
	for i := range pts {
		if ms(pts[i].at) == fdRel && fdRel >= 0 {
			rel = fmt.Sprintf("def:%d;forced:%d;zcn:%d", pts[i].fdDef, pts[i].fdFrc, pts[i].zcNotif)
			break
		}
	}
	fmt.Fprintf(&sb, " eng_at_fd_release=%s", rel)
	bad, maxGap, n := 0, int64(0), 0
	for i := range pts {
		if pts[i].at > wEnd {
			break
		}
		n++
		if pts[i].srvState == -1 || pts[i].fdHeld == -1 || pts[i].conns == -1 || pts[i].cliState == -1 {
			bad++
		}
		if i > 0 {
			maxGap = max(maxGap, ms(pts[i].at-pts[i-1].at))
		}
	}
	fmt.Fprintf(&sb, " probe_points=%d probe_bad=%d probe_max_gap_ms=%d", n, bad, maxGap)
	secs := append([]float64(nil), l884g1bPoints...)
	var kept []float64
	for _, x := range secs {
		if x < wait.Seconds() {
			kept = append(kept, x)
		}
	}
	kept = append(kept, wait.Seconds())
	var tt []string
	for _, x := range kept {
		tt = append(tt, l884g1bTuple(l884g1bAt(pts, streamEnd+time.Duration(x*float64(time.Second))), x))
	}
	fmt.Fprintf(&sb, " t=%s", strings.Join(tt, ","))
	postTuple := func(from time.Duration) string {
		if from <= 0 {
			return "none"
		}
		var xs []float64
		for _, x := range l884g1bPostPoints {
			if x < post.Seconds() {
				xs = append(xs, x)
			}
		}
		xs = append(xs, post.Seconds())
		var o []string
		for _, x := range xs {
			o = append(o, l884g1bTuple(l884g1bAt(pts, from+time.Duration(x*float64(time.Second))), x))
		}
		return strings.Join(o, ",")
	}
	fmt.Fprintf(&sb, " pt=%s pc=%s", postTuple(tailDone), postTuple(cliClose))
	return sb.String()
}

// l884g1bSockInodeOf is the inode of the accepted descriptor fd, or 0.
func l884g1bSockInodeOf(fd int) uint64 {
	if fd < 0 {
		return 0
	}
	return l884g1bSockInode(fd)
}
