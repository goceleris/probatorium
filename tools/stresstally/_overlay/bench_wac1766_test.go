package celeris

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"strings"
	"testing"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"

	"github.com/goceleris/celeris/internal/conn"
	"github.com/goceleris/celeris/internal/protocol/h2/stream"
)

// The BenchmarkWAC1766 set: the in-process cost pair of celeris#1766 /
// celeris#1771 (write after Close). Each benchmark is ONE request, response or
// detach per b.N iteration (no hidden loop), reports allocations, and leaves no
// goroutine behind (every handler runs inline: the sync routes of the HTTP/2
// processor run on the event loop's goroutine, here the caller's).
//
// The file uses only identifiers that exist on main (routerAdapter, New,
// conn.ProcessH1, conn.ProcessH2, the stream package, the test helpers
// mockResponseWriter and newTestStream), so the SAME file compiles and runs on
// main and on the change for the A/B and the A/A. No sub-benchmarks, so that
// testing.Benchmark gives a per-iteration figure for each one (the cluster's
// go-test path cannot pass -bench; see the T10 report).
//
//	go test -run '^$' -bench '^BenchmarkWAC1766' -benchmem -count 10 .

// wacServer is the route table of the plain GET (the shape of
// BenchmarkHandleStreamFull: one middleware, a param route) and of the
// streamed response (WriteHeader, one 5-byte Write, Close).
func wacServer() *routerAdapter {
	srv := New(Config{})
	srv.Use(func(c *Context) error { return c.Next() })
	srv.GET("/users/:id", func(c *Context) error {
		return c.String(200, "user-%s", c.Param("id"))
	})
	WAC1766AddStreamRoute(srv)
	return &routerAdapter{server: srv}
}

// WAC1766AddStreamRoute registers GET /stream: the StreamWriter response of the
// StreamClose cells, with its headers given to WriteHeader explicitly. It is
// exported (this is a _test.go file) for the external test package of the cors
// cells, bench_wac1766_cors_test.go.
func WAC1766AddStreamRoute(srv *Server) {
	srv.GET("/stream", func(c *Context) error {
		sw := c.StreamWriter()
		if err := sw.WriteHeader(200, [][2]string{{"content-type", "text/plain"}}); err != nil {
			return err
		}
		if _, err := sw.Write([]byte("hello")); err != nil {
			return err
		}
		return sw.Close()
	})
}

// WAC1766Run is the body of a StreamClose cell for a server built by the caller
// (the cors cells: the middleware package imports celeris, so its benchmarks
// live in the external test package): one GET of path per iteration through
// ProcessH1 (h2 false) or ProcessH2 (h2 true), with an Origin header when
// origin is not empty. wantBody is the body the response must carry.
func WAC1766Run(b *testing.B, srv *Server, h2 bool, path, origin, wantBody string) {
	b.Helper()
	ra := &routerAdapter{server: srv}
	if h2 {
		h := newWACH2(b, ra, path, origin)
		defer conn.CloseH2(h.st)
		h.check(wantBody)
		b.ReportAllocs()
		for b.Loop() {
			h.do()
		}
		return
	}
	h := newWACH1(b, ra, path, origin)
	defer conn.CloseH1(h.st)
	h.check("HTTP/1.1 200", "5\r\n"+wantBody+"\r\n0\r\n\r\n")
	b.ReportAllocs()
	for b.Loop() {
		h.do()
	}
}

// wacH1 runs one keep-alive HTTP/1 connection through conn.ProcessH1 with a
// write hook that discards (or, for the one checked request, keeps) the bytes.
type wacH1 struct {
	b    *testing.B
	ra   *routerAdapter
	st   *conn.H1State
	req  []byte
	keep *bytes.Buffer
}

func newWACH1(b *testing.B, ra *routerAdapter, path, origin string) *wacH1 {
	b.Helper()
	hdr := ""
	if origin != "" {
		hdr = "Origin: " + origin + "\r\n"
	}
	return &wacH1{
		b:   b,
		ra:  ra,
		st:  conn.NewH1State(),
		req: []byte("GET " + path + " HTTP/1.1\r\nHost: localhost\r\n" + hdr + "\r\n"),
	}
}

func (h *wacH1) write(p []byte) {
	if h.keep != nil {
		h.keep.Write(p)
	}
}

func (h *wacH1) do() {
	if err := conn.ProcessH1(context.Background(), h.req, h.st, h.ra, h.write); err != nil {
		h.b.Fatal(err)
	}
}

// check runs one request outside the timing and fails the benchmark unless the
// response is the one the benchmark claims to measure, on the tree under test.
func (h *wacH1) check(want ...string) {
	h.b.Helper()
	var out bytes.Buffer
	h.keep = &out
	h.do()
	h.keep = nil
	for _, w := range want {
		if !strings.Contains(out.String(), w) {
			h.b.Fatalf("response %q does not contain %q", out.String(), w)
		}
	}
}

// BenchmarkWAC1766PlainGetH1 is a plain GET on a native HTTP/1 connection
// through ProcessH1, the router (HandleStream, with its end block) and the
// response adapter: c.String, no StreamWriter, no Detach.
func BenchmarkWAC1766PlainGetH1(b *testing.B) {
	h := newWACH1(b, wacServer(), "/users/42", "")
	defer conn.CloseH1(h.st)
	h.check("HTTP/1.1 200", "user-42")
	b.ReportAllocs()
	for b.Loop() {
		h.do()
	}
}

// BenchmarkWAC1766StreamCloseH1 is a streamed response on a native HTTP/1
// connection that begins (WriteHeader) and ends (Close) with the StreamWriter,
// the handler returning after the Close: the chunked response of 5 bytes.
func BenchmarkWAC1766StreamCloseH1(b *testing.B) {
	h := newWACH1(b, wacServer(), "/stream", "")
	defer conn.CloseH1(h.st)
	h.check("HTTP/1.1 200", "5\r\nhello\r\n0\r\n\r\n")
	b.ReportAllocs()
	for b.Loop() {
		h.do()
	}
}

// wacH2 runs one HTTP/2 connection through conn.ProcessH2: one GET per
// iteration on a new odd stream ID, END_STREAM on the HEADERS, the server's
// output drained and discarded (or kept for the one checked request).
type wacH2 struct {
	b    *testing.B
	ra   *routerAdapter
	st   *conn.H2State
	buf  []byte // the HEADERS frame; bytes 5..8 are the stream ID
	wu   []byte // a connection WINDOW_UPDATE, to keep the server's send window open
	id   uint32
	n    int
	keep *bytes.Buffer
}

func newWACH2(b *testing.B, ra *routerAdapter, path, origin string) *wacH2 {
	b.Helper()
	h := &wacH2{b: b, ra: ra, id: 1}
	h.st = conn.NewH2State(h.ra, conn.H2Config{}, h.write, nil)
	var hb bytes.Buffer
	enc := hpack.NewEncoder(&hb)
	fields := [][2]string{{":method", "GET"}, {":scheme", "http"}, {":path", path}, {":authority", "localhost"}}
	if origin != "" {
		fields = append(fields, [2]string{"origin", origin})
	}
	for _, f := range fields {
		_ = enc.WriteField(hpack.HeaderField{Name: f[0], Value: f[1]})
	}
	var tmpl bytes.Buffer
	if err := http2.NewFramer(&tmpl, nil).WriteRawFrame(http2.FrameHeaders,
		http2.FlagHeadersEndHeaders|http2.FlagHeadersEndStream, 1, hb.Bytes()); err != nil {
		b.Fatal(err)
	}
	h.buf = append([]byte(nil), tmpl.Bytes()...)
	var wu bytes.Buffer
	if err := http2.NewFramer(&wu, nil).WriteWindowUpdate(0, 1<<20); err != nil {
		b.Fatal(err)
	}
	h.wu = wu.Bytes()
	var pre bytes.Buffer
	pre.WriteString(http2.ClientPreface)
	if err := http2.NewFramer(&pre, nil).WriteSettings(); err != nil {
		b.Fatal(err)
	}
	if err := conn.ProcessH2(context.Background(), pre.Bytes(), h.st, h.ra, h.write, conn.H2Config{}); err != nil {
		b.Fatal(err)
	}
	h.st.DrainWriteQueue(h.write)
	return h
}

func (h *wacH2) write(p []byte) {
	if h.keep != nil {
		h.keep.Write(p)
	}
}

func (h *wacH2) do() {
	if h.n&4095 == 4095 {
		// The client sends no WINDOW_UPDATE of its own: top the connection's
		// window up (every 4096 requests), or the bodies would spend it.
		if err := conn.ProcessH2(context.Background(), h.wu, h.st, h.ra, h.write, conn.H2Config{}); err != nil {
			h.b.Fatal(err)
		}
	}
	h.n++
	binary.BigEndian.PutUint32(h.buf[5:], h.id)
	h.id += 2
	if err := conn.ProcessH2(context.Background(), h.buf, h.st, h.ra, h.write, conn.H2Config{}); err != nil {
		h.b.Fatal(err)
	}
	h.st.DrainWriteQueue(h.write)
}

// check runs one request outside the timing and fails the benchmark unless the
// server answered it in full (a 200 HEADERS and the DATA ending the stream
// with the wanted body) by the time ProcessH2 returned: a handler that had
// gone to the worker pool would not have.
func (h *wacH2) check(wantBody string) {
	h.b.Helper()
	var out bytes.Buffer
	h.keep = &out
	h.do()
	h.keep = nil
	fr := http2.NewFramer(nil, &out)
	var body []byte
	ended := false
	for {
		f, err := fr.ReadFrame()
		if err == io.EOF {
			break
		}
		if err != nil {
			h.b.Fatalf("reading the server's frames: %v", err)
		}
		if d, ok := f.(*http2.DataFrame); ok {
			body = append(body, d.Data()...)
			ended = ended || d.StreamEnded()
		}
	}
	if !ended || string(body) != wantBody {
		h.b.Fatalf("stream not answered in full inline: body %q, ended %v, want %q", body, ended, wantBody)
	}
}

// BenchmarkWAC1766PlainGetH2 is a plain GET on a native HTTP/2 connection
// through ProcessH2, the router (HandleStream, with its end block) and the
// stream's response writer.
func BenchmarkWAC1766PlainGetH2(b *testing.B) {
	h := newWACH2(b, wacServer(), "/users/42", "")
	defer conn.CloseH2(h.st)
	h.check("user-42")
	b.ReportAllocs()
	for b.Loop() {
		h.do()
	}
}

// BenchmarkWAC1766StreamCloseH2 is a streamed response on a native HTTP/2
// connection that begins (WriteHeader) and ends (Close) with the StreamWriter,
// the handler returning after the Close.
func BenchmarkWAC1766StreamCloseH2(b *testing.B) {
	h := newWACH2(b, wacServer(), "/stream", "")
	defer conn.CloseH2(h.st)
	h.check("hello")
	b.ReportAllocs()
	for b.Loop() {
		h.do()
	}
}

// BenchmarkWAC1766DetachDoneH1 is a detached request that never takes a
// StreamWriter (the WebSocket upgrade's shape): acquire the Context on an
// HTTP/1 stream, Detach, the engine's release of the stream, the handler
// goroutine's done(), the Context's release. BenchmarkDetachH2836 is the same
// on an HTTP/2 stream.
func BenchmarkWAC1766DetachDoneH1(b *testing.B) {
	rw := &mockResponseWriter{}
	b.ReportAllocs()
	for b.Loop() {
		s := stream.NewH1Stream(1)
		s.Method, s.Path, s.Scheme, s.Authority = "GET", "/ws", "http", "localhost"
		s.ResponseWriter = rw
		c := acquireContext(s)
		done := c.Detach()
		s.Release()
		done()
		releaseContext(c)
	}
}

// ---- stage 4 cells: coverage of the paths the first set did not run ----------------------------------------------------------------------------------
// They use their own servers (routes added to wacServer would change the router of the older cells).

// wacWritesRoute registers GET path: StreamWriter WriteHeader, n Writes of 5 bytes, Close.
func wacWritesRoute(srv *Server, path string, n int) {
	srv.GET(path, func(c *Context) error {
		sw := c.StreamWriter()
		if err := sw.WriteHeader(200, [][2]string{{"content-type", "text/plain"}}); err != nil {
			return err
		}
		for range n {
			if _, err := sw.Write([]byte("hello")); err != nil {
				return err
			}
		}
		return sw.Close()
	})
}

func benchWACWrites(b *testing.B, n int) {
	srv := New(Config{})
	wacWritesRoute(srv, "/w", n)
	h := newWACH1(b, &routerAdapter{server: srv}, "/w", "")
	defer conn.CloseH1(h.st)
	h.check("HTTP/1.1 200", strings.Repeat("5\r\nhello\r\n", n)+"0\r\n\r\n")
	b.ReportAllocs()
	for b.Loop() {
		h.do()
	}
}

// BenchmarkWAC1766StreamWrites1H1 is a streamed h1 response of WriteHeader, ONE
// 5-byte Write and Close. With BenchmarkWAC1766StreamWrites32H1 (32 Writes) the
// difference of the two, divided by 31, is the cost of one Write on the tree
// under test: the change in the per-Write cost is the difference between that
// figure on the change and on main.
func BenchmarkWAC1766StreamWrites1H1(b *testing.B) { benchWACWrites(b, 1) }

// BenchmarkWAC1766StreamWrites32H1 is BenchmarkWAC1766StreamWrites1H1 with 32 Writes.
func BenchmarkWAC1766StreamWrites32H1(b *testing.B) { benchWACWrites(b, 32) }

// BenchmarkWAC1766CloseBeforeHeadH1 is a StreamWriter taken and closed with no
// WriteHeader before it, on a native h1 connection. THE TWO TREES DO NOT DO THE
// SAME WORK HERE, by design: main writes a bare last chunk (the wire of the bug
// celeris#1766), the change answers with the empty 200 (answerEmpty). The cell
// is the cost of the new path against the old one; it checks only that
// ProcessH1 succeeds and that something is written, and its A/A is main against
// main as for every cell.
func BenchmarkWAC1766CloseBeforeHeadH1(b *testing.B) {
	srv := New(Config{})
	srv.GET("/ch", func(c *Context) error {
		return c.StreamWriter().Close()
	})
	h := newWACH1(b, &routerAdapter{server: srv}, "/ch", "")
	defer conn.CloseH1(h.st)
	var out bytes.Buffer
	h.keep = &out
	h.do()
	h.keep = nil
	if out.Len() == 0 {
		b.Fatal("Close before WriteHeader wrote nothing")
	}
	b.ReportAllocs()
	for b.Loop() {
		h.do()
	}
}

// wacDetachHandler is a stream.Handler of its own for the detached-stream cell: the router's HandleStream is
// not used because its release of a detached Context is ASYNCHRONOUS (recoverAndRelease starts a goroutine,
// for every detached Context, that waits for done() and then runs releaseContext, whose reset reaches the
// stream the request ran on); an iteration of a benchmark that has returned and torn its connection down
// (CloseH1 gives the pooled Stream back, and the next iteration takes it again) races that goroutine, which
// is what made the first version of this cell flaky (see the T10 addendum 5). Here everything happens in the
// handler, in order, on the caller's goroutine except the one goroutine that is joined before it goes on, and
// nothing outlives the iteration. The fields are written by the handler on the benchmark's goroutine
// (ProcessH1 runs it inline) and read after ProcessH1 returns: no sharing between iterations, the done
// closure is a local of the call.
type wacDetachHandler struct {
	ran int   // calls of HandleStream
	err error // the last call's StreamWriter error
}

func (h *wacDetachHandler) HandleStream(_ context.Context, s *stream.Stream) error {
	h.ran++
	h.err = nil
	c := acquireContext(s)
	sw := c.StreamWriter()
	done := c.Detach() // the Detach comes first; the goroutine starts after it (the supported order)
	fin := make(chan error, 1)
	go func() {
		if err := sw.WriteHeader(200, [][2]string{{"content-type", "text/event-stream"}}); err != nil {
			fin <- err
			return
		}
		if _, err := sw.Write([]byte("hello")); err != nil {
			fin <- err
			return
		}
		fin <- sw.Close()
	}()
	h.err = <-fin // the join: nothing of the goroutine runs after this
	done()        // exactly once, and for this iteration's Detach only
	releaseContext(c)
	return nil
}

// BenchmarkWAC1766DetachStreamCloseH1 is a DETACH, JOINED INSIDE THE HANDLER: take the StreamWriter, Detach,
// start a goroutine (after the Detach: the supported order) that does WriteHeader, one Write and Close, wait for
// it, then done() and the release of the Context, all inside the handler of wacDetachHandler, through the real
// conn layer (ProcessH1 and the h1 adapter). It does NOT take the h1 adapter's swapped-gate path
// (gateSwapped / enterStream: the gate swaps only when the engine's OnDetach switches the stream hooks, which
// this rig has none of) that a production SSE takes, whose writes come after the handler has returned. So it
// measures the take, Detach, the adapter's WriteHeader/Write/Close on the ordinary (not swapped) side, the done
// closure, the release, and the endStreamWriters term of the reset; not the detached-side cost of a Write.
// A detached connection serves one response, so each iteration has a connection state of its own (NewH1State
// and CloseH1 are in the cell, on both trees). It does not depend on timing: no goroutine outlives the iteration.
func BenchmarkWAC1766DetachStreamCloseH1(b *testing.B) {
	h := &wacDetachHandler{}
	req := []byte("GET /sse HTTP/1.1\r\nHost: localhost\r\n\r\n")
	run := func(w func([]byte)) {
		before := h.ran
		st := conn.NewH1State()
		if err := conn.ProcessH1(context.Background(), req, st, h, w); err != nil {
			b.Fatal(err)
		}
		conn.CloseH1(st)
		if h.ran != before+1 {
			b.Fatalf("the handler ran %d times for one request (want exactly 1)", h.ran-before)
		}
		if h.err != nil {
			b.Fatalf("the detached StreamWriter returned %v", h.err)
		}
	}
	var out bytes.Buffer
	run(func(p []byte) { out.Write(p) })
	if !strings.Contains(out.String(), "HTTP/1.1 200") || !strings.Contains(out.String(), "5\r\nhello\r\n0\r\n\r\n") {
		b.Fatalf("detached stream response is not the expected one: %q", out.String())
	}
	discard := func([]byte) {}
	b.ReportAllocs()
	for b.Loop() {
		run(discard)
	}
}
