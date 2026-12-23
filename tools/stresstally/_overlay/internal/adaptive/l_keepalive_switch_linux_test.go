//go:build linux

// Lane ITM98KA (celeris item 98, PR #1758; TEST LANE, never for main): keep-alive HTTP/1.1
// connections held open with requests in flight while the adaptive engine is switched by
// force, in both directions, plus idle keep-alive connections that send again after a switch.
// Every response is checked for status, id, length and full body.
//
// The file uses only API that both celeris main (e3bf955e) and the change (8c37ef3a) have:
// New, ForceSwitch, ActiveEngine, FreezeSwitching, SwitchRejectedCount, Metrics, Listen,
// newFromEngines, newSyntheticSampler, ctrl.cooldown, ctrl.loadDownRevert. Every top-level
// name carries the suffix ka98 so it collides with nothing.
//
// Selection (one queue token, CELERIS_SWLOSS_PLAN, so the ITM98VAL lane's timing host job
// keeps the job's own CPU set for it):
//
//	itm98valka       real adaptive engine (New), full plan
//	itm98valkasmoke  real adaptive engine, tiny plan
//	itm98valkapair   two real epoll engines behind the adaptive engine (no io_uring, for Docker):
//	                 checks the HARNESS only; the reader refuses its logs as evidence
//
// The arm role comes from STRESS_CASE: CHG* forces both directions on every server;
// MAIN* runs the control with NO forced switch and a second set with one forced up switch
// per server (what main does in production); MAIN never forces a switch back.
//
// Lines start with "ka98 ": ENV, SRV, SW, FAIL, SUMMARY.

package adaptive

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/goceleris/celeris/internal/deferlinger"
	"github.com/goceleris/celeris/internal/engine"
	"github.com/goceleris/celeris/internal/engine/epoll"
	"github.com/goceleris/celeris/internal/probe"
	"github.com/goceleris/celeris/internal/protocol/h2/stream"
	"github.com/goceleris/celeris/internal/resource"
)

// Connection classes. "busy" loops back to back, "think" loops with 5 to 50 ms gaps (so it is
// often at a clean request boundary while a drain runs), "idle" sends around a switch and is
// silent across it (half reuse right after the switch, half after the hold), "split" sends the
// first half of a request before the switch and the rest after it, "slow" sends before the
// switch and reads a 1 MiB response through a tiny receive buffer after it, "pipe" sends four
// requests back to back before the switch, "inh" (async handlers only) has its handler running
// while the switch happens.
const (
	nBusy98ka  = 16
	nThink98ka = 12
	nIdle98ka  = 16
	nSplit98ka = 8
	nSlow98ka  = 4
	nPipe98ka  = 4
	nInh98ka   = 4

	pipeDepth98ka    = 4
	inhDelayMs98ka   = 150
	slowSize98ka     = 1 << 20
	maxFailLines98ka = 25
)

// reqDeadline98ka bounds one write and one response read (a var so that the checker's own
// test can shorten it).
var reqDeadline98ka = 10 * time.Second

type plan98ka struct {
	name      string
	pair      bool
	srvPer    int // servers per handler mode of the cycle set (change) and of the no-switch set (main)
	rounds    int // rounds per such server (each forced set: one switch per round)
	upSrvPer  int // servers per handler mode of main's up-only set
	upRounds  int
	hold      time.Duration // from the switch to the after-linger checks
	boxMinute int
}

func planFor98ka(name string) (plan98ka, bool) {
	switch name {
	case "itm98valka":
		return plan98ka{name: name, srvPer: 10, rounds: 10, upSrvPer: 15, upRounds: 2, hold: 2200 * time.Millisecond, boxMinute: 22}, true
	case "itm98valkasmoke":
		return plan98ka{name: name, srvPer: 1, rounds: 4, upSrvPer: 1, upRounds: 2, hold: 2200 * time.Millisecond, boxMinute: 8}, true
	case "itm98valkapair":
		return plan98ka{name: name, pair: true, srvPer: 1, rounds: 4, upSrvPer: 1, upRounds: 2, hold: 700 * time.Millisecond, boxMinute: 8}, true
	}
	return plan98ka{}, false
}

// body98ka fills dst with bytes that are a function of the request id alone, so a response
// that belongs to another request (or a shifted or truncated one) does not compare equal.
func body98ka(dst []byte, id uint64) {
	x := id*0x9E3779B97F4A7C15 + 0x1234567
	for i := 0; i < len(dst); i += 8 {
		x += 0x9E3779B97F4A7C15
		z := x
		z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
		z = (z ^ (z >> 27)) * 0x94D049BB133111EB
		z ^= z >> 31
		for j := 0; j < 8 && i+j < len(dst); j++ {
			dst[i+j] = byte(z >> (8 * j))
		}
	}
}

// handler98ka answers GET or POST /k/<id>/<size>/<delayMs> with size bytes derived from id,
// echoing the id and, for a request with a body, the body's CRC-32.
type handler98ka struct{}

func (handler98ka) HandleStream(_ context.Context, s *stream.Stream) error {
	if s.ResponseWriter == nil {
		return nil
	}
	parts := strings.Split(strings.TrimPrefix(s.Path, "/"), "/")
	if len(parts) != 4 || parts[0] != "k" {
		return s.ResponseWriter.WriteResponse(s, 404, [][2]string{{"content-length", "0"}}, nil)
	}
	id, e1 := strconv.ParseUint(parts[1], 10, 64)
	n, e2 := strconv.Atoi(parts[2])
	d, e3 := strconv.Atoi(parts[3])
	if e1 != nil || e2 != nil || e3 != nil || n < 0 || n > 4<<20 || d < 0 || d > 2000 {
		return s.ResponseWriter.WriteResponse(s, 400, [][2]string{{"content-length", "0"}}, nil)
	}
	if d > 0 {
		time.Sleep(time.Duration(d) * time.Millisecond)
	}
	sum := crc32.ChecksumIEEE(s.GetData())
	body := make([]byte, n)
	body98ka(body, id)
	return s.ResponseWriter.WriteResponse(s, 200, [][2]string{
		{"content-type", "application/octet-stream"},
		{"content-length", strconv.Itoa(n)},
		{"x-id", strconv.FormatUint(id, 10)},
		{"x-sum", strconv.FormatUint(uint64(sum), 10)},
	}, body)
}

type asyncHandler98ka struct{ handler98ka }

func (asyncHandler98ka) RouteAsync(_, _ string) bool { return true }
func (asyncHandler98ka) HasAsyncRoutes() bool        { return true }

var (
	_ stream.Handler            = handler98ka{}
	_ stream.AsyncRouteResolver = asyncHandler98ka{}
)

// fail98ka is one failed request (or dial).
type fail98ka struct {
	cls, what string
	es, ed    int // epoch at the send and at the failure
	detail    string
	since     time.Duration // since the last switch call began
}

// server98ka is the state of one server lifetime.
type server98ka struct {
	addr  string
	epoch atomic.Int64 // 2k+1 while switch k runs, 2k+2 after it
	swT0  atomic.Int64 // UnixNano of the last switch call
	ids   atomic.Uint64
}

// conn98ka is one client connection and everything counted on it. One goroutine uses it
// at a time (its loop, or the coordinator's goroutine for this round, joined before the next).
type conn98ka struct {
	srv       *server98ka
	cls       string
	c         net.Conn
	br        *bufio.Reader
	buf, want []byte
	rcvbuf    int

	firstOK, lastOK int // epochs; firstOK -1 until a success on this connection
	spans           [][2]int

	ok       map[int]int // by window: 0 before the first switch, k+1 after switch k
	bad      map[int]int
	inflight map[int]int // by switch: requests whose send..response covers the switch call
	fails    []fail98ka
	nfail    int
	byWhat   map[string]int // every failure by "class/what", not capped like fails
	dials    int
	byWin    map[int]map[string]int // failures by window and "class/what"
}

func newConn98ka(s *server98ka, cls string) *conn98ka {
	return &conn98ka{srv: s, cls: cls, firstOK: -1, ok: map[int]int{}, bad: map[int]int{}, inflight: map[int]int{}, byWhat: map[string]int{}, byWin: map[int]map[string]int{}}
}

func window98ka(epoch int) int {
	if epoch == 0 {
		return 0
	}
	return (epoch-1)/2 + 1
}

func (k *conn98ka) ensure() bool {
	if k.c != nil {
		return true
	}
	d := net.Dialer{Timeout: 3 * time.Second}
	if k.rcvbuf > 0 {
		sz := k.rcvbuf
		d.Control = func(_, _ string, rc syscall.RawConn) error {
			return rc.Control(func(fd uintptr) { _ = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF, sz) })
		}
	}
	es := int(k.srv.epoch.Load())
	c, err := d.Dial("tcp", k.srv.addr)
	k.dials++
	if err != nil {
		k.fail("dial", es, err.Error())
		return false
	}
	k.c, k.br = c, bufio.NewReaderSize(c, 8<<10)
	k.firstOK, k.lastOK = -1, -1
	return true
}

func (k *conn98ka) endSpan() {
	if k.firstOK >= 0 {
		k.spans = append(k.spans, [2]int{k.firstOK, k.lastOK})
	}
	k.firstOK, k.lastOK = -1, -1
}

func (k *conn98ka) drop() {
	k.endSpan()
	if k.c != nil {
		_ = k.c.Close()
		k.c, k.br = nil, nil
	}
}

func (k *conn98ka) fail(what string, es int, detail string) {
	ed := int(k.srv.epoch.Load())
	k.nfail++
	k.byWhat[k.cls+"/"+what]++
	w := window98ka(ed)
	k.bad[w]++
	if k.byWin[w] == nil {
		k.byWin[w] = map[string]int{}
	}
	k.byWin[w][k.cls+"/"+what]++
	k.mark(es, ed)
	if len(k.fails) < 5 {
		var since time.Duration
		if t0 := k.srv.swT0.Load(); t0 > 0 {
			since = time.Duration(time.Now().UnixNano() - t0)
		}
		k.fails = append(k.fails, fail98ka{cls: k.cls, what: what, es: es, ed: ed, detail: detail, since: since})
	}
	k.drop()
}

// mark counts the request against every switch whose call its send..response covers.
func (k *conn98ka) mark(es, ed int) {
	for v := es; v <= ed; v++ {
		if v%2 == 1 {
			k.inflight[(v-1)/2]++
		}
	}
}

func (k *conn98ka) succeed(es int) {
	ed := int(k.srv.epoch.Load())
	k.ok[window98ka(ed)]++
	k.mark(es, ed)
	if k.firstOK < 0 {
		k.firstOK = ed
	}
	k.lastOK = ed
}

// req98ka is one request: its bytes, the id, the response size, and the CRC of its body.
type req98ka struct {
	id   uint64
	size int
	sum  uint32
	raw  []byte
	head int // offset where a split request is cut
}

func (k *conn98ka) newReq(size, delayMs, postLen int) req98ka {
	id := k.srv.ids.Add(1)
	r := req98ka{id: id, size: size}
	method := "GET"
	var body []byte
	if postLen > 0 {
		method = "POST"
		body = make([]byte, postLen)
		body98ka(body, id^0x5555)
	}
	r.sum = crc32.ChecksumIEEE(body)
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s /k/%d/%d/%d HTTP/1.1\r\nHost: x\r\nX-Pad: 0123456789012345678901234567890123456789\r\n", method, id, size, delayMs)
	if postLen > 0 {
		fmt.Fprintf(&b, "Content-Type: application/octet-stream\r\nContent-Length: %d\r\n", postLen)
	}
	b.WriteString("\r\n")
	head := b.Len()
	b.Write(body)
	r.raw = b.Bytes()
	if postLen > 0 {
		r.head = head + postLen/2 // headers and half the body
	} else {
		r.head = head / 2 // half the header block
	}
	return r
}

func (k *conn98ka) write(b []byte, es int) bool {
	if !k.ensure() {
		return false
	}
	_ = k.c.SetWriteDeadline(time.Now().Add(reqDeadline98ka))
	if _, err := k.c.Write(b); err != nil {
		k.fail("write", es, err.Error())
		return false
	}
	return true
}

func class98ka(err error, inBody bool) string {
	var ne net.Error
	switch {
	case errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	case errors.Is(err, syscall.ECONNRESET):
		return "reset"
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		if inBody {
			return "short"
		}
		return "eof"
	}
	return "other"
}

// read reads and checks one response. es is the epoch at which the request was sent.
func (k *conn98ka) read(r req98ka, es int) bool {
	if k.c == nil {
		return false // the failure was already counted
	}
	_ = k.c.SetReadDeadline(time.Now().Add(reqDeadline98ka))
	resp, err := http.ReadResponse(k.br, nil)
	if err != nil {
		k.fail(class98ka(err, false), es, err.Error())
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		k.fail("status", es, "status "+strconv.Itoa(resp.StatusCode))
		return false
	}
	if got := resp.Header.Get("x-id"); got != strconv.FormatUint(r.id, 10) {
		k.fail("badid", es, fmt.Sprintf("x-id %q want %d", got, r.id))
		return false
	}
	if resp.ContentLength != int64(r.size) {
		k.fail("badlen", es, fmt.Sprintf("content-length %d want %d", resp.ContentLength, r.size))
		return false
	}
	if got := resp.Header.Get("x-sum"); got != strconv.FormatUint(uint64(r.sum), 10) {
		k.fail("badreqbody", es, fmt.Sprintf("server saw a request body crc %s, sent %d", got, r.sum))
		return false
	}
	if cap(k.buf) < r.size+1 {
		k.buf, k.want = make([]byte, r.size+1), make([]byte, r.size)
	}
	got := k.buf[:r.size]
	n, err := io.ReadFull(resp.Body, got)
	if err != nil {
		k.fail(class98ka(err, true), es, fmt.Sprintf("body %d of %d: %v", n, r.size, err))
		return false
	}
	if m, err := resp.Body.Read(k.buf[r.size : r.size+1]); m != 0 || err != io.EOF {
		k.fail("badlen", es, fmt.Sprintf("bytes past the declared length: %d %v", m, err))
		return false
	}
	want := k.want[:r.size]
	body98ka(want, r.id)
	if !bytes.Equal(got, want) {
		i := 0
		for i < len(got) && got[i] == want[i] {
			i++
		}
		k.fail("badbody", es, fmt.Sprintf("first differing byte %d of %d", i, r.size))
		return false
	}
	k.succeed(es)
	return true
}

// roundTrip is one whole exchange.
func (k *conn98ka) roundTrip(size, delayMs, postLen int) bool {
	es := int(k.srv.epoch.Load())
	r := k.newReq(size, delayMs, postLen)
	if !k.write(r.raw, es) {
		return false
	}
	return k.read(r, es)
}

// noExtra fails the connection if the server sent bytes nobody asked for.
func (k *conn98ka) noExtra(es int) {
	if k.br != nil && k.br.Buffered() > 0 {
		k.fail("extra", es, fmt.Sprintf("%d unasked bytes after the last response", k.br.Buffered()))
	}
}

var sizes98ka = []int{64, 4 << 10, 32 << 10}

// loop runs a busy or a think connection until stop.
func (k *conn98ka) loop(stop <-chan struct{}, think bool, seed int) {
	x := uint32(seed*2654435761 + 1)
	for {
		select {
		case <-stop:
			return
		default:
		}
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		if !k.roundTrip(sizes98ka[int(x%uint32(len(sizes98ka)))], 0, 0) {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if think {
			time.Sleep(time.Duration(5+int(x%46)) * time.Millisecond)
		}
	}
}

func sleepUntil98ka(t time.Time) {
	if d := time.Until(t); d > 0 {
		time.Sleep(d)
	}
}

// par98ka runs f on every connection at once and waits.
func par98ka(cs []*conn98ka, f func(i int, k *conn98ka)) {
	var wg sync.WaitGroup
	for i, k := range cs {
		wg.Go(func() { f(i, k) })
	}
	wg.Wait()
}

// sw98ka is one round's switch record.
type sw98ka struct {
	dir            string // up, down, or post (no switch asked in the up-only set)
	forced, landed bool
	rejected       uint64
	dur            time.Duration
	oldNow, newNow int64 // connections held by the outgoing and incoming engine right after the switch call
	oldHold        int64 // and after the hold
	newHold        int64
	armed          [4]int // split, slow, pipe, inh connections that had sent before the switch call
}

func active98ka(e engine.Engine) int64 {
	if e == nil {
		return -1
	}
	return e.Metrics().ActiveConnections
}

// pair98ka is the Docker variant: two real epoll engines behind the adaptive engine.
func pair98ka(t *testing.T, h stream.Handler, async bool) (*Engine, string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	cfg := resource.Config{
		Addr:               addr,
		Protocol:           engine.HTTP1,
		AsyncHandlers:      async,
		DisableDeferAccept: true,
		Resources:          resource.Resources{Workers: 2},
		ReusePort:          true,
		Logger:             slog.New(slog.DiscardHandler),
	}.WithDefaults()
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	start := func() *epoll.Engine {
		eng, err := epoll.New(cfg, h)
		if err != nil {
			cancel()
			t.Fatalf("epoll.New: %v", err)
		}
		wg.Go(func() { _ = eng.Listen(ctx) })
		for dl := time.Now().Add(10 * time.Second); eng.Addr() == nil; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(dl) {
				cancel()
				t.Fatal("epoll engine did not bind")
			}
		}
		return eng
	}
	primary, standby := start(), start()
	if err := standby.PauseAccept(); err != nil {
		cancel()
		t.Fatalf("standby PauseAccept: %v", err)
	}
	e := newFromEngines(primary, standby, newSyntheticSampler(), cfg)
	e.ctrl.cooldown = 0
	e.FreezeSwitching()
	return e, addr, func() {
		cancel()
		wg.Wait()
	}
}

// real98ka builds the adaptive engine the way the server does, with the controller frozen so
// that only ForceSwitch switches it.
func real98ka(t *testing.T, h stream.Handler, async bool) (*Engine, string, func()) {
	t.Helper()
	if !probe.Probe().IOUringTier.Available() {
		t.Fatalf("ka98: io_uring is not available here: the real plan cannot run (the pair plan is the Docker variant)")
	}
	e, err := New(resource.Config{Addr: "127.0.0.1:0", Protocol: engine.HTTP1, AsyncHandlers: async, Logger: slog.New(slog.DiscardHandler)}, h, nil)
	if err != nil {
		t.Fatalf("adaptive.New: %v", err)
	}
	e.ctrl.cooldown = 0
	e.FreezeSwitching()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.Listen(ctx) }()
	for dl := time.Now().Add(15 * time.Second); e.Addr() == nil; time.Sleep(5 * time.Millisecond) {
		select {
		case err := <-done:
			cancel()
			t.Fatalf("adaptive Listen ended before it bound: %v", err)
		default:
		}
		if time.Now().After(dl) {
			cancel()
			t.Fatal("adaptive engine did not bind")
		}
	}
	return e, e.Addr().String(), func() {
		cancel()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Error("ka98: adaptive engine did not stop within 30s")
		}
	}
}

type tally98ka struct {
	servers, serversDone, forcedPlanned, forcedLanded int
	ok, fail, dials                                   int
	failBy                                            map[string]int
}

// runServer98ka is one server lifetime of one set: set is cycle, none or up.
func runServer98ka(t *testing.T, p plan98ka, set, mode string, idx int, tot *tally98ka) {
	t.Helper()
	async := mode == "async"
	var h stream.Handler = handler98ka{}
	if async {
		h = asyncHandler98ka{}
	}
	var e *Engine
	var addr string
	var stopEngine func()
	if p.pair {
		e, addr, stopEngine = pair98ka(t, h, async)
	} else {
		e, addr, stopEngine = real98ka(t, h, async)
		if got := e.ActiveEngine().Type(); got != engine.Epoll {
			stopEngine()
			t.Fatalf("ka98: the engine started on %v, want epoll", got)
		}
	}
	defer stopEngine()
	rounds := p.rounds
	if set == "up" {
		rounds = p.upRounds
	}
	srv := &server98ka{addr: addr}
	mk := func(cls string, n int) []*conn98ka {
		cs := make([]*conn98ka, n)
		for i := range cs {
			cs[i] = newConn98ka(srv, cls)
		}
		return cs
	}
	busy, think, idle := mk("busy", nBusy98ka), mk("think", nThink98ka), mk("idle", nIdle98ka)
	split, slow, pipe := mk("split", nSplit98ka), mk("slow", nSlow98ka), mk("pipe", nPipe98ka)
	var inh []*conn98ka
	if async {
		inh = mk("inh", nInh98ka)
	}
	for _, k := range slow {
		k.rcvbuf = 8 << 10
	}
	all := append(append(append(append(append(append(append([]*conn98ka{}, busy...), think...), idle...), split...), slow...), pipe...), inh...)
	defer func() {
		for _, k := range all {
			k.drop()
		}
	}()

	// Every connection completes one exchange before anything is measured.
	par98ka(all, func(_ int, k *conn98ka) { k.roundTrip(4<<10, 0, 0) })

	stop := make(chan struct{})
	var loops sync.WaitGroup
	for i, k := range busy {
		loops.Go(func() { k.loop(stop, false, i+1) })
	}
	for i, k := range think {
		loops.Go(func() { k.loop(stop, true, i+101) })
	}
	time.Sleep(300 * time.Millisecond)

	var sws []sw98ka
	for r := range rounds {
		rec := sw98ka{dir: "up", oldNow: -1, newNow: -1, oldHold: -1, newHold: -1}
		if r%2 == 1 {
			rec.dir = "down"
		}
		rec.forced = set == "cycle" || (set == "up" && r == 0)
		if set == "up" && r > 0 {
			rec.dir = "post"
		}

		// Arm: put requests in flight.
		splitReq := make([]req98ka, len(split))
		splitES := make([]int, len(split))
		splitOK := make([]bool, len(split))
		par98ka(split, func(i int, k *conn98ka) {
			splitES[i] = int(srv.epoch.Load())
			post := 0
			if i%2 == 1 {
				post = 8 << 10
			}
			if !k.ensure() {
				return
			}
			splitReq[i] = k.newReq(4<<10, 0, post)
			splitOK[i] = k.write(splitReq[i].raw[:splitReq[i].head], splitES[i])
		})
		slowReq := make([]req98ka, len(slow))
		slowES := make([]int, len(slow))
		slowOK := make([]bool, len(slow))
		par98ka(slow, func(i int, k *conn98ka) {
			slowES[i] = int(srv.epoch.Load())
			if !k.ensure() {
				return
			}
			slowReq[i] = k.newReq(slowSize98ka, 0, 0)
			slowOK[i] = k.write(slowReq[i].raw, slowES[i])
		})
		pipeReq := make([][]req98ka, len(pipe))
		pipeES := make([]int, len(pipe))
		pipeOK := make([]bool, len(pipe))
		par98ka(pipe, func(i int, k *conn98ka) {
			pipeES[i] = int(srv.epoch.Load())
			if !k.ensure() {
				return
			}
			var all []byte
			for range pipeDepth98ka {
				q := k.newReq(4<<10, 0, 0)
				pipeReq[i] = append(pipeReq[i], q)
				all = append(all, q.raw...)
			}
			pipeOK[i] = k.write(all, pipeES[i])
		})
		inhReq := make([]req98ka, len(inh))
		inhES := make([]int, len(inh))
		inhOK := make([]bool, len(inh))
		par98ka(inh, func(i int, k *conn98ka) {
			inhES[i] = int(srv.epoch.Load())
			if !k.ensure() {
				return
			}
			inhReq[i] = k.newReq(4<<10, inhDelayMs98ka, 0)
			inhOK[i] = k.write(inhReq[i].raw, inhES[i])
		})
		for i, set := range [][]bool{splitOK, slowOK, pipeOK, inhOK} {
			for _, v := range set {
				if v {
					rec.armed[i]++
				}
			}
		}
		time.Sleep(30 * time.Millisecond)

		// Switch (or not).
		before := e.ActiveEngine()
		if rec.forced && !p.pair {
			// The direction is what this switch does, not the round's parity: a refused
			// switch leaves the engine where it was.
			rec.dir = "up"
			if before.Type() == engine.IOUring {
				rec.dir = "down"
			}
		}
		sw0, rej0 := e.Metrics().AdaptiveSwitches, e.SwitchRejectedCount()
		t0 := time.Now()
		srv.swT0.Store(t0.UnixNano())
		srv.epoch.Add(1)
		if rec.forced {
			e.ForceSwitch()
		}
		srv.epoch.Add(1)
		rec.dur = time.Since(t0)
		after := e.ActiveEngine()
		rec.rejected = e.SwitchRejectedCount() - rej0
		if rec.forced {
			rec.landed = after != before && e.Metrics().AdaptiveSwitches == sw0+1
			if rec.landed && !p.pair {
				rec.landed = after.Type() != before.Type()
			}
			tot.forcedPlanned++
			if rec.landed {
				tot.forcedLanded++
			}
			rec.oldNow, rec.newNow = active98ka(before), active98ka(after)
		} else {
			rec.oldNow = active98ka(before)
		}
		swDone := time.Now()

		// Release, and the first half of the idle connections.
		var rel sync.WaitGroup
		rel.Go(func() {
			par98ka(split, func(i int, k *conn98ka) {
				if splitOK[i] && k.write(splitReq[i].raw[splitReq[i].head:], splitES[i]) {
					k.read(splitReq[i], splitES[i])
				}
			})
		})
		rel.Go(func() {
			par98ka(pipe, func(i int, k *conn98ka) {
				if !pipeOK[i] {
					return
				}
				for _, q := range pipeReq[i] {
					if !k.read(q, pipeES[i]) {
						return
					}
				}
				k.noExtra(pipeES[i])
			})
		})
		rel.Go(func() {
			time.Sleep(200 * time.Millisecond)
			par98ka(slow, func(i int, k *conn98ka) {
				if slowOK[i] {
					k.read(slowReq[i], slowES[i])
				}
			})
		})
		rel.Go(func() {
			par98ka(inh, func(i int, k *conn98ka) {
				if inhOK[i] {
					k.read(inhReq[i], inhES[i])
				}
			})
		})
		rel.Go(func() {
			time.Sleep(20 * time.Millisecond)
			par98ka(idle[:len(idle)/2], func(_ int, k *conn98ka) { k.roundTrip(16<<10, 0, 0) })
		})
		rel.Wait()
		sleepUntil98ka(swDone.Add(p.hold))
		rec.oldHold = active98ka(before)
		if after != before {
			rec.newHold = active98ka(after)
		}
		// The second half of the idle connections: silent since before the switch.
		par98ka(idle[len(idle)/2:], func(_ int, k *conn98ka) { k.roundTrip(16<<10, 0, 0) })
		time.Sleep(100 * time.Millisecond)
		sws = append(sws, rec)
	}
	close(stop)
	loops.Wait()
	// Every connection answers once more (the split/pipe conns have had their last round).
	par98ka(all, func(_ int, k *conn98ka) {
		es := int(srv.epoch.Load())
		if k.roundTrip(4<<10, 0, 0) {
			k.noExtra(es)
		}
	})
	for _, k := range all {
		k.endSpan()
	}

	okBy, badBy, inflight := map[int]int{}, map[int]int{}, map[int]int{}
	crossing := make([]int, rounds)
	nfail, nok, dials := 0, 0, 0
	byClass := map[string]int{}
	winClass := map[int]map[string]int{}
	var fails []fail98ka
	for _, k := range all {
		for w, n := range k.ok {
			okBy[w] += n
			nok += n
		}
		for w, n := range k.bad {
			badBy[w] += n
		}
		for s, n := range k.inflight {
			inflight[s] += n
		}
		nfail += k.nfail
		dials += k.dials
		fails = append(fails, k.fails...)
		for w, m := range k.byWin {
			if winClass[w] == nil {
				winClass[w] = map[string]int{}
			}
			for c, n := range m {
				winClass[w][c] += n
			}
		}
		for c, n := range k.byWhat {
			byClass[c] += n
			tot.failBy[c] += n
		}
		for _, sp := range k.spans {
			for s := range rounds {
				if sp[0] <= 2*s && sp[1] >= 2*s+2 {
					crossing[s]++
				}
			}
		}
	}
	tot.ok += nok
	tot.fail += nfail
	tot.dials += dials
	tot.serversDone++
	for i, rec := range sws {
		fmt.Printf("ka98 SW set=%s mode=%s srv=%d k=%d dir=%s forced=%d landed=%d rejected=%d switch_us=%d conns_old=%d conns_new=%d conns_old_hold=%d conns_new_hold=%d reqs_ok=%d reqs_failed=%d inflight=%d crossing_conns=%d armed_split=%d armed_slow=%d armed_pipe=%d armed_inh=%d fail_classes=%s\n",
			set, mode, idx, i, rec.dir, b98ka(rec.forced), b98ka(rec.landed), rec.rejected, rec.dur.Microseconds(),
			rec.oldNow, rec.newNow, rec.oldHold, rec.newHold, okBy[i+1], badBy[i+1], inflight[i], crossing[i],
			rec.armed[0], rec.armed[1], rec.armed[2], rec.armed[3], classes98ka(winClass[i+1]))
	}
	for i, f := range fails {
		if i >= maxFailLines98ka {
			fmt.Printf("ka98 NOTE set=%s mode=%s srv=%d: %d more failure lines not printed\n", set, mode, idx, len(fails)-i)
			break
		}
		k := -1
		dir := "pre"
		if f.ed > 0 {
			k = (f.ed - 1) / 2
			if k < len(sws) {
				dir = sws[k].dir
			}
		}
		fmt.Printf("ka98 FAIL set=%s mode=%s srv=%d k=%d dir=%s conn=%s what=%s since_switch_us=%d detail=%q\n",
			set, mode, idx, k, dir, f.cls, f.what, f.since.Microseconds(), f.detail)
	}
	classes := classes98ka(byClass)
	fmt.Printf("ka98 SRV set=%s mode=%s srv=%d rounds=%d conns=%d workers=%d reqs_pre=%d reqs_pre_failed=%d reqs_ok=%d reqs_failed=%d dials=%d pre_fail_classes=%s fail_classes=%s\n",
		set, mode, idx, rounds, len(all), e.ActiveEngine().Metrics().Workers, okBy[0], badBy[0], nok, nfail, dials, classes98ka(winClass[0]), classes)
}

func b98ka(b bool) int {
	if b {
		return 1
	}
	return 0
}

// classes98ka lists a class count map as "class/what:n,..." in order, or none.
func classes98ka(m map[string]int) string {
	by := make([]string, 0, len(m))
	for k, n := range m {
		by = append(by, fmt.Sprintf("%s:%d", k, n))
	}
	slices.Sort(by)
	if len(by) == 0 {
		return "none"
	}
	return strings.Join(by, ",")
}

func clean98ka(s string) string {
	if s == "" {
		return "na"
	}
	return strings.ReplaceAll(s, " ", "_")
}

func readProc98ka(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "na"
	}
	return clean98ka(strings.TrimSpace(string(b)))
}

// TestKeepAliveAcrossSwitch98 is the lane. It fails when any request fails or any forced
// switch does not land; the reader judges the change against main from the lines.
func TestKeepAliveAcrossSwitch98(t *testing.T) {
	name := os.Getenv("CELERIS_SWLOSS_PLAN")
	p, ok := planFor98ka(name)
	if !ok {
		t.Skipf("ka98: CELERIS_SWLOSS_PLAN %q is not a plan of this lane", name)
	}
	cas := os.Getenv("STRESS_CASE")
	var role string
	switch {
	case strings.HasPrefix(cas, "CHG"):
		role = "change"
	case strings.HasPrefix(cas, "MAIN"):
		role = "main"
	default:
		t.Fatalf("ka98: STRESS_CASE %q: want MAIN* or CHG*", cas)
	}

	// Facts that prove which code this binary carries.
	probeEngine := func() (hasResume bool, loadDown bool) {
		var e *Engine
		var stopE func()
		if p.pair {
			e, _, stopE = pair98ka(t, handler98ka{}, false)
		} else {
			e, _, stopE = real98ka(t, handler98ka{}, false)
		}
		defer stopE()
		var anyE any = e
		_, hasResume = anyE.(interface{ ResumeAborts() uint64 })
		return hasResume, e.ctrl.loadDownRevert
	}
	hasResume, loadDown := probeEngine()
	if (role == "change") != hasResume {
		t.Fatalf("ka98: role %s but the code under test has the resume API = %v", role, hasResume)
	}
	fmt.Printf("ka98 ENV plan=%s variant=%s role=%s case=%s arm_sha=%s blk=%s arch=%s kernel=%s gomaxprocs=%d numcpu=%d has_resume_api=%d load_down_revert=%d linger_ms=%d tcp_migrate_req=%s servers_per_mode=%d rounds=%d up_servers_per_mode=%d up_rounds=%d hold_ms=%d box_min=%d conns_busy=%d conns_think=%d conns_idle=%d conns_split=%d conns_slow=%d conns_pipe=%d conns_inh=%d\n",
		p.name, map[bool]string{true: "pair", false: "real"}[p.pair], role, clean98ka(cas), clean98ka(os.Getenv("STRESS_CELERIS_SHA")), clean98ka(os.Getenv("STRESS_SHARD")),
		runtime.GOARCH, readProc98ka("/proc/sys/kernel/osrelease"), runtime.GOMAXPROCS(0), runtime.NumCPU(), b98ka(hasResume), b98ka(loadDown),
		deferlinger.Linger().Milliseconds(), readProc98ka("/proc/sys/net/ipv4/tcp_migrate_req"),
		p.srvPer, p.rounds, p.upSrvPer, p.upRounds, p.hold.Milliseconds(), p.boxMinute,
		nBusy98ka, nThink98ka, nIdle98ka, nSplit98ka, nSlow98ka, nPipe98ka, nInh98ka)

	type job struct {
		set, mode string
		idx       int
	}
	var jobs []job
	most := p.srvPer
	if role == "main" && p.upSrvPer > most {
		most = p.upSrvPer
	}
	for i := range most {
		for _, mode := range []string{"sync", "async"} {
			if i < p.srvPer {
				set := "none"
				if role == "change" {
					set = "cycle"
				}
				jobs = append(jobs, job{set, mode, i})
			}
			if role == "main" && i < p.upSrvPer {
				jobs = append(jobs, job{"up", mode, i})
			}
		}
	}

	tot := &tally98ka{servers: len(jobs), failBy: map[string]int{}}
	start := time.Now()
	boxed := false
	for _, j := range jobs {
		if time.Since(start) > time.Duration(p.boxMinute)*time.Minute {
			boxed = true
			break
		}
		runServer98ka(t, p, j.set, j.mode, j.idx, tot)
		if t.Failed() {
			break // a premise failed inside the server (Fatal does not return here)
		}
	}
	classes := classes98ka(tot.failBy)
	fmt.Printf("ka98 SUMMARY role=%s servers_planned=%d servers_done=%d forced_planned=%d forced_landed=%d reqs_ok=%d reqs_failed=%d dials=%d boxed=%d elapsed_s=%d fail_classes=%s\n",
		role, tot.servers, tot.serversDone, tot.forcedPlanned, tot.forcedLanded, tot.ok, tot.fail, tot.dials, b98ka(boxed), int(time.Since(start).Seconds()), classes)
	if tot.fail > 0 {
		t.Errorf("ka98: %d request(s) failed: %s", tot.fail, classes)
	}
	if tot.forcedLanded != tot.forcedPlanned {
		t.Errorf("ka98: %d of %d forced switches did not land", tot.forcedPlanned-tot.forcedLanded, tot.forcedPlanned)
	}
	if boxed || tot.serversDone != tot.servers {
		t.Errorf("ka98: %d of %d servers ran (boxed %v)", tot.serversDone, tot.servers, boxed)
	}
}

// TestKeepAliveChecker98 proves the client check of the lane: each way a response can be wrong
// is counted under its own class, and a correct one is not. It uses a plain listener, so it
// needs neither engine. The queue does not run it.
func TestKeepAliveChecker98(t *testing.T) {
	const size = 1000
	good := func(id uint64) []byte {
		b := make([]byte, size)
		body98ka(b, id)
		return b
	}
	head := func(status string, id uint64, cl int) string {
		return fmt.Sprintf("HTTP/1.1 %s\r\nContent-Length: %d\r\nX-Id: %d\r\nX-Sum: %d\r\n\r\n", status, cl, id, crc32.ChecksumIEEE(nil))
	}
	cases := []struct {
		name, want string
		send       func(c *net.TCPConn, id uint64)
	}{
		{"correct", "", func(c *net.TCPConn, id uint64) {
			_, _ = c.Write(append([]byte(head("200 OK", id, size)), good(id)...))
			time.Sleep(time.Second)
		}},
		{"short body then close", "short", func(c *net.TCPConn, id uint64) {
			_, _ = c.Write(append([]byte(head("200 OK", id, size)), good(id)[:size-7]...))
		}},
		{"short body left open", "timeout", func(c *net.TCPConn, id uint64) {
			_, _ = c.Write(append([]byte(head("200 OK", id, size)), good(id)[:size-7]...))
			time.Sleep(3 * time.Second)
		}},
		{"one wrong byte", "badbody", func(c *net.TCPConn, id uint64) {
			b := good(id)
			b[501] ^= 1
			_, _ = c.Write(append([]byte(head("200 OK", id, size)), b...))
			time.Sleep(time.Second)
		}},
		{"another request's id", "badid", func(c *net.TCPConn, id uint64) {
			_, _ = c.Write(append([]byte(head("200 OK", id+1, size)), good(id+1)...))
			time.Sleep(time.Second)
		}},
		{"wrong declared length", "badlen", func(c *net.TCPConn, id uint64) {
			_, _ = c.Write(append([]byte(head("200 OK", id, size-1)), good(id)[:size-1]...))
			time.Sleep(time.Second)
		}},
		{"status 500", "status", func(c *net.TCPConn, id uint64) {
			_, _ = c.Write([]byte(head("500 Internal Server Error", id, 0)))
			time.Sleep(time.Second)
		}},
		{"closed with no response", "eof", func(*net.TCPConn, uint64) {}},
		{"reset with no response", "reset", func(c *net.TCPConn, _ uint64) { _ = c.SetLinger(0) }},
		{"no response", "timeout", func(*net.TCPConn, uint64) { time.Sleep(3 * time.Second) }},
	}
	old := reqDeadline98ka
	reqDeadline98ka = 500 * time.Millisecond
	defer func() { reqDeadline98ka = old }()
	for _, tc := range cases {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen: %v", err)
		}
		var wg sync.WaitGroup
		wg.Go(func() {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer func() { _ = c.Close() }()
			br := bufio.NewReader(c)
			for {
				line, err := br.ReadString('\n')
				if err != nil {
					return
				}
				if line == "\r\n" {
					break
				}
			}
			tc.send(c.(*net.TCPConn), 1)
		})
		srv := &server98ka{addr: ln.Addr().String()}
		k := newConn98ka(srv, "unit")
		ok := k.ensure() && func() bool {
			r := k.newReq(size, 0, 0)
			return k.write(r.raw, 0) && k.read(r, 0)
		}()
		k.drop()
		wg.Wait()
		_ = ln.Close()
		got := classes98ka(k.byWhat)
		want := "none"
		if tc.want != "" {
			want = "unit/" + tc.want + ":1"
		}
		if got != want || ok != (tc.want == "") {
			t.Errorf("%s: counted %q ok=%v, want %q", tc.name, got, ok, want)
			continue
		}
		t.Logf("%s: counted %s", tc.name, got)
	}
}
