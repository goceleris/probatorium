// Command server serves Context.Blob behind 0, 1, 3 or 8 handler headers, over
// HTTP/1.1 and HTTP/2 (h2c) on the epoll engine, for the count harness
// (throwaway branch, not for merge). On SIGUSR1 it prints allocation counters.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/goceleris/celeris"
)

var body = []byte("blob-body-13b")

// headers are the handler's own; a route sets the first n of them.
var headers = [8][2]string{
	{"x-request-id", "0123456789abcdef"},
	{"x-frame-options", "DENY"},
	{"cache-control", "no-store"},
	{"x-content-type-options", "nosniff"},
	{"referrer-policy", "no-referrer"},
	{"x-xss-protection", "0"},
	{"vary", "accept-encoding"},
	{"content-language", "en"},
}

func main() {
	bind := flag.String("bind", "127.0.0.1:8080", "address:port")
	flag.Parse()

	srv := celeris.New(celeris.Config{
		Addr:            *bind,
		Engine:          celeris.Epoll,
		Protocol:        celeris.Auto,
		AsyncHandlers:   true,
		ReadTimeout:     30 * time.Second,
		WriteTimeout:    30 * time.Second,
		IdleTimeout:     120 * time.Second,
		ShutdownTimeout: 10 * time.Second,
	})
	for _, n := range []int{0, 1, 3, 8} {
		own := headers[:n]
		srv.GET(fmt.Sprintf("/b%d", n), func(c *celeris.Context) error {
			for _, h := range own {
				c.SetHeader(h[0], h[1])
			}
			return c.Blob(200, "text/plain", body)
		})
	}

	usr := make(chan os.Signal, 4)
	signal.Notify(usr, syscall.SIGUSR1)
	go func() {
		var ms runtime.MemStats
		for range usr {
			runtime.ReadMemStats(&ms)
			fmt.Fprintf(os.Stderr, "MEMSTATS mallocs=%d totalalloc=%d\n", ms.Mallocs, ms.TotalAlloc)
		}
	}()
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		<-term
		os.Exit(0)
	}()

	if err := srv.Start(); err != nil {
		log.Fatalf("start: %v", err)
	}
}
