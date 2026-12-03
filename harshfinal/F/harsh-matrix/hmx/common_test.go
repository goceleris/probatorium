package hmx

// HARSH matrix harness (analysis only, never committed). Shape H of
// HARSH-MATRIX-DEFINITION.md: 8 goroutines, 24 KiB values, 20-420 us deadlines
// on half of the calls (the rest 5 s), per-call markers checked on every reply,
// immediate reuse of the client after a failure, no instrument.
//
// Env:
//   HM_DRIVER  redis|rediscluster|pg|mc
//   HM_MODE    bare | unstarted | std | epoll | adaptive
//                bare       no engine
//                unstarted  WithEngine(server that is not started, epoll, not async)
//                std        WithEngine(started std-engine server) + 4 HTTP load goroutines;
//                           the calls run inside an inline handler
//                epoll      WithEngine(started epoll server), calls inside an inline handler
//                adaptive   WithEngine(started adaptive server), calls inside an inline handler
//   HM_KIND    comma list "kind[:weight]" (driver specific); empty = driver default set
//   HM_CALLS   target number of calls    HM_SECS  time cap (s)
//   HM_ADDR    server host:port (redis/mc) or DSN (pg)
//   HM_PAD     value size in bytes (default 24000)
//   HM_OUT     directory for goroutine dumps   HM_CELL  name of the run (dump file name)

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/goceleris/celeris"
)

func envInt(k string, d int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil {
		return v
	}
	return d
}

const latCap = 1 << 15

type kstats struct {
	name                                          string
	calls, failed, other, wrong, panics, ok, slow atomic.Int64
	hangs                                         atomic.Int64
	mu                                            sync.Mutex
	samples                                       []string
	otherCls                                      map[string]int
	extra                                         map[string]*atomic.Int64
	lat                                           [latCap]atomic.Int64 // overshoot (us) of failed calls: elapsed - deadline (atomic: late handler goroutines may still store while the summary copies the samples)
	latN                                          atomic.Int64
}

func (k *kstats) x(name string) *atomic.Int64 {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.extra == nil {
		k.extra = map[string]*atomic.Int64{}
	}
	v, ok := k.extra[name]
	if !ok {
		v = new(atomic.Int64)
		k.extra[name] = v
	}
	return v
}

// call is one invocation.
type call struct {
	g, i   int
	tight  bool
	d      time.Duration
	ctx    context.Context
	rng    *rand.Rand
	ks     *kstats
	id     string // unique per call marker: g-i
	failed bool
	h      *harness
	start  time.Time
	slot   int
}

// own makes the call's deadline d (for a kind that sets its own context): overshoot, SLOW and the hang watchdog use it.
func (c *call) own(d time.Duration) {
	c.d = d
	c.tight = true
	c.h.inflight[c.slot].Store(c.start.Add(d).UnixNano())
}

func (c *call) wrongf(format string, a ...any) {
	n := c.ks.wrong.Add(1)
	if n <= 12 {
		c.ks.mu.Lock()
		c.ks.samples = append(c.ks.samples, fmt.Sprintf("[%s id=%s tight=%v d=%v] ", c.ks.name, c.id, c.tight, c.d)+fmt.Sprintf(format, a...))
		c.ks.mu.Unlock()
	}
}

func isDeadlineErr(err error) bool {
	var ne net.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || errors.Is(err, os.ErrDeadlineExceeded) ||
		(errors.As(err, &ne) && ne.Timeout()) || strings.Contains(err.Error(), "i/o timeout") || strings.Contains(err.Error(), "deadline exceeded") ||
		strings.Contains(err.Error(), "context canceled")
}

// fail classifies err. Returns true if err != nil.
func (c *call) fail(err error) bool {
	if err == nil {
		return false
	}
	c.failed = true
	if isDeadlineErr(err) {
		c.ks.failed.Add(1)
		if !c.tight {
			c.ks.x("generousCtxFail").Add(1)
			c.note("generous-ctx-fail: " + err.Error())
		}
		return true
	}
	c.ks.other.Add(1)
	c.note(fmt.Sprintf("tight=%v: %v", c.tight, err))
	return true
}

func (c *call) note(s string) {
	if len(s) > 140 {
		s = s[:140]
	}
	b := []byte(s)
	for i := range b {
		if b[i] >= '0' && b[i] <= '9' {
			b[i] = '#'
		}
	}
	c.ks.mu.Lock()
	if c.ks.otherCls == nil {
		c.ks.otherCls = map[string]int{}
	}
	c.ks.otherCls[string(b)]++
	c.ks.mu.Unlock()
}

type kind struct {
	name   string
	weight int
	fn     func(c *call)
	st     *kstats
}

type harness struct {
	kinds    []*kind
	total    int
	target   int64
	stop     time.Time
	calls    atomic.Int64
	inflight [64]atomic.Int64 // deadline (unix nano) of the call running on slot, 0 = idle
	inKind   [64]atomic.Pointer[kstats]
	flagged  [64]atomic.Int64
	out      string
	cell     string
	hangDump atomic.Bool
	hangs    atomic.Int64
	// late-call mode (HM_LATE_WINDOW=<seconds>, alone runs only; unset = the old behaviour): a call that passes its 5 s watchdog is recorded as LATE, not declared a hang; it is a hang only when it
	// has not returned <window> seconds after its deadline. The first late call writes a full goroutine dump next to the log; the summary has the late-return distribution.
	lateWin   time.Duration
	lateCalls atomic.Int64
	lateMu    sync.Mutex
	lateRet   []float64 // seconds past the deadline at which each late call returned
	stuck     [64]atomic.Int64
	mode      string
	httpBase  string
	client    *http.Client
	engine    string
	loadN     atomic.Int64
	ctxHook   func(context.Context) context.Context
	mu        sync.RWMutex               // publishes the setup (kinds, hooks) to the server's handler goroutines: the race detector does not see the HTTP request as a happens-before edge
	side      func(stop <-chan struct{}) // optional side goroutine (canary), started by run, reports itself
}

func parseKinds() map[string]int {
	m := map[string]int{}
	for _, s := range strings.Split(os.Getenv("HM_KIND"), ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		w := 0
		if i := strings.IndexByte(s, ':'); i >= 0 {
			w, _ = strconv.Atoi(s[i+1:])
			s = s[:i]
		}
		m[s] = w
	}
	return m
}

// add registers a kind with a default weight; when HM_KIND is set only the listed kinds run.
func (h *harness) add(name string, defW int, fn func(c *call)) {
	want := parseKinds()
	w := defW
	if len(want) > 0 {
		ew, ok := want[name]
		if !ok {
			return
		}
		if ew > 0 {
			w = ew
		}
	}
	h.mu.Lock()
	h.kinds = append(h.kinds, &kind{name: name, weight: w, fn: fn, st: &kstats{name: name}})
	h.total += w
	h.mu.Unlock()
}

func (h *harness) pick(r *rand.Rand) *kind {
	n := r.IntN(h.total)
	for _, k := range h.kinds {
		if n < k.weight {
			return k
		}
		n -= k.weight
	}
	return h.kinds[0]
}

// one runs a single call on logical goroutine g, sequence i.
func (h *harness) one(g int, i int, r *rand.Rand) {
	h.mu.RLock()
	k := h.pick(r)
	hook := h.ctxHook
	h.mu.RUnlock()
	tight := r.IntN(2) == 0
	d := 5 * time.Second
	if tight {
		d = time.Duration(20+r.IntN(400)) * time.Microsecond
	}
	slot := g % len(h.inflight)
	ctx, cancel := context.WithTimeout(context.Background(), d)
	if hook != nil {
		ctx = hook(ctx)
	}
	start := time.Now()
	c := &call{g: g, i: i, tight: tight, d: d, ctx: ctx, rng: r, ks: k.st, id: fmt.Sprintf("%d-%d", g, i), h: h, start: start, slot: slot}
	k.st.calls.Add(1)
	h.inKind[slot].Store(k.st)
	h.inflight[slot].Store(start.Add(d).UnixNano())
	h.flagged[slot].Store(0)
	// HTTP modes (std, epoll, adaptive): the call runs in a server goroutine and its results reach the summary over TCP, an edge the race detector does not see. This runs LAST (defers are LIFO):
	// an RLock/RUnlock here and the Lock/Unlock in run() before the summary give every plain per-goroutine state written by the call (the states of redis_test.go, ...) a happens-before edge to the summary.
	defer func() { h.mu.RLock(); h.mu.RUnlock() }()
	defer func() {
		if h.lateWin > 0 {
			if fl := h.flagged[slot].Load(); fl != 0 {
				over := float64(time.Now().UnixNano()-fl) / 1e9
				h.lateMu.Lock()
				h.lateRet = append(h.lateRet, over)
				h.lateMu.Unlock()
			}
		}
		h.inflight[slot].Store(0)
		cancel()
		if rec := recover(); rec != nil {
			k.st.panics.Add(1)
			k.st.mu.Lock()
			if len(k.st.samples) < 14 {
				buf := make([]byte, 8192)
				n := runtime.Stack(buf, false)
				k.st.samples = append(k.st.samples, fmt.Sprintf("PANIC [%s id=%s]: %v\n%s", k.name, c.id, rec, buf[:n]))
			}
			k.st.mu.Unlock()
			return
		}
		over := time.Since(start) - c.d
		if c.failed {
			n := k.st.latN.Add(1) - 1
			k.st.lat[n%latCap].Store(int64(over / time.Microsecond))
		}
		if over > time.Second {
			k.st.slow.Add(1)
			k.st.mu.Lock()
			if len(k.st.samples) < 14 {
				k.st.samples = append(k.st.samples, fmt.Sprintf("SLOW [%s id=%s tight=%v d=%v] returned %v after its deadline (failed=%v)", k.name, c.id, c.tight, c.d, over.Round(time.Millisecond), c.failed))
			}
			k.st.mu.Unlock()
		}
	}()
	k.fn(c)
}

func (h *harness) watchdog(done chan struct{}) {
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
			now := time.Now().UnixNano()
			for s := range h.inflight {
				dl := h.inflight[s].Load()
				kn := "?"
				ks := h.inKind[s].Load()
				if ks != nil {
					kn = ks.name
				}
				if h.lateWin > 0 && dl != 0 && now > dl+int64(h.lateWin) && h.stuck[s].CompareAndSwap(0, dl) {
					// late mode: the call has not returned <window> seconds after its deadline: a real hang
					h.hangs.Add(1)
					if ks != nil {
						ks.hangs.Add(1)
					}
					fmt.Printf("HM HANG slot=%d kind=%s: call still running %.1fs past its deadline (late window %v: NEVER RETURNED)\n", s, kn, float64(now-dl)/1e9, h.lateWin)
				}
				if dl != 0 && now > dl+int64(5*time.Second) && h.flagged[s].CompareAndSwap(0, dl) {
					if h.lateWin > 0 {
						h.lateCalls.Add(1)
						fmt.Printf("HM LATE slot=%d kind=%s: call still running %.1fs past its deadline (late mode: waiting, not a hang)\n", s, kn, float64(now-dl)/1e9)
					} else {
						h.hangs.Add(1)
						if ks != nil {
							ks.hangs.Add(1)
						}
						fmt.Printf("HM HANG slot=%d kind=%s: call still running %.1fs past its deadline\n", s, kn, float64(now-dl)/1e9)
					}
					if h.hangDump.CompareAndSwap(false, true) {
						buf := make([]byte, 8<<20)
						n := runtime.Stack(buf, true)
						_ = os.WriteFile(h.out+"/hang-stack-"+h.cell+".txt", buf[:n], 0o644)
					}
				}
			}
		}
	}
}

// startServer builds the celeris server for the mode. bare: nil.
func startServer(t testing.TB, mode string, h *harness) *celeris.Server {
	h.mode = mode
	h.cell = os.Getenv("HM_CELL")
	h.out = os.Getenv("HM_OUT")
	switch mode {
	case "bare":
		h.engine = "none"
		return nil
	case "unstarted":
		h.engine = "epoll-unstarted"
		return celeris.New(celeris.Config{Addr: "127.0.0.1:0", Engine: celeris.Epoll})
	case "std", "epoll", "adaptive":
		et := map[string]celeris.EngineType{"std": celeris.Std, "epoll": celeris.Epoll, "adaptive": celeris.Adaptive}[mode]
		srv := celeris.New(celeris.Config{Addr: "127.0.0.1:0", Engine: et})
		srv.GET("/w", func(c *celeris.Context) error {
			g, _ := strconv.Atoi(c.Query("g"))
			i, _ := strconv.Atoi(c.Query("i"))
			r := rand.New(rand.NewPCG(uint64(g)+1, uint64(i)+uint64(time.Now().UnixNano())))
			h.one(g, i, r)
			return c.String(200, "ok")
		})
		srv.GET("/ping", func(c *celeris.Context) error { return c.String(200, "pong") })
		go func() {
			if err := srv.Start(); err != nil {
				fmt.Println("HM server Start:", err)
			}
		}()
		for n := 0; n < 500 && srv.Addr() == nil; n++ {
			time.Sleep(10 * time.Millisecond)
		}
		if srv.Addr() == nil {
			t.Fatal("server did not start")
		}
		for n := 0; n < 300 && srv.EventLoopProvider() == nil; n++ {
			time.Sleep(10 * time.Millisecond)
		}
		h.engine = "?"
		if ei := srv.EngineInfo(); ei != nil {
			h.engine = ei.Type.String()
		}
		h.engine += fmt.Sprintf(" (eventLoopProvider=%v)", srv.EventLoopProvider() != nil)
		h.httpBase = "http://" + srv.Addr().String()
		h.client = &http.Client{Timeout: 90 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 32, MaxConnsPerHost: 32}}
		return srv
	}
	t.Fatalf("bad HM_MODE %q", mode)
	return nil
}

func pct(v []int64, p float64) float64 {
	if len(v) == 0 {
		return 0
	}
	return float64(v[int(float64(len(v)-1)*p)]) / 1000
}

func (h *harness) run(t *testing.T, driver, mode string) {
	if v := envInt("HM_LATE_WINDOW", 0); v > 0 { // before the publish: handler goroutines read lateWin
		h.lateWin = time.Duration(v) * time.Second
	}
	h.mu.Lock() // the setup is complete: publish it
	h.mu.Unlock()
	h.target = int64(envInt("HM_CALLS", 1000000))
	secs := envInt("HM_SECS", 120)
	h.stop = time.Now().Add(time.Duration(secs) * time.Second)
	done := make(chan struct{})
	go h.watchdog(done)
	sideDone := make(chan struct{})
	if h.side != nil {
		go func() { h.side(done); close(sideDone) }()
	} else {
		close(sideDone)
	}
	var wg sync.WaitGroup
	httpFail := atomic.Int64{}
	start := time.Now()
	if mode == "std" { // 4 HTTP load goroutines on a plain handler
		for l := 0; l < 4; l++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for time.Now().Before(h.stop) && h.calls.Load() <= h.target {
					resp, err := h.client.Get(h.httpBase + "/ping")
					if err != nil {
						time.Sleep(time.Millisecond)
						continue
					}
					io.Copy(io.Discard, resp.Body)
					resp.Body.Close()
					h.loadN.Add(1)
				}
			}()
		}
	}
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			r := rand.New(rand.NewPCG(uint64(g)+100, uint64(time.Now().UnixNano())))
			for i := 0; h.calls.Add(1) <= h.target && time.Now().Before(h.stop); i++ {
				if h.client != nil {
					resp, err := h.client.Get(fmt.Sprintf("%s/w?g=%d&i=%d", h.httpBase, g, i))
					if err != nil {
						if httpFail.Add(1) <= 3 {
							fmt.Println("HM http error:", err)
						}
						continue
					}
					io.Copy(io.Discard, resp.Body)
					resp.Body.Close()
					continue
				}
				h.one(g, i, r)
			}
		}(g)
	}
	fin := make(chan struct{})
	go func() { wg.Wait(); close(fin) }()
	hung := false
	select {
	case <-fin:
	case <-time.After(time.Until(h.stop) + 45*time.Second + h.lateWin):
		fmt.Println("HM workers did not finish within 45s after the stop time (hang)")
		hung = true
	}
	close(done)
	select {
	case <-sideDone:
	case <-time.After(10 * time.Second):
	}
	h.mu.Lock() // synchronise with the end of every call that ran in a handler goroutine (see one()): its writes happen-before the summary
	h.mu.Unlock()
	el := time.Since(start)
	var calls, failed, other, wrong, panics, ok, slow int64
	for _, k := range h.kinds {
		c := k.st.calls.Load()
		if c == 0 {
			continue
		}
		calls += c
		failed += k.st.failed.Load()
		other += k.st.other.Load()
		wrong += k.st.wrong.Load()
		panics += k.st.panics.Load()
		ok += k.st.ok.Load()
		slow += k.st.slow.Load()
		xs := ""
		k.st.mu.Lock()
		names := make([]string, 0, len(k.st.extra))
		for n := range k.st.extra {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			xs += fmt.Sprintf(" %s=%d", n, k.st.extra[n].Load())
		}
		k.st.mu.Unlock()
		n := int(k.st.latN.Load())
		if n > latCap {
			n = latCap
		}
		l := make([]int64, n)
		for i := range l {
			l[i] = k.st.lat[i].Load()
		}
		sort.Slice(l, func(a, b int) bool { return l[a] < l[b] })
		mx := 0.0
		if len(l) > 0 {
			mx = float64(l[len(l)-1]) / 1000
		}
		fmt.Printf("HMKIND driver=%s mode=%s kind=%s calls=%d failed=%d other=%d okChecks=%d WRONG=%d panics=%d hangs=%d slow=%d overshoot_ms_p50=%.2f p90=%.2f p99=%.2f max=%.2f%s\n",
			driver, mode, k.name, c, k.st.failed.Load(), k.st.other.Load(), k.st.ok.Load(), k.st.wrong.Load(), k.st.panics.Load(), k.st.hangs.Load(), k.st.slow.Load(), pct(l, .5), pct(l, .9), pct(l, .99), mx, xs)
	}
	if h.lateWin > 0 {
		h.lateMu.Lock()
		lr := append([]float64(nil), h.lateRet...)
		h.lateMu.Unlock()
		sort.Float64s(lr)
		q := func(p float64) float64 {
			if len(lr) == 0 {
				return 0
			}
			return lr[int(float64(len(lr)-1)*p)]
		}
		late := h.lateCalls.Load()
		fmt.Printf("HM LATE-SUMMARY window=%v late=%d returned=%d never_returned=%d late_return_s_past_deadline min=%.1f median=%.1f p95=%.1f max=%.1f\n", h.lateWin, late, len(lr), late-int64(len(lr)), q(0), q(.5), q(.95), q(1))
	}
	fmt.Printf("HM driver=%s mode=%s engine=%s kinds=%s calls=%d failed=%d other=%d okChecks=%d WRONG=%d panics=%d hangs=%d slow=%d httpfail=%d load=%d secs=%.0f race=%v\n",
		driver, mode, strings.ReplaceAll(h.engine, " ", "_"), strings.ReplaceAll(os.Getenv("HM_KIND"), " ", ""), calls, failed, other, ok, wrong, panics, h.hangs.Load(), slow, httpFail.Load(), h.loadN.Load(), el.Seconds(), raceEnabled)
	for _, k := range h.kinds {
		k.st.mu.Lock()
		for _, s := range k.st.samples {
			if len(s) > 500 {
				s = s[:500] + "..."
			}
			fmt.Println("HM wrong:", s)
		}
		type kv struct {
			s string
			n int
		}
		var l []kv
		for s, n := range k.st.otherCls {
			l = append(l, kv{s, n})
		}
		sort.Slice(l, func(a, b int) bool { return l[a].n > l[b].n })
		for j, e := range l {
			if j >= 4 {
				break
			}
			fmt.Printf("HM errclass [%s] %d x %s\n", k.name, e.n, e.s)
		}
		k.st.mu.Unlock()
	}
	if wrong > 0 || panics > 0 || h.hangs.Load() > 0 {
		t.Fail()
	}
	if hung || h.hangs.Load() > 0 {
		fmt.Println("HM exiting the process: workers are stuck")
		os.Exit(3)
	}
}

func padStr(n int, ch byte) string { return strings.Repeat(string(rune(ch)), n) }
