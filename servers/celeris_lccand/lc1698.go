package main

import (
	"log"

	"github.com/goceleris/celeris"
)

// LINGERCOST lane (throwaway branch ab/lingercost-*, not for merge): the server-close route of the cost read of celeris#1698.
// Identical in every servers/celeris_lc* module.
//
// GET /srvclose1698 answers 200, text/plain, the body of "/" ("Hello, World!"), and the response header Connection: close on every request. The
// server ends the connection after the response (the handler's close, which the PR makes the engine honour and, on its two engines, linger on). On a build
// without the handler-close half the header goes out and the connection stays open: the loadgen then waits 50 ms for a FIN that never comes and resets the
// connection (close_aborts), which is a different workload, not a cost.
func mountLC1698(srv *celeris.Server) {
	srv.GET("/srvclose1698", func(c *celeris.Context) error {
		c.SetHeader("connection", "close")
		return c.String(200, "Hello, World!")
	})
	log.Printf("celeris: lc1698 route GET /srvclose1698: the handler answers every request with Connection: close")
}
