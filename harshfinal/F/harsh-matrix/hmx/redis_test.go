package hmx

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	rd "github.com/goceleris/celeris/driver/redis"
)

type rdState struct {
	ps      *rd.PubSub
	seen    map[int64]bool
	pubSeq  int64
	ownLast int64
	slowPS  *rd.PubSub
	slowSeq int64
	slowN   int
}

// hgetallMap decodes an HGETALL reply (RESP3 map or RESP2 flat array).
func hgetallMap(v *rd.Value) map[string]string {
	m := map[string]string{}
	if len(v.Map) > 0 {
		for _, kv := range v.Map {
			m[string(kv.K.Str)] = string(kv.V.Str)
		}
		return m
	}
	for i := 0; i+1 < len(v.Array); i += 2 {
		m[string(v.Array[i].Str)] = string(v.Array[i+1].Str)
	}
	return m
}

func TestHarshRedis(t *testing.T) {
	if os.Getenv("HM_DRIVER") != "redis" {
		t.Skip("HM_DRIVER!=redis")
	}
	mode := os.Getenv("HM_MODE")
	addr := os.Getenv("HM_ADDR")
	padN := envInt("HM_PAD", 24000)
	pad := padStr(padN, 'x')
	h := &harness{}
	srv := startServer(t, mode, h)
	var opts []rd.Option
	if srv != nil {
		opts = append(opts, rd.WithEngine(srv))
	}
	cl, err := rd.NewClient(addr, opts...)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	bg := context.Background()
	prefix := fmt.Sprintf("hm%d", time.Now().UnixNano()%1e9)
	const nkeys = 500
	key := func(i int) string { return fmt.Sprintf("%s-k%d", prefix, i) }
	val := func(k string) string { return "v-" + k + "|" + pad }
	hfield := func(k string, f int) string { return fmt.Sprintf("f%d-%s|%s", f, k, padStr(8000, 'h')) }
	for i := 0; i < nkeys; i++ {
		if err := cl.Set(bg, key(i), val(key(i)), 0); err != nil {
			t.Fatal(err)
		}
		hk := "h-" + key(i)
		for f := 0; f < 3; f++ {
			if _, err := cl.Do(bg, "HSET", hk, fmt.Sprintf("f%d", f), hfield(key(i), f)); err != nil {
				t.Fatal(err)
			}
		}
	}
	states := make([]*rdState, 64)
	for i := range states {
		states[i] = &rdState{seen: map[int64]bool{}}
	}
	rk := func(c *call) string { return key(c.rng.IntN(nkeys)) }

	// ---- single commands: GET/SET 24 KiB, MGET, HGETALL, DO, ECHO, own-key ----
	h.add("single", 4, func(c *call) {
		st := states[c.g%64]
		switch r := c.rng.IntN(100); {
		case r < 30: // GET
			k := rk(c)
			v, err := cl.Get(c.ctx, k)
			if c.fail(err) {
				return
			}
			if v != val(k) {
				c.wrongf("GET %s => %.60q (len %d)", k, v, len(v))
			} else {
				c.ks.ok.Add(1)
			}
		case r < 45: // SET
			k := rk(c)
			if !c.fail(cl.Set(c.ctx, k, val(k), 0)) {
				c.ks.ok.Add(1)
			}
		case r < 58: // MGET
			ks := []string{rk(c), rk(c), rk(c)}
			vs, err := cl.MGet(c.ctx, ks...)
			if c.fail(err) {
				return
			}
			if len(vs) != 3 {
				c.wrongf("MGET %v => %d values", ks, len(vs))
				return
			}
			for i, k := range ks {
				if vs[i] != val(k) {
					c.wrongf("MGET %v [%d]=%s => %.60q (len %d)", ks, i, k, vs[i], len(vs[i]))
				} else {
					c.ks.ok.Add(1)
				}
			}
		case r < 70: // HGETALL
			k := rk(c)
			v, err := cl.Do(c.ctx, "HGETALL", "h-"+k)
			if c.fail(err) {
				return
			}
			m := hgetallMap(v)
			if len(m) != 3 {
				c.wrongf("HGETALL h-%s => %d fields", k, len(m))
				return
			}
			for f := 0; f < 3; f++ {
				if m[fmt.Sprintf("f%d", f)] != hfield(k, f) {
					c.wrongf("HGETALL h-%s f%d => %.60q", k, f, m[fmt.Sprintf("f%d", f)])
					return
				}
			}
			c.ks.ok.Add(1)
		case r < 78: // Do GET
			k := rk(c)
			v, err := cl.DoString(c.ctx, "GET", k)
			if c.fail(err) {
				return
			}
			if v != val(k) {
				c.wrongf("DO GET %s => %.60q (len %d)", k, v, len(v))
			} else {
				c.ks.ok.Add(1)
			}
		case r < 90: // ECHO with a unique per-call large marker
			m := "e-" + c.id + "|" + pad
			v, err := cl.DoString(c.ctx, "ECHO", m)
			if c.fail(err) {
				return
			}
			if v != m {
				c.wrongf("ECHO %.40q => %.60q (len %d)", m, v, len(v))
			} else {
				c.ks.ok.Add(1)
			}
		default: // own key: SET with seq, GET must return an own value with seq <= last attempted
			ok := fmt.Sprintf("%s-own%d", prefix, c.g)
			if c.rng.IntN(2) == 0 {
				st.ownLast = int64(c.i)
				if !c.fail(cl.Set(c.ctx, ok, fmt.Sprintf("o-%d-%d|%s", c.g, c.i, pad), 0)) {
					c.ks.ok.Add(1)
				}
				return
			}
			v, err := cl.Get(c.ctx, ok)
			if err == rd.ErrNil || c.fail(err) {
				return
			}
			var gg int
			var seq int64
			i := strings.IndexByte(v, '|')
			if i < 0 {
				c.wrongf("GET own %s => %.60q (len %d)", ok, v, len(v))
				return
			}
			if n, _ := fmt.Sscanf(v[:i], "o-%d-%d", &gg, &seq); n != 2 || gg != c.g || v[i+1:] != pad {
				c.wrongf("GET own %s => %.60q (len %d)", ok, v, len(v))
				return
			}
			if seq > st.ownLast {
				c.wrongf("GET own %s => seq %d > last attempted %d", ok, seq, st.ownLast)
			} else {
				c.ks.ok.Add(1)
			}
		}
	})

	// ---- Tx (MULTI/EXEC) ----
	txBody := func(c *call, tx *rd.Tx) error {
		ks := []string{rk(c), rk(c), rk(c)}
		sk := rk(c)
		g1 := tx.Get(ks[0])
		s1 := tx.Set(sk, val(sk), 0)
		g2 := tx.Get(ks[1])
		g3 := tx.Get(ks[2])
		if err := tx.Exec(c.ctx); err != nil {
			return err
		}
		for i, g := range []*rd.StringCmd{g1, g2, g3} {
			v, err := g.Result()
			if err != nil {
				c.fail(err)
				continue
			}
			if v != val(ks[i]) {
				c.wrongf("TX GET#%d %s => %.60q (len %d)", i, ks[i], v, len(v))
			} else {
				c.ks.ok.Add(1)
			}
		}
		if s, err := s1.Result(); err != nil {
			c.fail(err)
		} else if s != "OK" {
			c.wrongf("TX SET %s => %q", sk, s)
		} else {
			c.ks.ok.Add(1)
		}
		return nil
	}
	h.add("tx", 2, func(c *call) {
		tx, err := cl.TxPipeline(c.ctx)
		if c.fail(err) {
			return
		}
		err = txBody(c, tx)
		_ = tx.Discard()
		if err != nil {
			c.fail(err)
		}
	})
	// ---- Watch ----
	h.add("watch", 2, func(c *call) {
		wk := rk(c)
		err := cl.Watch(c.ctx, func(tx *rd.Tx) error { return txBody(c, tx) }, wk)
		if err != nil && err != rd.ErrTxAborted {
			c.fail(err)
		}
	})

	// ---- Pipeline shapes ----
	queue := func(c *call, p *rd.Pipeline) ([]*rd.StringCmd, []string) {
		n := 3 + c.rng.IntN(4)
		ks := make([]string, n)
		cmds := make([]*rd.StringCmd, n)
		for i := range ks {
			ks[i] = rk(c)
			cmds[i] = p.Get(ks[i])
		}
		return cmds, ks
	}
	check := func(c *call, what string, cmds []*rd.StringCmd, ks []string) {
		for i, cm := range cmds {
			v, e := cm.Result()
			if e != nil {
				c.fail(e)
				continue
			}
			if v != val(ks[i]) {
				c.wrongf("%s GET#%d %s => %.60q (len %d)", what, i, ks[i], v, len(v))
			} else {
				c.ks.ok.Add(1)
			}
		}
	}
	// retry as-is: after a failed Exec queue fresh commands on the same Pipeline and Exec again
	h.add("pipe-retry", 2, func(c *call) {
		p := cl.Pipeline()
		cmds, ks := queue(c, p)
		err := p.Exec(c.ctx)
		if err == nil {
			check(c, "PIPE-RETRY", cmds, ks)
			p.Release()
			return
		}
		c.fail(err)
		for try := 1; try <= 3; try++ {
			cmds, ks = queue(c, p)
			rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			err = p.Exec(rctx)
			cancel()
			if err == nil {
				check(c, "PIPE-RETRY(try)", cmds, ks)
				break
			}
			c.ks.x("retryErr").Add(1)
			c.note("pipe-retry retry error: " + err.Error())
		}
		p.Release()
	})
	// Release after a failed Exec, the pooled buffers go to the next caller (any goroutine)
	h.add("pipe-release", 2, func(c *call) {
		p := cl.Pipeline()
		cmds, ks := queue(c, p)
		err := p.Exec(c.ctx)
		if err == nil {
			check(c, "PIPE-RELEASE", cmds, ks)
		} else {
			c.fail(err)
		}
		p.Release()
	})
	// Exec twice
	h.add("pipe-twice", 1, func(c *call) {
		p := cl.Pipeline()
		cmds, ks := queue(c, p)
		err := p.Exec(c.ctx)
		if err != nil {
			c.fail(err)
			p.Release()
			return
		}
		check(c, "PIPE-TWICE#1", cmds, ks)
		rctx, cancel := context.WithTimeout(context.Background(), 2*time.Second) // a second Exec on the same Pipeline
		err2 := p.Exec(rctx)
		cancel()
		if err2 == nil {
			check(c, "PIPE-TWICE#2", cmds, ks)
		} else {
			c.ks.x("secondExecErr").Add(1)
			c.note("pipe-twice second Exec error: " + err2.Error())
		}
		p.Release()
	})

	// ---- pub/sub ----
	chanName := func(g int) string { return fmt.Sprintf("%s-ch%d", prefix, g) }
	h.add("pubsub", 2, func(c *call) {
		st := states[c.g%64]
		if st.ps == nil {
			c.own(7 * time.Second) // Subscribe is bounded by DialTimeout (5 s), not by the call's ctx
			ps, err := cl.Subscribe(bg, chanName(c.g))
			if err != nil {
				c.fail(err)
				return
			}
			st.ps = ps
			st.seen = map[int64]bool{}
			time.Sleep(5 * time.Millisecond)
		}
		if c.rng.IntN(300) == 0 { // resubscribe churn
			_ = st.ps.Close()
			st.ps = nil
			return
		}
		st.pubSeq++
		msg := fmt.Sprintf("m-%d-%d|%s", c.g, st.pubSeq, pad)
		_, err := cl.Publish(c.ctx, chanName(c.g), msg)
		c.fail(err)
		select { // receive under the same (tight) deadline
		case m, ok := <-st.ps.Channel():
			if !ok {
				st.ps = nil
				c.ks.x("chclosed").Add(1)
				return
			}
			checkMsg(c, m, chanName(c.g), pad, st.seen, st.pubSeq)
		case <-c.ctx.Done():
			c.fail(c.ctx.Err())
		}
	})
	// a subscriber that stops reading: messages pile up (drops allowed), then are drained and checked
	h.add("pubsub-slow", 1, func(c *call) {
		st := states[c.g%64]
		ch := chanName(c.g) + "-slow"
		if st.slowPS == nil {
			c.own(7 * time.Second) // Subscribe is bounded by DialTimeout (5 s), not by the call's ctx
			ps, err := cl.Subscribe(bg, ch)
			if err != nil {
				c.fail(err)
				return
			}
			st.slowPS = ps
			st.slowN = 0
			time.Sleep(5 * time.Millisecond)
		}
		st.slowSeq++
		_, err := cl.Publish(c.ctx, ch, fmt.Sprintf("m-%d-%d|%s", c.g, st.slowSeq, pad))
		c.fail(err)
		st.slowN++
		if st.slowN%400 == 0 { // finally read what is left
			seen := map[int64]bool{}
			n := 0
			for n < 600 {
				select {
				case m, ok := <-st.slowPS.Channel():
					if !ok {
						st.slowPS = nil
						return
					}
					checkMsg(c, m, ch, pad, seen, st.slowSeq)
					n++
				default:
					n = 1 << 20
				}
			}
			c.ks.x("drops").Store(int64(st.slowPS.Drops()))
		}
	})

	h.run(t, "redis", mode)
	for _, st := range states {
		if st.ps != nil {
			_ = st.ps.Close()
		}
		if st.slowPS != nil {
			_ = st.slowPS.Close()
		}
	}
}

// checkMsg validates a pub/sub message: header, channel, intact padding, no duplicate, no seq from the future.
// A message published by a call that failed on its deadline may reach the server late (another connection),
// so reordering is allowed; a duplicate or a foreign/garbled message is not.
func checkMsg(c *call, m *rd.Message, ch, pad string, seen map[int64]bool, published int64) {
	i := strings.IndexByte(m.Payload, '|')
	var g int
	var seq int64
	if i < 0 || m.Channel != ch || m.Payload[i+1:] != pad {
		c.wrongf("PUBSUB ch=%s payload %.50q (len %d)", m.Channel, m.Payload, len(m.Payload))
		return
	}
	if n, _ := fmt.Sscanf(m.Payload[:i], "m-%d-%d", &g, &seq); n != 2 {
		c.wrongf("PUBSUB bad header %.50q", m.Payload)
		return
	}
	if g != c.g {
		c.wrongf("PUBSUB got foreign message of goroutine %d on channel of %d", g, c.g)
		return
	}
	if seen[seq] {
		c.wrongf("PUBSUB duplicate seq %d", seq)
		return
	}
	if seq > published {
		c.wrongf("PUBSUB seq %d from the future (published %d)", seq, published)
		return
	}
	seen[seq] = true
	c.ks.ok.Add(1)
}

func TestHarshRedisCluster(t *testing.T) {
	if os.Getenv("HM_DRIVER") != "rediscluster" {
		t.Skip("HM_DRIVER!=rediscluster")
	}
	mode := os.Getenv("HM_MODE")
	addr := os.Getenv("HM_ADDR")
	pad := padStr(envInt("HM_PAD", 24000), 'x')
	h := &harness{}
	srv := startServer(t, mode, h)
	cfg := rd.ClusterConfig{Addrs: []string{addr}}
	if srv != nil {
		cfg.Engine = srv
	}
	cc, err := rd.NewClusterClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer cc.Close()
	bg := context.Background()
	prefix := fmt.Sprintf("hm%d", time.Now().UnixNano()%1e9)
	const nkeys = 300
	key := func(i int) string { return fmt.Sprintf("%s-k%d", prefix, i) }
	val := func(k string) string { return "v-" + k + "|" + pad }
	for i := 0; i < nkeys; i++ {
		if err := cc.Set(bg, key(i), val(key(i)), 0); err != nil {
			t.Fatal(err)
		}
	}
	rk := func(c *call) string { return key(c.rng.IntN(nkeys)) }
	h.add("single", 4, func(c *call) {
		switch c.rng.IntN(3) {
		case 0:
			k := rk(c)
			v, err := cc.Get(c.ctx, k)
			if c.fail(err) {
				return
			}
			if v != val(k) {
				c.wrongf("CGET %s => %.60q (len %d)", k, v, len(v))
			} else {
				c.ks.ok.Add(1)
			}
		case 1:
			k := rk(c)
			if !c.fail(cc.Set(c.ctx, k, val(k), 0)) {
				c.ks.ok.Add(1)
			}
		default:
			m := "e-" + c.id + "|" + pad
			v, err := cc.Do(c.ctx, "ECHO", m)
			if c.fail(err) {
				return
			}
			if string(v.Str) != m {
				c.wrongf("CECHO %.40q => %.60q (len %d)", m, v.Str, len(v.Str))
			} else {
				c.ks.ok.Add(1)
			}
		}
	})
	h.add("pipeline", 2, func(c *call) {
		p := cc.Pipeline()
		n := 3 + c.rng.IntN(4)
		ks := make([]string, n)
		for i := range ks {
			ks[i] = rk(c)
			p.Get(ks[i])
		}
		vs, errs := p.Exec(c.ctx)
		for i := range ks {
			if i < len(errs) && errs[i] != nil {
				c.fail(errs[i])
				continue
			}
			if i >= len(vs) {
				c.wrongf("CPIPE short result")
				continue
			}
			if string(vs[i].Str) != val(ks[i]) {
				c.wrongf("CPIPE GET#%d %s => %.60q (len %d)", i, ks[i], vs[i].Str, len(vs[i].Str))
			} else {
				c.ks.ok.Add(1)
			}
		}
	})
	h.add("tx", 2, func(c *call) {
		tag := fmt.Sprintf("{%s-t%d}", prefix, c.rng.IntN(20))
		k1, k2 := tag+"a", tag+"b"
		a1, a2 := "ta-"+c.id+"|"+pad, "tb-"+c.id+"|"+pad
		tx := cc.TxPipeline()
		s1 := tx.Set(k1, a1, 0)
		s2 := tx.Set(k2, a2, 0)
		g1 := tx.Get(k1)
		g2 := tx.Get(k2)
		if err := tx.Exec(c.ctx); err != nil {
			c.fail(err)
			return
		}
		for _, s := range []*rd.StatusCmd{s1, s2} {
			if r, e := s.Result(); e != nil {
				c.fail(e)
			} else if r != "OK" {
				c.wrongf("CTX SET => %q", r)
			}
		}
		if v, e := g1.Result(); e == nil && v != a1 {
			c.wrongf("CTX GET k1 => %.60q (len %d)", v, len(v))
		} else if e == nil {
			c.ks.ok.Add(1)
		}
		if v, e := g2.Result(); e == nil && v != a2 {
			c.wrongf("CTX GET k2 => %.60q (len %d)", v, len(v))
		} else if e == nil {
			c.ks.ok.Add(1)
		}
	})
	h.run(t, "rediscluster", mode)
}
