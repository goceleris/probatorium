//go:build linux

package epoll

// BENCH (lane LANE885, celeris#885 box 1), evidence only: the engine constructor of zz_bench885_test.go for the layout AFTER
// celeris#443 (internal/engine/epoll: the commit before #960 and main). The other layout's copy differs in two import lines
// and nothing else. Two loops (Workers 2, the minimum config validation accepts: resource.MinWorkers) bound to a free loopback port, a no-op handler.

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/goceleris/celeris/internal/protocol/h2/stream"
	"github.com/goceleris/celeris/internal/resource"
)

func bench885NewEngine(b *testing.B) (*Engine, func()) {
	b.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		b.Fatalf("probe listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	cfg := resource.Config{Addr: addr, Resources: resource.Resources{Workers: 2}}
	eng, err := New(cfg, stream.HandlerFunc(func(_ context.Context, _ *stream.Stream) error { return nil }))
	if err != nil {
		b.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = eng.Listen(ctx)
		close(done)
	}()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if eng.Addr() != nil && eng.NumWorkers() > 0 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if eng.Addr() == nil {
		cancel()
		<-done
		b.Fatalf("engine did not bind within deadline")
	}
	return eng, func() {
		cancel()
		<-done
	}
}
