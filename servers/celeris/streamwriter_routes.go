package main

import "github.com/goceleris/celeris"

// The routes of the sw-short and sw-mw4-echo rows (scenarios/streamwriter.go).
//
// This file is the same in servers/celeris and servers/celeris_v1511
// (servers/baseline_test.go), so it does what a v1.5.11 program has to do:
// WriteHeader before the first Write, with every header the response is to
// carry passed to it. v1.5.11 puts none of the Context's headers on a
// StreamWriter's head by itself.

// swBody is the one chunk a streamed response writes.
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

func registerStreamWriterRoutes(srv *celeris.Server) {
	srv.GET("/sw-short", func(c *celeris.Context) error {
		return swStream(c, swHeaders)
	})
	// The handler passes the Context's headers on to WriteHeader itself, so
	// the four of the middleware are on the wire whether or not the library
	// would add them.
	srv.GET("/sw-mw4-echo", swFourHeaders, func(c *celeris.Context) error {
		set := c.ResponseHeaders()
		h := make([][2]string, 0, len(set)+len(swHeaders))
		h = append(h, set...)
		h = append(h, swHeaders...)
		return swStream(c, h)
	})
}
