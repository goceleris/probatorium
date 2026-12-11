package hmx

// D SHAPE (frozen definition): a pause in 1 of 10 dispatches, modelling a descheduled worker. This file exists only in the
// copy of the harness that build.sh places at driver/hmd (HMX_DEST=driver/hmd), because the hook lives in
// driver/internal/eventloop and only code under driver/ may import it. The delay is the STIMULUS of the shape (two
// delays: 300 us and 5 ms), it is not a trigger of any cut or kill.
//   HM_DELAY_US=300|5000   HM_DELAY_EVERY=10 (default)
// The hook is called by the event loop's workers (every driver that uses the loop: memcached, Redis standalone/loop,
// Postgres loop) and by the memcached driver's dispatch; the Redis driver's own dispatch call comes with #1446.

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/goceleris/celeris/driver/internal/eventloop"
)

var dPause *eventloop.Pause

func init() {
	us, _ := strconv.Atoi(os.Getenv("HM_DELAY_US"))
	if us <= 0 {
		return
	}
	every := 10
	if e, err := strconv.Atoi(os.Getenv("HM_DELAY_EVERY")); err == nil && e > 0 {
		every = e
	}
	dPause = eventloop.NewPause(every, time.Duration(us)*time.Microsecond)
	eventloop.SetDispatchPause(dPause)
	fmt.Printf("HMD pause installed: 1 in %d dispatches sleeps %d us\n", every, us)
	// FINAL (28 Nov 2026): nothing called dPauseReport, so the definition's "HMD pause calls/hits is printed so that a cell where the hook never fired is visible" did not hold.
	// A report every 5 s (the last one is at most 5 s before the end of the run) makes a D cell whose hook never fired visible in the log: hits=0.
	go func() {
		for {
			time.Sleep(5 * time.Second)
			dPauseReport()
		}
	}()
}

// dPauseReport prints how often the pause fired (called from the cell's summary when it exists).
func dPauseReport() {
	if dPause != nil {
		fmt.Printf("HMD pause calls=%d hits=%d\n", dPause.Calls(), dPause.Hits())
	}
}
