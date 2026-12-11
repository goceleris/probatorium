package hmx

// NESTED-QUERY program of CONNECTOR-STARTED-ENGINE.md section 3.1: PAR goroutines each hold a 3000-row streaming result open and run
// a second statement (SELECT 1) inside the rows loop, on one database/sql DB (default Connector, no engine). Per run a fresh
// sql.DB; "stalled" = the longest inner statement took >= 1 s; the run context is 25 s. D1 (database/sql direct by default) must
// show no stall; with HM_STREAMING=1 (WithStreaming, loop) the stall of main stays (EXPECTED-STALL).
// Env: HM_DRIVER=nested  HM_ADDR=<DSN>  HM_PAR=4|8  HM_RUNS=30  HM_STREAMING=0|1

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pg "github.com/goceleris/celeris/driver/postgres"
)

func TestNested(t *testing.T) {
	if os.Getenv("HM_DRIVER") != "nested" {
		t.Skip("HM_DRIVER!=nested")
	}
	dsn := os.Getenv("HM_ADDR")
	par := envInt("HM_PAR", 4)
	runs := envInt("HM_RUNS", 30)
	var ok, stalled, late, ctxHit, errs int
	var worst time.Duration
	for r := 0; r < runs; r++ {
		cn, err := pg.NewConnector(dsn)
		if err != nil {
			t.Fatal(err)
		}
		if streamingOn() {
			cn = applyStreaming(t, cn)
		}
		db := sql.OpenDB(cn)
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		var wg sync.WaitGroup
		var maxInner atomic.Int64
		var runErr atomic.Pointer[error]
		for g := 0; g < par; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				rows, err := db.QueryContext(ctx, "SELECT g, repeat('x', 20) FROM generate_series(1,3000) g")
				if err != nil {
					runErr.Store(&err)
					return
				}
				defer rows.Close()
				for rows.Next() {
					var a int
					var b string
					_ = rows.Scan(&a, &b)
					var x int
					st := time.Now()
					if err := db.QueryRowContext(ctx, "SELECT 1").Scan(&x); err != nil {
						runErr.Store(&err)
						return
					}
					if d := int64(time.Since(st)); d > maxInner.Load() {
						maxInner.Store(d)
					}
				}
			}()
		}
		wg.Wait()
		hit := ctx.Err() != nil
		cancel()
		_ = db.Close()
		mi := time.Duration(maxInner.Load())
		if mi > worst {
			worst = mi
		}
		switch {
		case runErr.Load() != nil && hit:
			ctxHit++
			stalled++
		case runErr.Load() != nil:
			errs++
			stalled++
		case mi >= time.Second:
			late++
			stalled++
		default:
			ok++
		}
	}
	fmt.Printf("HMN par=%d streaming=%v runs=%d ok=%d stalled=%d (until the 25 s ctx=%d, error=%d, late without error=%d) worstInner=%v\n",
		par, streamingOn(), runs, ok, stalled, ctxHit, errs, late, worst.Round(time.Millisecond))
}
