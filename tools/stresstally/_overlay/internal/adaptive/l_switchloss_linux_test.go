//go:build linux

package adaptive

// ITM98VAL ADAPTATION (21 Dec 2026) of l_switchloss_linux_test-acc98.go (sha256 4417b4f0...), the item 98 VALIDATION LANE test: the same test binary is
// built from TWO celeris code bases (main 8e3578a8 and the change) and run in interleaved windows on one host; this file measures the reset rate of
// new connections dialled during an adaptive switch (fwd, rev) and the no-switch control, with the accept ledger (acc98) carried in every cell. The
// plans "itm98val" (per window: msr1 fwd 88, rev 38, ctl 8; msa2 fwd 50, rev 50, ctl 8) and "itm98valsmoke" (5 per switch set, 3 control), the capweight
// arm is the engine's own default (cw=na: live on msr1, absent on msa2), every line carries the arm identity (arm, case, arm_sha, blk) and the ENV line
// carries the arm's ref SHA, the kernel and the async-cancel probe's answer. No engine code, no unexported name that the acc98 file did not already use.
// Every difference from the acc98 file is in the diff file of the lane.

// ACC98 ADAPTATION (21 Dec 2026) of l_switchloss_linux_test-diag98-v3.go (sha256 01f5eef1...), the ACCEPT-STAGE test: in which stage is a dialing
// client's failure during the reverse switch? S1: the kernel completed the connection and NO engine accepted it (it is reset when the listener is
// shut down or closed); S2: an engine accepted it. Test-only, no engine code. The plans "acc98" and "acc98smoke" (reverse and control cycles of the
// dial client, async handler, capweight on and off); the HANDLER records every request path it receives in a per-cycle set (swlSeen); every
// dialer records every failed dial (path, phase, kind, bytes got, whether a request was written) and its successful connects; after the
// dialers stopped and a settle, before the server stops, each failed dial that wrote a request is looked up in the handler's set, and the
// adaptive engine's AcceptCount delta of the cycle is read. Eleven new fields at the END of the cycle line, after knet= (see swlAccText).
// Every difference from the diag98 file is in the diff file of the lane.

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
	"unsafe"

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
//
// ACC98: seen, when not nil, is the cycle's record of the paths the handler received (nil: the handler records nothing, as before). The path is
// recorded FIRST, before the response is written, so a client that read a response has its path in the set already.
type swlHandler struct{ seen *swlSeen }

func (h swlHandler) HandleStream(_ context.Context, s *stream.Stream) error {
	h.seen.mark(s.Path)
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
	revCycles  int           // ITM98VAL: CELERIS_SWLOSS_REV_CYCLES, cycles of a rev set (-1: the same as cycles)
	accSettle  time.Duration // ACC98: CELERIS_SWLOSS_ACC_SETTLE_MS (default 500): the time after the dialers stopped (server still running) before the seen lookup and the AcceptCount read; never under the original 300 ms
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
	// acc98 (the accept-stage test): the REVERSE direction and the no-switch control only, the dial client only, the async handler only, capweight on and off
	// arms as in diag98; 150 cycles per reverse set and 30 per control set: 2 x 150 + 2 x 30 = 360 cycles (about 36 minutes at the measured 6.14 s per reverse
	// and 3.82 s per control cycle plus 0.2 s of settle; 29 minutes at 4.8 s per cycle), the box stops new blocks after 50 minutes.
	"acc98": {{"CELERIS_SWLOSS_DIRS", "rev,none"}, {"CELERIS_SWLOSS_CLIENTS", "dial"}, {"CELERIS_SWLOSS_HANDLERS", "async"}, {"CELERIS_SWLOSS_CW", "on,off"},
		{"CELERIS_SWLOSS_CYCLES", "150"}, {"CELERIS_SWLOSS_OFF_CYCLES", "0"}, {"CELERIS_SWLOSS_CTL_CYCLES", "30"}, {"CELERIS_SWLOSS_BOX_MIN", "50"}},
	// itm98val (the validation lane: one WINDOW of one arm; the dispatch runs 4 blocks of two windows, MAIN and CHG, in the plan's counterbalanced order): forward,
	// reverse and no-switch control, the dial client, the async handler, the engine's own capweight default (cw=na). The per-arch composition is the plan's
	// "itm98val@<GOARCH>" entries (below). Box 20 minutes per window (a window takes about 11 minutes on msr1 and 10 on msa2; the dispatch gives go test 25 minutes per window).
	"itm98val": {{"CELERIS_SWLOSS_DIRS", "fwd,rev,none"}, {"CELERIS_SWLOSS_CLIENTS", "dial"}, {"CELERIS_SWLOSS_HANDLERS", "async"}, {"CELERIS_SWLOSS_CW", "na"},
		{"CELERIS_SWLOSS_OFF_CYCLES", "0"}, {"CELERIS_SWLOSS_BOX_MIN", "20"}},
	"itm98val@arm64": {{"CELERIS_SWLOSS_CYCLES", "88"}, {"CELERIS_SWLOSS_REV_CYCLES", "38"}, {"CELERIS_SWLOSS_CTL_CYCLES", "8"}},
	"itm98val@amd64": {{"CELERIS_SWLOSS_CYCLES", "50"}, {"CELERIS_SWLOSS_REV_CYCLES", "50"}, {"CELERIS_SWLOSS_CTL_CYCLES", "8"}},
	// itm98valsmoke: 5 cycles per switch set and 3 per control set (13 cycles per window, about 1.2 minutes), no box, on both hosts.
	"itm98valsmoke": {{"CELERIS_SWLOSS_DIRS", "fwd,rev,none"}, {"CELERIS_SWLOSS_CLIENTS", "dial"}, {"CELERIS_SWLOSS_HANDLERS", "async"}, {"CELERIS_SWLOSS_CW", "na"},
		{"CELERIS_SWLOSS_CYCLES", "5"}, {"CELERIS_SWLOSS_REV_CYCLES", "5"}, {"CELERIS_SWLOSS_OFF_CYCLES", "0"}, {"CELERIS_SWLOSS_CTL_CYCLES", "3"}},
	// acc98smoke: the same sets, 5 cycles per reverse set and 3 per control set (16 cycles, about 1.5 minutes), no box.
	"acc98smoke": {{"CELERIS_SWLOSS_DIRS", "rev,none"}, {"CELERIS_SWLOSS_CLIENTS", "dial"}, {"CELERIS_SWLOSS_HANDLERS", "async"}, {"CELERIS_SWLOSS_CW", "on,off"},
		{"CELERIS_SWLOSS_CYCLES", "5"}, {"CELERIS_SWLOSS_OFF_CYCLES", "0"}, {"CELERIS_SWLOSS_CTL_CYCLES", "3"}},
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
	// ITM98VAL: a plan may carry per-arch entries under "<name>@<GOARCH>" (the one queue token serves both hosts).
	vars = append(append([][2]string{}, vars...), swlPlans[name+"@"+runtime.GOARCH]...)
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
		revCycles:  swlEnvInt("CELERIS_SWLOSS_REV_CYCLES", -1),
		accSettle:  time.Duration(max(300, swlEnvInt("CELERIS_SWLOSS_ACC_SETTLE_MS", 500))) * time.Millisecond,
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
//
// ACC98: rec is the dialer's OWN record (no lock: one goroutine writes it, the cycle reads it after wg.Wait): every successful connect, every
// failed dial (path, phase, kind, bytes got, whether a request was written) and every OK dial whose path the handler's set (seen) does not hold.
func swlDialer(addr string, src net.IP, id int, pause, strand time.Duration, stop <-chan struct{}, t *swlTally, seen *swlSeen, rec *swlDialRec) {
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
			rec.fail(id, seq, path, "connect", t.swlDialFail("connect", err, 0), 0, false)
			time.Sleep(pause)
			continue
		}
		rec.connectOK++
		_ = c.SetWriteDeadline(time.Now().Add(strand))
		if _, werr := c.Write([]byte("GET " + path + " HTTP/1.1\r\nHost: x\r\n\r\n")); werr != nil {
			rec.fail(id, seq, path, "write", t.swlDialFail("write", werr, 0), 0, true)
			_ = c.Close()
			time.Sleep(pause)
			continue
		}
		got := 0
		body, rerr := swlRead(c, bufio.NewReaderSize(c, 1024), time.Now().Add(strand), &got)
		_ = c.Close()
		switch {
		case rerr != nil:
			rec.fail(id, seq, path, "read", t.swlDialFail("read", rerr, got), got, true)
		case body != path:
			t.dialMismatch.Add(1)
			t.swlKind("mismatch")
			rec.fail(id, seq, path, "read", "mismatch", got, true)
		default:
			t.ok.Add(1)
			if !seen.has(path) {
				rec.okUnseen++
			}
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

// swlDialFail files a failed dial under the original counters (swlDialErr, unchanged) and under its KIND (swlKindOf), and returns the kind (ACC98).
func (t *swlTally) swlDialFail(phase string, err error, got int) string {
	t.swlDialErr(err)
	k := swlKindOf(phase, err, got)
	t.swlKind(k)
	return k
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

// ---- ACC98: the handler's set, the dialers' records and the cycle's accept ledger ----

const swlSeenShards = 16

type swlSeenShard struct {
	mu sync.Mutex
	m  map[string]struct{}
}

// swlSeen is the set of request paths the HANDLER received in one cycle. It is sharded by the dialer id (the number after "/d"; any other
// path goes to shard 0) with one mutex per shard: each dialer has ONE dial in flight, so a shard's lock is taken by the handler goroutine of
// that one request and by that one dialer (its has() after an OK response) and by nobody else: there is no contention, and the critical
// section is one map operation on a short string. The handler allocates nothing for a path already present; a new path costs one string
// copy (strings.Clone: the stream's Path is never retained) and one map insert, about 1000 to 2500 of them per cycle. A nil *swlSeen
// records nothing (the handler of the unit tests).
type swlSeen struct{ sh [swlSeenShards]swlSeenShard }

func swlSeenIdx(path string) int {
	if len(path) < 3 || path[0] != '/' || path[1] != 'd' {
		return 0
	}
	n := 0
	for i := 2; i < len(path) && path[i] >= '0' && path[i] <= '9'; i++ {
		n = n*10 + int(path[i]-'0')
		if n > 1<<20 {
			break
		}
	}
	return n % swlSeenShards
}

func (s *swlSeen) mark(path string) {
	if s == nil {
		return
	}
	sh := &s.sh[swlSeenIdx(path)]
	sh.mu.Lock()
	if sh.m == nil {
		sh.m = make(map[string]struct{}, 512)
	}
	if _, ok := sh.m[path]; !ok {
		sh.m[strings.Clone(path)] = struct{}{}
	}
	sh.mu.Unlock()
}

func (s *swlSeen) has(path string) bool {
	if s == nil {
		return false
	}
	sh := &s.sh[swlSeenIdx(path)]
	sh.mu.Lock()
	_, ok := sh.m[path]
	sh.mu.Unlock()
	return ok
}

// total is the number of DISTINCT paths the handler received.
func (s *swlSeen) total() int {
	if s == nil {
		return 0
	}
	n := 0
	for i := range s.sh {
		s.sh[i].mu.Lock()
		n += len(s.sh[i].m)
		s.sh[i].mu.Unlock()
	}
	return n
}

// swlFail is one failed dial as the client saw it: phase connect, write or read; kind as swlKindOf names it (or "mismatch"); got the bytes of
// the response consumed; wrote false for a failed connect (no request written, so no path was ever sent).
type swlFail struct {
	id, seq           int
	path, phase, kind string
	got               int
	wrote             bool
}

// swlDialRec is ONE dialer's own record (no lock: its goroutine writes it, the cycle reads it after wg.Wait).
type swlDialRec struct {
	fails     []swlFail
	connectOK int64 // dials whose connect call succeeded
	okUnseen  int64 // OK dials whose path the handler's set did not hold at the moment of the response (must be 0)
}

func (r *swlDialRec) fail(id, seq int, path, phase, kind string, got int, wrote bool) {
	r.fails = append(r.fails, swlFail{id: id, seq: seq, path: path, phase: phase, kind: kind, got: got, wrote: wrote})
}

// swlAcc is what a cycle prints about the stage of its failed dials (see swlAccText).
type swlAcc struct {
	failSeen, failUnseen, failNoreq int
	connectOK, accBase, accDelta    int64
	okUnseen                        int64
	seenTotal                       int
	failGot                         int
	detail                          []string // at most swlAccDetailMax entries
	trunc                           int
}

const swlAccDetailMax = 40

// swlAccFinish classifies every failed dial of the cycle against the handler's set: a failed dial that wrote a request is seen when the set
// holds its path and unseen when not; a failed connect wrote nothing (noreq). The caller sets accBase and accDelta.
func swlAccFinish(recs []*swlDialRec, seen *swlSeen) swlAcc {
	var a swlAcc
	var all []swlFail
	for _, r := range recs {
		a.connectOK += r.connectOK
		a.okUnseen += r.okUnseen
		all = append(all, r.fails...)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].id != all[j].id {
			return all[i].id < all[j].id
		}
		return all[i].seq < all[j].seq
	})
	for _, f := range all {
		label := "noreq"
		switch {
		case !f.wrote:
			a.failNoreq++
		case seen.has(f.path):
			a.failSeen++
			label = "seen"
		default:
			a.failUnseen++
			label = "unseen"
		}
		if f.got > 0 {
			a.failGot++
		}
		if len(a.detail) < swlAccDetailMax {
			a.detail = append(a.detail, f.path+":"+f.phase+":"+f.kind+":"+label)
		} else {
			a.trunc++
		}
	}
	a.seenTotal = seen.total()
	return a
}

// swlAccText is the cycle line's new tail, scalar fields first and fail_detail last (always present: "none" when no dial failed):
//
//	fail_seen     failed dials that wrote a request and whose path the handler's set holds (the handler ran: a request lost on an engine-owned connection)
//	fail_unseen   failed dials that wrote a request and whose path the set does not hold
//	fail_noreq    failed connects (no request written)
//	connect_ok    dials whose connect call succeeded
//	acc_base      the adaptive engine's Metrics().AcceptCount when the dialers started (it sums both sub-engines, adaptive/engine.go:1663; cumulative
//	              per engine, and every cycle builds a fresh engine, so it is 0 in a cycle whose engine accepted nothing before the dialers)
//	acc_delta     AcceptCount after the settle minus acc_base
//	acc_gap       connect_ok - acc_delta: connections the client completed that no engine counted as accepted
//	ok_unseen     OK dials whose path the handler's set did not hold when the response came (must be 0)
//	seen_total    distinct paths the handler received (must equal ok + fail_seen)
//	fail_got      failed dials that had consumed at least one response byte
//	fail_detail_trunc  failed dials beyond the first 40 (sorted by dialer id, sequence)
//	fail_detail   path:phase:kind:seen|unseen|noreq,... (the kind may itself contain a colon, other:eof_partial)
func swlAccText(a swlAcc) string {
	d := "none"
	if len(a.detail) > 0 {
		d = strings.Join(a.detail, ",")
	}
	return fmt.Sprintf("fail_seen=%d fail_unseen=%d fail_noreq=%d connect_ok=%d acc_base=%d acc_delta=%d acc_gap=%d ok_unseen=%d seen_total=%d fail_got=%d fail_detail_trunc=%d fail_detail=%s",
		a.failSeen, a.failUnseen, a.failNoreq, a.connectOK, a.accBase, a.accDelta, a.connectOK-a.accDelta, a.okUnseen, a.seenTotal, a.failGot, a.trunc, d)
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
	acc                   swlAcc // ACC98: the stage evidence of the cycle's failed dials and the accept ledger (zero on a cycle that returned before its dialers started)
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
	seen := &swlSeen{}
	var h stream.Handler = swlHandler{seen: seen}
	if v.handler == "async" {
		h = swlAsyncHandler{swlHandler{seen: seen}}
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
	accBase := int64(e.Metrics().AcceptCount) // ACC98: read where the dialers are about to start (after the rev pre-step and its linger)
	var recs []*swlDialRec
	var registeredPre bool
	stop := make(chan struct{})
	var wg sync.WaitGroup
	var up sync.WaitGroup
	tally := res.tally
	if v.client == "dial" {
		src := swlSource()
		for i := 0; i < p.dialers; i++ {
			rec := &swlDialRec{}
			recs = append(recs, rec)
			wg.Add(1)
			go func(i int, rec *swlDialRec) {
				defer wg.Done()
				swlDialer(addr, src, i, p.dialPause, p.strand, stop, tally, seen, rec)
			}(i, rec)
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
	// ACC98: the settle (p.accSettle, at least the 300 ms above, the server STILL RUNNING: stopSrv is deferred), then the lookup of every failed
	// dial's path in the handler's set and the AcceptCount read. Every dial had finished (wg.Wait), so no request is in flight on the client side.
	if extra := p.accSettle - 300*time.Millisecond; extra > 0 {
		time.Sleep(extra)
	}
	res.acc = swlAccFinish(recs, seen)
	res.acc.accBase = accBase
	res.acc.accDelta = int64(e.Metrics().AcceptCount) - accBase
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
		"cw=%s capweight=%s cw_members_pre=%d cw_members_post=%d loops_pre=%d loops_post=%d dial_kinds=%s knet=%s %s %s",
		v.dir, v.handler, v.client, depth, r.n, k, r.migrated, ty.sent.Load(), ty.ok.Load(), ty.stranded.Load(), ty.eof.Load()+ty.rst.Load(), ty.timeoutPartial.Load(),
		ty.dialfail(), r.msSwitch,
		v.tp, r.status, ty.eof.Load(), ty.rst.Load(), ty.mismatch.Load(), ty.lostreq.Load(), ty.initfail.Load(), ty.dials.Load(), ty.dialRefused.Load(), ty.dialReset.Load(), ty.dialTimeout.Load(), ty.dialMismatch.Load(),
		r.placedPre, r.placedPost, r.srcLeft, r.dstConns, strings.ReplaceAll(r.activeAfter, " ", "_"), r.switchesSeen, r.led.detached, r.led.staleXplant, r.led.staleClosed, r.led.staleUnattr,
		r.led.inflight, r.led.reaps, r.led.reapMiss, r.led.held, r.led.rescued, r.led.doubleClaim, r.led.stranded, r.led.slotOcc, r.led.refused, r.led.drainStopped, r.led.adoptRefused,
		r.led.errs, r.led.promoted, r.warns, warn, r.elapsedMs,
		r.cw, r.capObs, r.cwPre, r.cwPost, r.loopsPre, r.loopsPost, ty.swlKindsText(), r.knet, swlAccText(r.acc), swlIdentText())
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
						nc := p.cycles
						if d == "rev" && p.revCycles >= 0 {
							nc = p.revCycles // ITM98VAL: the reverse set has its own count
						}
						if nc > 0 {
							vs = append(vs, v)
							plan[v] = nc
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
		"tcp_migrate_req=%s cap=%s loops_plan=%d host_differ=%v cw_arms=%s knet_names=%s acc_settle_ms=%d acc_fields=%s rev_cycles=%d async_cancel=%s %s",
		planName, runtime.GOARCH, strings.TrimSpace(swlReadFile("/proc/sys/kernel/osrelease")), prof.IOUringTier, ioViable, runtime.GOMAXPROCS(0), runtime.NumCPU(),
		p.cycles, p.offCycles, p.ctlCycles, p.force, strings.Join(p.dirs, ","), strings.Join(p.handlers, ","), strings.Join(p.clients, ","), strings.Join(p.offClients, ","),
		p.ns, p.depth, p.think.Microseconds(), p.pre.Milliseconds(), p.post.Milliseconds(), p.strand.Milliseconds(), p.dialers, p.dialPause.Milliseconds(), p.block, int(p.box.Minutes()),
		p.linger.Milliseconds(), ru.Cur, len(vs), total, runtime.Version(),
		swlTCPMigrateReq(), swlCapName(swlHostPlan().Capacity), len(swlHostPlan().CPUs), swlHostDiffer(), strings.Join(p.cw, ","), strings.Join(swlKnetPresent(), ","),
		p.accSettle.Milliseconds(), "fail_seen,fail_unseen,fail_noreq,connect_ok,acc_base,acc_delta,acc_gap,ok_unseen,seen_total,fail_got,fail_detail_trunc,fail_detail",
		p.revCycles, swlAsyncCancelProbe(), swlIdentText())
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
	}); k != "read_rst" && k != "connect_rst" {
		// ACC98: the client's connect call can itself return ECONNRESET when the server accepts and resets before it returns (seen in the second
		// Docker run of the ACC98 lane, 21 Dec 2026): the same connection, filed under the connect phase. The diag98 file expected read_rst only.
		t.Errorf("accept then close with SO_LINGER 0: kind %s, want read_rst (or connect_rst when the reset wins the race with connect's return)", k)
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

// swlAccServer is a plain TCP server for TestSwitchLossSWLAcc, with the handler's recording (seen) and an accept counter (accepted):
//
//	ok             answers every request with its path as the body (the engine's handler)
//	rst_after_read reads the request line, records the path, then closes with SO_LINGER 0 (the client gets a reset after the handler "ran")
//	rst_no_read    accepts and closes at once with SO_LINGER 0 without reading (the handler never runs)
func swlAccServer(t *testing.T, mode string) (addr string, stop func(), seen *swlSeen, accepted *atomic.Int64) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	seen, accepted = &swlSeen{}, &atomic.Int64{}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			accepted.Add(1)
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { _ = c.Close() }()
				if mode == "rst_no_read" {
					_ = c.(*net.TCPConn).SetLinger(0)
					return
				}
				br := bufio.NewReader(c)
				_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
				line, rerr := br.ReadString('\n')
				if rerr != nil {
					return
				}
				f := strings.Fields(line)
				if len(f) < 2 {
					return
				}
				seen.mark(f[1])
				if mode == "rst_after_read" {
					_ = c.(*net.TCPConn).SetLinger(0)
					return
				}
				for { // the headers, up to the empty line
					h, herr := br.ReadString('\n')
					if herr != nil || h == "\r\n" {
						break
					}
				}
				body := f[1]
				_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\ncontent-type: text/plain\r\ncontent-length: " + strconv.Itoa(len(body)) + "\r\n\r\n" + body))
			}()
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close(); wg.Wait() }, seen, accepted
}

// TestSwitchLossSWLAcc checks the ACC98 machinery without io_uring: the handler's set (a nil set, the shard rule, a key that must not follow a
// reused buffer), the classification and the text of the failed dials (colon in a kind, the 40-entry cut), and the real dialer against three real
// servers: a good one (every connect accepted, every OK dial seen, no failure), one that resets AFTER reading the request (every failed dial seen)
// and one that resets WITHOUT reading it (every failed dial unseen). Runs only when asked (the lane's queue runs ^TestSwitchLossSWL$ only).
func TestSwitchLossSWLAcc(t *testing.T) {
	var nilSeen *swlSeen
	nilSeen.mark("/d0-1")
	if nilSeen.has("/d0-1") || nilSeen.total() != 0 {
		t.Errorf("a nil swlSeen holds a path")
	}
	for path, want := range map[string]int{"/d0-1": 0, "/d17-5": 1, "/d33-2": 1, "/c4-2": 0, "/d": 0, "/dx-1": 0, "/d15-1": 15, "": 0} {
		if got := swlSeenIdx(path); got != want {
			t.Errorf("swlSeenIdx(%q)=%d, want %d", path, got, want)
		}
	}
	buf := []byte("/d3-7")
	set := &swlSeen{}
	set.mark(unsafe.String(&buf[0], len(buf)))
	buf[4] = '9'
	set.mark("/d3-7")
	if !set.has("/d3-7") || set.has("/d3-9") || set.total() != 1 {
		t.Errorf("the set follows a reused buffer or double-counts: has(/d3-7)=%v has(/d3-9)=%v total=%d", set.has("/d3-7"), set.has("/d3-9"), set.total())
	}

	// classification and text
	seen := &swlSeen{}
	seen.mark("/d0-3")
	seen.mark("/d2-1") // an OK dial
	recs := []*swlDialRec{{connectOK: 5, okUnseen: 0}, {connectOK: 2, okUnseen: 1}, {}}
	recs[1].fail(1, 1, "/d1-1", "write", "write_rst", 0, true)
	recs[0].fail(0, 3, "/d0-3", "read", "other:eof_partial", 12, true)
	recs[0].fail(0, 2, "/d0-2", "read", "read_rst", 0, true)
	recs[0].fail(0, 1, "/d0-1", "connect", "connect_rst", 0, false)
	a := swlAccFinish(recs, seen)
	a.accBase, a.accDelta = 1, 4
	want := "fail_seen=1 fail_unseen=2 fail_noreq=1 connect_ok=7 acc_base=1 acc_delta=4 acc_gap=3 ok_unseen=1 seen_total=2 fail_got=1 fail_detail_trunc=0 " +
		"fail_detail=/d0-1:connect:connect_rst:noreq,/d0-2:read:read_rst:unseen,/d0-3:read:other:eof_partial:seen,/d1-1:write:write_rst:unseen"
	if got := swlAccText(a); got != want {
		t.Errorf("swlAccText=\n%s\nwant\n%s", got, want)
	}
	if got := swlAccText(swlAcc{}); got != "fail_seen=0 fail_unseen=0 fail_noreq=0 connect_ok=0 acc_base=0 acc_delta=0 acc_gap=0 ok_unseen=0 seen_total=0 fail_got=0 fail_detail_trunc=0 fail_detail=none" {
		t.Errorf("the empty swlAccText=%q", got)
	}
	big := &swlDialRec{}
	for i := 1; i <= 45; i++ {
		big.fail(0, i, "/d0-"+strconv.Itoa(i), "connect", "connect_refused", 0, false)
	}
	ab := swlAccFinish([]*swlDialRec{big}, &swlSeen{})
	if len(ab.detail) != 40 || ab.trunc != 5 || ab.failNoreq != 45 || !strings.Contains(swlAccText(ab), "fail_detail_trunc=5 ") {
		t.Errorf("45 failed connects: detail %d trunc %d noreq %d", len(ab.detail), ab.trunc, ab.failNoreq)
	}

	// the real dialer against real servers
	run := func(mode string) (*swlTally, swlAcc, int64) {
		addr, stopSrv, srvSeen, accepted := swlAccServer(t, mode)
		tl := &swlTally{}
		stop := make(chan struct{})
		var wg sync.WaitGroup
		var rs []*swlDialRec
		src := swlSource()
		for i := 0; i < 3; i++ {
			r := &swlDialRec{}
			rs = append(rs, r)
			wg.Add(1)
			go func(i int, r *swlDialRec) {
				defer wg.Done()
				swlDialer(addr, src, i, time.Millisecond, 2*time.Second, stop, tl, srvSeen, r)
			}(i, r)
		}
		time.Sleep(400 * time.Millisecond)
		close(stop)
		wg.Wait()
		time.Sleep(100 * time.Millisecond)
		stopSrv()
		return tl, swlAccFinish(rs, srvSeen), accepted.Load()
	}
	tl, acc, accepted := run("ok")
	if tl.ok.Load() < 20 || tl.dialfail() != 0 || acc.failSeen+acc.failUnseen+acc.failNoreq != 0 || acc.okUnseen != 0 ||
		acc.connectOK != accepted || acc.connectOK != tl.ok.Load() || int64(acc.seenTotal) != tl.ok.Load() {
		t.Errorf("good server: ok=%d dialfail=%d acc=%+v accepted=%d", tl.ok.Load(), tl.dialfail(), acc, accepted)
	}
	tl, acc, accepted = run("rst_after_read")
	if tl.dialfail() < 10 || tl.ok.Load() != 0 || acc.failSeen != int(tl.dialfail()) || acc.failUnseen != 0 || acc.failNoreq != 0 || acc.connectOK != accepted {
		t.Errorf("reset after read: ok=%d dialfail=%d kinds=%s acc=%+v accepted=%d", tl.ok.Load(), tl.dialfail(), tl.swlKindsText(), acc, accepted)
	}
	tl, acc, accepted = run("rst_no_read")
	// A failed CONNECT here is a connection the server accepted and reset before the client's connect call returned (connect_rst, seen in the first
	// Docker run of this test): it counts as noreq and the server's accepted count is then ABOVE connect_ok. The declaration says what that does to the gap.
	if tl.dialfail() < 10 || tl.ok.Load() != 0 || acc.failUnseen+acc.failNoreq != int(tl.dialfail()) || acc.failUnseen < 10 || acc.failSeen != 0 || acc.seenTotal != 0 ||
		acc.connectOK != int64(acc.failUnseen) || accepted < acc.connectOK || accepted > acc.connectOK+int64(acc.failNoreq) {
		t.Errorf("reset without reading: ok=%d dialfail=%d kinds=%s acc=%+v accepted=%d", tl.ok.Load(), tl.dialfail(), tl.swlKindsText(), acc, accepted)
	}
	t.Logf("acc unit test, reset without reading: %s", swlAccText(acc)[:min(400, len(swlAccText(acc)))])
}

// ---- ITM98VAL (21 Dec 2026): the validation lane's additions ----

// swlItm98MainSHA is the main commit the validation lane compares against (celeris main at the lane's pin). An arm whose checkout is this commit is "main"; any other
// full commit is "change"; no commit in the environment is "unknown" (which the reader refuses).
const swlItm98MainSHA = "8e3578a8eae8b1c2d8da0c21f4705af96cc3cb34"

// swlArmOf maps the celeris commit of the arm's checkout (STRESS_CELERIS_SHA, which the host script exports to every shard and so to the test binary) to the arm's role.
func swlArmOf(sha string) string {
	if sha == swlItm98MainSHA {
		return "main"
	}
	if len(sha) != 40 {
		return "unknown"
	}
	for _, c := range sha {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return "unknown"
		}
	}
	return "change"
}

// swlIdentText is the arm identity every line ends with: arm (main, change or unknown), case (the plan's name of the arm, STRESS_CASE: MAIN, CHG, or the stress
// mode's "stress"), arm_sha (the commit the binary was built from), blk (the block of the dispatch, STRESS_SHARD) and the architecture.
func swlIdentText() string {
	clean := func(s string) string {
		if s == "" {
			return "na"
		}
		return strings.Map(func(r rune) rune {
			if r == ' ' || r == '\t' || r == '\n' {
				return '_'
			}
			return r
		}, s)
	}
	sha := os.Getenv("STRESS_CELERIS_SHA")
	return fmt.Sprintf("arm=%s case=%s arm_sha=%s blk=%s", swlArmOf(sha), clean(os.Getenv("STRESS_CASE")), clean(sha), clean(os.Getenv("STRESS_SHARD")))
}

// swlAsyncCancelProbe asks the running kernel the question the engine's own probe asks (internal/engine/iouring probeAsyncCancel): an IORING_OP_ASYNC_CANCEL with
// IORING_ASYNC_CANCEL_ALL for a user_data nothing carries. It is self-contained (raw syscalls on a private 8-entry ring) because the code bases under test
// differ in what they export: main has no accessor for the answer and the change's accessor does not exist on main. The word is the engine's own:
//
//	accepted      the flags were accepted (cqe.res >= 0 or -ENOENT): IORING_ASYNC_CANCEL is present (Linux 5.19 and later)
//	rejected      -EINVAL: the kernel does not know the flags
//	unexpected_X  any other result X
//	noanswer_why  no answer (setup, mmap, submit or the wait failed: why)
func swlAsyncCancelProbe() string {
	const (
		sqeSize    = 64
		cqeSize    = 16
		offSQRing  = 0
		offCQRing  = 0x8000000
		offSQEs    = 0x10000000
		opCancel   = 14
		cancelAll  = 1
		probeTag   = 0xCA4CE17A6
		probeAimed = 0xCA4CE17A26E7
	)
	var prm [120]byte
	fd, _, en := unix.Syscall(unix.SYS_IO_URING_SETUP, 8, uintptr(unsafe.Pointer(&prm[0])), 0)
	if en != 0 {
		return "noanswer_setup_" + strings.ReplaceAll(en.Error(), " ", "_")
	}
	defer func() { _ = unix.Close(int(fd)) }()
	u32 := func(off int) uint32 { return *(*uint32)(unsafe.Pointer(&prm[off])) }
	sqEntries, cqEntries := u32(0), u32(4)
	sqHead, sqTail, sqMask, sqArray := u32(40), u32(44), u32(48), u32(64)
	cqHead, cqTail, cqMask, cqCqes := u32(80), u32(84), u32(88), u32(100)
	_ = sqHead
	sq, err := unix.Mmap(int(fd), offSQRing, int(sqArray+sqEntries*4), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED|unix.MAP_POPULATE)
	if err != nil {
		return "noanswer_mmap_sq"
	}
	defer func() { _ = unix.Munmap(sq) }()
	cq, err := unix.Mmap(int(fd), offCQRing, int(cqCqes+cqEntries*cqeSize), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED|unix.MAP_POPULATE)
	if err != nil {
		return "noanswer_mmap_cq"
	}
	defer func() { _ = unix.Munmap(cq) }()
	sqes, err := unix.Mmap(int(fd), offSQEs, int(sqEntries*sqeSize), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED|unix.MAP_POPULATE)
	if err != nil {
		return "noanswer_mmap_sqes"
	}
	defer func() { _ = unix.Munmap(sqes) }()
	sqes[0] = opCancel
	*(*uint64)(unsafe.Pointer(&sqes[16])) = probeAimed
	*(*uint32)(unsafe.Pointer(&sqes[28])) = cancelAll
	*(*uint64)(unsafe.Pointer(&sqes[32])) = probeTag
	*(*uint32)(unsafe.Pointer(&sq[sqArray])) = 0
	atomic.StoreUint32((*uint32)(unsafe.Pointer(&sq[sqTail])), 1)
	if n, _, en := unix.Syscall6(unix.SYS_IO_URING_ENTER, fd, 1, 0, 0, 0, 0); en != 0 || n != 1 {
		return "noanswer_submit"
	}
	_ = sqMask
	for i := 0; i < 100; i++ {
		head := atomic.LoadUint32((*uint32)(unsafe.Pointer(&cq[cqHead])))
		tail := atomic.LoadUint32((*uint32)(unsafe.Pointer(&cq[cqTail])))
		if head != tail {
			off := int(cqCqes + (head&*(*uint32)(unsafe.Pointer(&cq[cqMask])))*cqeSize)
			ud := *(*uint64)(unsafe.Pointer(&cq[off]))
			res := *(*int32)(unsafe.Pointer(&cq[off+8]))
			if ud != probeTag {
				return "noanswer_other_cqe"
			}
			switch {
			case res >= 0, res == -int32(unix.ENOENT):
				return "accepted"
			case res == -int32(unix.EINVAL):
				return "rejected"
			}
			return fmt.Sprintf("unexpected_%d", res)
		}
		time.Sleep(5 * time.Millisecond)
	}
	return "noanswer_no_cqe"
}

// TestSwitchLossSWLItm98 checks the validation lane's additions without io_uring: the per-arch plan entries and the reverse count, the arm
// mapping, the identity text (from the environment the host script gives a shard) and the async-cancel probe's word (any of the documented ones).
func TestSwitchLossSWLItm98(t *testing.T) {
	for arch, want := range map[string][3]string{"arm64": {"88", "38", "8"}, "amd64": {"50", "50", "8"}} {
		got := swlPlans["itm98val@"+arch]
		have := map[string]string{}
		for _, kv := range got {
			have[kv[0]] = kv[1]
		}
		if have["CELERIS_SWLOSS_CYCLES"] != want[0] || have["CELERIS_SWLOSS_REV_CYCLES"] != want[1] || have["CELERIS_SWLOSS_CTL_CYCLES"] != want[2] {
			t.Errorf("plan itm98val@%s = %v, want fwd %s rev %s ctl %s", arch, have, want[0], want[1], want[2])
		}
	}
	p := swlParams{dirs: []string{"fwd", "rev", "none"}, handlers: []string{"async"}, clients: []string{"dial"}, cw: []string{"na"}, cycles: 88, revCycles: 38, ctlCycles: 8}
	vs, plan := swlVariants(p, true)
	got := map[string]int{}
	for _, v := range vs {
		got[v.dir] = plan[v]
	}
	if len(vs) != 3 || got["fwd"] != 88 || got["rev"] != 38 || got["none"] != 8 {
		t.Errorf("variants %v plan %v, want fwd 88 rev 38 none 8 in 3 sets", vs, got)
	}
	p.revCycles = -1
	vs, plan = swlVariants(p, true)
	for _, v := range vs {
		if v.dir == "rev" && plan[v] != 88 {
			t.Errorf("rev count with no REV_CYCLES = %d, want the fwd count 88", plan[v])
		}
	}
	for sha, want := range map[string]string{swlItm98MainSHA: "main", "0123456789abcdef0123456789abcdef01234567": "change", "": "unknown", "HEAD": "unknown",
		"0123456789ABCDEF0123456789ABCDEF01234567": "unknown", swlItm98MainSHA + "0": "unknown"} {
		if g := swlArmOf(sha); g != want {
			t.Errorf("swlArmOf(%q)=%s, want %s", sha, g, want)
		}
	}
	t.Setenv("STRESS_CELERIS_SHA", swlItm98MainSHA)
	t.Setenv("STRESS_CASE", "MAIN")
	t.Setenv("STRESS_SHARD", "3")
	if g, want := swlIdentText(), "arm=main case=MAIN arm_sha="+swlItm98MainSHA+" blk=3"; g != want {
		t.Errorf("swlIdentText()=%q, want %q", g, want)
	}
	t.Setenv("STRESS_CELERIS_SHA", "")
	t.Setenv("STRESS_CASE", "")
	t.Setenv("STRESS_SHARD", "")
	if g, want := swlIdentText(), "arm=unknown case=na arm_sha=na blk=na"; g != want {
		t.Errorf("swlIdentText() with no environment = %q, want %q", g, want)
	}
	// the plan applies the arch entries of THIS host and the environment still wins
	t.Setenv("CELERIS_SWLOSS_PLAN", "itm98val")
	if name := swlApplyPlan(t); name != "itm98val" {
		t.Errorf("swlApplyPlan = %q", name)
	}
	wantFwd, wantRev := "88", "38"
	if runtime.GOARCH == "amd64" {
		wantFwd, wantRev = "50", "50"
	}
	if os.Getenv("CELERIS_SWLOSS_CYCLES") != wantFwd || os.Getenv("CELERIS_SWLOSS_REV_CYCLES") != wantRev || os.Getenv("CELERIS_SWLOSS_DIRS") != "fwd,rev,none" ||
		os.Getenv("CELERIS_SWLOSS_CW") != "na" || os.Getenv("CELERIS_SWLOSS_BOX_MIN") != "20" {
		t.Errorf("plan itm98val on %s set cycles=%q rev=%q dirs=%q cw=%q box=%q", runtime.GOARCH, os.Getenv("CELERIS_SWLOSS_CYCLES"), os.Getenv("CELERIS_SWLOSS_REV_CYCLES"),
			os.Getenv("CELERIS_SWLOSS_DIRS"), os.Getenv("CELERIS_SWLOSS_CW"), os.Getenv("CELERIS_SWLOSS_BOX_MIN"))
	}
	atoi := func(s string) int { n, _ := strconv.Atoi(s); return n }
	if pp := swlParamsFromEnv(); pp.cycles != atoi(wantFwd) || pp.revCycles != atoi(wantRev) || pp.ctlCycles != 8 || pp.box != 20*time.Minute {
		t.Errorf("params from the plan: cycles %d rev %d box %v", pp.cycles, pp.revCycles, pp.box)
	}
	w := swlAsyncCancelProbe()
	ok := w == "accepted" || w == "rejected" || strings.HasPrefix(w, "unexpected_") || strings.HasPrefix(w, "noanswer_")
	if !ok || strings.ContainsAny(w, " \t") {
		t.Errorf("swlAsyncCancelProbe()=%q, want accepted, rejected, unexpected_N or noanswer_why", w)
	}
	t.Logf("async_cancel probe on this kernel: %s", w)
}
