//go:build linux

package main

import (
	"slices"
	"syscall"
	"testing"
)

func TestParseTfds(t *testing.T) {
	s := "pos:\t0\nflags:\t02000002\nmnt_id:\t15\nino:\t1060\ntfd:        5 events:     2019 data:     7ffe pos:0 ino:1a2b sdev:8\ntfd:       12 events: 80002019 data: 12 pos:0 ino:1a2c sdev:8\ntfd:      130 events:     2019 data: 130 pos:0 ino:1a2d sdev:8\n"
	if got := parseTfds(s); !slices.Equal(got, []int{5, 12, 130}) {
		t.Fatalf("%v", got)
	}
	if got := parseTfds("pos:\t0\n"); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

// TestSampleLoopConns builds two "loops" the way the epoll engine does (an epoll instance that holds a listen socket and the sockets it accepted) and checks the counts. Linux only.
func TestSampleLoopConns(t *testing.T) {
	// two SO_REUSEPORT listen sockets on one port, each with its own epoll instance
	mk := func(port int) (lfd, ep int, p int) {
		lfd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.SetsockoptInt(lfd, syscall.SOL_SOCKET, 0xf /* SO_REUSEPORT */, 1); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Bind(lfd, &syscall.SockaddrInet4{Port: port, Addr: [4]byte{127, 0, 0, 1}}); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Listen(lfd, 16); err != nil {
			t.Fatal(err)
		}
		sa, _ := syscall.Getsockname(lfd)
		ep, err = syscall.EpollCreate1(syscall.EPOLL_CLOEXEC)
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.EpollCtl(ep, syscall.EPOLL_CTL_ADD, lfd, &syscall.EpollEvent{Events: syscall.EPOLLIN, Fd: int32(lfd)}); err != nil {
			t.Fatal(err)
		}
		return lfd, ep, sa.(*syscall.SockaddrInet4).Port
	}
	l1, e1, port := mk(0)
	l2, e2, _ := mk(port)
	defer syscall.Close(l1)
	defer syscall.Close(l2)
	defer syscall.Close(e1)
	defer syscall.Close(e2)
	// 3 accepted-style sockets in loop 1, 1 in loop 2 (socketpair-free: connect to the port and accept on whichever listener the kernel picks, then register on the loop that owns it)
	var open []int
	defer func() {
		for _, fd := range open {
			syscall.Close(fd)
		}
	}()
	owned := map[int]int{}
	for i := 0; i < 4; i++ {
		c, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
		if err != nil {
			t.Fatal(err)
		}
		open = append(open, c)
		if err := syscall.Connect(c, &syscall.SockaddrInet4{Port: port, Addr: [4]byte{127, 0, 0, 1}}); err != nil {
			t.Fatal(err)
		}
		for _, l := range []struct{ lfd, ep int }{{l1, e1}, {l2, e2}} {
			nfd, _, err := syscall.Accept4(l.lfd, syscall.SOCK_CLOEXEC|syscall.SOCK_NONBLOCK)
			if err != nil {
				continue
			}
			open = append(open, nfd)
			if err := syscall.EpollCtl(l.ep, syscall.EPOLL_CTL_ADD, nfd, &syscall.EpollEvent{Events: syscall.EPOLLIN, Fd: int32(nfd)}); err != nil {
				t.Fatal(err)
			}
			owned[l.ep]++
			break
		}
	}
	got, err := sampleLoopConns(port)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) < 2 {
		t.Fatalf("got %v, want the two test loops (plus none from the runtime)", got)
	}
	// the two test loops are the last two instances created (highest epoll fds)
	tail := got[len(got)-2:]
	if tail[0] != owned[e1] || tail[1] != owned[e2] {
		t.Fatalf("loops %v, want [%d %d]", tail, owned[e1], owned[e2])
	}
	if _, err := sampleLoopConns(port + 1); err == nil {
		t.Fatal("a port with no listen socket must be an error")
	}
}
