//go:build linux

package adaptive

// DIAG98 ADAPTATION (21 Dec 2026) of l_switchloss_linux_test-v3.go (sha256 975fe930...), the accept-side diagnostic lane: the plan
// "diag98" (dial client only, async handler, capweight on and off arms), the capweight knob (resource.Config.DisableCapacityWeighting,
// the field the adaptive engine itself sets for a caller's ReusePort), the dial failure kinds, the host's TCP counters around a cycle
// and the ENV facts. Every cycle-line field of the original stays, in its order; the new fields are at the END of the line. Every
// difference is in the diff file of the lane.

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
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/goceleris/celeris/internal/capweight"
	"github.com/goceleris/celeris/internal/deferlinger"
	"github.com/goceleris/celeris/internal/engine"
	"github.com/goceleris/celeris/internal/platform"
	"github.com/goceleris/celeris/internal/probe"
	"github.com/goceleris/celeris/internal/protocol/h2/stream"
	"github.com/goceleris/celeris/internal/resource"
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
	cw         []string      // CELERIS_SWLOSS_CW: the capweight arms, "on" and/or "off" ("na": the engine's own default, no knob; the default)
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
	// diag98 (the accept-side diagnostic lane): forward, reverse and no-switch control, the dial client only, the async handler only,
	// capweight on and off arms; 150 cycles per switch set and 60 per control set: 4 x 150 + 2 x 60 = 720 cycles (about 58 minutes),
	// the box stops new blocks after 70 minutes (the planned run is 58 minutes, the job with its build stays under 80).
	"diag98": {{"CELERIS_SWLOSS_DIRS", "fwd,rev,none"}, {"CELERIS_SWLOSS_CLIENTS", "dial"}, {"CELERIS_SWLOSS_HANDLERS", "async"}, {"CELERIS_SWLOSS_CW", "on,off"},
		{"CELERIS_SWLOSS_CYCLES", "150"}, {"CELERIS_SWLOSS_OFF_CYCLES", "0"}, {"CELERIS_SWLOSS_CTL_CYCLES", "60"}, {"CELERIS_SWLOSS_BOX_MIN", "70"}},
	// diag98smoke: the same sets, 5 cycles each (30 cycles, about 2.5 minutes), to prove on the host that the switches land, the arms are
	// what they say and the new fields print.
	"diag98smoke": {{"CELERIS_SWLOSS_DIRS", "fwd,rev,none"}, {"CELERIS_SWLOSS_CLIENTS", "dial"}, {"CELERIS_SWLOSS_HANDLERS", "async"}, {"CELERIS_SWLOSS_CW", "on,off"},
		{"CELERIS_SWLOSS_CYCLES", "5"}, {"CELERIS_SWLOSS_OFF_CYCLES", "0"}, {"CELERIS_SWLOSS_CTL_CYCLES", "5"}},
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
		linger:     deferlinger.Linger() + time.Duration(swlEnvInt("CELERIS_SWLOSS_LINGER_EXTRA_MS", 800))*time.Millisecond,
		cw:         swlEnvList("CELERIS_SWLOSS_CW", "na"),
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
	cw      string // the capweight arm: on, off, na (no knob)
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
	kmu                       sync.Mutex
	kinds                     map[string]int64 // dial failures by kind (swlKindOf)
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
			t.swlDialFail("connect", err, 0)
			time.Sleep(pause)
			continue
		}
		_ = c.SetWriteDeadline(time.Now().Add(strand))
		if _, werr := c.Write([]byte("GET " + path + " HTTP/1.1\r\nHost: x\r\n\r\n")); werr != nil {
			t.swlDialFail("write", werr, 0)
			_ = c.Close()
			time.Sleep(pause)
			continue
		}
		got := 0
		body, rerr := swlRead(c, bufio.NewReaderSize(c, 1024), time.Now().Add(strand), &got)
		_ = c.Close()
		switch {
		case rerr != nil:
			t.swlDialFail("read", rerr, got)
		case body != path:
			t.dialMismatch.Add(1)
			t.swlKind("mismatch")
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

// swlDialFail files a failed dial under the original counters (swlDialErr, unchanged) and under its KIND (swlKindOf).
func (t *swlTally) swlDialFail(phase string, err error, got int) {
	t.swlDialErr(err)
	t.swlKind(swlKindOf(phase, err, got))
}

func (t *swlTally) swlKind(k string) {
	t.kmu.Lock()
	if t.kinds == nil {
		t.kinds = map[string]int64{}
	}
	t.kinds[k]++
	t.kmu.Unlock()
}

// swlKindsText is the cycle line's dial_kinds value: kind:count pairs by name, "none" when no dial failed.
func (t *swlTally) swlKindsText() string {
	t.kmu.Lock()
	defer t.kmu.Unlock()
	if len(t.kinds) == 0 {
		return "none"
	}
	names := make([]string, 0, len(t.kinds))
	for k := range t.kinds {
		names = append(names, k)
	}
	sort.Strings(names)
	parts := make([]string, len(names))
	for i, k := range names {
		parts[i] = k + ":" + strconv.FormatInt(t.kinds[k], 10)
	}
	return strings.Join(parts, ",")
}

// swlShort turns an error text into at most 24 characters of [a-z0-9_] for the "other:" kind.
func swlShort(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "_") {
				b.WriteByte('_')
			}
		}
		if b.Len() >= 24 {
			break
		}
	}
	out := strings.TrimRight(b.String(), "_")
	if out == "" {
		return "unknown"
	}
	if len(out) > 24 {
		out = out[:24]
	}
	return out
}

// swlKindOf names what a failed dial was, by the phase it failed in (connect, write, read) and the error:
// connect_rst, connect_refused, connect_timeout, write_rst, read_rst, read_eof (EOF before any response byte),
// read_timeout, else other:<errno name or short text>.
func swlKindOf(phase string, err error, got int) string {
	var ne net.Error
	timeout := errors.As(err, &ne) && ne.Timeout()
	switch phase {
	case "connect":
		switch {
		case errors.Is(err, syscall.ECONNREFUSED):
			return "connect_refused"
		case timeout:
			return "connect_timeout"
		case errors.Is(err, syscall.ECONNRESET):
			return "connect_rst"
		}
	case "write":
		switch {
		case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
			return "write_rst"
		case timeout:
			return "other:write_timeout"
		}
	case "read":
		switch {
		case timeout:
			return "read_timeout"
		case errors.Is(err, syscall.ECONNRESET):
			return "read_rst"
		case errors.Is(err, io.EOF) && got == 0:
			return "read_eof"
		case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
			return "other:eof_partial"
		}
	}
	var en syscall.Errno
	if errors.As(err, &en) {
		if n := unix.ErrnoName(en); n != "" {
			return "other:" + swlShort(phase+"_"+n)
		}
	}
	return "other:" + swlShort(phase+"_"+err.Error())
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
	e.slotsMu.Lock()
	defer e.slotsMu.Unlock()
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
	return swlLedger{
		adopted: m.TransplantAdopted, detached: m.TransplantDetached,
		staleXplant: m.StaleRecvDataTransplanted, staleClosed: m.StaleRecvDataClosed, staleUnattr: m.StaleRecvDataUnattributed,
		inflight: m.TransplantHandoffInFlight, reaps: m.TransplantReaps, reapMiss: m.TransplantReapMisses, held: m.TransplantHeld,
		rescued: m.TransplantHoldRescued, doubleClaim: m.TransplantDoubleClaim, stranded: m.TransplantStranded,
		slotOcc: m.TransplantAdoptSlotOccupied, refused: m.TransplantHandoffRefused, drainStopped: m.TransplantDrainStopped,
		adoptRefused: m.TransplantAdoptRefused, errs: m.ErrorCount, promoted: m.AsyncPromotedConns, switches: m.AdaptiveSwitches,
	}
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

// swlListen starts the engine's Listen and waits for the bound address. It never fails the test.
func swlListen(e *Engine) (addr string, stop func(), err error) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	ended := make(chan struct{})
	go func() { done <- e.Listen(ctx); close(ended) }()
	a, _, berr := awaitBind890(e.Addr, ended, bindLimit890)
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
	cw                    string // the arm: on, off, na
	capObs                string // what the capweight model showed: on, off, absent, unexpected_on, unexpected_absent
	cwPre, cwPost         int    // members of the capweight group of the cycle's address before the switch / after the post phase (0: not registered)
	loopsPre, loopsPost   int    // Workers of the active sub-engine's own metrics before the switch / after the post phase: the loops it started
	knet                  string // the host's TCP counter deltas over the cycle (swlKnetText)
}

// swlRunCycle runs one cycle of v and returns what it saw. It does not touch t's pass/fail state.
func swlRunCycle(t *testing.T, p swlParams, v swlVariant, n int, spinOff bool) swlResult {
	t0 := time.Now()
	res := swlResult{status: "OK", n: n, tally: &swlTally{}, activeAfter: "na", capObs: "na", knet: "na"}
	wc := &swlWarnCounter{}
	cfg := resource.Config{
		Addr: "127.0.0.1:0", Protocol: engine.HTTP1, AsyncHandlers: v.handler == "async",
		Logger: slog.New(slog.NewTextHandler(wc, &slog.HandlerOptions{Level: slog.LevelWarn})),
	}
	// The capweight knob: the arm "off" is resource.Config.DisableCapacityWeighting, the field the adaptive engine sets itself
	// for a caller's ReusePort. New copies it to both sub-engines' configs, whose Listen passes CapacityWeighted() (false then)
	// to capweight.Register, which returns nil: no group, so capweight.Listen and capweight.Leave are one atomic load. The arm
	// "on" and "na" leave the field false: the engine's own default (weighted on a host whose loops' CPUs differ in capacity).
	cfg.DisableCapacityWeighting = v.cw == "off"
	res.cw = v.cw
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

	// The host's TCP counters, read just before the clients start (after the rev pre-step and its linger) and again after the post
	// phase: the deltas are the host's own (the clients are loopback), noise from other processes included; the control cycles show it.
	k0 := swlReadKnet()
	var registeredPre bool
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
	registeredPre, res.cwPre = swlCapGroup(e, addr)
	res.loopsPre = swlWorkers(e)
	res.capObs = swlCapStatus(v.cw, registeredPre, swlHostDiffer())

	if switching {
		want := engine.IOUring
		res.wantSwitchedTo = "io_uring"
		if v.dir == "rev" {
			want = engine.Epoll
			res.wantSwitchedTo = "epoll"
		}
		var spinStop chan struct{}
		var spinWG sync.WaitGroup
		if spinOff {
			// No test-only switch skips applyTransplant, so the drain is suppressed from the window the
			// switch opens (switchWindowHook runs on the switching goroutine just before applyTransplant): a
			// goroutine clears the leaving engine's drain over and over until the switch has returned. A
			// request handled between StartTransplant's store and the next clear can still move one
			// connection; the line's migrated count says how many did.
			spinStop = make(chan struct{})
			switchWindowHook = func(_, newStandby engine.Engine) {
				if s, ok := newStandby.(interface{ StopTransplant() }); ok {
					spinWG.Add(1)
					go func() {
						defer spinWG.Done()
						for {
							s.StopTransplant()
							select {
							case <-spinStop:
								return
							default:
								runtime.Gosched()
							}
						}
					}()
				}
			}
		}
		ts := time.Now()
		e.ForceSwitch()
		res.msSwitch = time.Since(ts).Milliseconds()
		if spinOff {
			close(spinStop)
			spinWG.Wait()
			switchWindowHook = nil
		}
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
	_, res.cwPost = swlCapGroup(e, addr)
	res.loopsPost = swlWorkers(e)
	if k1 := swlReadKnet(); k0 != nil && k1 != nil {
		res.knet = swlKnetText(k0, k1)
	} else {
		res.knet = "na"
	}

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
		"engine_errs=%d promoted=%d warns=%d warn_first=%s elapsed_ms=%d "+
		"cw=%s capweight=%s cw_members_pre=%d cw_members_post=%d loops_pre=%d loops_post=%d dial_kinds=%s knet=%s",
		v.dir, v.handler, v.client, depth, r.n, k, r.migrated, ty.sent.Load(), ty.ok.Load(), ty.stranded.Load(), ty.eof.Load()+ty.rst.Load(), ty.timeoutPartial.Load(),
		ty.dialfail(), r.msSwitch,
		v.tp, r.status, ty.eof.Load(), ty.rst.Load(), ty.mismatch.Load(), ty.lostreq.Load(), ty.initfail.Load(), ty.dials.Load(), ty.dialRefused.Load(), ty.dialReset.Load(), ty.dialTimeout.Load(), ty.dialMismatch.Load(),
		r.placedPre, r.placedPost, r.srcLeft, r.dstConns, strings.ReplaceAll(r.activeAfter, " ", "_"), r.switchesSeen, r.led.detached, r.led.staleXplant, r.led.staleClosed, r.led.staleUnattr,
		r.led.inflight, r.led.reaps, r.led.reapMiss, r.led.held, r.led.rescued, r.led.doubleClaim, r.led.stranded, r.led.slotOcc, r.led.refused, r.led.drainStopped, r.led.adoptRefused,
		r.led.errs, r.led.promoted, r.warns, warn, r.elapsedMs,
		r.cw, r.capObs, r.cwPre, r.cwPost, r.loopsPre, r.loopsPost, ty.swlKindsText(), r.knet)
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
				for _, cw := range p.cw {
					switch d {
					case "none":
						v := swlVariant{dir: d, handler: hd, client: cl, tp: "na", cw: cw}
						if p.ctlCycles > 0 {
							vs = append(vs, v)
							plan[v] = p.ctlCycles
						}
					default:
						v := swlVariant{dir: d, handler: hd, client: cl, tp: "on", cw: cw}
						if p.cycles > 0 {
							vs = append(vs, v)
							plan[v] = p.cycles
						}
						if p.offCycles > 0 && has(p.offClients, cl) {
							o := swlVariant{dir: d, handler: hd, client: cl, tp: "off", cw: cw}
							vs = append(vs, o)
							plan[o] = p.offCycles
						}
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
	t.Logf("swloss ENV plan=%s arch=%s kernel=%s io_uring_tier=%v io_uring_viable=%v gomaxprocs=%d numcpu=%d cycles=%d off_cycles=%d ctl_cycles=%d force=%v dirs=%s handlers=%s clients=%s off_clients=%s ns=%v depth=%d think_us=%d pre_ms=%d post_ms=%d strand_ms=%d dialers=%d dial_pause_ms=%d block=%d box_min=%d linger_ms=%d memlock_cur=%d sets=%d cycles_planned=%d go=%s "+
		"tcp_migrate_req=%s cap=%s loops_plan=%d host_differ=%v cw_arms=%s knet_names=%s",
		planName, runtime.GOARCH, strings.TrimSpace(swlReadFile("/proc/sys/kernel/osrelease")), prof.IOUringTier, ioViable, runtime.GOMAXPROCS(0), runtime.NumCPU(),
		p.cycles, p.offCycles, p.ctlCycles, p.force, strings.Join(p.dirs, ","), strings.Join(p.handlers, ","), strings.Join(p.clients, ","), strings.Join(p.offClients, ","),
		p.ns, p.depth, p.think.Microseconds(), p.pre.Milliseconds(), p.post.Milliseconds(), p.strand.Milliseconds(), p.dialers, p.dialPause.Milliseconds(), p.block, int(p.box.Minutes()),
		p.linger.Milliseconds(), ru.Cur, len(vs), total, runtime.Version(),
		swlTCPMigrateReq(), swlCapName(swlHostPlan().Capacity), len(swlHostPlan().CPUs), swlHostDiffer(), strings.Join(p.cw, ","), strings.Join(swlKnetPresent(), ","))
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

// swlHostPlan is the CPU plan an engine of this process would get with the default worker count (the engines call
// platform.PlanWorkerCPUsFor with the address as well; the rx-port rule it adds never raises the loop count and the loopback address
// has no NIC vectors). Its length is the loop count; its Capacity says whether capweight can register (CapacityDiffer).
var swlHostPlanOnce = sync.OnceValue(func() platform.CPUPlan {
	workers := resource.Config{Protocol: engine.HTTP1}.WithDefaults().Resources.Resolve().Workers
	return platform.PlanWorkerCPUsFor(workers, false, "")
})

func swlHostPlan() platform.CPUPlan { return swlHostPlanOnce() }

// swlHostDiffer reports whether capweight registers on this host: loops on CPUs of different capacity (capweight.Register's own test).
func swlHostDiffer() bool {
	pl := swlHostPlan()
	return pl.Capacity == platform.CapacityDiffer && len(pl.CPUs) >= 2 && len(pl.CPUs) <= capweight.MaxMembers
}

func swlCapName(c platform.CapacityState) string {
	switch c {
	case platform.CapacityAlike:
		return "alike"
	case platform.CapacityAbsent:
		return "absent"
	case platform.CapacityPartial:
		return "partial"
	case platform.CapacityDiffer:
		return "differ"
	}
	return "notasked"
}

// swlWorkers is the number of loops the active sub-engine reports it started (EngineMetrics.Workers: epoll counts its loops,
// io_uring its workers; io_uring can start fewer than the plan when the memlock limit cuts the plan).
func swlWorkers(e *Engine) int {
	if a := e.ActiveEngine(); a != nil {
		return a.Metrics().Workers
	}
	return 0
}

// swlCapGroup reads the capweight model of the cycle's address (the key the engines register under is the adaptive engine's
// resolved Config.Addr; the bound address is tried as well): whether it is registered and how many listen sockets it holds.
func swlCapGroup(e *Engine, addr string) (registered bool, members int) {
	for _, a := range []string{e.cfg.Addr, addr} {
		if m, _, ok := capweight.Snapshot(a); ok {
			return true, len(m)
		}
	}
	return false, 0
}

// swlCapStatus is the line's capweight= value: what the model showed against what the arm asked.
//
//	on                  the arm is on (or na) and the group is registered: capweight is live
//	off                 the arm is off and no group is registered
//	absent              the arm is on (or na), no group, and this host's loops' CPUs do not differ (the engine registers nothing)
//	unexpected_on       the arm is off and a group is registered: the knob did not work
//	unexpected_absent   the arm is on (or na), the host differs and no group is registered
func swlCapStatus(arm string, registered, hostDiffer bool) string {
	switch {
	case arm == "off" && registered:
		return "unexpected_on"
	case arm == "off":
		return "off"
	case registered:
		return "on"
	case hostDiffer:
		return "unexpected_absent"
	}
	return "absent"
}

func swlTCPMigrateReq() string {
	v := swlReadFile("/proc/sys/net/ipv4/tcp_migrate_req")
	if v == "na" || v == "" {
		return "absent"
	}
	return strings.ReplaceAll(v, " ", "_")
}

// swlKnetNames are the counters of /proc/net/netstat (TcpExt) and /proc/net/snmp (Tcp) a cycle reports the deltas of, whichever of
// them the kernel has.
var swlKnetNames = []string{
	"ListenOverflows", "ListenDrops", "TCPAbortOnData", "TCPAbortOnClose", "TCPAbortOnMemory", "TCPAbortOnTimeout", "TCPAbortOnLinger",
	"TCPAbortFailed", "EmbryonicRsts", "TCPReqQFullDrop", "TCPReqQFullDoCookies", "TCPMigrateReqSuccess", "TCPMigrateReqFailure",
	"TCPSynRetrans", "TCPTimeouts",
	"AttemptFails", "EstabResets", "OutRsts", "InErrs", "RetransSegs",
}

// swlParseProcNet parses a /proc/net/netstat or /proc/net/snmp text (a header line and a value line per protocol, both starting
// with "Proto:") into the names of the protocol prefix wanted ("TcpExt:" or "Tcp:").
func swlParseProcNet(text, prefix string, into map[string]uint64) {
	lines := strings.Split(text, "\n")
	for i := 0; i+1 < len(lines); i++ {
		if !strings.HasPrefix(lines[i], prefix) || !strings.HasPrefix(lines[i+1], prefix) {
			continue
		}
		names, vals := strings.Fields(lines[i]), strings.Fields(lines[i+1])
		if len(names) != len(vals) {
			continue
		}
		for j := 1; j < len(names); j++ {
			if n, err := strconv.ParseUint(vals[j], 10, 64); err == nil {
				into[names[j]] = n
			}
		}
		i++
	}
}

// swlReadKnet returns the wanted counters this kernel has (nil when neither file can be read).
func swlReadKnet() map[string]uint64 {
	ns, err1 := os.ReadFile("/proc/net/netstat")
	sn, err2 := os.ReadFile("/proc/net/snmp")
	if err1 != nil && err2 != nil {
		return nil
	}
	all := map[string]uint64{}
	swlParseProcNet(string(ns), "TcpExt:", all)
	swlParseProcNet(string(sn), "Tcp:", all)
	out := map[string]uint64{}
	for _, n := range swlKnetNames {
		if v, ok := all[n]; ok {
			out[n] = v
		}
	}
	return out
}

// swlKnetPresent lists the wanted counters this kernel has, for the ENV line.
func swlKnetPresent() []string {
	k := swlReadKnet()
	var out []string
	for _, n := range swlKnetNames {
		if _, ok := k[n]; ok {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return []string{"none"}
	}
	return out
}

// swlKnetText is the line's knet= value: name:delta of the counters that moved, in swlKnetNames order, "none" when none did.
func swlKnetText(k0, k1 map[string]uint64) string {
	var parts []string
	for _, n := range swlKnetNames {
		a, ok0 := k0[n]
		b, ok1 := k1[n]
		if ok0 && ok1 && b != a {
			parts = append(parts, n+":"+strconv.FormatInt(int64(b)-int64(a), 10))
		}
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ",")
}

// TestSwitchLossSWLCapweightKnob proves the capweight knob without a host whose CPUs differ: a resource.Config with
// DisableCapacityWeighting reaches the adaptive engine's configs as CapacityWeighted() == false, and capweight.Register, called as the
// engines' Listen call it (e.cfg.CapacityWeighted() as the enabled argument) with a plan of CapacityDiffer, returns no registration:
// no group exists, capweight.Listen and capweight.Leave stay one atomic load. The other arm registers. It runs only when asked
// (the lane's queue runs ^TestSwitchLossSWL$ only).
func TestSwitchLossSWLCapweightKnob(t *testing.T) {
	plan := platform.CPUPlan{CPUs: []int{0, 1, 2, 3}, Capacity: platform.CapacityDiffer, Capacities: map[int]int{0: 1024, 1: 1024, 2: 984, 3: 984}}
	for _, arm := range []string{"on", "off"} {
		cfg := resource.Config{Addr: "127.0.0.1:0", Protocol: engine.HTTP1}
		cfg.DisableCapacityWeighting = arm == "off"
		e, err := New(cfg, swlHandler{}, nil)
		if err != nil {
			t.Fatalf("arm %s: New: %v", arm, err)
		}
		if got, want := e.cfg.CapacityWeighted(), arm == "on"; got != want {
			t.Fatalf("arm %s: the adaptive engine's config says CapacityWeighted()=%v, want %v", arm, got, want)
		}
		addr := "127.0.0.1:" + strconv.Itoa(40000+len(arm))
		reg := capweight.Register(addr, plan, e.cfg.CapacityWeighted(), nil, "epoll")
		_, _, registered := capweight.Snapshot(addr)
		if (reg != nil) != (arm == "on") || registered != (arm == "on") {
			t.Fatalf("arm %s: capweight.Register returned registration=%v, group registered=%v", arm, reg != nil, registered)
		}
		if st := swlCapStatus(arm, registered, true); st != arm {
			t.Fatalf("arm %s: swlCapStatus=%s", arm, st)
		}
		reg.End()
		if _, _, still := capweight.Snapshot(addr); still {
			t.Fatalf("arm %s: the group is still registered after End", arm)
		}
		t.Logf("capweight knob arm=%s: e.cfg.CapacityWeighted()=%v, capweight.Register on a CapacityDiffer plan gave a registration=%v", arm, e.cfg.CapacityWeighted(), reg != nil)
	}
	// the line's status words
	for _, c := range []struct {
		arm       string
		reg, diff bool
		want      string
	}{
		{"on", true, true, "on"}, {"on", false, false, "absent"}, {"on", false, true, "unexpected_absent"},
		{"off", false, true, "off"}, {"off", false, false, "off"}, {"off", true, true, "unexpected_on"}, {"na", true, true, "on"},
	} {
		if got := swlCapStatus(c.arm, c.reg, c.diff); got != c.want {
			t.Fatalf("swlCapStatus(%s,%v,%v)=%s, want %s", c.arm, c.reg, c.diff, got, c.want)
		}
	}
}

// TestSwitchLossSWLKinds checks the dial failure kinds on REAL sockets (a refused connect, an accepted-then-closed connection, an
// accepted connection closed with SO_LINGER 0, a silent peer) and the /proc/net parser on a sample text.
func TestSwitchLossSWLKinds(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	addr := ln.Addr().String()
	// dial accepts one connection and lets serve act on it, reads one response on the client side (300 ms deadline) and returns the
	// kind of the failure. serve gets a channel that is closed after the client's read, for a peer that stays silent.
	dial := func(phase string, serve func(c net.Conn, release <-chan struct{})) string {
		done := make(chan struct{})
		release := make(chan struct{})
		go func() {
			defer close(done)
			c, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			serve(c, release)
		}()
		defer func() { close(release); <-done }()
		c, derr := net.DialTimeout("tcp", addr, time.Second)
		if derr != nil {
			return swlKindOf("connect", derr, 0)
		}
		defer func() { _ = c.Close() }()
		got := 0
		_, rerr := swlRead(c, bufio.NewReaderSize(c, 256), time.Now().Add(300*time.Millisecond), &got)
		if rerr == nil {
			return "ok"
		}
		return swlKindOf(phase, rerr, got)
	}
	if k := dial("read", func(c net.Conn, _ <-chan struct{}) { _ = c.Close() }); k != "read_eof" {
		t.Errorf("accept then close: kind %s, want read_eof", k)
	}
	if k := dial("read", func(c net.Conn, _ <-chan struct{}) {
		_ = c.(*net.TCPConn).SetLinger(0)
		_ = c.Close()
	}); k != "read_rst" {
		t.Errorf("accept then close with SO_LINGER 0: kind %s, want read_rst", k)
	}
	if k := dial("read", func(c net.Conn, release <-chan struct{}) { <-release; _ = c.Close() }); k != "read_timeout" {
		t.Errorf("silent peer: kind %s, want read_timeout", k)
	}
	if k := dial("read", func(c net.Conn, _ <-chan struct{}) {
		_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\ncontent-le"))
		_ = c.Close()
	}); k != "other:eof_partial" {
		t.Errorf("partial response then close: kind %s, want other:eof_partial", k)
	}
	_ = ln.Close()
	if _, derr := net.DialTimeout("tcp", addr, time.Second); derr == nil {
		t.Errorf("dial to a closed listener succeeded")
	} else if k := swlKindOf("connect", derr, 0); k != "connect_refused" {
		t.Errorf("dial to a closed listener: kind %s, want connect_refused", k)
	}
	for _, c := range []struct {
		phase string
		err   error
		got   int
		want  string
	}{
		{"connect", syscall.ECONNRESET, 0, "connect_rst"},
		{"write", syscall.ECONNRESET, 0, "write_rst"},
		{"write", syscall.EPIPE, 0, "write_rst"},
		{"read", syscall.ECONNRESET, 3, "read_rst"},
		{"read", io.EOF, 0, "read_eof"},
		{"read", io.EOF, 5, "other:eof_partial"},
		{"connect", syscall.ETIMEDOUT, 0, "connect_timeout"},
		{"connect", syscall.EADDRNOTAVAIL, 0, "other:connect_eaddrnotavail"},
		{"read", errors.New(`status line "HTTP/1.1 503 Service Unavailable"`), 40, "other:read_status_line_http_1"},
	} {
		if got := swlKindOf(c.phase, c.err, c.got); got != c.want {
			t.Errorf("swlKindOf(%s,%v,%d)=%q, want %q", c.phase, c.err, c.got, got, c.want)
		}
	}
	tl := &swlTally{}
	tl.swlKind("read_eof")
	tl.swlKind("connect_rst")
	tl.swlKind("read_eof")
	if got := tl.swlKindsText(); got != "connect_rst:1,read_eof:2" {
		t.Errorf("swlKindsText=%q", got)
	}
	if got := (&swlTally{}).swlKindsText(); got != "none" {
		t.Errorf("empty swlKindsText=%q", got)
	}
	const netstat = "TcpExt: SyncookiesSent ListenOverflows ListenDrops TCPAbortOnData EmbryonicRsts\nTcpExt: 0 7 9 3 1\nIpExt: InNoRoutes\nIpExt: 5\n"
	const snmp = "Tcp: RtoAlgorithm AttemptFails EstabResets OutRsts InErrs\nTcp: 1 4 5 6 7\nUdp: InDatagrams\nUdp: 1\n"
	k0 := map[string]uint64{}
	swlParseProcNet(netstat, "TcpExt:", k0)
	swlParseProcNet(snmp, "Tcp:", k0)
	if k0["ListenOverflows"] != 7 || k0["AttemptFails"] != 4 || k0["OutRsts"] != 6 || k0["InNoRoutes"] != 0 {
		t.Errorf("parsed counters %v", k0)
	}
	k1 := map[string]uint64{"ListenOverflows": 7, "ListenDrops": 12, "AttemptFails": 6, "TCPAbortOnData": 3}
	k0 = map[string]uint64{"ListenOverflows": 7, "ListenDrops": 9, "AttemptFails": 4, "TCPAbortOnData": 3}
	if got := swlKnetText(k0, k1); got != "ListenDrops:3,AttemptFails:2" {
		t.Errorf("swlKnetText=%q", got)
	}
	if got := swlKnetText(k0, k0); got != "none" {
		t.Errorf("swlKnetText unchanged=%q", got)
	}
}
