//go:build linux

package celeris_test

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/goceleris/celeris"
)

// Lane SMALLJOB 19 Dec 2026, job J1 (celeris#884 box 1, from #815 item 4).
//
// The reviewer's finding (#815 item 4): over the send cap the async path
// dropped whole responses and left the connection open, so a pipelining client
// lost responses without a close and could read a later response as the answer
// to an earlier request. #805 (711d6f9) made a refused write set writeRefused
// and made the dispatch goroutine's path close on it. This file is not the
// reviewer's probe (zz_review_overcap_linux_test.go is not on disk): it drives
// the same shapes on main and asserts the rule the box asks to record.
//
// What "the cap" is on main for an HTTP/1 conn that runs its handler async:
//   - a write has no per-write cap (sendCap, writeCap: unbounded for HTTP/1);
//     a response, however large, is staged whole;
//   - per request: a request that finds more than 4 MiB of earlier responses
//     unsent (maxSendQueueBytes, maxPendingBytes) is not served and the conn is
//     closed once what is staged has gone out (WriteBacklogged);
//   - a StreamWriter that has not detached holds its response in memory, and
//     StreamWriteErr refuses a chunk that would take what is unsent past 64 MiB
//     (maxSendQueueBytesDetached, maxPendingBytesDetached): the write returns
//     ErrWriteRefused, writeRefused is set, and the conn is closed once what is
//     staged has gone out.
//
// Four arms per engine and shape, each logging one line:
//
//	celeris884 OVERCAP engine=E arch=A shape=S arm=R outcome=O got=N want=W responses=K closed=C ms=T detail=D
//
//	pipeline7: the reviewer's shape (zz_review_overcap: /big with its tail
//	  still unsent, then 6 pipelined requests), with 3 MiB bodies so that the
//	  unsent responses pass the 4 MiB cap whatever the kernel buffers hold, to a
//	  client that reads nothing until the server has queued all it will and has
//	  refused a request (conn.BacklogRefusedHook). Pass: k whole responses, each
//	  equal to the expected body and in order, then the conn is closed (k < 7).
//	  Fail: a corrupt or shifted response, the conn left open with fewer than 7
//	  and nothing more coming, or all 7 served with no refusal (the cap was not
//	  reached, so the arm tested nothing).
//	blob80: one 80 MiB c.Blob (no cap applies to a single HTTP/1 response).
//	  Pass: the whole body, then the conn answers /ping.
//	stream72-careful and stream72-sloppy: a StreamWriter that does not detach
//	  writes 72 chunks of 1 MiB (the last 8 MiB are over 64 MiB). The careful
//	  handler returns at the first Write error; the sloppy one ignores every
//	  error and closes the writer, which is what a handler that does not check
//	  does. Pass: the chunked body ends with its terminator and then every byte
//	  is there, or the conn is closed with no terminator. Fail: a terminator
//	  with bytes missing (a truncated 200 that looks whole), or the conn left
//	  open with the body unfinished.
//
// A start that fails ends the cell loudly (the helper fails the test); this
// file never skips.

const (
	sj884Chunk      = 1 << 20
	sj884StreamMiB  = 72
	sj884BlobMiB    = 80
	sj884Pipeline   = 7
	sj884IdleCap    = 5 * time.Second
	sj884ClosedWait = 3 * time.Second
	// sj884Budget is the time after process start at which no new cell is begun
	// (the lane runs go test with -timeout 45m; a timeout kills the binary): the
	// cells not run are logged as outcome=TIMEBOXED and fail the test.
	sj884Budget = 25 * time.Minute
)

var sj884ProcStart = time.Now()

type sj884Shape struct {
	name                    string
	asyncServer, asyncRoute bool
}

// sj884Line is one result line. Free text goes last and has no spaces broken
// by '=' of its own: spaces in detail are replaced by '_'.
func sj884Line(t *testing.T, engine, shape, arm, outcome string, got, want, responses int, closed string, began time.Time, detail string) {
	t.Helper()
	t.Logf("celeris884 OVERCAP engine=%s arch=%s shape=%s arm=%s outcome=%s got=%d want=%d responses=%d closed=%s ms=%d detail=%s",
		engine, runtime.GOARCH, shape, arm, outcome, got, want, responses, closed, time.Since(began).Milliseconds(),
		strings.ReplaceAll(strings.ReplaceAll(detail, " ", "_"), "=", ":"))
}

// sj884EndClass says how a read ended: eof, rst (a reset), idle (nothing for
// sj884IdleCap with the conn open) or the error text.
func sj884EndClass(err error) string {
	var ne net.Error
	switch {
	case err == nil:
		return "none"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "eof"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return "rst"
	case errors.As(err, &ne) && ne.Timeout():
		return "idle"
	}
	return "other:" + err.Error()
}

func sj884IsClose(err error) bool {
	c := sj884EndClass(err)
	return c == "eof" || c == "rst"
}

// sj884ConnClosed reports whether the server has closed raw: a read that
// returns EOF or a reset within sj884ClosedWait. Bytes still arriving are
// drained; an idle conn is "open".
func sj884ConnClosed(raw net.Conn, br *bufio.Reader) (bool, string) {
	buf := make([]byte, 32<<10)
	extra := 0
	if n := br.Buffered(); n > 0 {
		d, _ := br.Discard(n)
		extra += d
	}
	end := time.Now().Add(sj884ClosedWait)
	for time.Now().Before(end) {
		_ = raw.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
		n, err := raw.Read(buf)
		extra += n
		if err != nil {
			if sj884IsClose(err) {
				if extra > 0 {
					return true, fmt.Sprintf("closed_after_%d_extra_bytes", extra)
				}
				return true, "closed"
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return false, sj884EndClass(err)
		}
	}
	return false, fmt.Sprintf("open_%d_extra_bytes", extra)
}

func TestOverCapAsyncNeverDropsSilently884Box1(t *testing.T) {
	engines := []struct {
		name string
		eng  celeris.EngineType
	}{{"epoll", celeris.Epoll}, {"io_uring", celeris.IOUring}, {"adaptive", celeris.Adaptive}}
	shapes := []sj884Shape{{"async-loop", true, false}, {"async-route", false, true}}

	want := bodies761(sj884BlobMiB << 20)[sj884BlobMiB<<20]
	big3 := want[:3<<20]
	stream := want[:sj884StreamMiB<<20]

	for _, e := range engines {
		for _, sh := range shapes {
			cell := e.name + "/" + sh.name
			t.Run(cell, func(t *testing.T) {
				began := time.Now()
				if time.Since(sj884ProcStart) > sj884Budget {
					for _, arm := range []string{"pipeline7", "blob80", "stream72-careful", "stream72-sloppy"} {
						sj884Line(t, e.name, sh.name, arm, "TIMEBOXED", 0, 0, 0, "n/a", began, "no_new_cell_after_"+sj884Budget.String())
					}
					t.Errorf("%s: not run: the time budget of %v after process start was spent", cell, sj884Budget)
					return
				}
				reported := false
				defer func() {
					if !reported && t.Failed() {
						sj884Line(t, e.name, sh.name, "start", "NOTSTARTED", 0, 0, 0, "n/a", began, "the_server_did_not_start_or_the_cell_failed_before_its_first_arm")
					}
				}()
				addr := startServer761(t, e.eng, sh.asyncServer, func(s *celeris.Server) {
					mark := func(r *celeris.Route) {
						if sh.asyncRoute {
							r.Async()
						}
					}
					mark(s.GET("/big3", func(c *celeris.Context) error {
						return c.Blob(http.StatusOK, "application/octet-stream", big3)
					}))
					mark(s.GET("/blob80", func(c *celeris.Context) error {
						return c.Blob(http.StatusOK, "application/octet-stream", want)
					}))
					for _, careful := range []bool{true, false} {
						path := "/stream-sloppy"
						if careful {
							path = "/stream-careful"
						}
						mark(s.GET(path, func(c *celeris.Context) error {
							sw := c.StreamWriter()
							if sw == nil {
								return errors.New("no StreamWriter")
							}
							if err := sw.WriteHeader(http.StatusOK, [][2]string{{"content-type", "application/octet-stream"}}); err != nil && careful {
								return err
							}
							for i := range sj884StreamMiB {
								if _, err := sw.Write(stream[i*sj884Chunk : (i+1)*sj884Chunk]); err != nil && careful {
									return err
								}
							}
							_ = sw.Close()
							return nil
						}))
					}
				})
				reported = true
				sj884Pipeline7(t, e.name, sh.name, addr, big3)
				sj884Blob80(t, e.name, sh.name, addr, want)
				sj884Stream(t, e.name, sh.name, "stream72-careful", addr, "/stream-careful", stream)
				sj884Stream(t, e.name, sh.name, "stream72-sloppy", addr, "/stream-sloppy", stream)
			})
		}
	}
}

// sj884Pipeline7 is the reviewer's shape (see the file comment).
func sj884Pipeline7(t *testing.T, engine, shape, addr string, body []byte) {
	const arm = "pipeline7"
	began := time.Now()
	raw, err := net.Dial("tcp", addr)
	if err != nil {
		t.Errorf("%s/%s %s: dial: %v", engine, shape, arm, err)
		sj884Line(t, engine, shape, arm, "NODIAL", 0, sj884Pipeline, 0, "n/a", began, err.Error())
		return
	}
	defer func() { _ = raw.Close() }()
	_ = raw.(*net.TCPConn).SetReadBuffer(64 << 10)
	refused := watchBacklogRefusal890(t, raw.LocalAddr().String())
	req := "GET /big3 HTTP/1.1\r\nHost: x\r\n\r\n"
	if _, err := io.WriteString(raw, req); err != nil {
		t.Errorf("%s/%s %s: write: %v", engine, shape, arm, err)
		sj884Line(t, engine, shape, arm, "NOWRITE", 0, sj884Pipeline, 0, "n/a", began, err.Error())
		return
	}
	waitServerReadAll761(t, raw, addr)
	waitServerSendQueued761(raw, addr) // the first response's tail is now outstanding
	if _, err := io.WriteString(raw, strings.Repeat(req, sj884Pipeline-1)); err != nil {
		t.Errorf("%s/%s %s: write 2: %v", engine, shape, arm, err)
		sj884Line(t, engine, shape, arm, "NOWRITE", 0, sj884Pipeline, 0, "n/a", began, err.Error())
		return
	}
	waitServerReadAll761(t, raw, addr)
	// The refusal of a request that finds the unsent responses over the 4 MiB
	// cap is the server-side event that says the cap was reached; the client
	// reads only after it (or after 10 s, logged as refused=no).
	sawRefusal := "no"
	select {
	case <-refused:
		sawRefusal = "yes"
	case <-time.After(10 * time.Second):
	}
	waitServerSendQueued761(raw, addr)

	br := bufio.NewReaderSize(idleConn761{raw}, 64<<10)
	whole, got := 0, 0
	outcome, detail := "", ""
	for whole < sj884Pipeline {
		resp, err := http.ReadResponse(br, nil)
		if err != nil {
			cls := sj884EndClass(err)
			if sj884IsClose(err) {
				outcome, detail = "CLOSE", "closed_after_whole_responses_"+cls
			} else if cls == "idle" {
				outcome, detail = "HANG", "the_conn_was_left_open_with_no_more_bytes"
			} else {
				outcome, detail = "CORRUPT", "next_response_head_unreadable_"+cls
			}
			break
		}
		b, rerr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		got += len(b)
		if rerr != nil {
			if sj884IsClose(rerr) {
				outcome, detail = "CLOSE-TRUNC", fmt.Sprintf("response_%d_cut_at_%d_of_%d_bytes_then_%s", whole+1, len(b), len(body), sj884EndClass(rerr))
			} else {
				outcome, detail = "HANG", fmt.Sprintf("response_%d_stopped_at_%d_bytes_%s", whole+1, len(b), sj884EndClass(rerr))
			}
			break
		}
		if resp.StatusCode != http.StatusOK || !bytes.Equal(b, body) {
			outcome, detail = "CORRUPT", fmt.Sprintf("response_%d_status_%d_%d_bytes_equal_%v", whole+1, resp.StatusCode, len(b), bytes.Equal(b, body))
			break
		}
		whole++
	}
	closed := "unknown"
	switch {
	case outcome == "" && whole == sj884Pipeline:
		// All seven came: the conn must still be usable (it was not closed).
		if _, err := io.WriteString(raw, "GET /ping HTTP/1.1\r\nHost: x\r\n\r\n"); err != nil {
			outcome, detail, closed = "CLOSE", "all_7_then_the_conn_took_no_request", "yes"
		} else if resp, err := http.ReadResponse(br, nil); err != nil {
			outcome, detail, closed = "CLOSE", "all_7_then_no_answer_"+sj884EndClass(err), "yes"
		} else {
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK && string(b) == "ok" {
				outcome, detail, closed = "FULL", "all_7_whole_and_the_conn_answered_ping", "no"
			} else {
				outcome, detail, closed = "CORRUPT", fmt.Sprintf("ping_answered_%d_%q", resp.StatusCode, b), "no"
			}
		}
	case outcome == "CLOSE" || outcome == "CLOSE-TRUNC":
		closed = "yes"
	case outcome == "HANG":
		closed = "no"
	}
	detail += "_refusal_seen_" + sawRefusal
	sj884Line(t, engine, shape, arm, outcome, got, sj884Pipeline*len(body), whole, closed, began, detail)
	if sawRefusal == "no" && whole == sj884Pipeline {
		t.Errorf("%s/%s %s: all %d responses (%d MiB) were served to a client that read nothing and no request was refused: the 4 MiB cap was not reached, so this arm did not test the over-cap path", engine, shape, arm, sj884Pipeline, sj884Pipeline*len(body)>>20)
	}
	switch outcome {
	case "FULL", "CLOSE", "CLOSE-TRUNC":
		if outcome != "FULL" && whole == 0 {
			t.Errorf("%s/%s %s: not even the first response arrived (%s)", engine, shape, arm, detail)
		}
	default:
		t.Errorf("%s/%s %s: %s after %d whole responses of %d: %s (a response was lost or damaged without a close)", engine, shape, arm, outcome, whole, sj884Pipeline, detail)
	}
}

// sj884Blob80: one response of 80 MiB, no cap applies; the whole body must
// arrive and the conn must answer the next request.
func sj884Blob80(t *testing.T, engine, shape, addr string, want []byte) {
	const arm = "blob80"
	began := time.Now()
	raw, err := net.Dial("tcp", addr)
	if err != nil {
		t.Errorf("%s/%s %s: dial: %v", engine, shape, arm, err)
		sj884Line(t, engine, shape, arm, "NODIAL", 0, len(want), 0, "n/a", began, err.Error())
		return
	}
	defer func() { _ = raw.Close() }()
	br := bufio.NewReaderSize(idleConn761{raw}, 64<<10)
	if _, err := io.WriteString(raw, "GET /blob80 HTTP/1.1\r\nHost: x\r\n\r\n"); err != nil {
		t.Errorf("%s/%s %s: write: %v", engine, shape, arm, err)
		sj884Line(t, engine, shape, arm, "NOWRITE", 0, len(want), 0, "n/a", began, err.Error())
		return
	}
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Errorf("%s/%s %s: no response head: %s", engine, shape, arm, sj884EndClass(err))
		sj884Line(t, engine, shape, arm, "NOHEAD", 0, len(want), 0, sj884EndClass(err), began, "no_response_head")
		return
	}
	b, rerr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if rerr != nil || !bytes.Equal(b, want) {
		out := "CORRUPT"
		closed := "unknown"
		if rerr != nil && sj884IsClose(rerr) {
			out, closed = "CLOSE-TRUNC", "yes"
		} else if rerr != nil && sj884EndClass(rerr) == "idle" {
			out, closed = "HANG", "no"
		}
		sj884Line(t, engine, shape, arm, out, len(b), len(want), 0, closed, began, fmt.Sprintf("read_error_%s_equal_%v", sj884EndClass(rerr), bytes.Equal(b, want)))
		t.Errorf("%s/%s %s: %s: %d of %d bytes (%s): a single response has no cap on HTTP/1", engine, shape, arm, out, len(b), len(want), sj884EndClass(rerr))
		return
	}
	if _, err := io.WriteString(raw, "GET /ping HTTP/1.1\r\nHost: x\r\n\r\n"); err != nil {
		sj884Line(t, engine, shape, arm, "FULL-THEN-CLOSE", len(b), len(want), 1, "yes", began, "whole_body_then_the_conn_took_no_request")
		t.Errorf("%s/%s %s: the conn was closed after a whole 80 MiB response on a keep-alive request: %v", engine, shape, arm, err)
		return
	}
	next, err := http.ReadResponse(br, nil)
	if err != nil {
		sj884Line(t, engine, shape, arm, "FULL-THEN-CLOSE", len(b), len(want), 1, "yes", began, "whole_body_then_no_answer_"+sj884EndClass(err))
		t.Errorf("%s/%s %s: no answer to /ping after the whole body (%s)", engine, shape, arm, sj884EndClass(err))
		return
	}
	pb, _ := io.ReadAll(next.Body)
	_ = next.Body.Close()
	if next.StatusCode != http.StatusOK || string(pb) != "ok" {
		sj884Line(t, engine, shape, arm, "CORRUPT", len(b), len(want), 1, "no", began, fmt.Sprintf("ping_answered_%d_%q", next.StatusCode, pb))
		t.Errorf("%s/%s %s: /ping answered %d %q", engine, shape, arm, next.StatusCode, pb)
		return
	}
	sj884Line(t, engine, shape, arm, "FULL", len(b), len(want), 1, "no", began, "whole_body_and_the_conn_answered_ping")
}

// sj884Stream drives a StreamWriter response of 72 MiB (see the file comment).
func sj884Stream(t *testing.T, engine, shape, arm, addr, target string, want []byte) {
	began := time.Now()
	raw, err := net.Dial("tcp", addr)
	if err != nil {
		t.Errorf("%s/%s %s: dial: %v", engine, shape, arm, err)
		sj884Line(t, engine, shape, arm, "NODIAL", 0, len(want), 0, "n/a", began, err.Error())
		return
	}
	defer func() { _ = raw.Close() }()
	br := bufio.NewReaderSize(idleConn761{raw}, 64<<10)
	if _, err := fmt.Fprintf(raw, "GET %s HTTP/1.1\r\nHost: x\r\n\r\n", target); err != nil {
		t.Errorf("%s/%s %s: write: %v", engine, shape, arm, err)
		sj884Line(t, engine, shape, arm, "NOWRITE", 0, len(want), 0, "n/a", began, err.Error())
		return
	}
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		cls := sj884EndClass(err)
		if sj884IsClose(err) {
			// The conn was closed with no response head at all: a close, which
			// the client can tell from an answer. Allowed.
			sj884Line(t, engine, shape, arm, "CLOSE-NOHEAD", 0, len(want), 0, "yes", began, "closed_before_any_response_head_"+cls)
			return
		}
		sj884Line(t, engine, shape, arm, "HANG", 0, len(want), 0, "no", began, "no_response_head_"+cls)
		t.Errorf("%s/%s %s: no response head and no close (%s)", engine, shape, arm, cls)
		return
	}
	b, rerr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	switch {
	case rerr == nil:
		// The chunked body ended with its terminator: the client takes it for
		// a complete 200, so every byte must be there.
		if resp.StatusCode == http.StatusOK && bytes.Equal(b, want) {
			closedNow, why := sj884ConnClosed(raw, br)
			closed := "no"
			if closedNow {
				closed = "yes"
			}
			sj884Line(t, engine, shape, arm, "FULL", len(b), len(want), 1, closed, began, "terminator_and_every_byte_"+why)
			return
		}
		i := 0
		for i < len(b) && i < len(want) && b[i] == want[i] {
			i++
		}
		sj884Line(t, engine, shape, arm, "SILENT-TRUNC", len(b), len(want), 1, "unknown", began, fmt.Sprintf("terminator_seen_status_%d_first_difference_at_%d", resp.StatusCode, i))
		t.Errorf("%s/%s %s: the chunked body ended with its terminator but is %d of %d bytes (status %d, first difference at %d): a truncated 200 that looks whole",
			engine, shape, arm, len(b), len(want), resp.StatusCode, i)
	case sj884IsClose(rerr):
		if !bytes.Equal(b, want[:len(b)]) {
			sj884Line(t, engine, shape, arm, "CORRUPT", len(b), len(want), 1, "yes", began, "bytes_before_the_close_differ_from_the_expected_prefix")
			t.Errorf("%s/%s %s: the %d bytes before the close are not the expected prefix", engine, shape, arm, len(b))
			return
		}
		sj884Line(t, engine, shape, arm, "CLOSE-TRUNC", len(b), len(want), 1, "yes", began, "no_terminator_then_"+sj884EndClass(rerr))
	default:
		out := "HANG"
		if strings.HasPrefix(sj884EndClass(rerr), "other:") {
			// Not a close and not silence: the chunk framing broke (bytes that are
			// not a chunk, such as a second response written after the cut).
			out = "CORRUPT"
		}
		sj884Line(t, engine, shape, arm, out, len(b), len(want), 1, "unknown", began, "body_stopped_"+sj884EndClass(rerr))
		t.Errorf("%s/%s %s: %s: the body stopped at %d of %d bytes (%s)", engine, shape, arm, out, len(b), len(want), sj884EndClass(rerr))
	}
}
