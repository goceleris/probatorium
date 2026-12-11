package main

import (
	"log"

	"github.com/goceleris/celeris"
)

// ROWS56 cost lane (throwaway branch ab/rows56cost-*, not for merge): the server shape that runs the paths celeris#1689 and celeris#1690 change.
// Identical in every servers/celeris_r56* module.
//
//   - one global middleware that only calls Next, so a request no route matches runs a chain of its own;
//   - a NotFound handler that answers 200 with the built-in 404's body. The request still matches no route and runs the unmatched chain; the status is
//     200 because loadgen counts a status of 400 or above as an error and records no rate and no latency for it;
//   - one .Async() route, so a sync-default server dispatches async at all (the condition of celeris#1690).
func mountRows56(srv *celeris.Server) {
	srv.Use(func(c *celeris.Context) error { return c.Next() })
	srv.NotFound(func(c *celeris.Context) error { return c.Blob(200, "text/plain", []byte("404 Not Found")) })
	srv.GET("/r56-async", func(c *celeris.Context) error { return c.String(200, "async") }).Async()
	log.Printf("celeris: rows56 server shape: global middleware, NotFound answers 200, one .Async() route")
}
