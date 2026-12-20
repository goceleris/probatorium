//go:build linux

package adaptive

// v1.5.11 ADAPTATION (20 Dec 2026) of l_switchloss_linux_test-v3.go (sha256 975fe930...): the import paths of the
// pre-internal/ layout, a local copy of the pin's bind-wait helper, the slot lock, a ledger of the three counters
// v1.5.11 has, no tp=off (no switchWindowHook), no pause linger, and the plan "dial1511". The dial client, the cycle
// structure and the log line format are those of the original. Every difference is in the diff file of the lane.

// SWITCHLOSS lane (20 Dec 2026): does a LIVE engine switch strand or fail requests, per migrated
// connection, by direction. An overlay test for the cluster lane (and runnable in Docker, where only the
// no-switch control cycles run: Docker Desktop has no io_uring).
//
// One CYCLE builds a FRESH adaptive server (so a forward cycle's switch is always a cold, lazy io_uring
// build, the first promote), opens N keep-alive clients (or dialers), runs a steady request stream, forces
// exactly ONE switch (fwd: epoll to io_uring; rev: the server first goes to io_uring with no clients, waits
// out the linger, then N clients connect to io_uring and the switch back to epoll is forced), keeps traffic
// going for a fixed time after, stops the clients, and logs ONE line "swloss dir=... " (see swlLine).
//
// The three mechanisms the reader separates:
//
//	A  transplant loss: a keep-alive request already consumed or in flight when the connection is handed
//	   over. Observed by the keep-alive clients (client=b2b, client=pipe) of a fwd or rev cycle.
//	B  accept-side loss: new connections dialing during the switch while the leaving engine pauses accept
//	   (the SO_REUSEPORT group change; celeris#662 lingers about 1.5 s). Observed by the dialers
//	   (client=dial), which have no established connection to transplant, so they can only fail by B.
//	C  neither: the same cycle with NO switch (dir=none), the control.
//
// A keep-alive client's connection is established before the switch and never dials again, so it can fail
// by A (or by the pause), never by the dial path. Every line also carries the engines' own ledger deltas
// (StaleRecvDataTransplanted is the engine's own count of a stale read of a handed-off connection).
//
// Parameters come from the environment (CELERIS_SWLOSS_*), see swlParams. The test never fails on a loss: a loss
// is a count on a line. It has no Skip call: a run without a viable io_uring prints "swloss SKIP io_uring
// not viable" and runs the no-switch control cycles only.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/goceleris/celeris/engine"
	"github.com/goceleris/celeris/probe"
	"github.com/goceleris/celeris/protocol/h2/stream"
	"github.com/goceleris/celeris/resource"
)

// swlHandler answers every request with its own path as the body, so a client can check that the response
// it reads belongs to the request it sent (a sequence number rides in the path).
type swlHandler struct{}

func (swlHandler) HandleStream(_ context.Context, s *stream.Stream) error {
	if s.ResponseWriter == nil {
		return nil
	}
	body := []byte(s.Path)
	return s.ResponseWriter.WriteResponse(s, 200,
		[][2]string{{"content-type", "text/plain"}, {"content-length", strconv.Itoa(len(body))}}, body)
}

// swlAsyncHandler marks every route async, so with Config.AsyncHandlers every conn runs its handler on the
// per-conn dispatch goroutine (the async transplant path).
type swlAsyncHandler struct{ swlHandler }

func (swlAsyncHandler) RouteAsync(_, _ string) bool { return true }
func (swlAsyncHandler) HasAsyncRoutes() bool        { return true }

var (
	_ stream.Handler            = swlHandler{}
	_ stream.AsyncRouteResolver = swlAsyncHandler{}
)

// swlParams are the run's parameters (the declaration's defaults; the SMOKE and the runs override some).
type swlParams struct {
	cycles     int           // cycles per variant set (transplant on)
	offCycles  int           // cycles per variant set with the transplant suppressed (0: none)
	ctlCycles  int           // cycles per variant set of dir=none
	dirs       []string      // fwd, rev, none
	handlers   []string      // sync, async
	clients    []string      // b2b, pipe, dial
	offClients []string      // the clients the transplant-off sets run
	ns         []int         // keep-alive connections per cycle, alternated cycle by cycle
	depth      int           // outstanding requests per connection of client=pipe
	think      time.Duration // pause between a client's request rounds
	pre        time.Duration // steady traffic before the switch
	post       time.Duration // steady traffic after the switch returned
	strand     time.Duration // a response that does not start within this is stranded
	dialers    int           // dialer goroutines of client=dial
	dialPause  time.Duration // pause between a dialer's attempts
	block      int           // cycles of one variant set per round-robin block
	box        time.Duration // no new block starts after this much time (0: no box)
	linger     time.Duration // wait after the rev pre-step switch before the clients connect
	force      bool          // CELERIS_SWLOSS_FORCE=1: run fwd and rev cycles although io_uring is not viable (their line is then NOTSWITCHED)
}

func swlEnvInt(name string, def int) int {
	if v := os.Getenv(name); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			return n
		}
	}
	return def
}

func swlEnvList(name, def string) []string {
	v := os.Getenv(name)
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

// swlPlans are the named parameter sets of the lane's queue files. The dispatcher queues ONE token in a
// queue line's extra=, so a run names its plan (CELERIS_SWLOSS_PLAN=smoke|run1|run2) and the plan sets the
// parameters it needs; a variable set explicitly in the environment still wins over the plan.
var swlPlans = map[string][][2]string{
	"smoke": {{"CELERIS_SWLOSS_DIRS", "fwd,rev,none"}, {"CELERIS_SWLOSS_CYCLES", "5"}, {"CELERIS_SWLOSS_OFF_CYCLES", "5"}, {"CELERIS_SWLOSS_CTL_CYCLES", "5"}},
	"run1":  {{"CELERIS_SWLOSS_DIRS", "fwd,none"}, {"CELERIS_SWLOSS_OFF_CYCLES", "100"}, {"CELERIS_SWLOSS_BOX_MIN", "200"}},
	"run2":  {{"CELERIS_SWLOSS_DIRS", "rev,none"}, {"CELERIS_SWLOSS_OFF_CYCLES", "60"}, {"CELERIS_SWLOSS_CTL_CYCLES", "100"}, {"CELERIS_SWLOSS_BOX_MIN", "270"}},
	// dial1511 (the v1.5.11 lane): forward switch and no-switch control, the dial client only, transplant on only, 200
	// cycles per switch set and 100 per control set, for both handlers; the rest are the defaults of run1's dial cells.
	"dial1511": {{"CELERIS_SWLOSS_DIRS", "fwd,none"}, {"CELERIS_SWLOSS_CLIENTS", "dial"}, {"CELERIS_SWLOSS_CYCLES", "200"}, {"CELERIS_SWLOSS_OFF_CYCLES", "0"}, {"CELERIS_SWLOSS_CTL_CYCLES", "100"}, {"CELERIS_SWLOSS_BOX_MIN", "75"}},
	// dial1511smoke: the same sets, 5 cycles each (20 cycles, about 80 s), to prove on the host that the switch lands.
	"dial1511smoke": {{"CELERIS_SWLOSS_DIRS", "fwd,none"}, {"CELERIS_SWLOSS_CLIENTS", "dial"}, {"CELERIS_SWLOSS_CYCLES", "5"}, {"CELERIS_SWLOSS_OFF_CYCLES", "0"}, {"CELERIS_SWLOSS_CTL_CYCLES", "5"}},
}

// swlApplyPlan sets the variables of the named plan that the environment does not already set (t.Setenv puts
// them back at the end of the test) and returns the plan's name ("none" when no plan is named; an unknown
// name is applied as no plan and returned as "unknown:<name>", which the reader refuses).
func swlApplyPlan(t *testing.T) string {
	name := os.Getenv("CELERIS_SWLOSS_PLAN")
	if name == "" {
		return "none"
	}
	vars, ok := swlPlans[name]
	if !ok {
		return "unknown:" + name
	}
	for _, kv := range vars {
		if _, set := os.LookupEnv(kv[0]); !set {
			t.Setenv(kv[0], kv[1])
		}
	}
	return name
}

func swlParamsFromEnv() swlParams {
	p := swlParams{
		cycles:     swlEnvInt("CELERIS_SWLOSS_CYCLES", 200),
		offCycles:  swlEnvInt("CELERIS_SWLOSS_OFF_CYCLES", 0),
		ctlCycles:  swlEnvInt("CELERIS_SWLOSS_CTL_CYCLES", 100),
		dirs:       swlEnvList("CELERIS_SWLOSS_DIRS", "fwd,rev,none"),
		handlers:   swlEnvList("CELERIS_SWLOSS_HANDLERS", "sync,async"),
		clients:    swlEnvList("CELERIS_SWLOSS_CLIENTS", "b2b,pipe,dial"),
		offClients: swlEnvList("CELERIS_SWLOSS_OFF_CLIENTS", "b2b,dial"),
		depth:      swlEnvInt("CELERIS_SWLOSS_DEPTH", 4),
		think:      time.Duration(swlEnvInt("CELERIS_SWLOSS_THINK_US", 500)) * time.Microsecond,
		pre:        time.Duration(swlEnvInt("CELERIS_SWLOSS_PRE_MS", 500)) * time.Millisecond,
		post:       time.Duration(swlEnvInt("CELERIS_SWLOSS_POST_MS", 3000)) * time.Millisecond,
		strand:     time.Duration(swlEnvInt("CELERIS_SWLOSS_STRAND_MS", 2000)) * time.Millisecond,
		dialers:    swlEnvInt("CELERIS_SWLOSS_DIALERS", 4),
		dialPause:  time.Duration(swlEnvInt("CELERIS_SWLOSS_DIAL_PAUSE_MS", 5)) * time.Millisecond,
		block:      max(1, swlEnvInt("CELERIS_SWLOSS_BLOCK", 5)),
		box:        time.Duration(swlEnvInt("CELERIS_SWLOSS_BOX_MIN", 0)) * time.Minute,
		force:      os.Getenv("CELERIS_SWLOSS_FORCE") == "1",
		linger:     time.Duration(swlEnvInt("CELERIS_SWLOSS_LINGER_EXTRA_MS", 800)) * time.Millisecond,
	}
	for _, f := range swlEnvList("CELERIS_SWLOSS_NS", "64,256") {
		if n, err := strconv.Atoi(f); err == nil && n > 0 {
			p.ns = append(p.ns, n)
		}
	}
	if len(p.ns) == 0 {
		p.ns = []int{64, 256}
	}
	if p.depth < 2 {
		p.depth = 4
	}
	return p
}

// swlVariant is one variant set: a direction, a handler, a client kind and whether the transplant runs.
type swlVariant struct {
	dir     string // fwd, rev, none
	handler string // sync, async
	client  string // b2b, pipe, dial
	tp      string // on, off, na (dir none)
}

func (v swlVariant) depth(p swlParams) int {
	switch v.client {
	case "pipe":
		return p.depth
	case "b2b":
		return 1
	}
	return 0
}

// swlTally is one cycle's client counts. Everything is an atomic: the clients are goroutines.
type swlTally struct {
	sent, ok                  atomic.Int64 // requests written / responses read and matching
	stranded, timeoutPartial  atomic.Int64 // keep-alive conns: no response byte within strand / a partial response
	eof, rst                  atomic.Int64 // keep-alive conns: end of stream / any other read or write error
	mismatch                  atomic.Int64 // responses whose body is not the request's
	lostreq                   atomic.Int64 // requests outstanding on a conn that failed (not counting a mismatch)
	initfail                  atomic.Int64 // keep-alive conns that never connected
	dials                     atomic.Int64 // dial attempts
	dialRefused, dialReset    atomic.Int64
	dialTimeout, dialMismatch atomic.Int64
	connsUp                   atomic.Int64
}

func (t *swlTally) dialfail() int64 {
	return t.dialRefused.Load() + t.dialReset.Load() + t.dialTimeout.Load() + t.dialMismatch.Load()
}

// swlRead reads one response (status line, headers, content-length body) from br and returns the body. got
// counts the bytes of THIS response consumed so far, so the caller can tell a response that never started
// from a partial one. deadline bounds the whole response.
func swlRead(c net.Conn, br *bufio.Reader, deadline time.Time, got *int) (string, error) {
	_ = c.SetReadDeadline(deadline)
	clen := -1
	first := true
	for {
		line, err := br.ReadString('\n')
		*got += len(line)
		if err != nil {
			return "", err
		}
		if first {
			first = false
			if !strings.HasPrefix(line, "HTTP/1.1 200") {
				return "", fmt.Errorf("status line %q", strings.TrimSpace(line))
			}
			continue
		}
		if line == "\r\n" {
			break
		}
		if len(line) > 15 && strings.EqualFold(line[:15], "content-length:") {
			n, err := strconv.Atoi(strings.TrimSpace(line[15:]))
			if err != nil {
				return "", err
			}
			clen = n
		}
	}
	if clen < 0 || clen > 4096 {
		return "", fmt.Errorf("content-length %d", clen)
	}
	buf := make([]byte, clen)
	n, err := io.ReadFull(br, buf)
	*got += n
	if err != nil {
		return "", err
	}
	return string(buf), nil
}

// swlClassify files a keep-alive connection's failure under one of the four conn-level counts.
func (t *swlTally) swlClassify(err error, got int) {
	var ne net.Error
	switch {
	case errors.As(err, &ne) && ne.Timeout():
		if got == 0 {
			t.stranded.Add(1)
		} else {
			t.timeoutPartial.Add(1)
		}
	case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
		t.eof.Add(1)
	default:
		t.rst.Add(1)
	}
}

// swlKeepAlive is one keep-alive client: write `depth` requests (a sequence number in each path), read the
// `depth` responses in order, check each body, pause, repeat. The first failure ends the connection, so a
// cycle's conn-level failures never exceed N. A stop lets the outstanding round finish first.
func swlKeepAlive(addr string, id, depth int, think, strand time.Duration, stop <-chan struct{}, t *swlTally, up *sync.WaitGroup) {
	c, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.initfail.Add(1)
		up.Done()
		return
	}
	defer func() { _ = c.Close() }()
	t.connsUp.Add(1)
	up.Done()
	br := bufio.NewReaderSize(c, 2048)
	seq := 0
	var wbuf []byte
	want := make([]string, depth)
	for {
		select {
		case <-stop:
			return
		default:
		}
		wbuf = wbuf[:0]
		for i := 0; i < depth; i++ {
			seq++
			want[i] = "/c" + strconv.Itoa(id) + "-" + strconv.Itoa(seq)
			wbuf = append(wbuf, "GET "...)
			wbuf = append(wbuf, want[i]...)
			wbuf = append(wbuf, " HTTP/1.1\r\nHost: x\r\n\r\n"...)
		}
		_ = c.SetWriteDeadline(time.Now().Add(strand))
		if _, werr := c.Write(wbuf); werr != nil {
			t.sent.Add(int64(depth))
			t.lostreq.Add(int64(depth))
			t.swlClassify(werr, 1)
			return
		}
		t.sent.Add(int64(depth))
		for i := 0; i < depth; i++ {
			got := 0
			body, rerr := swlRead(c, br, time.Now().Add(strand), &got)
			if rerr != nil {
				t.lostreq.Add(int64(depth - i))
				t.swlClassify(rerr, got)
				return
			}
			if body != want[i] {
				t.mismatch.Add(1)
				t.lostreq.Add(int64(depth - i - 1))
				return
			}
			t.ok.Add(1)
		}
		if think > 0 {
			time.Sleep(think)
		}
	}
}

// swlDialer opens a NEW connection per request from the cycle's own source address (127.x.y.z, never reused
// by a later cycle, so the client side never runs short of ports or sits in a TIME_WAIT of an old cycle),
// sends one request and reads the response, then closes. A refused or reset dial, a dial or first response
// that does not come within strand, or a wrong body is a dial failure.
func swlDialer(addr string, src net.IP, id int, pause, strand time.Duration, stop <-chan struct{}, t *swlTally) {
	seq := 0
	for {
		select {
		case <-stop:
			return
		default:
		}
		seq++
		path := "/d" + strconv.Itoa(id) + "-" + strconv.Itoa(seq)
		d := net.Dialer{Timeout: strand, LocalAddr: &net.TCPAddr{IP: src}}
		t.dials.Add(1)
		t.sent.Add(1)
		c, err := d.Dial("tcp", addr)
		if err != nil {
			t.swlDialErr(err)
			time.Sleep(pause)
			continue
		}
		_ = c.SetWriteDeadline(time.Now().Add(strand))
		if _, werr := c.Write([]byte("GET " + path + " HTTP/1.1\r\nHost: x\r\n\r\n")); werr != nil {
			t.swlDialErr(werr)
			_ = c.Close()
			time.Sleep(pause)
			continue
		}
		got := 0
		body, rerr := swlRead(c, bufio.NewReaderSize(c, 1024), time.Now().Add(strand), &got)
		_ = c.Close()
		switch {
		case rerr != nil:
			t.swlDialErr(rerr)
		case body != path:
			t.dialMismatch.Add(1)
		default:
			t.ok.Add(1)
		}
		time.Sleep(pause)
	}
}

func (t *swlTally) swlDialErr(err error) {
	var ne net.Error
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		t.dialRefused.Add(1)
	case errors.As(err, &ne) && ne.Timeout():
		t.dialTimeout.Add(1)
	default:
		t.dialReset.Add(1)
	}
}

var swlSrcSeq atomic.Int64

// swlSource is the cycle's own loopback source address: 127.(8+a).b.c, with a, b, c a counter that never
// repeats within the process.
func swlSource() net.IP {
	s := swlSrcSeq.Add(1)
	c := 1 + s%253
	b := (s / 253) % 256
	a := 8 + (s/(253*256))%200
	return net.IPv4(127, byte(a), byte(b), byte(c))
}

// swlWarnCounter counts the WARN and ERROR log records of one cycle's engine (the hand-off failures log at
// WARN), and keeps the first one for the line.
type swlWarnCounter struct {
	mu    sync.Mutex
	n     int
	first string
}

func (w *swlWarnCounter) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.n++
	if w.first == "" {
		w.first = strings.TrimSpace(string(p))
		if len(w.first) > 160 {
			w.first = w.first[:160]
		}
	}
	w.mu.Unlock()
	return len(p), nil
}

// swlSlots reads the two sub-engines under the engine's slot lock (a switch publishes them there).
func swlSlots(e *Engine) (primary, secondary engine.Engine) {
	e.switchMu.Lock()
	defer e.switchMu.Unlock()
	return e.primary, e.secondary
}

func swlConns(eng engine.Engine) int64 {
	if eng == nil {
		return 0
	}
	return eng.Metrics().ActiveConnections
}

// swlLedger is the set of engine counters a cycle reports as deltas (the adaptive engine sums both
// sub-engines).
type swlLedger struct {
	adopted, detached, staleXplant, staleClosed, staleUnattr, inflight, reaps, reapMiss, held uint64
	rescued, doubleClaim, stranded, slotOcc, refused, drainStopped, adoptRefused, errs        uint64
	promoted                                                                                  uint64
	switches                                                                                  uint64
}

func swlLedgerOf(e *Engine) swlLedger {
	m := e.Metrics()
	// v1.5.11's engine.EngineMetrics has no transplant or stale-recv counters: only the three below exist,
	// every other column of the line stays 0 and means "no counter at this tag", never "counted zero".
	return swlLedger{errs: m.ErrorCount, promoted: m.AsyncPromotedConns, switches: m.AdaptiveSwitches}
}

func (a swlLedger) minus(b swlLedger) swlLedger {
	return swlLedger{
		adopted: a.adopted - b.adopted, detached: a.detached - b.detached, staleXplant: a.staleXplant - b.staleXplant,
		staleClosed: a.staleClosed - b.staleClosed, staleUnattr: a.staleUnattr - b.staleUnattr, inflight: a.inflight - b.inflight,
		reaps: a.reaps - b.reaps, reapMiss: a.reapMiss - b.reapMiss, held: a.held - b.held, rescued: a.rescued - b.rescued,
		doubleClaim: a.doubleClaim - b.doubleClaim, stranded: a.stranded - b.stranded, slotOcc: a.slotOcc - b.slotOcc,
		refused: a.refused - b.refused, drainStopped: a.drainStopped - b.drainStopped, adoptRefused: a.adoptRefused - b.adoptRefused,
		errs: a.errs - b.errs, promoted: a.promoted, switches: a.switches - b.switches,
	}
}

// swlBindLimit and swlAwaitBind are the package's awaitBind890 and bindLimit890 of the pin (a test helper
// of internal/adaptive at the pin, absent at v1.5.11), copied with the same logic.
const swlBindLimit = 30 * time.Second

func swlAwaitBind(addr func() net.Addr, ended <-chan struct{}, limit time.Duration) (net.Addr, time.Duration, error) {
	start := time.Now()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	limitC := time.NewTimer(limit)
	defer limitC.Stop()
	for {
		if a := addr(); a != nil {
			return a, time.Since(start), nil
		}
		select {
		case <-ended:
			if a := addr(); a != nil {
				return a, time.Since(start), nil
			}
			return nil, time.Since(start), errors.New("Listen returned before the engine published an address")
		case <-limitC.C:
			return nil, time.Since(start), fmt.Errorf("no address after %v", limit)
		case <-tick.C:
		}
	}
}

// swlListen starts the engine's Listen and waits for the bound address. It never fails the test.
func swlListen(e *Engine) (addr string, stop func(), err error) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	ended := make(chan struct{})
	go func() { done <- e.Listen(ctx); close(ended) }()
	a, _, berr := swlAwaitBind(e.Addr, ended, swlBindLimit)
	if berr != nil {
		cancel()
		<-done
		return "", nil, berr
	}
	return a.String(), func() { cancel(); <-done }, nil
}

// swlResult is everything one cycle prints.
type swlResult struct {
	status                string
	migrated              int64
	msSwitch              int64
	n                     int
	placedPre, placedPost int64 // the conns on the engine the clients started on / on the other engine, before the switch
	srcLeft, dstConns     int64 // after the post phase, before the clients stop
	activeAfter           string
	led                   swlLedger
	warns                 int
	warnFirst             string
	tally                 *swlTally
	elapsedMs             int64
	wantSwitchedTo        string
	switchesSeen          uint64
}

// swlRunCycle runs one cycle of v and returns what it saw. It does not touch t's pass/fail state.
func swlRunCycle(t *testing.T, p swlParams, v swlVariant, n int, spinOff bool) swlResult {
	t0 := time.Now()
	res := swlResult{status: "OK", n: n, tally: &swlTally{}, activeAfter: "na"}
	if spinOff {
		// tp=off needs switchWindowHook, which v1.5.11 does not have: the set is never planned by the plans of
		// this lane; a run that plans one anyway gets this line, never a measurement.
		res.status = "NOTSTARTED"
		res.warnFirst = "tp=off needs switchWindowHook (absent at v1.5.11)"
		return res
	}
	wc := &swlWarnCounter{}
	cfg := resource.Config{
		Addr: "127.0.0.1:0", Protocol: engine.HTTP1, AsyncHandlers: v.handler == "async",
		Logger: slog.New(slog.NewTextHandler(wc, &slog.HandlerOptions{Level: slog.LevelWarn})),
	}
	var h stream.Handler = swlHandler{}
	if v.handler == "async" {
		h = swlAsyncHandler{}
	}
	e, err := New(cfg, h, nil)
	if err != nil {
		res.status = "NOTSTARTED"
		res.warnFirst = "New: " + err.Error()
		res.elapsedMs = time.Since(t0).Milliseconds()
		return res
	}
	// Exactly one switch: the controller's own switches are off (its tick is parked for an hour, the load
	// switch is off, as in newBoundAdaptiveH), and the line reports the switch count so that an extra one
	// (the always-on error revert) is flagged and not read as loss.
	e.ctrl.cooldown = 0
	e.ctrl.connSwitchEnabled = false
	e.ctrl.loadDownRevert = false
	e.ctrl.evalInterval = time.Hour
	addr, stopSrv, lerr := swlListen(e)
	if lerr != nil {
		res.status = "NOTSTARTED"
		res.warnFirst = "Listen: " + lerr.Error()
		res.elapsedMs = time.Since(t0).Milliseconds()
		return res
	}
	defer stopSrv()

	switching := v.dir == "fwd" || v.dir == "rev"
	if v.dir == "rev" {
		// Production's reverse is a switch back to an epoll that was active before: go to io_uring first with
		// no client, then wait out the pause linger of the engine we left (celeris#662).
		e.ForceSwitch()
		if e.ActiveEngine().Type() != engine.IOUring {
			res.status = "NOTSWITCHED"
			res.warnFirst = "rev pre-step: the switch to io_uring did not land"
			res.elapsedMs = time.Since(t0).Milliseconds()
			return res
		}
		time.Sleep(p.linger)
	}

	stop := make(chan struct{})
	var wg sync.WaitGroup
	var up sync.WaitGroup
	tally := res.tally
	if v.client == "dial" {
		src := swlSource()
		for i := 0; i < p.dialers; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				swlDialer(addr, src, i, p.dialPause, p.strand, stop, tally)
			}(i)
		}
		res.n = 0
	} else {
		for i := 0; i < n; i++ {
			up.Add(1)
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				swlKeepAlive(addr, i, v.depth(p), p.think, p.strand, stop, tally, &up)
			}(i)
		}
		up.Wait()
		if tally.initfail.Load() > 0 {
			res.status = "NOTREADY"
		}
	}
	time.Sleep(p.pre)

	prim, sec := swlSlots(e)
	activeIsIOU := e.ActiveEngine().Type() == engine.IOUring
	if activeIsIOU {
		res.placedPre = swlConns(sec)
		res.placedPost = swlConns(prim)
	} else {
		res.placedPre = swlConns(prim)
		res.placedPost = swlConns(sec)
	}
	before := swlLedgerOf(e)

	if switching {
		want := engine.IOUring
		res.wantSwitchedTo = "io_uring"
		if v.dir == "rev" {
			want = engine.Epoll
			res.wantSwitchedTo = "epoll"
		}
		ts := time.Now()
		e.ForceSwitch()
		res.msSwitch = time.Since(ts).Milliseconds()
		if e.ActiveEngine().Type() != want {
			res.status = "NOTSWITCHED"
		}
	}
	time.Sleep(p.post)

	prim, sec = swlSlots(e)
	if v.dir == "rev" {
		res.srcLeft, res.dstConns = swlConns(sec), swlConns(prim)
	} else {
		res.srcLeft, res.dstConns = swlConns(prim), swlConns(sec)
	}
	res.activeAfter = e.ActiveEngine().Type().String()

	close(stop)
	wg.Wait()
	time.Sleep(300 * time.Millisecond)
	after := swlLedgerOf(e)
	res.led = after.minus(before)
	res.migrated = int64(res.led.adopted)
	if switching && res.status == "OK" && res.led.switches != 1 {
		res.status = "EXTRA_SWITCH"
	}
	if !switching && res.led.switches != 0 {
		res.status = "EXTRA_SWITCH"
	}
	res.switchesSeen = res.led.switches
	wc.mu.Lock()
	res.warns, res.warnFirst = wc.n, wc.first
	wc.mu.Unlock()
	res.elapsedMs = time.Since(t0).Milliseconds()
	return res
}

func swlLine(v swlVariant, p swlParams, k int, r swlResult) string {
	ty := r.tally
	depth := v.depth(p)
	warn := strings.ReplaceAll(r.warnFirst, " ", "_")
	if warn == "" {
		warn = "none"
	}
	return fmt.Sprintf("swloss dir=%s handler=%s client=%s depth=%d n=%d cycle=%d migrated=%d sent=%d ok=%d stranded=%d reset=%d timeout=%d dialfail=%d ms_switch=%d "+
		"tp=%s status=%s eof=%d rst=%d mismatch=%d lostreq=%d initfail=%d dials=%d dial_refused=%d dial_reset=%d dial_timeout=%d dial_mismatch=%d "+
		"placed_pre=%d placed_other_pre=%d src_left=%d dst_conns=%d active_after=%s switches=%d detached=%d stale_xplant=%d stale_closed=%d stale_unattr=%d "+
		"handoff_inflight=%d reaps=%d reap_miss=%d held=%d rescued=%d double_claim=%d t_stranded=%d slot_occ=%d refused=%d drain_stopped=%d adopt_refused=%d "+
		"engine_errs=%d promoted=%d warns=%d warn_first=%s elapsed_ms=%d",
		v.dir, v.handler, v.client, depth, r.n, k, r.migrated, ty.sent.Load(), ty.ok.Load(), ty.stranded.Load(), ty.eof.Load()+ty.rst.Load(), ty.timeoutPartial.Load(),
		ty.dialfail(), r.msSwitch,
		v.tp, r.status, ty.eof.Load(), ty.rst.Load(), ty.mismatch.Load(), ty.lostreq.Load(), ty.initfail.Load(), ty.dials.Load(), ty.dialRefused.Load(), ty.dialReset.Load(), ty.dialTimeout.Load(), ty.dialMismatch.Load(),
		r.placedPre, r.placedPost, r.srcLeft, r.dstConns, strings.ReplaceAll(r.activeAfter, " ", "_"), r.switchesSeen, r.led.detached, r.led.staleXplant, r.led.staleClosed, r.led.staleUnattr,
		r.led.inflight, r.led.reaps, r.led.reapMiss, r.led.held, r.led.rescued, r.led.doubleClaim, r.led.stranded, r.led.slotOcc, r.led.refused, r.led.drainStopped, r.led.adoptRefused,
		r.led.errs, r.led.promoted, r.warns, warn, r.elapsedMs)
}

// swlVariants builds the variant sets in the declared order: for each direction, handler and client, the
// transplant-on set (and the off set where asked). dir=none sets run CELERIS_SWLOSS_CTL_CYCLES cycles.
func swlVariants(p swlParams, ioViable bool) (vs []swlVariant, plan map[swlVariant]int) {
	plan = map[swlVariant]int{}
	has := func(l []string, s string) bool {
		for _, x := range l {
			if x == s {
				return true
			}
		}
		return false
	}
	for _, d := range p.dirs {
		if (d == "fwd" || d == "rev") && !ioViable && !p.force {
			continue
		}
		for _, hd := range p.handlers {
			for _, cl := range p.clients {
				switch d {
				case "none":
					v := swlVariant{dir: d, handler: hd, client: cl, tp: "na"}
					if p.ctlCycles > 0 {
						vs = append(vs, v)
						plan[v] = p.ctlCycles
					}
				default:
					v := swlVariant{dir: d, handler: hd, client: cl, tp: "on"}
					if p.cycles > 0 {
						vs = append(vs, v)
						plan[v] = p.cycles
					}
					if p.offCycles > 0 && has(p.offClients, cl) {
						o := swlVariant{dir: d, handler: hd, client: cl, tp: "off"}
						vs = append(vs, o)
						plan[o] = p.offCycles
					}
				}
			}
		}
	}
	return vs, plan
}

func swlReadFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "na"
	}
	return strings.TrimSpace(string(b))
}

// TestSwitchLossSWL is the lane's test (see the file's header). It never fails on a loss.
func TestSwitchLossSWL(t *testing.T) {
	planName := swlApplyPlan(t)
	p := swlParamsFromEnv()
	prof := probe.Probe()
	t.Setenv("CELERIS_ADAPTIVE_START", "epoll")
	var ru unix.Rlimit
	_ = unix.Getrlimit(unix.RLIMIT_MEMLOCK, &ru)
	ioViable := ioUringViable(prof, resource.Config{Protocol: engine.HTTP1})
	vs, plan := swlVariants(p, ioViable)
	total := 0
	for _, v := range vs {
		total += plan[v]
	}
	t.Logf("swloss ENV plan=%s arch=%s kernel=%s io_uring_tier=%v io_uring_viable=%v gomaxprocs=%d numcpu=%d cycles=%d off_cycles=%d ctl_cycles=%d force=%v dirs=%s handlers=%s clients=%s off_clients=%s ns=%v depth=%d think_us=%d pre_ms=%d post_ms=%d strand_ms=%d dialers=%d dial_pause_ms=%d block=%d box_min=%d linger_ms=%d memlock_cur=%d sets=%d cycles_planned=%d go=%s",
		planName, runtime.GOARCH, strings.TrimSpace(swlReadFile("/proc/sys/kernel/osrelease")), prof.IOUringTier, ioViable, runtime.GOMAXPROCS(0), runtime.NumCPU(),
		p.cycles, p.offCycles, p.ctlCycles, p.force, strings.Join(p.dirs, ","), strings.Join(p.handlers, ","), strings.Join(p.clients, ","), strings.Join(p.offClients, ","),
		p.ns, p.depth, p.think.Microseconds(), p.pre.Milliseconds(), p.post.Milliseconds(), p.strand.Milliseconds(), p.dialers, p.dialPause.Milliseconds(), p.block, int(p.box.Minutes()),
		p.linger.Milliseconds(), ru.Cur, len(vs), total, runtime.Version())
	if !ioViable {
		t.Logf("swloss SKIP io_uring not viable")
	}

	start := time.Now()
	done := map[swlVariant]int{}
	logged, notOK := 0, 0
	boxed := false
	for round := 0; ; round++ {
		progressed := false
		for _, v := range vs {
			if done[v] >= plan[v] {
				continue
			}
			if p.box > 0 && time.Since(start) > p.box {
				boxed = true
				break
			}
			progressed = true
			for b := 0; b < p.block && done[v] < plan[v]; b++ {
				k := done[v] + 1
				n := p.ns[(k-1)%len(p.ns)]
				r := swlRunCycle(t, p, v, n, v.tp == "off")
				done[v]++
				logged++
				if r.status != "OK" {
					notOK++
				}
				t.Logf("%s", swlLine(v, p, k, r))
			}
		}
		if boxed || !progressed {
			break
		}
	}
	short := 0
	for _, v := range vs {
		if done[v] < plan[v] {
			short++
		}
	}
	t.Logf("swloss SUMMARY sets=%d cycles_logged=%d cycles_planned=%d not_ok=%d sets_short=%d boxed=%v elapsed_s=%d",
		len(vs), logged, total, notOK, short, boxed, int(time.Since(start).Seconds()))
}
