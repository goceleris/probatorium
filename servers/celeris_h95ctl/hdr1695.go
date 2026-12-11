package main

import (
	"log"
	"strings"

	"github.com/goceleris/celeris"
)

// HDR1695 cost lane (throwaway branch ab/hdr1695cost-*, not for merge): the header-heavy route of the cost read of celeris#1697.
// Identical in every servers/celeris_h95* module.
//
// GET /hdr1695 answers 200, application/json, the body of /json, and ten ordinary response headers. Context.Blob hands the HTTP/2
// writer content-type, content-length and these ten: twelve headers. The pre-encoded block is taken only for exactly two, so every
// response of this route goes through encodeHeaders (thirteen fields with :status), the function the change is in.
// None of the ten is connection-specific: every arm puts the same bytes on the wire. Four names have a length the new scan
// compares (:status and expires 7, set-cookie 10, content-language 16); the others it passes by their length alone.
var hdr1695Headers = [][2]string{
	{"cache-control", "public, max-age=60"},
	{"content-language", "en"},
	{"expires", "Fri, 01 Jan 2027 00:00:00 GMT"},
	{"set-cookie", "sid=0123456789abcdef; Path=/; HttpOnly"},
	{"etag", "\"33a64df551425fcc55e4d42a148795d9\""},
	{"vary", "accept-encoding"},
	{"x-content-type-options", "nosniff"},
	{"x-frame-options", "DENY"},
	{"x-request-id", "7f9c24e8-3b1a-4c1e-9d6f-2a5b8c0d1e2f"},
	{"referrer-policy", "no-referrer"},
}

var hdr1695Body = []byte(`{"message":"Hello, World!"}`)

func mountHDR1695(srv *celeris.Server) {
	srv.GET("/hdr1695", func(c *celeris.Context) error {
		for _, h := range hdr1695Headers {
			c.SetHeader(h[0], h[1])
		}
		return c.Blob(200, "application/json", hdr1695Body)
	})
	names := make([]string, len(hdr1695Headers))
	for i, h := range hdr1695Headers {
		names[i] = h[0]
	}
	log.Printf("celeris: hdr1695 route GET /hdr1695: %d headers besides content-type and content-length: %s", len(names), strings.Join(names, ","))
}
