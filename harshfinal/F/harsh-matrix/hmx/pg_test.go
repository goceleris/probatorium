package hmx

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pg "github.com/goceleris/celeris/driver/postgres"
)

type pgRows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close() error
	Columns() ([]string, error)
}

type pgTx interface {
	queryRow(ctx context.Context, q string, args []any, dest ...any) error
	exec(ctx context.Context, q string, args []any) error
	commit() error
	rollback() error
}

type pgAPI interface {
	queryRow(ctx context.Context, q string, args []any, dest ...any) error
	rows(ctx context.Context, q string, args []any) (pgRows, error)
	exec(ctx context.Context, q string, args []any) error
	begin(ctx context.Context) (pgTx, error)
	close()
}

// ---- native adapter ----
type nativeAPI struct{ p *pg.Pool }
type nativeRows struct{ r *pg.Rows }

func (n nativeRows) Next() bool                 { return n.r.Next() }
func (n nativeRows) Scan(dest ...any) error     { return n.r.Scan(dest...) }
func (n nativeRows) Err() error                 { return n.r.Err() }
func (n nativeRows) Close() error               { return n.r.Close() }
func (n nativeRows) Columns() ([]string, error) { return n.r.Columns(), nil }

func (a nativeAPI) queryRow(ctx context.Context, q string, args []any, dest ...any) error {
	return a.p.QueryRow(ctx, q, args...).Scan(dest...)
}
func (a nativeAPI) rows(ctx context.Context, q string, args []any) (pgRows, error) {
	r, err := a.p.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return nativeRows{r}, nil
}
func (a nativeAPI) exec(ctx context.Context, q string, args []any) error {
	_, err := a.p.ExecContext(ctx, q, args...)
	return err
}
func (a nativeAPI) begin(ctx context.Context) (pgTx, error) {
	tx, err := a.p.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return nativeTx{tx}, nil
}
func (a nativeAPI) close() { _ = a.p.Close() }

type nativeTx struct{ t *pg.Tx }

func (a nativeTx) queryRow(ctx context.Context, q string, args []any, dest ...any) error {
	return a.t.QueryRow(ctx, q, args...).Scan(dest...)
}
func (a nativeTx) exec(ctx context.Context, q string, args []any) error {
	_, err := a.t.ExecContext(ctx, q, args...)
	return err
}
func (a nativeTx) commit() error   { return a.t.Commit() }
func (a nativeTx) rollback() error { return a.t.Rollback() }

// ---- database/sql adapter ----
type sqlAPI struct{ db *sql.DB }

func (a sqlAPI) queryRow(ctx context.Context, q string, args []any, dest ...any) error {
	return a.db.QueryRowContext(ctx, q, args...).Scan(dest...)
}
func (a sqlAPI) rows(ctx context.Context, q string, args []any) (pgRows, error) {
	r, err := a.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return r, nil
}
func (a sqlAPI) exec(ctx context.Context, q string, args []any) error {
	_, err := a.db.ExecContext(ctx, q, args...)
	return err
}
func (a sqlAPI) begin(ctx context.Context) (pgTx, error) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return sqlTx{tx}, nil
}
func (a sqlAPI) close() { _ = a.db.Close() }

type sqlTx struct{ t *sql.Tx }

func (a sqlTx) queryRow(ctx context.Context, q string, args []any, dest ...any) error {
	return a.t.QueryRowContext(ctx, q, args...).Scan(dest...)
}
func (a sqlTx) exec(ctx context.Context, q string, args []any) error {
	_, err := a.t.ExecContext(ctx, q, args...)
	return err
}
func (a sqlTx) commit() error   { return a.t.Commit() }
func (a sqlTx) rollback() error { return a.t.Rollback() }

type cfState struct {
	mu    sync.Mutex
	calls map[string]cfCall
	n     int
}
type cfCall struct {
	n  int
	ok bool
}

func TestHarshPG(t *testing.T) {
	if os.Getenv("HM_DRIVER") != "pg" {
		t.Skip("HM_DRIVER!=pg")
	}
	mode := os.Getenv("HM_MODE")
	api := os.Getenv("HM_API") // native | sql (NewConnector, loop) | sqlreg (sql.Open("celeris-postgres", dsn))
	dsn := os.Getenv("HM_ADDR")
	padN := envInt("HM_PAD", 24000)
	h := &harness{}
	srv := startServer(t, mode, h)
	bg := context.Background()
	tag := fmt.Sprintf("%d", time.Now().UnixNano()%1e9)
	tb := func(n string) string { return "hm" + tag + "_" + n }

	vp, err := pg.Open(dsn, pg.WithMaxOpen(2))
	if err != nil {
		t.Fatal(err)
	}
	defer vp.Close()
	for _, q := range []string{
		"CREATE UNLOGGED TABLE " + tb("b") + " (id text, pad text)",
		"CREATE UNLOGGED TABLE " + tb("tx") + " (id text, pad text)",
		"CREATE UNLOGGED TABLE " + tb("m") + " (id text, pad text)",
		"CREATE UNLOGGED TABLE " + tb("rs") + " (id text)",
	} {
		if _, err := vp.ExecContext(bg, q); err != nil {
			t.Fatal(err, q)
		}
	}
	for g := 0; g < 8; g++ {
		q := fmt.Sprintf("CREATE UNLOGGED TABLE %s%d (call text, g int, pad text)", tb("cf"), g)
		if _, err := vp.ExecContext(bg, q); err != nil {
			t.Fatal(err, q)
		}
	}
	defer func() {
		for _, n := range []string{"b", "tx", "m", "rs"} {
			_, _ = vp.ExecContext(bg, "DROP TABLE IF EXISTS "+tb(n))
		}
		for g := 0; g < 8; g++ {
			_, _ = vp.ExecContext(bg, fmt.Sprintf("DROP TABLE IF EXISTS %s%d", tb("cf"), g))
		}
	}()

	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	dsnCached := dsn + sep + "auto_cache_statements=true"
	dsnUnnamed := dsn + sep + "auto_cache_statements=false"
	var native *pg.Pool
	mk := func(d string) pgAPI {
		switch api {
		case "native":
			opts := []pg.Option{pg.WithMaxOpen(8)}
			if srv != nil {
				opts = append(opts, pg.WithEngine(srv))
			}
			p, err := pg.Open(d, opts...)
			if err != nil {
				t.Fatal(err)
			}
			if native == nil {
				native = p
			}
			return nativeAPI{p}
		case "sql":
			cn, err := pg.NewConnector(d)
			if err != nil {
				t.Fatal(err)
			}
			if streamingOn() {
				cn = applyStreaming(t, cn)
			}
			if srv != nil {
				cn = cn.WithEngine(srv)
			}
			db := sql.OpenDB(cn)
			db.SetMaxOpenConns(8)
			db.SetMaxIdleConns(8)
			return sqlAPI{db}
		default: // sqlreg
			db, err := sql.Open(pg.DriverName, streamingDSN(d))
			if err != nil {
				t.Fatal(err)
			}
			db.SetMaxOpenConns(8)
			db.SetMaxIdleConns(8)
			return sqlAPI{db}
		}
	}
	cached := mk(dsnCached)
	unnamed := mk(dsnUnnamed)
	defer cached.close()
	defer unnamed.close()
	a := cached

	if os.Getenv("HM_CANARY") == "1" { // pin the workload and a canary to worker 0 (native pools)
		if api == "native" {
			h.ctxHook = func(ctx context.Context) context.Context { return pg.WithWorker(ctx, 0) }
		}
		var cn, cslow, cerr atomic.Int64
		var cmax atomic.Int64
		h.side = func(stop <-chan struct{}) {
			// live line every 3 s, so a run that hangs and exits still reports the canary (the last "HM canary-live" line)
			go func() {
				t := time.NewTicker(3 * time.Second)
				defer t.Stop()
				for {
					select {
					case <-stop:
						return
					case <-t.C:
						fmt.Printf("HM canary-live: calls=%d slow(>1s)=%d errors=%d max_ms=%.1f\n", cn.Load(), cslow.Load(), cerr.Load(), float64(cmax.Load())/1000)
					}
				}
			}()
			for {
				select {
				case <-stop:
					fmt.Printf("HM canary: calls=%d slow(>1s)=%d errors=%d max_ms=%.1f\n", cn.Load(), cslow.Load(), cerr.Load(), float64(cmax.Load())/1000)
					return
				default:
				}
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				if api == "native" {
					ctx = pg.WithWorker(ctx, 0)
				}
				st := time.Now()
				var m string
				err := unnamedCanary(a, ctx, &m)
				cancel()
				el := time.Since(st)
				cn.Add(1)
				if err != nil || m != "canary" {
					cerr.Add(1)
				}
				if el > time.Second {
					cslow.Add(1)
				}
				if us := el.Microseconds(); us > cmax.Load() {
					cmax.Store(us)
				}
				time.Sleep(2 * time.Millisecond)
			}
		}
	}

	chk := func(c *call, what string, got, exp string) bool {
		if got != exp {
			c.wrongf("%s => %.50q (len %d), want %.50q (len %d)", what, got, len(got), exp, len(exp))
			return false
		}
		return true
	}
	rn := func(c *call, lo int) int { return lo + c.rng.IntN(padN-lo+1) }

	// ---- simple protocol (no arguments), large value ----
	h.add("simple", 4, func(c *call) {
		n := rn(c, 1000)
		var m, p string
		q := fmt.Sprintf("SELECT 's-%s', repeat('x', %d)", c.id, n)
		if c.fail(cached.queryRow(c.ctx, q, nil, &m, &p)) {
			return
		}
		if chk(c, "simple marker", m, "s-"+c.id) && chk(c, "simple pad", p, strings.Repeat("x", n)) {
			c.ks.ok.Add(1)
		}
	})
	extQ := "SELECT $1::text || '|' || repeat('y', $2::int), $2::int"
	ext := func(ap pgAPI) func(c *call) {
		return func(c *call) {
			n := rn(c, 1000)
			var v string
			var k int64
			if c.fail(ap.queryRow(c.ctx, extQ, []any{c.id, int64(n)}, &v, &k)) {
				return
			}
			if chk(c, "ext value", v, c.id+"|"+strings.Repeat("y", n)) && k == int64(n) {
				c.ks.ok.Add(1)
			} else if k != int64(n) {
				c.wrongf("ext int col => %d want %d", k, n)
			}
		}
	}
	h.add("ext-cached", 4, ext(cached))
	h.add("ext-unnamed", 4, ext(unnamed))

	// ---- Rows ----
	rowsKind := func(minRows, maxRows, lo, hi int, tail bool) func(c *call) {
		return func(c *call) {
			nrows := minRows + c.rng.IntN(maxRows-minRows+1)
			n := lo + c.rng.IntN(hi-lo+1)
			take := nrows
			if tail && c.rng.IntN(3) == 0 {
				take = 1 + c.rng.IntN(nrows)
			}
			rs, err := a.rows(c.ctx, "SELECT g::int, $1::text || '-' || g, repeat('z', $2::int) FROM generate_series(1, $3::int) g", []any{c.id, int64(n), int64(nrows)})
			if c.fail(err) {
				return
			}
			got := 0
			for rs.Next() {
				var g int64
				var m, p string
				if err := rs.Scan(&g, &m, &p); err != nil {
					c.fail(err)
					break
				}
				got++
				if g != int64(got) || m != fmt.Sprintf("%s-%d", c.id, got) || len(p) != n || strings.Count(p, "z") != n {
					c.wrongf("rows row %d: g=%d m=%.40q plen=%d (want n=%d, marker %s-%d)", got, g, m, len(p), n, c.id, got)
					break
				}
				c.ks.ok.Add(1)
				if got >= take {
					break
				}
			}
			if rerr := rs.Err(); rerr != nil {
				c.fail(rerr)
			} else if got < take {
				c.wrongf("rows short: got %d of %d with no error", got, take)
			}
			if cerr := rs.Close(); cerr != nil {
				c.fail(cerr)
			}
		}
	}
	h.add("rows-stream", 1, rowsKind(64, 100, 2000, 8000, true)) // >= 64 rows
	h.add("rows-small", 2, rowsKind(1, 8, 2000, padN, false))    // few rows, fully read

	// ---- the waitForQueryRows hang shape ----
	h.add("hang", 1, func(c *call) {
		d := time.Duration(200+c.rng.IntN(14800)) * time.Microsecond
		c.own(d)
		ctx, cancel := context.WithTimeout(context.Background(), d)
		defer cancel()
		h.mu.RLock()
		hook := h.ctxHook
		h.mu.RUnlock()
		if hook != nil {
			ctx = hook(ctx)
		}
		rs, err := a.rows(ctx, "SELECT g, repeat('x', 200) FROM generate_series(1, 300000) g", nil)
		if c.fail(err) {
			return
		}
		got := 0
		for rs.Next() && got < 10 {
			var g int64
			var p string
			if err := rs.Scan(&g, &p); err != nil {
				c.fail(err)
				break
			}
			got++
			if g != int64(got) || p != strings.Repeat("x", 200) {
				c.wrongf("hang-shape row %d: g=%d plen=%d", got, g, len(p))
				break
			}
			c.ks.ok.Add(1)
		}
		if rerr := rs.Err(); rerr != nil {
			c.fail(rerr)
		}
		if cerr := rs.Close(); cerr != nil {
			c.fail(cerr)
		}
	})

	// ---- batch: three INSERTs in one simple multi-statement Exec (atomic), verified at the end ----
	var batchOK sync.Map
	h.add("batch", 1, func(c *call) {
		q := fmt.Sprintf("INSERT INTO %[2]s VALUES ('%[1]s-0', repeat('b',200)); INSERT INTO %[2]s VALUES ('%[1]s-1', repeat('b',200)); INSERT INTO %[2]s VALUES ('%[1]s-2', repeat('b',200))", c.id, tb("b"))
		if !c.fail(a.exec(c.ctx, q, nil)) {
			batchOK.Store(c.id, true)
			c.ks.ok.Add(1)
		}
	})

	// ---- Tx under deadlines ----
	var txCommitted, txRolled sync.Map
	h.add("tx", 2, func(c *call) {
		tx, err := a.begin(c.ctx)
		if c.fail(err) {
			return
		}
		n1 := rn(c, 1000)
		var v string
		var k int64
		if err = tx.queryRow(c.ctx, extQ, []any{c.id + "a", int64(n1)}, &v, &k); err != nil {
			c.fail(err)
			_ = tx.rollback()
			return
		}
		if !chk(c, "tx q1", v, c.id+"a|"+strings.Repeat("y", n1)) || k != int64(n1) {
			_ = tx.rollback()
			return
		}
		c.ks.ok.Add(1)
		if err := tx.exec(c.ctx, "INSERT INTO "+tb("tx")+" VALUES ($1, repeat('t', 200))", []any{c.id}); err != nil {
			c.fail(err)
			_ = tx.rollback()
			return
		}
		n2 := rn(c, 1000)
		var m, p string
		if err = tx.queryRow(c.ctx, "SELECT $1::text, repeat('u', $2::int)", []any{c.id + "b", int64(n2)}, &m, &p); err != nil {
			c.fail(err)
			_ = tx.rollback()
			return
		}
		if !chk(c, "tx q2 marker", m, c.id+"b") || !chk(c, "tx q2 pad", p, strings.Repeat("u", n2)) {
			_ = tx.rollback()
			return
		}
		c.ks.ok.Add(1)
		if c.rng.IntN(5) == 0 {
			if err := tx.rollback(); err != nil {
				c.fail(err)
			} else {
				txRolled.Store(c.id, true)
			}
			return
		}
		if err := tx.commit(); err != nil {
			c.fail(err)
			return
		}
		txCommitted.Store(c.id, true)
	})

	// ---- multi-statement shapes (simple protocol, QueryContext): record exactly what comes back ----
	var mInserted sync.Map // id -> true when the call returned no error
	multiQ := func(name string, build func(id string, n int) string, expectSelectRows int) {
		h.add(name, 1, func(c *call) {
			n := 1000 + c.rng.IntN(8000)
			id := c.id
			rs, err := a.rows(c.ctx, build(id, n), nil)
			if c.fail(err) {
				return
			}
			sig := []string{}
			total := 0
			cols, _ := rs.Columns()
			sig = append(sig, fmt.Sprintf("cols=%d", len(cols)))
			for rs.Next() {
				nc := len(cols)
				if nc == 0 {
					nc = 1
				}
				dest := make([]string, nc)
				ptrs := make([]any, nc)
				for i := range dest {
					ptrs[i] = &dest[i]
				}
				if err := rs.Scan(ptrs...); err != nil {
					sig = append(sig, "scanErr")
					if isDeadlineErr(err) {
						c.fail(err)
					} else {
						c.wrongf("multi %s: Columns()=%d %v but Scan of row %d failed: %v", name, len(cols), cols, total+1, err)
					}
					break
				}
				total++
				sig = append(sig, fmt.Sprintf("row%d[%.1s]", total, dest[0]))
				for i, v := range dest {
					okv := v == "" || v == "bb" || v == "a-"+id || v == "b-"+id || v == "hm-"+id
					if !okv && len(v) >= 100 {
						okv = strings.Trim(v, "a") == "" || strings.Trim(v, "b") == ""
					}
					if !okv {
						c.wrongf("multi %s row %d col %d => %.50q (len %d): not this call's data", name, total, i, v, len(v))
					}
				}
			}
			if rerr := rs.Err(); rerr != nil {
				c.fail(rerr)
			}
			if cerr := rs.Close(); cerr != nil {
				c.fail(cerr)
			}
			if c.failed {
				return
			}
			c.note(fmt.Sprintf("outcome %s: %s", name, strings.Join(sig, " ")))
			if total != expectSelectRows {
				c.ks.x("rowsNotAsSelects").Add(1)
			}
			mInserted.Store(id, true)
			c.ks.ok.Add(1)
		})
	}
	P := func(ch byte, n int) string { return strings.Repeat(string(rune(ch)), n) }
	multiQ("m-2then3", func(id string, n int) string {
		return fmt.Sprintf("SELECT 'a-%s', '%s'; SELECT 'b-%s', 'bb', '%s'", id, P('a', n), id, P('b', n))
	}, 2)
	multiQ("m-same", func(id string, n int) string {
		return fmt.Sprintf("SELECT 'a-%s', '%s'; SELECT 'b-%s', '%s'", id, P('a', n), id, P('b', n))
	}, 2)
	multiQ("m-set-select", func(id string, n int) string {
		return fmt.Sprintf("SET application_name = 'hm-%s'; SELECT current_setting('application_name'), 'a-%s'", id, id)
	}, 1)
	multiQ("m-select-update", func(id string, n int) string {
		return fmt.Sprintf("SELECT 'a-%s', '%s'; UPDATE %s SET pad = 'u' WHERE id = '%s'", id, P('a', n), tb("m"), id)
	}, 1)
	multiQ("m-update-select", func(id string, n int) string {
		return fmt.Sprintf("UPDATE %s SET pad = 'u' WHERE id = '%s'; SELECT 'a-%s', '%s'", tb("m"), id, id, P('a', n))
	}, 1)
	multiQ("m-insert-select", func(id string, n int) string {
		return fmt.Sprintf("INSERT INTO %s VALUES ('%s', 'p'); SELECT 'a-%s', '%s'", tb("m"), id, id, P('a', n))
	}, 1)
	multiQ("m-select-insert", func(id string, n int) string {
		return fmt.Sprintf("SELECT 'a-%s', '%s'; INSERT INTO %s VALUES ('%s', 'p')", id, P('a', n), tb("m"), id)
	}, 1)
	h.add("m-exec-selects", 1, func(c *call) {
		n := 1000 + c.rng.IntN(8000)
		q := fmt.Sprintf("SELECT 'a-%s', '%s'; SELECT 'b-%s'; SELECT 3", c.id, P('a', n), c.id)
		if !c.fail(a.exec(c.ctx, q, nil)) {
			c.ks.ok.Add(1)
		}
	})

	// ---- ResetSession / IsValid: a database/sql conn returned mid-transaction ----
	if api != "native" {
		sdb := a.(sqlAPI).db
		var rsStored sync.Map
		h.add("resetsession", 1, func(c *call) {
			cn, err := sdb.Conn(c.ctx)
			if c.fail(err) {
				return
			}
			_, err = cn.ExecContext(c.ctx, "BEGIN")
			if err == nil {
				_, err = cn.ExecContext(c.ctx, "INSERT INTO "+tb("rs")+" VALUES ('"+c.id+"')")
			}
			c.fail(err)
			_ = cn.Close() // returned mid-transaction
			if err != nil {
				return
			}
			var n int64
			if c.fail(sdb.QueryRowContext(c.ctx, "SELECT count(*) FROM "+tb("rs")+" WHERE id = '"+c.id+"'").Scan(&n)) {
				return
			}
			if n != 0 {
				c.wrongf("row inserted in a transaction that was never committed is visible (count=%d)", n)
				return
			}
			rsStored.Store(c.id, true)
			c.ks.ok.Add(1)
		})
	}

	// ---- native only: CopyTo, CopyFrom ----
	cfs := make([]*cfState, 64)
	for i := range cfs {
		cfs[i] = &cfState{calls: map[string]cfCall{}}
	}
	var cfBad atomic.Int64
	if api == "native" {
		h.add("copyto", 1, func(c *call) {
			n := 3 + c.rng.IntN(28)
			padc := rn(c, 2000)
			q := fmt.Sprintf("COPY (SELECT g, '%s-'||g, repeat('c', %d) FROM generate_series(1,%d) g) TO STDOUT", c.id, padc, n)
			var done atomic.Bool
			var cnt, late atomic.Int64
			var badRow atomic.Bool
			err := native.CopyTo(c.ctx, q, func(row []byte) error {
				if done.Load() {
					late.Add(1)
				}
				j := cnt.Add(1)
				s := strings.TrimSuffix(string(row), "\n")
				f := strings.Split(s, "\t")
				if len(f) != 3 || f[0] != fmt.Sprint(j) || f[1] != fmt.Sprintf("%s-%d", c.id, j) || f[2] != strings.Repeat("c", padc) {
					if !badRow.Swap(true) {
						c.wrongf("copyto row %d => %.60q (len %d), want id %s-%d plen %d", j, s, len(s), c.id, j, padc)
					}
				}
				return nil
			})
			done.Store(true)
			if late.Load() > 0 {
				c.ks.x("lateDestCb").Add(late.Load())
			}
			if c.fail(err) {
				return
			}
			if cnt.Load() != int64(n) && !badRow.Load() {
				c.wrongf("copyto got %d rows, want %d", cnt.Load(), n)
			} else if !badRow.Load() {
				c.ks.ok.Add(1)
			}
		})
		h.add("copyfrom", 1, func(c *call) {
			st := cfs[c.g%64]
			tbl := fmt.Sprintf("%s%d", tb("cf"), c.g%8)
			n := 2 + c.rng.IntN(9)
			rows := make([][]any, n)
			for i := range rows {
				rows[i] = []any{c.id, i + 1, strings.Repeat("c", padN)}
			}
			cnt, err := native.CopyFrom(c.ctx, tbl, []string{"call", "g", "pad"}, pg.CopyFromSlice(rows))
			st.mu.Lock()
			st.calls[c.id] = cfCall{n: n, ok: err == nil}
			st.n++
			doVerify := st.n%60 == 0
			st.mu.Unlock()
			if !c.fail(err) {
				if cnt != int64(n) {
					c.wrongf("copyfrom returned count %d, want %d", cnt, n)
				} else {
					c.ks.ok.Add(1)
				}
			}
			if doVerify {
				verifyCF(vp, tbl, st, padN, &cfBad)
			}
		})
	}

	h.run(t, "pg-"+api, mode)

	// ---- end-of-run verification of what was stored ----
	var bad []string
	cnt := map[string]int{}
	if rs, err := vp.QueryContext(bg, "SELECT id FROM "+tb("b")); err == nil {
		for rs.Next() {
			var id string
			_ = rs.Scan(&id)
			cnt[id[:strings.LastIndexByte(id, '-')]]++
		}
		rs.Close()
		nOK, nTorn := 0, 0
		batchOK.Range(func(k, _ any) bool {
			nOK++
			if cnt[k.(string)] != 3 {
				bad = append(bad, fmt.Sprintf("batch call %v succeeded but stored %d of 3 rows", k, cnt[k.(string)]))
			}
			return true
		})
		for id, n := range cnt {
			if n != 3 {
				nTorn++
				bad = append(bad, fmt.Sprintf("batch call %s stored %d of 3 rows (torn)", id, n))
			}
		}
		fmt.Printf("HM verify batch: ok-calls=%d stored-calls=%d torn=%d\n", nOK, len(cnt), nTorn)
	}
	cnt = map[string]int{}
	if rs, err := vp.QueryContext(bg, "SELECT id FROM "+tb("tx")); err == nil {
		for rs.Next() {
			var id string
			_ = rs.Scan(&id)
			cnt[id]++
		}
		rs.Close()
		nc, nr := 0, 0
		txCommitted.Range(func(k, _ any) bool {
			nc++
			if cnt[k.(string)] != 1 {
				bad = append(bad, fmt.Sprintf("tx %v committed OK but stored %d rows", k, cnt[k.(string)]))
			}
			return true
		})
		txRolled.Range(func(k, _ any) bool {
			nr++
			if cnt[k.(string)] != 0 {
				bad = append(bad, fmt.Sprintf("tx %v rolled back OK but stored %d rows", k, cnt[k.(string)]))
			}
			return true
		})
		for id, n := range cnt {
			if n > 1 {
				bad = append(bad, fmt.Sprintf("tx %s stored %d rows", id, n))
			}
		}
		fmt.Printf("HM verify tx: committed-ok=%d rolledback-ok=%d stored=%d\n", nc, nr, len(cnt))
	}
	cnt = map[string]int{}
	if rs, err := vp.QueryContext(bg, "SELECT id FROM "+tb("m")); err == nil {
		for rs.Next() {
			var id string
			_ = rs.Scan(&id)
			cnt[id]++
		}
		rs.Close()
		mInserted.Range(func(k, _ any) bool { return true })
		dup := 0
		for id, n := range cnt {
			if n > 1 {
				dup++
				bad = append(bad, fmt.Sprintf("multi-statement insert %s stored %d rows (duplicated)", id, n))
			}
		}
		fmt.Printf("HM verify multi-inserts: stored=%d duplicated=%d\n", len(cnt), dup)
	}
	for g := 0; g < 8; g++ {
		verifyCF(vp, fmt.Sprintf("%s%d", tb("cf"), g), cfs[g], padN, &cfBad)
	}
	fmt.Printf("HM verify copyfrom: bad=%d\n", cfBad.Load())
	sort.Strings(bad)
	for i, b := range bad {
		if i < 6 {
			fmt.Println("HM wrong: [verify]", b)
		}
	}
	fmt.Printf("HM verify total stored-data WRONG=%d\n", len(bad)+int(cfBad.Load()))
	if len(bad) > 0 || cfBad.Load() > 0 {
		t.Fail()
	}
	_ = rand.IntN
}

func unnamedCanary(a pgAPI, ctx context.Context, m *string) error {
	return a.queryRow(ctx, "SELECT 'canary'", nil, m)
}

func verifyCF(vp *pg.Pool, tbl string, st *cfState, padN int, bad *atomic.Int64) {
	st.mu.Lock()
	calls := st.calls
	st.calls = map[string]cfCall{}
	st.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rs, err := vp.QueryContext(ctx, fmt.Sprintf("SELECT call, count(*), min(g), max(g), count(*) filter (where pad <> repeat('c', %d)) FROM %s GROUP BY call", padN, tbl))
	if err != nil {
		return
	}
	seen := map[string]bool{}
	for rs.Next() {
		var id string
		var n, mn, mx, badpad int64
		if err := rs.Scan(&id, &n, &mn, &mx, &badpad); err != nil {
			break
		}
		seen[id] = true
		cc, known := calls[id]
		if badpad != 0 || mn != 1 || mx != n || (known && n != int64(cc.n)) {
			if bad.Add(1) <= 6 {
				fmt.Printf("HM wrong: [copyfrom-verify %s] call %s rows=%d min=%d max=%d badpad=%d known=%v want=%d\n", tbl, id, n, mn, mx, badpad, known, cc.n)
			}
		}
	}
	_ = rs.Close()
	for id, cc := range calls {
		if cc.ok && !seen[id] {
			if bad.Add(1) <= 6 {
				fmt.Printf("HM wrong: [copyfrom-verify %s] call %s succeeded but stored no rows\n", tbl, id)
			}
		}
	}
	_, _ = vp.ExecContext(ctx, "TRUNCATE "+tbl)
}
