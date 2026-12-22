package celeris_test

import (
	"testing"

	"github.com/goceleris/celeris"
	"github.com/goceleris/celeris/middleware/cors"
)

// The cors cells of the BenchmarkWAC1766 set (celeris#1766 / #1771; the place of
// the merged-head cost of celeris#1770). A streamed response through the real
// conn layer (WriteHeader, one 5-byte Write, Close), as BenchmarkWAC1766StreamCloseH1
// and H2, behind the cors middleware, for a request that carries an Origin the
// middleware allows: the middleware sets access-control-allow-origin and vary on
// the Context before the handler runs.
//
// These cells measure the explicit head: the handler passes its own headers to
// StreamWriter.WriteHeader, and on main and on the #1771 head WriteHeader does NOT
// merge the Context's headers, so the cors headers are set and not sent. The
// cells therefore do the SAME work on main and on the #1771 head (they are
// comparable as the other cells are), and exist so that a head that merges the
// Context's headers into WriteHeader (celeris#1770) can be measured against
// them later: the difference is then the cost of the merge on a request with
// middleware headers.
//
// This is an external test package (the cors package imports celeris, so an
// internal test file cannot import it); it uses the runner exported by
// bench_wac1766_test.go (WAC1766Run, WAC1766AddStreamRoute), which is a
// _test.go file and so exists only in the test binary.

func benchWACCors(b *testing.B, h2 bool, want string) {
	srv := celeris.New(celeris.Config{})
	srv.Use(cors.New(cors.Config{AllowOrigins: []string{"https://example.com"}}))
	celeris.WAC1766AddStreamRoute(srv)
	celeris.WAC1766Run(b, srv, h2, "/stream", "https://example.com", want)
}

// BenchmarkWAC1766StreamCloseCorsH1 is BenchmarkWAC1766StreamCloseH1 behind the
// cors middleware, with an allowed Origin on the request.
func BenchmarkWAC1766StreamCloseCorsH1(b *testing.B) { benchWACCors(b, false, "hello") }

// BenchmarkWAC1766StreamCloseCorsH2 is BenchmarkWAC1766StreamCloseH2 behind the
// cors middleware, with an allowed Origin on the request.
func BenchmarkWAC1766StreamCloseCorsH2(b *testing.B) { benchWACCors(b, true, "hello") }
