package main

import (
	"github.com/goceleris/celeris"
	"github.com/goceleris/celeris/middleware/sse"
)

// Routes of the StreamWriter pair lane (throwaway branch ab/swpair-*, not for
// merge). This file is byte-identical in every servers/celeris_sw* module; only
// the celeris pin in go.mod differs between the modules.

// swBody is the one chunk a streamed cell writes.
var swBody = []byte("Hello, stream!\n")

// swHeaders are the headers the handler itself gives to WriteHeader.
var swHeaders = [][2]string{{"content-type", "text/plain; charset=utf-8"}}

// swStream is the short stream: WriteHeader, one Write, Close.
func swStream(c *celeris.Context, headers [][2]string) error {
	sw := c.StreamWriter()
	if sw == nil {
		return celeris.NewHTTPError(500, "no stream writer")
	}
	if err := sw.WriteHeader(200, headers); err != nil {
		return err
	}
	if _, err := sw.Write(swBody); err != nil {
		return err
	}
	return sw.Close()
}

// swFourHeaders is a middleware that sets four response headers.
func swFourHeaders(c *celeris.Context) error {
	c.SetHeader("x-content-type-options", "nosniff")
	c.SetHeader("x-frame-options", "DENY")
	c.SetHeader("referrer-policy", "no-referrer")
	c.SetHeader("x-request-id", "0123456789abcdef")
	return c.Next()
}

func registerSwPairRoutes(srv *celeris.Server) {
	srv.GET("/sw-short", func(c *celeris.Context) error {
		return swStream(c, swHeaders)
	})
	// The handler gives only its own header. What of the middleware's four
	// reaches the wire is the library's own behaviour.
	srv.GET("/sw-mw4", swFourHeaders, func(c *celeris.Context) error {
		return swStream(c, swHeaders)
	})
	// The handler passes the Context's headers on itself, so the same header
	// lines go on the wire whether or not the library adds them.
	srv.GET("/sw-mw4-echo", swFourHeaders, func(c *celeris.Context) error {
		set := c.ResponseHeaders()
		h := make([][2]string, 0, len(set)+len(swHeaders))
		h = append(h, set...)
		h = append(h, swHeaders...)
		return swStream(c, h)
	})
	// Server-Sent Events: the stream opens and the handler ends it at once.
	srv.GET("/sw-sse-end", sse.New(sse.Config{
		HeartbeatInterval: -1,
		Handler:           func(*sse.Client) {},
	}))
}
