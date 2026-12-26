package hmx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	mc "github.com/goceleris/celeris/driver/memcached"
)

func TestHarshMC(t *testing.T) {
	if os.Getenv("HM_DRIVER") != "mc" {
		t.Skip("HM_DRIVER!=mc")
	}
	mode := os.Getenv("HM_MODE")
	addr := os.Getenv("HM_ADDR")
	pad := padStr(envInt("HM_PAD", 24000), 'x')
	h := &harness{}
	srv := startServer(t, mode, h)
	var opts []mc.Option
	if os.Getenv("HM_PROTO") == "binary" {
		opts = append(opts, mc.WithProtocol(mc.ProtocolBinary))
	}
	if srv != nil {
		opts = append(opts, mc.WithEngine(srv))
	}
	cl, err := mc.NewClient(addr, opts...)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	bg := context.Background()
	prefix := fmt.Sprintf("hm%d", time.Now().UnixNano()%1e9)
	const nkeys = 500
	key := func(i int) string { return fmt.Sprintf("%s-k%d", prefix, i) }
	val := func(k string) string { return "v-" + k + "|" + pad }
	for i := 0; i < nkeys; i++ {
		if err := cl.Set(bg, key(i), val(key(i)), 0); err != nil {
			t.Fatal(err)
		}
	}
	// server-side LRU evictions during the run: a cache miss / missing key is a WRONG only if nothing was evicted
	// (run the cells against a memcached whose -m is larger than cells x 12 MB; see the evictions line)
	statc, _ := mc.NewClient(addr)
	evictions := func() string {
		if statc == nil {
			return "?"
		}
		ctx, cancel := context.WithTimeout(bg, 5*time.Second)
		defer cancel()
		m, err := statc.Stats(ctx)
		if err != nil {
			return "?"
		}
		return m["evictions"]
	}
	ev0 := evictions()
	rk := func(c *call) string { return key(c.rng.IntN(nkeys)) }
	h.add("get", 4, func(c *call) {
		k := rk(c)
		v, err := cl.Get(c.ctx, k)
		if c.fail(err) {
			return
		}
		if v != val(k) {
			c.wrongf("Get(%s)=%.40q (len %d)", k, v, len(v))
		} else {
			c.ks.ok.Add(1)
		}
	})
	h.add("gets", 2, func(c *call) {
		k := rk(c)
		it, err := cl.Gets(c.ctx, k)
		if c.fail(err) {
			return
		}
		if string(it.Value) != val(k) || (it.Key != "" && it.Key != k) {
			c.wrongf("Gets(%s)=key %q %.40q (len %d)", k, it.Key, it.Value, len(it.Value))
		} else {
			c.ks.ok.Add(1)
		}
	})
	h.add("multiget", 3, func(c *call) {
		ks := []string{rk(c), rk(c), rk(c)}
		m, err := cl.GetMulti(c.ctx, ks...)
		if c.fail(err) {
			return
		}
		wantSet := map[string]bool{ks[0]: true, ks[1]: true, ks[2]: true}
		for k, v := range m {
			if !wantSet[k] {
				c.wrongf("GetMulti(%v) returned foreign key %s=%.40q", ks, k, v)
			} else if v != val(k) {
				c.wrongf("GetMulti(%v) %s=%.40q (len %d)", ks, k, v, len(v))
			} else {
				c.ks.ok.Add(1)
			}
		}
		for k := range wantSet {
			if _, ok := m[k]; !ok {
				c.wrongf("GetMulti(%v) missing %s", ks, k)
			}
		}
	})
	h.add("set", 2, func(c *call) {
		k := rk(c)
		if !c.fail(cl.Set(c.ctx, k, val(k), 0)) {
			c.ks.ok.Add(1)
		}
	})
	h.add("delete", 1, func(c *call) { // per-call key: Set, Delete, Get must miss
		k := prefix + "-d" + c.id
		if c.fail(cl.Set(c.ctx, k, "d-"+c.id+"|"+pad, 0)) {
			return
		}
		if c.fail(cl.Delete(c.ctx, k)) {
			return
		}
		v, err := cl.Get(c.ctx, k)
		switch {
		case errors.Is(err, mc.ErrCacheMiss):
			c.ks.ok.Add(1)
		case err != nil:
			c.fail(err)
		default:
			c.wrongf("Get(%s) after Delete => %.40q (len %d)", k, v, len(v))
		}
	})
	// incr: per-goroutine counter; a result must be > last success and <= attempts
	var counters [64]struct{ attempts, last atomic.Int64 }
	for g := 0; g < 8; g++ {
		if err := cl.Set(bg, fmt.Sprintf("%s-ctr%d", prefix, g), "0", 0); err != nil {
			t.Fatal(err)
		}
	}
	h.add("incr", 1, func(c *call) {
		ct := &counters[c.g%64]
		ct.attempts.Add(1)
		v, err := cl.Incr(c.ctx, fmt.Sprintf("%s-ctr%d", prefix, c.g), 1)
		if c.fail(err) {
			return
		}
		if int64(v) <= ct.last.Load() || int64(v) > ct.attempts.Load() {
			c.wrongf("Incr ctr%d => %s, last success %d, attempts %d", c.g, strconv.FormatUint(v, 10), ct.last.Load(), ct.attempts.Load())
			return
		}
		ct.last.Store(int64(v))
		c.ks.ok.Add(1)
	})
	h.run(t, "mc-"+os.Getenv("HM_PROTO"), mode)
	fmt.Printf("HM server evictions: before=%s after=%s\n", ev0, evictions())
}
