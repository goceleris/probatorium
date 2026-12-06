package main

// PER-LOOP CONNECTION COUNTS of the measured window (MCP99 lane, throwaway branch ab/mcp99-*, not for merge; declaration CUT/MAXCONNS/MAXCONNS-JUDGED-DECLARATION-20261206.md).
//
// The lane asks whether the p99 of a window follows how many of the 128 keep-alive connections the busiest of the 8 epoll loops carries. celeris exports no per-loop count (Metrics has the
// total ActiveConnections and the loop count Workers only), and the server code under test is not changed for this lane: the count is read from OUTSIDE the engine, in this adapter, from the
// kernel's own view of the process: every epoll loop owns one epoll instance, the instance of a loop lists (in /proc/self/fdinfo/<epfd>, the "tfd:" lines) every descriptor registered with
// it, and a loop's instance is recognised by the listen socket on the server's port (one SO_REUSEPORT listen socket per loop). The connections of a loop are the registered sockets that are
// not listening. See loopconns_linux.go. Nothing here writes to the engine, takes a lock the engine takes on its request path, or adds a route.
//
// Switch: PROBATORIUM_CELERIS_LOOPCONNS=1, set by EVERY column of the lane (servers/mcp99_arms.go): the same code path in all three arms, a flag, not a different binary. Unset: nothing starts.
//
// Trigger: one goroutine polls Server.EngineInfo().Metrics.ActiveConnections (atomic loads) every 500 ms. A WINDOW opens when the count first reaches lcMin (32; the cells open 128
// connections together when their warm-up begins) and closes when it falls below lcLow (4; the connections of a cell are closed when the cell ends, the harness's own health probes are one
// connection). The first sample of a window is taken lcFirst (15 s) after it opened, i.e. 5 s inside the 35 s measured window (warm-up 10 s), the second lcSecond (40 s) after, 5 s before the
// window ends. ONE log line per sample, two per window, to server.log in a fixed format:
//
//	LOOPCONNS window=<n> loops=[c0 c1 ... c7] sample=<1|2> t=<seconds since the window opened> total=<sum of loops> active=<Metrics.ActiveConnections>
//
// window numbers the windows of the process in order (a column's cells run one after the other in ONE process: window 1 is its first cell, window 2 its second). A sample that cannot read
// the loops prints "loops=[] ... unavailable=<reason>". Cost: two polls a second reading an atomic, and per sample the read of about a hundred /proc entries and the fdinfo of the loops'
// epoll instances (a few hundred microseconds, twice per window; reading an epoll fdinfo takes that instance's mutex, which its loop holds only while it scans its ready list).

import (
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/goceleris/celeris"
)

const (
	loopConnsEnv       = "PROBATORIUM_CELERIS_LOOPCONNS"
	loopConnsColumnEnv = "PROBATORIUM_CELERIS_MCP_COLUMN"
	lcPoll             = 500 * time.Millisecond
	lcMin              = 32
	lcLow              = 4
	lcFirst            = 15 * time.Second
	lcSecond           = 40 * time.Second
)

// lcWindows is the window state machine (no clock, no I/O: the test drives it).
type lcWindows struct {
	n      int // windows opened so far
	open   bool
	t0     time.Time
	s1, s2 bool
}

// step takes the active-connection count at now and returns the sample due (0 none, 1 or 2) and the window it belongs to. At most one sample per step.
func (w *lcWindows) step(now time.Time, active int64) (sample, window int) {
	if !w.open {
		if active >= lcMin {
			w.open, w.t0, w.s1, w.s2 = true, now, false, false
			w.n++
		}
		return 0, w.n
	}
	age := now.Sub(w.t0)
	switch {
	case !w.s1 && age >= lcFirst:
		w.s1 = true
		sample = 1
	case !w.s2 && age >= lcSecond:
		w.s2 = true
		sample = 2
	}
	if active < lcLow {
		w.open = false
	}
	return sample, w.n
}

// lcLine formats one sample (the fixed format the reader parses).
func lcLine(window, sample int, age time.Duration, loops []int, active int64, err error) string {
	if err != nil {
		return fmt.Sprintf("LOOPCONNS window=%d loops=[] sample=%d t=%.1f unavailable=%v active=%d", window, sample, age.Seconds(), err, active)
	}
	parts := make([]string, len(loops))
	total := 0
	for i, c := range loops {
		parts[i] = strconv.Itoa(c)
		total += c
	}
	return fmt.Sprintf("LOOPCONNS window=%d loops=[%s] sample=%d t=%.1f total=%d active=%d", window, strings.Join(parts, " "), sample, age.Seconds(), total, active)
}

// startLoopConns starts the logger when PROBATORIUM_CELERIS_LOOPCONNS=1 (an unset or other value starts nothing). bind is the server's -bind value.
func startLoopConns(ctx context.Context, srv *celeris.Server, bind string) {
	if os.Getenv(loopConnsEnv) != "1" {
		return
	}
	_, ps, err := net.SplitHostPort(bind)
	port, perr := strconv.Atoi(ps)
	if err != nil || perr != nil {
		log.Printf("celeris: loopconns: bind %q has no port: logger off", bind)
		return
	}
	log.Printf("celeris: loopconns: on (column=%q port=%d min=%d first=%s second=%s poll=%s)", os.Getenv(loopConnsColumnEnv), port, lcMin, lcFirst, lcSecond, lcPoll)
	go func() {
		var w lcWindows
		tk := time.NewTicker(lcPoll)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-tk.C:
				info := srv.EngineInfo()
				if info == nil {
					continue
				}
				active := info.Metrics.ActiveConnections
				sample, window := w.step(now, active)
				if sample == 0 {
					continue
				}
				loops, err := sampleLoopConns(port)
				log.Print(lcLine(window, sample, now.Sub(w.t0), loops, active, err))
			}
		}
	}()
}
