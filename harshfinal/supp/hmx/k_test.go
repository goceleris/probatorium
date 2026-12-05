package hmx

// K LANE: "connection killed with a command in flight".
// Assertion: EVERY call in flight when the connection dies returns an ERROR. A call that returns success or a
// zero value is WRONG, except a retriable single idempotent call (Redis/memcached Get/Set/Delete/Incr,
// Pipeline/Tx/Watch, Postgres Query/QueryRow) whose success is verified correct (the driver retried on a new
// connection after the blackout): that is counted as retryOK, not WRONG. Postgres Exec, Commit, Rollback and
// CopyFrom cannot be retried by the driver: a nil error is WRONG.
//
// Method: a TCP proxy between the client and the real server. Per iteration: 8 goroutines prepare, the proxy
// starts HOLDING the server->client bytes, the 8 calls are issued (so each is in flight with its reply held),
// then every proxied connection is killed (FIN or RST, alternating) after releasing 0 bytes (before any reply
// byte), a random number of held bytes (mid-reply / between the replies of a multi-key reply), or all but the
// last held byte. The proxy then refuses new connections for 100 ms (a blackout), so a driver retry cannot
// succeed inside it. Results are classified; effects are verified through a control client that talks to the
// server directly.
//
// Env: HM_DRIVER=k-redis|k-pg|k-mc  HM_MODE (bare|unstarted|epoll|std|adaptive)  HM_API (pg: native|sql|sqlreg)
//      HM_PROTO (mc: text|binary)  HM_ADDR  HM_KIND  HM_ITERS (iterations per kind)  HM_CELL HM_OUT

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"database/sql"

	"github.com/goceleris/celeris"
	pg "github.com/goceleris/celeris/driver/postgres"
	mc "github.com/goceleris/celeris/driver/memcached"
	rd "github.com/goceleris/celeris/driver/redis"
)

// ---------------- proxy ----------------

// FINAL assertion (HM_KFINAL=1, bot ruling 2026-11-26): a call cut before its completion must return an error on every
// path (a Postgres call has succeeded only when its ReadyForQuery was read), `completeBeforeCut` is WRONG, and for
// Postgres the error must satisfy errors.Is(err, pg.ErrClosed) AND errors.Is(err, io.ErrUnexpectedEOF).
var kFinal = os.Getenv("HM_KFINAL") == "1"

// kAfter (HM_KAFTER=1): the 'closed AFTER the completion' kind (bot, 2026-11-26): the full reply is delivered and the
// connection is closed at once (FIN and RST). REQUIRED: the call reports its REAL result with a nil error; the NEXT call
// reports the connection loss (an error) or runs on a fresh connection, never a hang.
var kAfter = os.Getenv("HM_KAFTER") == "1"

// HM_KAFTER_MODE=gate|recorded: whether the FIRST call's outcome is a gate (a false error is WRONG) or only RECORDED (falseErrFIN / falseErrRST
// counters). Memcached and Redis: recorded; Postgres: gate while #1459 part 4 is in PR 12, recorded if it becomes a v1.6.1 issue.
// The NEXT-call rule is always a gate: an error or a correct result on a fresh connection, never a hang, never a stale or foreign result.
var kAfterRecorded = os.Getenv("HM_KAFTER_MODE") == "recorded"

// kAfterImm (HM_KAFTER_IMMEDIATE=1 with HM_KAFTER=1): the close-after kind without a hold (the reply and the close reach the client together,
// while it is still inside the call), see armImmediate.
var kAfterImm = os.Getenv("HM_KAFTER_IMMEDIATE") == "1"
var kConnLoss func(error) bool

// DIAGNOSTIC (5 Dec 2026, branch only): one client->server read of a proxied connection.
type kchunk struct {
	t      time.Time
	n      int
	incr   int
	by     int // occurrences of 'incrby' (Redis INCRBY: the diagnostic's next call)
	d1, d2 int // commands ending in ' 1\r\n' and ' 2\r\n' (memcached text: INCR with delta 1 / 2)
}

// diagNextKey marks the context of the NEXT call of the diagnostic: its INCR adds 2 where the first call's adds 1 (DIAGNOSTIC, branch only).
type diagNextKey struct{}

var diagOn = os.Getenv("HM_DIAG") == "1"

type kconn struct {
	c, s net.Conn
	mu   sync.Mutex
	held []byte
	dead bool
	in   atomic.Int64 // client->server bytes seen while the proxy holds replies (the request reached the proxy)
	fwd  atomic.Int64 // server->client bytes the proxy forwarded to the client since armHold (incl. released at kill)
	heldN atomic.Int64 // server->client bytes the proxy held back
	reqLog []byte      // client->server bytes since armHold (capped), to find which connection carried a call
	chunks []kchunk    // DIAGNOSTIC: every client->server read since the arm: time, bytes, count of 'incr' in it
	id   int
	born time.Time
	limit atomic.Int64 // when > 0: forward at most this many server->client bytes (since armLimits), then cut
	rstCut atomic.Bool
	imm    atomic.Bool // immediate close-after mode: forward at once; when the reply is complete, close at once
	immRST atomic.Bool
	acc    []byte // server->client bytes since armImmediate
}

type kproxy struct {
	ln       net.Listener
	target   string
	hold     atomic.Bool
	delay    atomic.Int64 // ms: delay every server->client forward (used to make warm-up calls overlap, one per connection)
	blackout atomic.Int64
	immDriver string // driver whose reply recogniser the immediate close-after mode uses
	mu       sync.Mutex
	conns    map[*kconn]struct{}
	all      []*kconn // connections alive at armHold or created since (for the per-call analysis)
	nextID   int
}

func newKProxy(target string) (*kproxy, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	p := &kproxy{ln: ln, target: target, conns: map[*kconn]struct{}{}}
	go p.serve()
	return p, nil
}

func (p *kproxy) addr() string { return p.ln.Addr().String() }

// armLimits gives every proxied connection a random byte limit in [lo, hi) for the server->client bytes it will
// forward from now on, and resets the counters: the connection is cut (FIN or RST) when the limit is reached.
func (p *kproxy) armLimits(rng *rand.Rand, lo, hi int, rst bool) {
	p.mu.Lock()
	for kc := range p.conns {
		kc.fwd.Store(0)
		kc.limit.Store(int64(lo + rng.IntN(hi-lo)))
		kc.rstCut.Store(rst)
	}
	p.mu.Unlock()
}

// armImmediate resets the request counters and puts every proxied connection into the immediate close-after mode.
func (p *kproxy) armImmediate(driver string, rst bool) {
	p.immDriver = driver
	p.mu.Lock()
	p.all = p.all[:0]
	for kc := range p.conns {
		kc.in.Store(0)
		kc.fwd.Store(0)
		kc.heldN.Store(0)
		kc.mu.Lock()
		kc.reqLog = kc.reqLog[:0]
		kc.chunks = kc.chunks[:0]
		kc.acc = kc.acc[:0]
		kc.mu.Unlock()
		kc.immRST.Store(rst)
		kc.imm.Store(true)
		p.all = append(p.all, kc)
	}
	p.mu.Unlock()
}

func (p *kproxy) endImmediate() {
	p.mu.Lock()
	for kc := range p.conns {
		kc.imm.Store(false)
	}
	p.mu.Unlock()
	p.blackout.Store(time.Now().Add(100 * time.Millisecond).UnixNano())
}

func (p *kproxy) clearLimits() {
	p.mu.Lock()
	for kc := range p.conns {
		kc.limit.Store(0)
	}
	p.mu.Unlock()
}

// armHold resets the request counters and starts holding replies.
func (p *kproxy) armHold() {
	p.mu.Lock()
	p.all = p.all[:0]
	for kc := range p.conns {
		kc.in.Store(0)
		kc.fwd.Store(0)
		kc.heldN.Store(0)
		kc.mu.Lock()
		kc.reqLog = kc.reqLog[:0]
		kc.chunks = kc.chunks[:0]
		kc.mu.Unlock()
		p.all = append(p.all, kc)
	}
	p.mu.Unlock()
	p.hold.Store(true)
}

// delivered returns how many proxied connections have seen request bytes since armHold.
func (p *kproxy) delivered() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for kc := range p.conns {
		if kc.in.Load() > 0 {
			n++
		}
	}
	return n
}

// ---- reply-completeness recognisers: the kill is triggered by an OBSERVED event (the bytes the proxy saw), never by a timer ----

// respSkip returns the end offset of the RESP value starting at b[pos], or -1 when the bytes end inside it.
func respSkip(b []byte, pos int) int {
	if pos >= len(b) {
		return -1
	}
	line := func(p int) (string, int) {
		i := bytes.Index(b[p:], []byte("\r\n"))
		if i < 0 {
			return "", -1
		}
		return string(b[p+1 : p+i]), p + i + 2
	}
	switch b[pos] {
	case '+', '-', ':', '_', '#', ',', '(':
		_, e := line(pos)
		return e
	case '$', '=', '!':
		l, e := line(pos)
		if e < 0 {
			return -1
		}
		n, _ := strconv.Atoi(l)
		if n < 0 {
			return e
		}
		if e+n+2 > len(b) {
			return -1
		}
		return e + n + 2
	case '*', '~', '>', '%', '|':
		l, e := line(pos)
		if e < 0 {
			return -1
		}
		n, _ := strconv.Atoi(l)
		if b[pos] == '%' || b[pos] == '|' {
			n *= 2
		}
		for i := 0; i < n; i++ {
			e = respSkip(b, e)
			if e < 0 {
				return -1
			}
		}
		return e
	}
	return len(b) // not RESP: treat as one opaque value
}

// respCount returns the number of complete top-level values and whether the bytes end exactly at a value boundary.
func respCount(b []byte) (n int, clean bool) {
	pos := 0
	for pos < len(b) {
		e := respSkip(b, pos)
		if e < 0 {
			return n, false
		}
		n++
		pos = e
	}
	return n, true
}

// pgReplyComplete: the server bytes are whole backend messages ending with ReadyForQuery.
func pgReplyComplete(h []byte) bool {
	pos, last := 0, byte(0)
	for pos < len(h) {
		if pos+5 > len(h) {
			return false
		}
		l := int(binary.BigEndian.Uint32(h[pos+1 : pos+5]))
		if l < 4 || pos+1+l > len(h) {
			return false
		}
		last = h[pos]
		pos += 1 + l
	}
	return pos == len(h) && last == 'Z'
}

// mcTextCommands counts the requests of a text-protocol request stream that expect a reply.
func mcTextCommands(b []byte) int {
	n, pos := 0, 0
	for pos < len(b) {
		i := bytes.Index(b[pos:], []byte("\r\n"))
		if i < 0 {
			break
		}
		f := strings.Fields(string(b[pos : pos+i]))
		pos += i + 2
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "set", "add", "replace", "append", "prepend", "cas":
			if len(f) >= 5 {
				l, _ := strconv.Atoi(f[4])
				pos += l + 2
			}
			if f[len(f)-1] != "noreply" {
				n++
			}
		default:
			if f[len(f)-1] != "noreply" {
				n++
			}
		}
	}
	return n
}

// mcTextReplies counts the terminal lines of a text-protocol reply stream and says whether the bytes end on a boundary.
func mcTextReplies(b []byte) (n int, clean bool) {
	pos := 0
	for pos < len(b) {
		i := bytes.Index(b[pos:], []byte("\r\n"))
		if i < 0 {
			return n, false
		}
		line := string(b[pos : pos+i])
		pos += i + 2
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		switch {
		case f[0] == "VALUE" || f[0] == "VA":
			l, _ := strconv.Atoi(f[len(f)-1])
			if f[0] == "VALUE" && len(f) >= 4 {
				l, _ = strconv.Atoi(f[3])
			} else if f[0] == "VA" && len(f) >= 2 {
				l, _ = strconv.Atoi(f[1])
			}
			if pos+l+2 > len(b) {
				return n, false
			}
			pos += l + 2
			if f[0] == "VA" {
				n++
			}
		case f[0] == "STAT":
		case line == "END" || line == "STORED" || line == "NOT_STORED" || line == "EXISTS" || line == "NOT_FOUND" || line == "DELETED" ||
			line == "TOUCHED" || line == "OK" || line == "ERROR" || line == "HD" || line == "EN" || line == "NF" || line == "NS" || line == "EX" || line == "MN" ||
			strings.HasPrefix(line, "CLIENT_ERROR") || strings.HasPrefix(line, "SERVER_ERROR") || strings.HasPrefix(line, "VERSION") ||
			strings.HasPrefix(line, "HD ") || strings.HasPrefix(line, "NF ") || strings.HasPrefix(line, "NS ") || strings.HasPrefix(line, "EX ") ||
			(len(f) == 1 && strings.Trim(f[0], "0123456789") == ""):
			n++
		}
	}
	return n, true
}

func mcQuietOp(op byte) bool {
	switch op {
	case 0x09, 0x0d, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a:
		return true
	}
	return false
}

// mcBinCount counts the non-quiet binary frames with the given magic and whether the bytes end on a frame boundary.
func mcBinCount(b []byte, magic byte) (n int, clean bool) {
	pos := 0
	for pos < len(b) {
		if pos+24 > len(b) || b[pos] != magic {
			return n, false
		}
		total := 24 + int(binary.BigEndian.Uint32(b[pos+8:pos+12]))
		if pos+total > len(b) {
			return n, false
		}
		if !mcQuietOp(b[pos+1]) {
			n++
		}
		pos += total
	}
	return n, true
}

// replyComplete says whether the server bytes h hold a COMPLETE reply to every request in req (both as seen by the proxy
// since armHold). driver: k-pg | k-redis | k-mc (HM_PROTO=binary for memcached binary).
func replyComplete(driver string, req, h []byte) bool {
	if len(h) == 0 {
		return false
	}
	switch driver {
	case "k-pg":
		return pgReplyComplete(h)
	case "k-redis":
		want, _ := respCount(req)
		got, clean := respCount(h)
		return clean && got >= max(1, want)
	case "k-mc":
		if os.Getenv("HM_PROTO") == "binary" {
			want, _ := mcBinCount(req, 0x80)
			got, clean := mcBinCount(h, 0x81)
			return clean && got >= max(1, want)
		}
		got, clean := mcTextReplies(h)
		return clean && got >= max(1, mcTextCommands(req))
	}
	return true
}

// waitReplyComplete blocks until every connection that carried a request holds a COMPLETE server reply (replyComplete),
// so that the trigger of the kill is an observed event and "the whole reply, then the close" is true however loaded the
// machine is. The 5 s is a bound on the observation, not a trigger: connections still without a complete reply then are
// counted and returned (the iteration is reported and the cell is INCONCLUSIVE).
func (p *kproxy) waitReplyComplete(driver string, firstBytesOnly bool) (incomplete int) {
	p.mu.Lock()
	list := make([]*kconn, 0, len(p.conns))
	for kc := range p.conns {
		if kc.in.Load() > 0 {
			list = append(list, kc)
		}
	}
	p.mu.Unlock()
	deadline := time.Now().Add(5 * time.Second)
	for _, kc := range list {
		for {
			kc.mu.Lock()
			ok := replyComplete(driver, kc.reqLog, kc.held)
			if firstBytesOnly {
				ok = len(kc.held) > 0
			}
			kc.mu.Unlock()
			if ok {
				break
			}
			if time.Now().After(deadline) {
				incomplete++
				break
			}
			time.Sleep(2 * time.Millisecond) // poll interval of the observation
		}
	}
	return incomplete
}

func (p *kproxy) serve() {
	for {
		c, err := p.ln.Accept()
		if err != nil {
			return
		}
		if time.Now().UnixNano() < p.blackout.Load() {
			if tc, ok := c.(*net.TCPConn); ok {
				_ = tc.SetLinger(0)
			}
			_ = c.Close()
			continue
		}
		s, err := net.DialTimeout("tcp", p.target, 2*time.Second)
		if err != nil {
			_ = c.Close()
			continue
		}
		p.mu.Lock()
		p.nextID++
		kc := &kconn{c: c, s: s, id: p.nextID, born: time.Now()}
		p.conns[kc] = struct{}{}
		p.all = append(p.all, kc)
		p.mu.Unlock()
		go func() { // client -> server
			buf := make([]byte, 64<<10)
			for {
				n, err := c.Read(buf)
				if n > 0 {
					if p.hold.Load() {
						kc.in.Add(int64(n))
					}
					kc.mu.Lock()
					if len(kc.reqLog) < 64<<10 {
						kc.reqLog = append(kc.reqLog, buf[:n]...)
					}
					if diagOn {
						kc.chunks = append(kc.chunks, kchunk{t: time.Now(), n: n, incr: bytes.Count(bytes.ToLower(buf[:n]), []byte("incr")), by: bytes.Count(bytes.ToLower(buf[:n]), []byte("incrby")), d1: bytes.Count(buf[:n], []byte(" 1\r\n")), d2: bytes.Count(buf[:n], []byte(" 2\r\n"))})
					}
					kc.mu.Unlock()
					if _, werr := s.Write(buf[:n]); werr != nil {
						break
					}
				}
				if err != nil {
					break
				}
			}
			p.drop(kc)
		}()
		go func() { // server -> client (held while p.hold)
			buf := make([]byte, 64<<10)
			for {
				n, err := s.Read(buf)
				if n > 0 {
					if d := p.delay.Load(); d > 0 {
						time.Sleep(time.Duration(d) * time.Millisecond)
					}
					kc.mu.Lock()
					if kc.dead {
						kc.mu.Unlock()
						return
					}
					if kc.imm.Load() {
						// IMMEDIATE close-after (HM_KAFTER_IMMEDIATE=1): no hold; the bytes are forwarded as they come and, the moment the
						// proxy has observed a COMPLETE reply to the requests it saw, the connection is closed (FIN, or RST once the client's
						// kernel has acknowledged every byte). The reply and the close reach the client within microseconds of each other,
						// while the client is still inside the call: the shape of a server that answers and disconnects.
						kc.acc = append(kc.acc, buf[:n]...)
						_, werr := c.Write(buf[:n])
						kc.fwd.Add(int64(n))
						if werr == nil && replyComplete(p.immDriver, kc.reqLog, kc.acc) {
							kc.dead = true
							kc.mu.Unlock()
							if tc, ok := c.(*net.TCPConn); ok && kc.immRST.Load() {
								waitSendQueueEmpty(c, 2*time.Second)
								_ = tc.SetLinger(0)
							}
							p.drop(kc)
							return
						}
						kc.mu.Unlock()
						if werr != nil {
							break
						}
					} else if p.hold.Load() {
						kc.held = append(kc.held, buf[:n]...)
						kc.heldN.Add(int64(n))
						kc.mu.Unlock()
					} else if lim := kc.limit.Load(); lim > 0 && kc.fwd.Load()+int64(n) >= lim {
						// controlled byte count: forward exactly up to the limit, then cut the connection
						rem := int(lim - kc.fwd.Load())
						if rem > 0 {
							_, _ = c.Write(buf[:rem])
							kc.fwd.Add(int64(rem))
						}
						kc.dead = true
						kc.mu.Unlock()
						if tc, ok := c.(*net.TCPConn); ok && kc.rstCut.Load() {
							_ = tc.SetLinger(0)
						}
						p.drop(kc)
						return
					} else {
						_, werr := c.Write(buf[:n])
						kc.fwd.Add(int64(n))
						kc.mu.Unlock()
						if werr != nil {
							break
						}
					}
				}
				if err != nil {
					break
				}
			}
			p.drop(kc)
		}()
	}
}

func (p *kproxy) drop(kc *kconn) {
	kc.mu.Lock()
	kc.dead = true
	kc.mu.Unlock()
	_ = kc.c.Close()
	_ = kc.s.Close()
	p.mu.Lock()
	delete(p.conns, kc)
	p.mu.Unlock()
}

// trace reports, for a request marker, which proxied connections carried it, how many request bytes each saw and
// how many reply bytes the PROXY forwarded to the client on it before the close (the proxy's own log).
func (p *kproxy) trace(marker string) (desc string, nconns int, anyFwd bool) {
	p.mu.Lock()
	all := append([]*kconn(nil), p.all...)
	p.mu.Unlock()
	var parts []string
	for _, kc := range all {
		kc.mu.Lock()
		has := strings.Contains(string(kc.reqLog), marker)
		kc.mu.Unlock()
		if has {
			nconns++
			f := kc.fwd.Load()
			if f > 0 {
				anyFwd = true
			}
			parts = append(parts, fmt.Sprintf("conn#%d(req=%dB fwd-to-client=%dB held=%dB)", kc.id, kc.in.Load(), f, kc.heldN.Load()))
		}
	}
	return strings.Join(parts, " + "), nconns, anyFwd
}

// diagDump (DIAGNOSTIC, branch only, decides nothing): for one incr next call prints the first call's result and return time, the next call's result, and
// every proxied connection that carried the marker or was accepted since the iteration started: accept time, and each read (time, bytes, incr count), all in
// milliseconds since the release of the first calls.
func (p *kproxy) diagDump(marker string, it, g int, startAt, firstRet time.Time, first, next kres, key string, before, after int, pass bool) {
	ms := func(t time.Time) float64 { return float64(t.Sub(startAt).Microseconds()) / 1000 }
	p.mu.Lock()
	all := append([]*kconn(nil), p.all...)
	p.mu.Unlock()
	var parts []string
	for _, kc := range all {
		kc.mu.Lock()
		has := strings.Contains(string(kc.reqLog), marker)
		fresh := !kc.born.Before(startAt)
		var cs []string
		for _, c := range kc.chunks {
			cs = append(cs, fmt.Sprintf("%.2f:%dB:incr%d:d1=%d:d2=%d:by=%d", ms(c.t), c.n, c.incr, c.d1, c.d2, c.by))
		}
		kc.mu.Unlock()
		if has || fresh {
			parts = append(parts, fmt.Sprintf("conn#%d{marker=%v born=%.2f fwd=%dB reads=[%s]}", kc.id, has, ms(kc.born), kc.fwd.Load(), strings.Join(cs, " ")))
		}
	}
	fe := "nil"
	if first.err != nil {
		fe = fmt.Sprintf("%q", first.err.Error())
	}
	ne := "nil"
	if next.err != nil {
		ne = fmt.Sprintf("%q", next.err.Error())
	}
	fmt.Printf("HMDIAG it=%d g=%d pass=%v first_err=%s first_val=%v first_ret_ms=%.2f next_err=%s next_val=%v key=%q before=%d after=%d conns: %s\n",
		it, g, pass, fe, first.val, ms(firstRet), ne, next.val, key, before, after, strings.Join(parts, " "))
}

// kill closes every proxied connection. relMode: 0 release nothing, 1 release a random part of the held bytes,
// 2 release all but the last held byte. rst: close with RST instead of FIN. Returns the held-bytes total.
func (p *kproxy) kill(relMode int, rst bool, rng *rand.Rand) (heldTotal int) {
	p.mu.Lock()
	list := make([]*kconn, 0, len(p.conns))
	for kc := range p.conns {
		list = append(list, kc)
	}
	p.mu.Unlock()
	for _, kc := range list {
		kc.mu.Lock()
		kc.dead = true
		h := kc.held
		kc.held = nil
		kc.mu.Unlock()
		heldTotal += len(h)
		n := 0
		switch relMode {
		case 1:
			if len(h) > 0 {
				n = rng.IntN(len(h))
			}
		case 2:
			if len(h) > 0 {
				n = len(h) - 1
			}
		case 3: // closed AFTER the completion: the whole reply, then the close at once
			n = len(h)
		}
		if n > 0 {
			_ = kc.c.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
			_, _ = kc.c.Write(h[:n])
			kc.fwd.Add(int64(n))
		}
		if tc, ok := kc.c.(*net.TCPConn); ok && rst {
			if relMode == 3 { // observed event: every released byte was acknowledged by the client's kernel, so the RST cannot discard part of the reply
				waitSendQueueEmpty(kc.c, 5*time.Second)
			}
			_ = tc.SetLinger(0)
		}
		_ = kc.c.Close()
		_ = kc.s.Close()
		p.mu.Lock()
		delete(p.conns, kc)
		p.mu.Unlock()
	}
	p.blackout.Store(time.Now().Add(100 * time.Millisecond).UnixNano())
	p.hold.Store(false)
	return heldTotal
}

// ---------------- generic driver of the lane ----------------

type kres struct {
	err error
	ok  bool   // success was returned
	bad string // a non-empty description = the success is WRONG whatever it was (zero value, truncated, ...)
	val any
}

type kcase struct {
	name      string
	retriable bool
	prep      func(g, it int) error                     // before the hold (on the connection that will be killed)
	call      func(ctx context.Context, g, it int) kres // the call in flight at the kill
	multiRT   bool                                      // the call needs several round trips (the next request is sent only after a reply): a single "complete reply" does not exist, the trigger is the first reply bytes
	warmSame  bool                                      // closed-after-completion: warm each connection with this kind's own call (extended statements prepared, one round trip)
	tag       func(g, it int) string                    // marker of the request text, to trace the call through the proxy
	verify    func(g, it int, r kres) string            // for a success: "" = effect verified (retry-ok), else WRONG text
	peek      func(g, it int) string                    // SUPPLEMENTARY RUN: the key's value as the control client reads it (the incr kind only)
}

type kstat struct {
	iters, calls, errs, retryOK, wrong, hangs, slow, prepFail, undelivered, nilNoReq, nilFwd, nilZeroFwd, completeBefore, falseFIN, falseRST, noReply, nilErr, wrongErrKind, nextOK atomic.Int64
	mu                                                       sync.Mutex
	samples                                                  []string
	nextOKs                                                  []string // SUPPLEMENTARY RUN: the first values of the next calls of the incr kind that passed
	errcls                                                   map[string]int
}

func (k *kstat) sample(s string) {
	k.mu.Lock()
	if len(k.samples) < 6 {
		k.samples = append(k.samples, s)
	}
	k.mu.Unlock()
}

// sampleOK keeps the first three passing next calls of the incr kind (SUPPLEMENTARY RUN), so the log shows the values.
func (k *kstat) sampleOK(s string) {
	k.mu.Lock()
	if len(k.nextOKs) < 3 {
		k.nextOKs = append(k.nextOKs, s)
	}
	k.mu.Unlock()
}

func (k *kstat) cls(err error) {
	s := err.Error()
	if len(s) > 90 {
		s = s[:90]
	}
	b := []byte(s)
	for i := range b {
		if b[i] >= '0' && b[i] <= '9' {
			b[i] = '#'
		}
	}
	k.mu.Lock()
	if k.errcls == nil {
		k.errcls = map[string]int{}
	}
	k.errcls[string(b)]++
	k.mu.Unlock()
}

// warmConns makes the client hold 8 live connections to the proxy (one per goroutine) before the calls are issued:
// without it, the calls of every iteration after the first would start with a dial + handshake under the hold,
// and the kill would hit the handshake instead of the command.
func warmConns(px *kproxy, warm func(g int) error) {
	if warm == nil {
		return
	}
	px.delay.Store(40)
	var ww sync.WaitGroup
	for g := 0; g < 8; g++ {
		ww.Add(1)
		go func(g int) {
			defer ww.Done()
			for try := 0; try < 40; try++ {
				if err := warm(g); err == nil {
					return
				} else if try == 39 || (g == 0 && os.Getenv("HM_KDEBUG") == "1") {
					fmt.Printf("HMK warm-up error g=%d try=%d t=%s: %v\n", g, try, time.Now().Format("15:04:05.000"), err)
				}
				time.Sleep(25 * time.Millisecond)
			}
		}(g)
	}
	ww.Wait()
	px.delay.Store(0)
}

func runK(t *testing.T, label string, px *kproxy, cases []kcase, iters int, warm func(g int) error) {
	rng := rand.New(rand.NewPCG(7, uint64(time.Now().UnixNano())))
	stopAfterHang := 0
	for _, kc := range cases {
		st := &kstat{}
		for it := 0; it < iters && stopAfterHang < 3; it++ {
			if kAfter && kc.warmSame {
				warmConns(px, func(g int) error {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					return kc.call(ctx, g, it).err
				})
			} else {
				warmConns(px, warm)
			}
			// prepare (retry while the blackout of the previous kill lasts)
			var pw sync.WaitGroup
			var prepOK atomic.Int64
			for g := 0; g < 8; g++ {
				pw.Add(1)
				go func(g int) {
					defer pw.Done()
					for try := 0; try < 60; try++ {
						if kc.prep == nil {
							prepOK.Add(1)
							return
						}
						if err := kc.prep(g, it); err == nil {
							prepOK.Add(1)
							return
						} else if try == 59 {
							st.sample(fmt.Sprintf("prep error (it=%d g=%d): %v", it, g, err))
						}
						time.Sleep(25 * time.Millisecond)
					}
				}(g)
			}
			pwd := make(chan struct{})
			go func() { pw.Wait(); close(pwd) }()
			select {
			case <-pwd:
			case <-time.After(30 * time.Second):
				buf := make([]byte, 8<<20)
				n := runtime.Stack(buf, true)
				_ = os.WriteFile(os.Getenv("HM_OUT")+"/hang-stack-"+os.Getenv("HM_CELL")+".txt", buf[:n], 0o644)
				fmt.Printf("HMK label=%s kind=%s iters=%d PREP-HANG: the preparation of iteration %d did not finish in 30 s (goroutine dump written)\n", label, kc.name, st.iters.Load(), it)
				os.Exit(3)
			}
			if prepOK.Load() < 8 {
				st.prepFail.Add(1)
			}
			// hold, release the 8 calls, let the requests reach the server, kill
			if kAfter && kAfterImm {
				px.armImmediate(os.Getenv("HM_DRIVER"), (it/3)%2 == 1)
			} else {
				px.armHold()
			}
			start := make(chan struct{})
			var startAt time.Time
			firstRet := make([]time.Time, 8)
			res := make([]kres, 8)
			took := make([]time.Duration, 8)
			var done sync.WaitGroup
			var killedAt atomic.Int64
			for g := 0; g < 8; g++ {
				done.Add(1)
				go func(g int) {
					defer done.Done()
					defer func() {
						if rec := recover(); rec != nil {
							res[g] = kres{bad: fmt.Sprintf("PANIC: %v", rec)}
						}
					}()
					<-start
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					t0 := time.Now()
					res[g] = kc.call(ctx, g, it)
					firstRet[g] = time.Now()
					if ka := killedAt.Load(); ka != 0 {
						took[g] = time.Duration(time.Now().UnixNano() - ka)
					}
					_ = t0
				}(g)
			}
			startAt = time.Now()
			close(start)
			if kAfter && kAfterImm {
				killedAt.Store(time.Now().UnixNano()) // nothing to kill: the proxy closes each connection when its reply is complete
			} else {
			// wait until all 8 requests have reached the server side of the proxy (a request that was never
			// delivered is not "in flight": the driver may then retry it safely), then give the server 4 ms
			if os.Getenv("HM_KBLIND") == "1" { // the first (flawed) version: a blind 12 ms timer, kept to reproduce the false positive
				time.Sleep(8 * time.Millisecond)
			}
			for w := 0; w < 400 && px.delivered() < 8 && os.Getenv("HM_KBLIND") != "1"; w++ {
				time.Sleep(5 * time.Millisecond)
			}
			if px.delivered() < 8 {
				st.undelivered.Add(int64(8 - px.delivered()))
			}
			relMode := it % 3
			if kAfter {
				relMode = 3
			}
			// the trigger of the kill is an OBSERVED event, not a timer: all 8 requests were seen by the proxy (above) and, unless
			// the kill releases nothing, every connection holds a complete server reply (the release is then a true cut of a whole
			// reply or the whole reply followed by the close). HM_KTIMER=1 restores the earlier 4 ms timer (kept to reproduce).
			if os.Getenv("HM_KTIMER") == "1" {
				time.Sleep(4 * time.Millisecond)
			} else if relMode != 0 {
				if n := px.waitReplyComplete(os.Getenv("HM_DRIVER"), kc.multiRT); n > 0 {
					st.noReply.Add(int64(n))
					fmt.Printf("HMK note: iteration %d: %d connection(s) without an observed complete reply after 5 s (trigger not observed: INCONCLUSIVE)\n", it, n)
				}
			}
			killedAt.Store(time.Now().UnixNano())
			px.kill(relMode, (it/3)%2 == 1, rng)
			}
			fin := make(chan struct{})
			go func() { done.Wait(); close(fin) }()
			select {
			case <-fin:
			case <-time.After(12 * time.Second):
				st.hangs.Add(1)
				stopAfterHang++
				st.sample(fmt.Sprintf("HANG: calls still running 12 s after the kill (iteration %d)", it))
				continue
			}
			if kAfter && kAfterImm {
				px.endImmediate()
			}
			st.iters.Add(1)
			for g := 0; g < 8; g++ {
				st.calls.Add(1)
				r := res[g]
				if r.err == nil && !strings.HasPrefix(r.bad, "PANIC") {
					st.nilErr.Add(1) // the call returned a nil error (in a cut cell: a call that did not report the connection loss)
				}
				if took[g] > time.Second {
					st.slow.Add(1)
				}
				switch {
				case kAfter && !strings.HasPrefix(r.bad, "PANIC"):
					switch {
					case r.err != nil:
						if (it/3)%2 == 1 {
							st.falseRST.Add(1)
						} else {
							st.falseFIN.Add(1)
						}
						if kAfterRecorded {
							continue
						}
						st.wrong.Add(1)
						st.sample(fmt.Sprintf("[%s it=%d g=%d close-after/%v] FALSE ERROR: the complete reply was delivered and the connection closed at once, the call must report its real result with a nil error, got: %v", kc.name, it, g, (it/3)%2 == 1, r.err))
					case r.bad != "":
						st.wrong.Add(1)
						st.sample(fmt.Sprintf("[%s it=%d g=%d close-after/%v] wrong result after a complete reply: %s", kc.name, it, g, (it/3)%2 == 1, r.bad))
					default:
						st.completeBefore.Add(1) // here: success with the real result (reported as completeBeforeCut = closedAfterOK)
					}
				case strings.HasPrefix(r.bad, "PANIC"):
					st.wrong.Add(1)
					st.sample(r.bad)
				case r.err != nil && kFinal && kConnLoss != nil && !kConnLoss(r.err):
					st.wrong.Add(1)
					st.wrongErrKind.Add(1)
					st.sample(fmt.Sprintf("[%s it=%d g=%d kill=%d/%v] returned an error that is not the connection-loss error (want errors.Is closed-connection AND io.ErrUnexpectedEOF): %v", kc.name, it, g, it%3, (it/3)%2 == 1, r.err))
				case r.err != nil:
					st.errs.Add(1)
					st.cls(r.err)
					if r.bad != "" { // error AND garbage is fine; ignore
						_ = r.bad
					}
				case r.bad != "":
					st.wrong.Add(1)
					st.sample(fmt.Sprintf("[%s it=%d g=%d kill=%d/%v] returned success: %s", kc.name, it, g, it%3, (it/3)%2 == 1, r.bad))
				case !r.ok:
					st.errs.Add(1)
				default:
					if kc.retriable {
						msg := kc.verify(g, it, r)
						if msg == "" && kc.tag != nil {
							// a success is only a retry if a SECOND connection saw the request; one connection that saw it
							// (and whose reply the proxy held back) means the success was returned with no reply at all
							d, n, fw := px.trace(kc.tag(g, it))
							if n <= 1 && !fw {
								msg = fmt.Sprintf("success returned with no reply and no retry: the request was seen on %d connection(s): %s", n, d)
							} else if n <= 1 {
								// reply bytes did reach the client and the data verified complete and correct: the call
								// completed on its own connection just before the cut (e.g. only the last byte of ReadyForQuery was cut)
								if kFinal {
									st.wrong.Add(1)
									st.sample(fmt.Sprintf("[%s it=%d g=%d kill=%d/%v] complete result returned with a nil error although the connection died before the completion (ReadyForQuery not read): %s", kc.name, it, g, it%3, (it/3)%2 == 1, d))
									continue
								}
								st.completeBefore.Add(1)
								continue
							}
						}
						if msg == "" {
							st.retryOK.Add(1)
						} else {
							st.wrong.Add(1)
							st.sample(fmt.Sprintf("[%s it=%d g=%d kill=%d/%v] returned success without the effect: %s", kc.name, it, g, it%3, (it/3)%2 == 1, msg))
						}
					} else {
						st.wrong.Add(1)
						tr := ""
						if kc.tag != nil {
							d, n, fw := px.trace(kc.tag(g, it))
							if n == 0 {
								st.nilNoReq.Add(1)
							} else if fw {
								st.nilFwd.Add(1)
							} else {
								st.nilZeroFwd.Add(1)
							}
							tr = fmt.Sprintf(" proxy-trace: request seen on %d connection(s): %s", n, d)
						}
						st.sample(fmt.Sprintf("[%s it=%d g=%d kill=%d/%v] returned nil (success) for a call in flight when the connection died; value=%v%s", kc.name, it, g, it%3, (it/3)%2 == 1, r.val, tr))
					}
				}
			}
			if kAfter { // the NEXT call: an error (connection loss) or a fresh connection, never a hang
				var nw sync.WaitGroup
				var nhang atomic.Int64
				// SUPPLEMENTARY RUN: how many proxied connections carried the request of the incr kind before the next call
				var seenBefore [8]int
				for g := 0; g < 8 && kc.name == "incr" && kc.peek != nil && kc.tag != nil; g++ {
					_, seenBefore[g], _ = px.trace(kc.tag(g, it))
				}
				for g := 0; g < 8; g++ {
					nw.Add(1)
					go func(g int) {
						defer nw.Done()
						done := make(chan kres, 1)
						go func() {
							ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
							defer cancel()
							if diagOn {
								ctx = context.WithValue(ctx, diagNextKey{}, true)
							}
							defer func() { recover() }()
							done <- kc.call(ctx, g, it)
						}()
						select {
						case r2 := <-done:
							if r2.err == nil {
								st.nextOK.Add(1) // the next call got through with a nil error
							}
							if kc.name == "incr" && kc.peek != nil && kc.tag != nil {
								// AMENDED RULE of the supplementary run, the incr kind only: a success must have been executed by the server on a
								// connection other than the killed one, must return 102, and the key must hold 102 (see k_incrnext_test.go)
								tr, nafter, _ := px.trace(kc.tag(g, it))
								key := ""
								if r2.err == nil {
									key = kc.peek(g, it)
								}
								kind, why := incrNextVerdict(r2.err, fmt.Sprint(r2.val), key, nafter > seenBefore[g])
								detail := fmt.Sprintf("returned %v, key holds %q, request on %d conn(s) before, %d after: %s", r2.val, key, seenBefore[g], nafter, tr)
								if diagOn {
									px.diagDump(kc.tag(g, it), it, g, startAt, firstRet[g], res[g], r2, key, seenBefore[g], nafter, kind == incrNextPass)
								}
								if r2.bad != "" || (r2.ok && kc.retriable && kind == incrNextFail) {
									st.wrong.Add(1)
									st.sample(fmt.Sprintf("[%s it=%d g=%d next-call] stale or wrong result on the call after a close-after-completion: %s%s; %s", kc.name, it, g, r2.bad, detail, why))
								} else if kind == incrNextPass {
									st.sampleOK(fmt.Sprintf("[%s it=%d g=%d] %s", kc.name, it, g, detail))
								}
							} else if r2.bad != "" || (r2.ok && r2.err == nil && kc.verify != nil && kc.retriable && kc.verify(g, it, r2) != "") {
								st.wrong.Add(1)
								st.sample(fmt.Sprintf("[%s it=%d g=%d next-call] stale or wrong result on the call after a close-after-completion: %s", kc.name, it, g, r2.bad))
							}
						case <-time.After(10 * time.Second):
							nhang.Add(1)
						}
					}(g)
				}
				nw.Wait()
				if nhang.Load() > 0 {
					st.hangs.Add(nhang.Load())
					st.sample(fmt.Sprintf("HANG: the call after a close-after-completion did not return in 10 s (iteration %d, %d goroutines)", it, nhang.Load()))
				}
			}
			time.Sleep(110 * time.Millisecond) // let the blackout pass
		}
		fmt.Printf("HMK label=%s kind=%s iters=%d calls=%d errors=%d retryOK=%d WRONG=%d hangs=%d slow=%d prepFail=%d undelivered=%d nilNoReqSeen=%d nilReplyForwarded=%d nilZeroBytesForwarded=%d completeBeforeCut=%d falseErrFIN=%d falseErrRST=%d noReplyObserved=%d nilErrReturned=%d wrongErrKind=%d race=%v nextOK=%d\n",
			label, kc.name, st.iters.Load(), st.calls.Load(), st.errs.Load(), st.retryOK.Load(), st.wrong.Load(), st.hangs.Load(), st.slow.Load(), st.prepFail.Load(), st.undelivered.Load(), st.nilNoReq.Load(), st.nilFwd.Load(), st.nilZeroFwd.Load(), st.completeBefore.Load(), st.falseFIN.Load(), st.falseRST.Load(), st.noReply.Load(), st.nilErr.Load(), st.wrongErrKind.Load(), raceEnabled, st.nextOK.Load())
		for _, s := range st.samples {
			if len(s) > 420 {
				s = s[:420] + "..."
			}
			fmt.Println("HMK wrong:", s)
		}
		for _, s := range st.nextOKs {
			fmt.Println("HMK next-call-ok:", s)
		}
		type kv struct {
			s string
			n int
		}
		var l []kv
		for s, n := range st.errcls {
			l = append(l, kv{s, n})
		}
		for i := 0; i < len(l); i++ {
			for j := i + 1; j < len(l); j++ {
				if l[j].n > l[i].n {
					l[i], l[j] = l[j], l[i]
				}
			}
		}
		for i, e := range l {
			if i >= 3 {
				break
			}
			fmt.Printf("HMK errclass [%s] %d x %s\n", kc.name, e.n, e.s)
		}
		if st.wrong.Load() > 0 || st.hangs.Load() > 0 {
			t.Fail()
		}
	}
}

func kWant(env string) map[string]bool {
	m := map[string]bool{}
	for _, s := range strings.Split(os.Getenv(env), ",") {
		if s = strings.TrimSpace(s); s != "" {
			m[s] = true
		}
	}
	return m
}

type celerisSrv struct{ srv *celeris.Server }

func kServer(t *testing.T, mode string) *celerisSrv {
	h := &harness{}
	srv := startServer(t, mode, h)
	return &celerisSrv{srv: srv}
}

// ---------------- Redis ----------------

func TestKRedis(t *testing.T) {
	if os.Getenv("HM_DRIVER") != "k-redis" {
		t.Skip("HM_DRIVER!=k-redis")
	}
	mode, addr := os.Getenv("HM_MODE"), os.Getenv("HM_ADDR")
	iters := envInt("HM_ITERS", 800)
	px, err := newKProxy(addr)
	if err != nil {
		t.Fatal(err)
	}
	ks := kServer(t, mode)
	var opts []rd.Option
	if ks.srv != nil {
		opts = append(opts, rd.WithEngine(ks.srv))
	}
	cl, err := rd.NewClient(px.addr(), opts...)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	ctl, err := rd.NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer ctl.Close()
	bg := context.Background()
	prefix := fmt.Sprintf("k%d", time.Now().UnixNano()%1e9)
	pad := padStr(24000, 'x')
	key := func(g int) string { return fmt.Sprintf("%s-g%d", prefix, g) }
	val := func(g int) string { return fmt.Sprintf("v-%s-%d|%s", prefix, g, pad) }
	// warm up: 8 pooled connections through the proxy
	for g := 0; g < 8; g++ {
		_ = ctl.Set(bg, key(g), val(g), 0)
		_ = ctl.Set(bg, key(g)+"b", val(g)+"b", 0)
		_ = ctl.Set(bg, key(g)+"c", val(g)+"c", 0)
	}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) { defer wg.Done(); _, _ = cl.Get(bg, key(g)) }(g)
	}
	wg.Wait()
	want := kWant("HM_KIND")
	use := func(n string) bool { return len(want) == 0 || want[n] }
	var cases []kcase
	if use("get") {
		cases = append(cases, kcase{name: "get", retriable: true,
			prep: func(g, it int) error { return ctl.Set(bg, key(g), val(g), 0) },
			call: func(ctx context.Context, g, it int) kres {
				v, err := cl.Get(ctx, key(g))
				if err != nil {
					return kres{err: err}
				}
				if v != val(g) {
					return kres{ok: true, bad: fmt.Sprintf("Get returned %.40q (len %d) with a nil error", v, len(v))}
				}
				return kres{ok: true, val: len(v)}
			},
			verify: func(g, it int, r kres) string { return "" }})
	}
	if use("set") {
		cases = append(cases, kcase{name: "set", retriable: true, tag: func(g, it int) string { return fmt.Sprintf("new-%d-%d|", it, g) },
			prep: func(g, it int) error { return ctl.Set(bg, key(g), "old", 0) },
			call: func(ctx context.Context, g, it int) kres {
				if err := cl.Set(ctx, key(g), fmt.Sprintf("new-%d-%d|%s", it, g, pad), 0); err != nil {
					return kres{err: err}
				}
				return kres{ok: true}
			},
			verify: func(g, it int, r kres) string {
				v, err := ctl.Get(bg, key(g))
				if err != nil || v != fmt.Sprintf("new-%d-%d|%s", it, g, pad) {
					return fmt.Sprintf("Set returned nil but the key holds %.30q (%v)", v, err)
				}
				return ""
			}})
	}
	if use("incr") {
		cases = append(cases, kcase{name: "incr", retriable: true, tag: func(g, it int) string { return key(g) + "n" },
			prep: func(g, it int) error { return ctl.Set(bg, key(g)+"n", "100", 0) },
			call: func(ctx context.Context, g, it int) kres {
				var v int64
				var err error
				if ctx.Value(diagNextKey{}) != nil {
					v, err = cl.IncrBy(ctx, key(g)+"n", 2)
				} else {
					v, err = cl.Incr(ctx, key(g)+"n")
				}
				if err != nil {
					return kres{err: err}
				}
				return kres{ok: true, val: v}
			},
			verify: func(g, it int, r kres) string {
				s, _ := ctl.Get(bg, key(g)+"n")
				if r.val != int64(101) || s != "101" {
					return fmt.Sprintf("Incr returned %v, the key holds %q (want 101 / 101)", r.val, s)
				}
				return ""
			},
			peek: func(g, it int) string { s, _ := ctl.Get(bg, key(g)+"n"); return s }})
	}
	if use("pipeline") {
		cases = append(cases, kcase{name: "pipeline", retriable: true,
			prep: func(g, it int) error { return ctl.Set(bg, key(g), val(g), 0) }, // a previous kind (set) rewrote the key
			call: func(ctx context.Context, g, it int) kres {
				p := cl.Pipeline()
				a, b, c := p.Get(key(g)), p.Get(key(g)+"b"), p.Get(key(g)+"c")
				err := p.Exec(ctx)
				if err != nil {
					p.Release()
					return kres{err: err}
				}
				va, ea := a.Result()
				vb, eb := b.Result()
				vc, ec := c.Result()
				p.Release()
				if ea != nil || eb != nil || ec != nil || va != val(g) || vb != val(g)+"b" || vc != val(g)+"c" {
					return kres{ok: true, bad: fmt.Sprintf("Pipeline.Exec returned nil; results %.20q/%v %.20q/%v %.20q/%v", va, ea, vb, eb, vc, ec)}
				}
				return kres{ok: true}
			},
			verify: func(g, it int, r kres) string { return "" }})
	}
	txBody := func(ctx context.Context, g int, tx *rd.Tx) error {
		s := tx.Set(key(g)+"t", "tx|"+pad, 0)
		a := tx.Get(key(g))
		if err := tx.Exec(ctx); err != nil {
			return err
		}
		if r, e := s.Result(); e != nil || r != "OK" {
			return fmt.Errorf("BADOK %q %v", r, e)
		}
		if v, e := a.Result(); e != nil || v != val(g) {
			return fmt.Errorf("BADVAL %.30q %v", v, e)
		}
		return nil
	}
	if use("tx") {
		cases = append(cases, kcase{name: "tx", retriable: true,
			prep: func(g, it int) error { return ctl.Set(bg, key(g), val(g), 0) },
			call: func(ctx context.Context, g, it int) kres {
				tx, err := cl.TxPipeline(ctx)
				if err != nil {
					return kres{err: err}
				}
				err = txBody(ctx, g, tx)
				_ = tx.Discard()
				if err != nil {
					if strings.HasPrefix(err.Error(), "BAD") {
						return kres{ok: true, bad: "Tx.Exec returned nil but " + err.Error()}
					}
					return kres{err: err}
				}
				return kres{ok: true}
			},
			verify: func(g, it int, r kres) string { return "" }})
	}
	if use("watch") {
		cases = append(cases, kcase{name: "watch", retriable: true, multiRT: true,
			prep: func(g, it int) error { return ctl.Set(bg, key(g), val(g), 0) },
			call: func(ctx context.Context, g, it int) kres {
				err := cl.Watch(ctx, func(tx *rd.Tx) error { return txBody(ctx, g, tx) }, key(g))
				if err != nil {
					if strings.HasPrefix(err.Error(), "BAD") {
						return kres{ok: true, bad: "Watch/Exec returned nil but " + err.Error()}
					}
					return kres{err: err}
				}
				return kres{ok: true}
			},
			verify: func(g, it int, r kres) string { return "" }})
	}
	const bigN = 100
	bigKey := func(i int) string { return fmt.Sprintf("%s-big%d", prefix, i) }
	bigVal := func(i int) string { return fmt.Sprintf("B%d|%s", i, pad) }
	if use("mget-big") || use("hgetall-big") {
		for i := 0; i < bigN; i++ {
			_ = ctl.Set(bg, bigKey(i), bigVal(i), 0)
			_, _ = ctl.Do(bg, "HSET", prefix+"-bigh", fmt.Sprintf("f%d", i), bigVal(i))
		}
	}
	if use("mget-big") { // a 2.4 MB reply cut mid-reply
		cases = append(cases, kcase{name: "mget-big", retriable: true,
			call: func(ctx context.Context, g, it int) kres {
				ks := make([]string, bigN)
				for i := range ks {
					ks[i] = bigKey(i)
				}
				vs, err := cl.MGet(ctx, ks...)
				if err != nil {
					return kres{err: err}
				}
				if len(vs) != bigN {
					return kres{ok: true, bad: fmt.Sprintf("MGet returned %d of %d values with a nil error (truncated reply looks complete)", len(vs), bigN)}
				}
				for i, v := range vs {
					if v != bigVal(i) {
						return kres{ok: true, bad: fmt.Sprintf("MGet value %d is %.30q (len %d) with a nil error", i, v, len(v))}
					}
				}
				return kres{ok: true}
			},
			verify: func(g, it int, r kres) string { return "" }})
	}
	if use("hgetall-big") {
		cases = append(cases, kcase{name: "hgetall-big", retriable: true,
			call: func(ctx context.Context, g, it int) kres {
				v, err := cl.Do(ctx, "HGETALL", prefix+"-bigh")
				if err != nil {
					return kres{err: err}
				}
				m := hgetallMap(v)
				if len(m) != bigN {
					return kres{ok: true, bad: fmt.Sprintf("HGETALL returned %d of %d fields with a nil error (truncated reply looks complete)", len(m), bigN)}
				}
				for i := 0; i < bigN; i++ {
					if m[fmt.Sprintf("f%d", i)] != bigVal(i) {
						return kres{ok: true, bad: fmt.Sprintf("HGETALL field f%d wrong with a nil error", i)}
					}
				}
				return kres{ok: true}
			},
			verify: func(g, it int, r kres) string { return "" }})
	}
	runK(t, "redis-"+mode, px, cases, iters, func(g int) error { _, err := cl.Get(bg, key(g)); return err })
}

// ---------------- memcached ----------------

func TestKMC(t *testing.T) {
	if os.Getenv("HM_DRIVER") != "k-mc" {
		t.Skip("HM_DRIVER!=k-mc")
	}
	mode, addr := os.Getenv("HM_MODE"), os.Getenv("HM_ADDR")
	iters := envInt("HM_ITERS", 800)
	px, err := newKProxy(addr)
	if err != nil {
		t.Fatal(err)
	}
	ks := kServer(t, mode)
	var opts, copts []mc.Option
	if os.Getenv("HM_PROTO") == "binary" {
		opts = append(opts, mc.WithProtocol(mc.ProtocolBinary))
		copts = append(copts, mc.WithProtocol(mc.ProtocolBinary))
	}
	if ks.srv != nil {
		opts = append(opts, mc.WithEngine(ks.srv))
	}
	cl, err := mc.NewClient(px.addr(), opts...)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	ctl, err := mc.NewClient(addr, copts...)
	if err != nil {
		t.Fatal(err)
	}
	defer ctl.Close()
	bg := context.Background()
	prefix := fmt.Sprintf("k%d", time.Now().UnixNano()%1e9)
	pad := padStr(24000, 'x')
	key := func(g int) string { return fmt.Sprintf("%s-g%d", prefix, g) }
	val := func(g int) string { return fmt.Sprintf("v-%s-%d|%s", prefix, g, pad) }
	for g := 0; g < 8; g++ {
		_ = ctl.Set(bg, key(g), val(g), 0)
		_ = ctl.Set(bg, key(g)+"b", val(g)+"b", 0)
		_ = ctl.Set(bg, key(g)+"c", val(g)+"c", 0)
	}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) { defer wg.Done(); _, _ = cl.Get(bg, key(g)) }(g)
	}
	wg.Wait()
	want := kWant("HM_KIND")
	use := func(n string) bool { return len(want) == 0 || want[n] }
	var cases []kcase
	if use("get") {
		cases = append(cases, kcase{name: "get", retriable: true,
			prep: func(g, it int) error { return ctl.Set(bg, key(g), val(g), 0) },
			call: func(ctx context.Context, g, it int) kres {
				v, err := cl.Get(ctx, key(g))
				if err != nil {
					return kres{err: err}
				}
				if v != val(g) {
					return kres{ok: true, bad: fmt.Sprintf("Get returned %.40q (len %d) with a nil error", v, len(v))}
				}
				return kres{ok: true}
			},
			verify: func(g, it int, r kres) string { return "" }})
	}
	if use("set") {
		cases = append(cases, kcase{name: "set", retriable: true, tag: func(g, it int) string { return fmt.Sprintf("new-%d-%d|", it, g) },
			prep: func(g, it int) error { return ctl.Set(bg, key(g), "old", 0) },
			call: func(ctx context.Context, g, it int) kres {
				if err := cl.Set(ctx, key(g), fmt.Sprintf("new-%d-%d|%s", it, g, pad), 0); err != nil {
					return kres{err: err}
				}
				return kres{ok: true}
			},
			verify: func(g, it int, r kres) string {
				v, err := ctl.Get(bg, key(g))
				if err != nil || v != fmt.Sprintf("new-%d-%d|%s", it, g, pad) {
					return fmt.Sprintf("Set returned nil but the key holds %.30q (%v)", v, err)
				}
				return ""
			}})
	}
	if use("delete") {
		cases = append(cases, kcase{name: "delete", retriable: true, tag: func(g, it int) string { return key(g) + "d" },
			prep: func(g, it int) error { return ctl.Set(bg, key(g)+"d", "x", 0) },
			call: func(ctx context.Context, g, it int) kres {
				if err := cl.Delete(ctx, key(g)+"d"); err != nil {
					return kres{err: err}
				}
				return kres{ok: true}
			},
			verify: func(g, it int, r kres) string {
				if _, err := ctl.Get(bg, key(g)+"d"); !errors.Is(err, mc.ErrCacheMiss) {
					return fmt.Sprintf("Delete returned nil but the key still exists (%v)", err)
				}
				return ""
			}})
	}
	if use("multiget") {
		cases = append(cases, kcase{name: "multiget", retriable: true,
			prep: func(g, it int) error { // the keys hold their own values (the set kind of the same run overwrites key(g))
				for _, k := range []string{key(g), key(g) + "b", key(g) + "c"} {
					v := val(g)
					if k != key(g) {
						v += k[len(k)-1:]
					}
					if err := ctl.Set(bg, k, v, 0); err != nil {
						return err
					}
				}
				return nil
			},
			call: func(ctx context.Context, g, it int) kres {
				m, err := cl.GetMulti(ctx, key(g), key(g)+"b", key(g)+"c")
				if err != nil {
					return kres{err: err}
				}
				if len(m) != 3 || m[key(g)] != val(g) || m[key(g)+"b"] != val(g)+"b" || m[key(g)+"c"] != val(g)+"c" {
					return kres{ok: true, bad: fmt.Sprintf("GetMulti returned nil error with %d of 3 items", len(m))}
				}
				return kres{ok: true}
			},
			verify: func(g, it int, r kres) string { return "" }})
	}
	if use("incr") {
		cases = append(cases, kcase{name: "incr", retriable: true, tag: func(g, it int) string { return key(g) + "n" },
			prep: func(g, it int) error { return ctl.Set(bg, key(g)+"n", "100", 0) },
			call: func(ctx context.Context, g, it int) kres {
				delta := uint64(1)
				if ctx.Value(diagNextKey{}) != nil {
					delta = 2
				}
				v, err := cl.Incr(ctx, key(g)+"n", delta)
				if err != nil {
					return kres{err: err}
				}
				return kres{ok: true, val: v}
			},
			verify: func(g, it int, r kres) string {
				s, _ := ctl.Get(bg, key(g)+"n")
				if r.val != uint64(101) || s != "101" {
					return fmt.Sprintf("Incr returned %v, the key holds %q (want 101 / 101)", r.val, s)
				}
				return ""
			},
			peek: func(g, it int) string { s, _ := ctl.Get(bg, key(g)+"n"); return s }})
	}
	if use("multiget-big") { // 40 x 24 KB reply cut mid-reply
		const bn = 40
		bkey := func(i int) string { return fmt.Sprintf("%s-big%d", prefix, i) }
		bval := func(i int) string { return fmt.Sprintf("B%d|%s", i, pad) }
		for i := 0; i < bn; i++ {
			_ = ctl.Set(bg, bkey(i), bval(i), 0)
		}
		cases = append(cases, kcase{name: "multiget-big", retriable: true,
			call: func(ctx context.Context, g, it int) kres {
				ks := make([]string, bn)
				for i := range ks {
					ks[i] = bkey(i)
				}
				m, err := cl.GetMulti(ctx, ks...)
				if err != nil {
					return kres{err: err}
				}
				if len(m) != bn {
					return kres{ok: true, bad: fmt.Sprintf("GetMulti returned %d of %d items with a nil error (truncated reply looks complete)", len(m), bn)}
				}
				for i := 0; i < bn; i++ {
					if m[bkey(i)] != bval(i) {
						return kres{ok: true, bad: fmt.Sprintf("GetMulti item %d wrong with a nil error", i)}
					}
				}
				return kres{ok: true}
			},
			verify: func(g, it int, r kres) string { return "" }})
	}
	runK(t, "mc-"+os.Getenv("HM_PROTO")+"-"+mode, px, cases, iters, func(g int) error { _, err := cl.Get(bg, key(g)); return err })
}

// ---------------- Postgres ----------------

func TestKPG(t *testing.T) {
	if os.Getenv("HM_DRIVER") != "k-pg" {
		t.Skip("HM_DRIVER!=k-pg")
	}
	mode, api, dsn := os.Getenv("HM_MODE"), os.Getenv("HM_API"), os.Getenv("HM_ADDR") // dsn: host:port of the real server
	iters := envInt("HM_ITERS", 800)
	px, err := newKProxy(dsn)
	if err != nil {
		t.Fatal(err)
	}
	kConnLoss = func(err error) bool { return errors.Is(err, pg.ErrClosed) && errors.Is(err, io.ErrUnexpectedEOF) }
	ks := kServer(t, mode)
	mkdsn := func(a string) string { return "postgres://postgres@" + a + "/postgres?sslmode=disable&auto_cache_statements=true" }
	vp, err := pg.Open(mkdsn(dsn), pg.WithMaxOpen(4))
	if err != nil {
		t.Fatal(err)
	}
	defer vp.Close()
	bg := context.Background()
	tag := fmt.Sprintf("%d", time.Now().UnixNano()%1e9)
	tbl := "hmk" + tag
	for _, q := range []string{"CREATE UNLOGGED TABLE " + tbl + " (id text)", "CREATE UNLOGGED TABLE " + tbl + "cf (id text, pad text)"} {
		if _, err := vp.ExecContext(bg, q); err != nil {
			t.Fatal(err, q)
		}
	}
	defer func() {
		_, _ = vp.ExecContext(bg, "DROP TABLE IF EXISTS "+tbl)
		_, _ = vp.ExecContext(bg, "DROP TABLE IF EXISTS "+tbl+"cf")
	}()
	var a pgAPI
	var native *pg.Pool
	switch api {
	case "native":
		opts := []pg.Option{pg.WithMaxOpen(8)}
		if ks.srv != nil {
			opts = append(opts, pg.WithEngine(ks.srv))
		}
		p, err := pg.Open(mkdsn(px.addr()), opts...)
		if err != nil {
			t.Fatal(err)
		}
		native = p
		a = nativeAPI{p}
	case "sql":
		cn, err := pg.NewConnector(mkdsn(px.addr()))
		if err != nil {
			t.Fatal(err)
		}
		if streamingOn() {
			cn = applyStreaming(t, cn)
		}
		if ks.srv != nil {
			cn = cn.WithEngine(ks.srv)
		}
		db := sql.OpenDB(cn)
		db.SetMaxOpenConns(8)
		db.SetMaxIdleConns(8)
		a = sqlAPI{db}
	default:
		db, err := sql.Open(pg.DriverName, streamingDSN(mkdsn(px.addr())))
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(8)
		db.SetMaxIdleConns(8)
		a = sqlAPI{db}
	}
	defer a.close()
	// warm 8 connections
	var wg sync.WaitGroup
	hold := make(chan struct{})
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var one string
			_ = a.queryRow(bg, "SELECT 'x'", nil, &one)
			<-hold
		}()
	}
	for w := 0; w < 2000; w++ { // observed event: the proxy holds 8 client connections (was a 300 ms timer)
		px.mu.Lock()
		nc := len(px.conns)
		px.mu.Unlock()
		if nc >= 8 {
			break
		}
		time.Sleep(5 * time.Millisecond) // poll interval
	}
	close(hold)
	wg.Wait()
	id := func(g, it int, p string) string { return fmt.Sprintf("%s-%s-%d-%d", tag, p, g, it) }
	count := func(idv string) int64 {
		var n int64
		_ = vp.QueryRow(bg, "SELECT count(*) FROM "+tbl+" WHERE id = $1", idv).Scan(&n)
		return n
	}
	want := kWant("HM_KIND")
	use := func(n string) bool { return len(want) == 0 || want[n] }
	var cases []kcase
	txs := make([]pgTx, 8)
	// Tx Commit FIRST
	if use("commit") {
		cases = append(cases, kcase{name: "commit",
			prep: func(g, it int) error {
				tx, err := a.begin(bg)
				if err != nil {
					return err
				}
				if err := tx.exec(bg, "INSERT INTO "+tbl+" VALUES ($1)", []any{id(g, it, "c")}); err != nil {
					_ = tx.rollback()
					return err
				}
				txs[g] = tx
				return nil
			},
			call: func(ctx context.Context, g, it int) kres {
				if err := txs[g].commit(); err != nil {
					_ = txs[g].rollback() // after a failed Commit the native Tx keeps its connection until Rollback
					return kres{err: err}
				}
				return kres{ok: true, val: fmt.Sprintf("row present=%d", count(id(g, it, "c")))}
			}})
	}
	if use("rollback") {
		cases = append(cases, kcase{name: "rollback",
			prep: func(g, it int) error {
				tx, err := a.begin(bg)
				if err != nil {
					return err
				}
				if err := tx.exec(bg, "INSERT INTO "+tbl+" VALUES ($1)", []any{id(g, it, "r")}); err != nil {
					_ = tx.rollback()
					return err
				}
				txs[g] = tx
				return nil
			},
			call: func(ctx context.Context, g, it int) kres {
				if err := txs[g].rollback(); err != nil {
					return kres{err: err}
				}
				return kres{ok: true, val: fmt.Sprintf("row present=%d", count(id(g, it, "r")))}
			}})
	}
	if use("exec") {
		cases = append(cases, kcase{name: "exec", tag: func(g, it int) string { return id(g, it, "e") },
			call: func(ctx context.Context, g, it int) kres {
				if err := a.exec(ctx, "INSERT INTO "+tbl+" VALUES ('"+id(g, it, "e")+"')", nil); err != nil {
					return kres{err: err}
				}
				return kres{ok: true, val: fmt.Sprintf("row present=%d", count(id(g, it, "e")))}
			}})
	}
	if use("query") {
		cases = append(cases, kcase{name: "query", retriable: true, tag: func(g, it int) string { return id(g, it, "w") },
			call: func(ctx context.Context, g, it int) kres {
				rs, err := a.rows(ctx, "/* "+id(g, it, "w")+" */ SELECT g::int, repeat('q', 3000) FROM generate_series(1, 30) g", nil)
				if err != nil {
					return kres{err: err}
				}
				n := 0
				for rs.Next() {
					var gg int64
					var p string
					if err := rs.Scan(&gg, &p); err != nil {
						_ = rs.Close()
						return kres{err: err}
					}
					n++
					if gg != int64(n) || len(p) != 3000 {
						_ = rs.Close()
						return kres{ok: true, bad: fmt.Sprintf("row %d wrong: g=%d plen=%d", n, gg, len(p))}
					}
				}
				if err := rs.Err(); err != nil {
					_ = rs.Close()
					return kres{err: err}
				}
				_ = rs.Close()
				if n != 30 {
					return kres{ok: true, bad: fmt.Sprintf("Rows ended with Err()==nil after %d of 30 rows (truncated result)", n)}
				}
				return kres{ok: true}
			},
			verify: func(g, it int, r kres) string { return "" }})
	}
	if use("insert-returning") { // INSERT .. RETURNING cut before its completion: nil is WRONG (not retriable)
		cases = append(cases, kcase{name: "insert-returning", warmSame: true,
			call: func(ctx context.Context, g, it int) kres {
				var rid string
				if err := a.queryRow(ctx, "INSERT INTO "+tbl+" VALUES ($1) RETURNING id", []any{id(g, it, "i")}, &rid); err != nil {
					return kres{err: err}
				}
				return kres{ok: true, val: rid}
			}})
	}
	for _, n := range []int{50, 500} { // closed-after-completion: results of 50 and 500 rows, simple and extended protocol
		for _, ext := range []bool{false, true} {
			n, ext := n, ext
			name := fmt.Sprintf("query%d-%s", n, map[bool]string{false: "simple", true: "ext"}[ext])
			if !use(name) {
				continue
			}
			cases = append(cases, kcase{name: name, retriable: true, warmSame: true,
				call: func(ctx context.Context, g, it int) kres {
					q := fmt.Sprintf("SELECT g::int, repeat('r', 100) FROM generate_series(1, %d) g", n)
					var args []any
					if ext {
						q = fmt.Sprintf("SELECT g::int, repeat('r', 100) FROM generate_series(1, $1::int) g")
						args = []any{int64(n)}
					}
					rs, err := a.rows(ctx, q, args)
					if err != nil {
						return kres{err: err}
					}
					got := 0
					for rs.Next() {
						var gg int64
						var p string
						if err := rs.Scan(&gg, &p); err != nil {
							_ = rs.Close()
							return kres{err: err}
						}
						got++
						if gg != int64(got) || len(p) != 100 {
							_ = rs.Close()
							return kres{ok: true, bad: fmt.Sprintf("row %d wrong", got)}
						}
					}
					if err := rs.Err(); err != nil {
						_ = rs.Close()
						return kres{err: err}
					}
					_ = rs.Close()
					if got != n {
						return kres{ok: true, bad: fmt.Sprintf("Rows ended with Err()==nil after %d of %d rows", got, n)}
					}
					return kres{ok: true}
				},
				verify: func(g, it int, r kres) string { return "" }})
		}
	}
	if use("queryrow") {
		cases = append(cases, kcase{name: "queryrow", retriable: true, warmSame: true,
			call: func(ctx context.Context, g, it int) kres {
				var m, p string
				if err := a.queryRow(ctx, "SELECT $1::text, repeat('z', 20000)", []any{id(g, it, "q")}, &m, &p); err != nil {
					return kres{err: err}
				}
				if m != id(g, it, "q") || len(p) != 20000 {
					return kres{ok: true, bad: fmt.Sprintf("QueryRow.Scan returned nil with m=%.30q plen=%d", m, len(p))}
				}
				return kres{ok: true}
			},
			verify: func(g, it int, r kres) string { return "" }})
	}
	if use("copyfrom") && api == "native" {
		cases = append(cases, kcase{name: "copyfrom", multiRT: true,
			call: func(ctx context.Context, g, it int) kres {
				rows := make([][]any, 5)
				for i := range rows {
					rows[i] = []any{id(g, it, "f"), strings.Repeat("c", 24000)}
				}
				n, err := native.CopyFrom(ctx, tbl+"cf", []string{"id", "pad"}, pg.CopyFromSlice(rows))
				if err != nil {
					return kres{err: err}
				}
				return kres{ok: true, val: fmt.Sprintf("count=%d", n)}
			}})
	}
	runK(t, "pg-"+api+"-"+mode, px, cases, iters, func(g int) error { var one string; return a.queryRow(bg, "SELECT 'x'", nil, &one) })
}

// ---------------- Postgres: kill MID-STREAM ----------------
// A Query of R rows (marker per row, count known). Each of 8 goroutines reads a random 10-5000 rows, then the
// proxy holds the rest, releases 0 / a random part / all but one held byte and closes every connection (FIN or
// RST). The caller then drains with for rows.Next(){} and reads rows.Err(). ASSERTION: rows read < R => Err() != nil.
// A truncated result with Err()==nil is WRONG ("a truncated result looks complete").

func kpgClient(t *testing.T, api, addr string, srv *celeris.Server) (*pg.Pool, *sql.DB) {
	d := "postgres://postgres@" + addr + "/postgres?sslmode=disable&auto_cache_statements=true"
	switch api {
	case "native":
		opts := []pg.Option{pg.WithMaxOpen(8)}
		if srv != nil {
			opts = append(opts, pg.WithEngine(srv))
		}
		p, err := pg.Open(d, opts...)
		if err != nil {
			t.Fatal(err)
		}
		return p, nil
	case "sql":
		cn, err := pg.NewConnector(d)
		if err != nil {
			t.Fatal(err)
		}
		if streamingOn() {
			cn = applyStreaming(t, cn)
		}
		if srv != nil {
			cn = cn.WithEngine(srv)
		}
		db := sql.OpenDB(cn)
		db.SetMaxOpenConns(8)
		db.SetMaxIdleConns(8)
		return nil, db
	default:
		db, err := sql.Open(pg.DriverName, streamingDSN(d))
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(8)
		db.SetMaxIdleConns(8)
		return nil, db
	}
}

func TestKPGStream(t *testing.T) {
	if os.Getenv("HM_DRIVER") != "k-pgstream" {
		t.Skip("HM_DRIVER!=k-pgstream")
	}
	mode, api, addr := os.Getenv("HM_MODE"), os.Getenv("HM_API"), os.Getenv("HM_ADDR")
	iters := envInt("HM_ITERS", 60)
	R := envInt("HM_ROWS", 60000)
	px, err := newKProxy(addr)
	if err != nil {
		t.Fatal(err)
	}
	ks := kServer(t, mode)
	native, db := kpgClient(t, api, px.addr(), ks.srv)
	bg := context.Background()
	rng := rand.New(rand.NewPCG(11, uint64(time.Now().UnixNano())))
	kinds := []string{"db", "tx", "conn"}
	if api == "native" {
		kinds = []string{"pool", "tx"}
	}
	if w := kWant("HM_KIND"); len(w) > 0 {
		var k2 []string
		for _, k := range kinds {
			if w[k] {
				k2 = append(k2, k)
			}
		}
		kinds = k2
	}
	for _, proto := range []string{"simple", "extended"} {
		for _, kind := range kinds {
			st := &kstat{}
			var complete, cutBeforeRows atomic.Int64
			// D9 (28 Nov): an RST can reach the client before the caller got its first row (the open returns the connection-loss error:
			// the loop and WithStreaming paths read ahead of the caller). Such a call is a cut, but not a mid-stream one: it is counted in
			// cutBeforeRows, NOT in calls/errors/undelivered, and the iterations go on (at most 2x) until iters*8 calls were cut after
			// their stream had opened (complete results do not count). Any shortfall at the cap is reported as undelivered (the cell then stays INCONCLUSIVE).
			for it := 0; it < iters || (st.calls.Load()-complete.Load() < int64(iters*8) && it < 2*iters); it++ {
				type out struct {
					read, n int
					err     error
					bad     string
					openErr error
				}
				res := make([]out, 8)
				var done sync.WaitGroup
				warmConns(px, func(g int) error {
					var one string
					if native != nil {
						return native.QueryRow(bg, "SELECT 'x'").Scan(&one)
					}
					return db.QueryRowContext(bg, "SELECT 'x'").Scan(&one)
				})
				px.armLimits(rng, 1300, 650000, (it/3)%2 == 1) // cut after a random 10-5000 rows' worth of reply bytes
				for g := 0; g < 8; g++ {
					done.Add(1)
					go func(g int) {
						defer done.Done()
						o := &res[g]
						o.n = 10 + rand.IntN(4991)
						defer func() {
							if rec := recover(); rec != nil {
								o.bad = fmt.Sprintf("PANIC: %v", rec)
							}
						}()
						ctx, cancel := context.WithTimeout(bg, 60*time.Second)
						defer cancel()
						id := fmt.Sprintf("s%d-%d", it, g)
						q := "SELECT g::int, $1::text || '-' || g, repeat('s', 100) FROM generate_series(1, " + fmt.Sprint(R) + ") g"
						var args []any
						if proto == "simple" {
							q = "SELECT g::int, '" + id + "-' || g, repeat('s', 100) FROM generate_series(1, " + fmt.Sprint(R) + ") g"
						} else {
							args = []any{id}
						}
						var rs pgRows
						var cleanup func()
						switch {
						case api == "native" && kind == "pool":
							r, err := native.QueryContext(ctx, q, args...)
							if err != nil {
								o.openErr = err
								return
							}
							rs = nativeRows{r}
						case api == "native" && kind == "tx":
							tx, err := native.BeginTx(ctx, nil)
							if err != nil {
								o.openErr = err
								return
							}
							cleanup = func() { _ = tx.Rollback() }
							r, err := tx.QueryContext(ctx, q, args...)
							if err != nil {
								cleanup()
								o.openErr = err
								return
							}
							rs = nativeRows{r}
						case kind == "db":
							r, err := db.QueryContext(ctx, q, args...)
							if err != nil {
								o.openErr = err
								return
							}
							rs = r
						case kind == "tx":
							tx, err := db.BeginTx(ctx, nil)
							if err != nil {
								o.openErr = err
								return
							}
							cleanup = func() { _ = tx.Rollback() }
							r, err := tx.QueryContext(ctx, q, args...)
							if err != nil {
								cleanup()
								o.openErr = err
								return
							}
							rs = r
						case kind == "conn":
							cn, err := db.Conn(ctx)
							if err != nil {
								o.openErr = err
								return
							}
							cleanup = func() { _ = cn.Close() }
							r, err := cn.QueryContext(ctx, q, args...)
							if err != nil {
								cleanup()
								o.openErr = err
								return
							}
							rs = r
						}
						defer func() {
							_ = rs.Close()
							if cleanup != nil {
								cleanup()
							}
						}()
						check := func() bool {
							var gg int64
							var m, p string
							if err := rs.Scan(&gg, &m, &p); err != nil {
								o.err = err
								return false
							}
							o.read++
							if gg != int64(o.read) || m != fmt.Sprintf("%s-%d", id, o.read) || len(p) != 100 {
								o.bad = fmt.Sprintf("row %d wrong: g=%d m=%.30q plen=%d", o.read, gg, m, len(p))
								return false
							}
							return true
						}
						for rs.Next() {
							if !check() {
								return
							}
						}
						if o.err == nil {
							o.err = rs.Err()
						}
					}(g)
				}
				fin := make(chan struct{})
				go func() { done.Wait(); close(fin) }()
				select {
				case <-fin:
				case <-time.After(30 * time.Second):
					st.hangs.Add(1)
					st.sample(fmt.Sprintf("HANG: draining after the kill did not finish in 30 s (iteration %d)", it))
					buf := make([]byte, 8<<20)
					n := runtime.Stack(buf, true)
					_ = os.WriteFile(os.Getenv("HM_OUT")+"/hang-stack-"+os.Getenv("HM_CELL")+".txt", buf[:n], 0o644)
					fmt.Printf("HMK label=%s kind=%s/%s iters=%d HANG exit\n", "pg-"+api+"-"+mode, kind, proto, st.iters.Load())
					os.Exit(3)
				}
				st.iters.Add(1)
				for g := 0; g < 8; g++ {
					o := res[g]
					if o.openErr != nil && !strings.HasPrefix(o.bad, "PANIC") {
						cutBeforeRows.Add(1) // cut before the caller got its first row: not a mid-stream cut, not counted as a call
						st.cls(fmt.Errorf("open: %w", o.openErr))
						continue
					}
					st.calls.Add(1)
					switch {
					case strings.HasPrefix(o.bad, "PANIC"):
						st.wrong.Add(1)
						st.sample(o.bad)
					case o.bad != "":
						st.wrong.Add(1)
						st.sample(fmt.Sprintf("[%s/%s it=%d g=%d kill=%d/%v] %s", kind, proto, it, g, it%3, (it/3)%2 == 1, o.bad))
					case o.read >= R:
						complete.Add(1) // the whole result was already in the client's buffers
					case o.err != nil && kFinal && !(errors.Is(o.err, pg.ErrClosed) && errors.Is(o.err, io.ErrUnexpectedEOF)):
						st.wrong.Add(1)
						st.sample(fmt.Sprintf("[%s/%s it=%d g=%d kill=%d/%v] error is not the connection-loss error (want errors.Is closed-connection AND io.ErrUnexpectedEOF): %v", kind, proto, it, g, it%3, (it/3)%2 == 1, o.err))
					case o.err != nil:
						st.errs.Add(1)
						st.cls(o.err)
					default:
						st.wrong.Add(1)
						st.sample(fmt.Sprintf("[%s/%s it=%d g=%d kill=%d/%v] TRUNCATED RESULT LOOKS COMPLETE: rows read %d of %d expected (caller had read %d when the connection was cut), rows.Err() == nil", kind, proto, it, g, it%3, (it/3)%2 == 1, o.read, R, o.n))
					}
				}
				px.clearLimits()
				time.Sleep(110 * time.Millisecond)
			}
			fmt.Printf("HMK label=%s kind=%s/%s iters=%d calls=%d errors=%d retryOK=%d WRONG=%d hangs=%d slow=%d prepFail=%d undelivered=%d nilNoReqSeen=0 nilReplyForwarded=0 nilZeroBytesForwarded=0 complete=%d race=%v cutBeforeRows=%d\n",
				"pg-"+api+"-"+mode, kind, proto, st.iters.Load(), st.calls.Load(), st.errs.Load(), 0, st.wrong.Load(), st.hangs.Load(), 0, 0, max(int64(iters*8)-(st.calls.Load()-complete.Load()), 0), complete.Load(), raceEnabled, cutBeforeRows.Load())
			for _, s := range st.samples {
				fmt.Println("HMK wrong:", s)
			}
			for s, n := range st.errcls {
				fmt.Printf("HMK errclass [%s/%s] %d x %s\n", kind, proto, n, s)
			}
			if st.wrong.Load() > 0 || st.hangs.Load() > 0 {
				t.Fail()
			}
		}
	}
}


// ---------------- Postgres: server-side kill (pg_terminate_backend) mid-stream ----------------
// No proxy: each goroutine streams a 60,000-row result through the client under test; after about 1,000 rows
// the harness terminates that backend with pg_terminate_backend (issued from a separate connection); the caller
// drains and reads Err(). ASSERTION: rows read < 60,000 => Err() != nil.
func TestKPGTerm(t *testing.T) {
	if os.Getenv("HM_DRIVER") != "k-pgterm" {
		t.Skip("HM_DRIVER!=k-pgterm")
	}
	mode, api, addr := os.Getenv("HM_MODE"), os.Getenv("HM_API"), os.Getenv("HM_ADDR")
	iters := envInt("HM_ITERS", 30)
	R := envInt("HM_ROWS", 60000)
	ks := kServer(t, mode)
	native, db := kpgClient(t, api, addr, ks.srv)
	vp, err := pg.Open("postgres://postgres@"+addr+"/postgres?sslmode=disable", pg.WithMaxOpen(2))
	if err != nil {
		t.Fatal(err)
	}
	defer vp.Close()
	bg := context.Background()
	var calls, errs, wrong, complete atomic.Int64
	var mu sync.Mutex
	var samples []string
	for it := 0; it < iters; it++ {
		var wg sync.WaitGroup
		for g := 0; g < 8; g++ {
			wg.Add(1)
			go func(g int) {
				defer wg.Done()
				id := fmt.Sprintf("term%d-%d-%d", os.Getpid(), it, g)
				ctx, cancel := context.WithTimeout(bg, 60*time.Second)
				defer cancel()
				q := "/* " + id + " */ SELECT g::int, repeat('s', 100) FROM generate_series(1, " + fmt.Sprint(R) + ") g"
				var rs pgRows
				if native != nil {
					r, err := native.QueryContext(ctx, q)
					if err != nil {
						return
					}
					rs = nativeRows{r}
				} else {
					r, err := db.QueryContext(ctx, q)
					if err != nil {
						return
					}
					rs = r
				}
				defer rs.Close()
				read := 0
				var gg int64
				var p string
				for read < 1000 && rs.Next() {
					_ = rs.Scan(&gg, &p)
					read++
				}
				// terminate this backend from another connection
				var n int64
				_ = vp.QueryRow(bg, "SELECT count(*) FROM (SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE query LIKE $1 AND pid <> pg_backend_pid()) x", "%"+id+"%").Scan(&n)
				for rs.Next() {
					_ = rs.Scan(&gg, &p)
					read++
				}
				e := rs.Err()
				calls.Add(1)
				switch {
				case n == 0:
					calls.Add(-1) // the backend was not found (query already over): not counted
				case read >= R:
					complete.Add(1)
				case e != nil:
					errs.Add(1)
				default:
					wrong.Add(1)
					mu.Lock()
					if len(samples) < 6 {
						samples = append(samples, fmt.Sprintf("[term it=%d g=%d] TRUNCATED RESULT LOOKS COMPLETE after pg_terminate_backend: rows read %d of %d, rows.Err() == nil", it, g, read, R))
					}
					mu.Unlock()
				}
			}(g)
		}
		wg.Wait()
		time.Sleep(150 * time.Millisecond)
	}
	fmt.Printf("HMK label=pg-%s-%s kind=terminate-backend/stream iters=%d calls=%d errors=%d retryOK=0 WRONG=%d hangs=0 slow=0 prepFail=0 undelivered=0 nilNoReqSeen=0 nilReplyForwarded=0 nilZeroBytesForwarded=0 complete=%d race=%v\n",
		api, mode, iters, calls.Load(), errs.Load(), wrong.Load(), complete.Load(), raceEnabled)
	for _, s := range samples {
		fmt.Println("HMK wrong:", s)
	}
	if wrong.Load() > 0 {
		t.Fail()
	}
}
