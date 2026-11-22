//go:build linux

package main

import (
	"net"
	"syscall"
	"testing"
)

// IDENTICAL file in servers/celeris, servers/celeris_x and servers/celeris_v1511. A local listener stands for Postgres: the sockets dialled to it
// are "outbound driver sockets" for the scan. No Postgres is needed.
func TestBPScanOutboundReadsAndTunes(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback listener:", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	pgPort := ln.Addr().(*net.TCPAddr).Port
	var conns []net.Conn
	for i := 0; i < 3; i++ {
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		conns = append(conns, c)
	}
	// an unrelated connection (other peer port) must not be seen
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	oc, err := net.Dial("tcp", other.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer oc.Close()

	fresh := func() int {
		fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer syscall.Close(fd)
		v, _ := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, bpSoBusyPoll)
		return v
	}()

	socks, tuned := bpScanOutbound(net.ParseIP("127.0.0.1"), pgPort, 0, 0)
	if len(socks) != 3 || tuned != 0 {
		t.Fatalf("read-only scan: %d sockets (want 3), tuned %d (want 0)", len(socks), tuned)
	}
	for _, k := range socks {
		if k.Value != fresh {
			t.Errorf("fd %d reads %d, a fresh socket reads %d", k.FD, k.Value, fresh)
		}
	}
	socks, tuned = bpScanOutbound(net.ParseIP("127.0.0.1"), pgPort, 0, 50)
	if len(socks) != 3 || tuned != 3 {
		t.Fatalf("treatment scan: %d sockets, tuned %d (want 3 and 3)", len(socks), tuned)
	}
	for _, k := range socks {
		if k.Value != 50 || k.First != fresh {
			t.Errorf("fd %d: value %d first %d, want 50 and %d", k.FD, k.Value, k.First, fresh)
		}
	}
	// read back from the descriptors themselves, as a separate getsockopt
	socks, tuned = bpScanOutbound(net.ParseIP("127.0.0.1"), pgPort, 0, 0)
	if len(socks) != 3 || tuned != 0 || socks[0].Value != 50 || socks[2].Value != 50 {
		t.Fatalf("after the treatment a read-only scan sees %+v tuned %d", socks, tuned)
	}
	// the server-side half of those connections (local port = the listener port) is excluded by serverPort
	if s, _ := bpScanOutbound(net.ParseIP("127.0.0.1"), pgPort, pgPort, 0); len(s) != 3 {
		t.Logf("note: with serverPort=%d the scan sees %d sockets (the dialled side has an ephemeral local port)", pgPort, len(s))
	}
	if got := bpSummarize(socks); got == "" {
		t.Error("empty summary")
	}
	_ = conns
}

func TestBPPGPeer(t *testing.T) {
	ip, port, note := bpPGPeer("postgres://bench:bench@127.0.0.1:54321/bench?sslmode=disable")
	if !ip.Equal(net.ParseIP("127.0.0.1")) || port != 54321 || note != "127.0.0.1:54321" {
		t.Errorf("got %v %d %q", ip, port, note)
	}
	if ip, _, _ := bpPGPeer(""); ip != nil {
		t.Error("empty DSN gave a peer")
	}
	if _, port, _ := bpPGPeer("postgres://u@127.0.0.1/db"); port != 5432 {
		t.Errorf("default port %d", port)
	}
}
