//go:build linux

package main

// BP direct test readback, part 2 of 2 (throwaway lane branch, not for merge). IDENTICAL file in servers/celeris and
// servers/celeris_v1511, so that every column of the run (A1, A2, B1, B2) answers the same question from inside the
// benched binary and nobody has to believe the flag: "what does the socket the engine accepted really carry?"
// (the way the maintainer's P2 arms did it: celeris_nobp probe_linux.go, and #1227's tests read SO_BUSY_POLL off the
// server-side descriptor found in /proc/self/fd).
//
// It runs only when PROBATORIUM_DEBUG_ADDR is set (the bench cell sets it, run_bench_cell.yml; unit tests do not), in ONE
// goroutine started from init (no change to server.go, so the drift guard of servers/baseline_test.go is untouched):
//
//  1. logs a "[bp-probe] start" line: the configured switch (PROBATORIUM_CELERIS_BUSY_POLL_US as the process sees it),
//     the host sysctls net.core.busy_read / busy_poll, SO_BUSY_POLL of a fresh unrelated TCP socket ("fresh", what a
//     socket nobody touched starts with: net.core.busy_read), and the TcpExt counter BusyPollRxPackets (host wide);
//  2. dials the server's own port over loopback once (before any load), finds the server-side accepted socket in
//     /proc/self/fd (the socket whose peer is the dial's own local address) and logs "[bp-probe] accepted-socket-probe"
//     with its SO_BUSY_POLL and SO_PREFER_BUSY_POLL read back with getsockopt (SO_BUSY_POLL_BUDGET too); the probe
//     connection is closed right away. celeris v1.5.11 sets 50 us on every accepted socket, X' sets nothing unless
//     Config.SocketBusyPoll > 0, so expected: B1 B2 50, A2 50, A1 = "fresh";
//  3. logs "[bp-probe] netstat" (BusyPollRxPackets) every 15 s and once more on SIGTERM/SIGINT. The counter is host wide;
//     the delta between the first and the last line of one server.log is the column's own count (one SUT process per
//     column, all scenarios of the column), the loopback has no NAPI id so only a real NIC socket can move it.
//
// All lines go to the process log, i.e. into the column's server.log in the run artifact. Nothing here touches a
// socket option or the request path; the probe never fails the process.

import (
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	bpSoBusyPoll       = 46 // SO_BUSY_POLL (asm-generic/socket.h, the same on linux/amd64 and linux/arm64)
	bpSoPreferBusyPoll = 69 // SO_PREFER_BUSY_POLL
	bpSoBusyPollBudget = 70 // SO_BUSY_POLL_BUDGET
	bpEnvName          = "PROBATORIUM_CELERIS_BUSY_POLL_US"
)

func init() {
	if os.Getenv("PROBATORIUM_DEBUG_ADDR") == "" {
		return
	}
	go bpRun(bpBindArg(os.Args[1:]))
}

func bpRun(bind string) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[bp-probe] probe panicked: %v", r)
		}
	}()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	log.Printf("[bp-probe] start pid=%d bind=%s cfg_env=%s=%q net.core.busy_read=%s net.core.busy_poll=%s fresh_socket_so_busy_poll=%s",
		os.Getpid(), bind, bpEnvName, os.Getenv(bpEnvName), bpReadTrim("/proc/sys/net/core/busy_read"), bpReadTrim("/proc/sys/net/core/busy_poll"), bpFreshSocketBusyPoll())
	bpLogCounter("start")
	if !bpProbe(bind, sig) {
		bpLogCounter("signal")
		return
	}
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			bpLogCounter("tick")
		case <-sig:
			bpLogCounter("signal")
			return
		}
	}
}

// bpLogCounter logs the host-wide TcpExt BusyPollRxPackets.
func bpLogCounter(phase string) {
	b, err := os.ReadFile("/proc/net/netstat")
	if err != nil {
		log.Printf("[bp-probe] netstat phase=%s FAILED: %v", phase, err)
		return
	}
	v, ok := bpNetstatCounter(string(b), "TcpExt", "BusyPollRxPackets")
	if !ok {
		log.Printf("[bp-probe] netstat phase=%s BusyPollRxPackets=absent", phase)
		return
	}
	log.Printf("[bp-probe] netstat phase=%s t=%d BusyPollRxPackets=%d", phase, time.Now().Unix(), v)
}

// bpFreshSocketBusyPoll is SO_BUSY_POLL of a new TCP socket nobody configured (it starts from net.core.busy_read).
func bpFreshSocketBusyPoll() string {
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return "ERR(" + err.Error() + ")"
	}
	defer syscall.Close(fd)
	v, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, bpSoBusyPoll)
	if err != nil {
		return "ERR(" + err.Error() + ")"
	}
	return strconv.Itoa(v)
}

// bpProbe dials bind once, reads the accepted socket's options and logs them. It returns false when a termination
// signal arrived first (the caller then logs the final counter and ends).
func bpProbe(bind string, sig <-chan os.Signal) bool {
	host, portStr, err := net.SplitHostPort(bind)
	if err != nil {
		log.Printf("[bp-probe] accepted-socket-probe FAILED: bad bind %q: %v", bind, err)
		return true
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		log.Printf("[bp-probe] accepted-socket-probe FAILED: bad port in %q: %v", bind, err)
		return true
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	var c net.Conn
	deadline := time.Now().Add(60 * time.Second)
	for {
		c, err = net.DialTimeout("tcp", net.JoinHostPort(host, portStr), time.Second)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			log.Printf("[bp-probe] accepted-socket-probe FAILED: listener never came up on %s: %v", bind, err)
			return true
		}
		select {
		case <-sig:
			return false
		case <-time.After(100 * time.Millisecond):
		}
	}
	defer c.Close()
	local, ok := c.LocalAddr().(*net.TCPAddr)
	if !ok {
		log.Printf("[bp-probe] accepted-socket-probe FAILED: local address %v is not TCP", c.LocalAddr())
		return true
	}
	dialed := time.Now()
	select { // the engine applies its options right after the accept completes
	case <-sig:
		return false
	case <-time.After(400 * time.Millisecond):
	}
	for try := 0; try < 50; try++ {
		if fd, found := bpFindAcceptedFD(port, local); found {
			log.Printf("[bp-probe] accepted-socket-probe fd=%d peer=%s so_busy_poll=%s prefer_busy_poll=%s busy_poll_budget=%s (read %d ms after the dial returned) uid=%d euid=%d",
				fd, local, bpGet(fd, bpSoBusyPoll), bpGet(fd, bpSoPreferBusyPoll), bpGet(fd, bpSoBusyPollBudget), time.Since(dialed).Milliseconds(), os.Getuid(), os.Geteuid())
			bpLogCounter("probe")
			return true
		}
		select {
		case <-sig:
			return false
		case <-time.After(100 * time.Millisecond):
		}
	}
	log.Printf("[bp-probe] accepted-socket-probe FAILED: no socket of this process has local port %d and peer %s", port, local)
	return true
}

func bpGet(fd, opt int) string {
	v, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, opt)
	if err != nil {
		return "ERR(" + err.Error() + ")"
	}
	return strconv.Itoa(v)
}

// bpSockaddr is the IP and port of an IPv4 or IPv6 socket address (a dual-stack listener such as the adaptive engine's
// [::]:8080 reports an IPv4 client as ::ffff:a.b.c.d).
func bpSockaddr(sa syscall.Sockaddr) (net.IP, int, bool) {
	switch a := sa.(type) {
	case *syscall.SockaddrInet4:
		return net.IP(a.Addr[:]), a.Port, true
	case *syscall.SockaddrInet6:
		return net.IP(a.Addr[:]), a.Port, true
	}
	return nil, 0, false
}

// bpFindAcceptedFD scans /proc/self/fd for the socket whose local port is serverPort and whose peer is peer (the probe's
// own client socket).
func bpFindAcceptedFD(serverPort int, peer *net.TCPAddr) (int, bool) {
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return 0, false
	}
	for _, e := range ents {
		fd, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if l, err := os.Readlink("/proc/self/fd/" + e.Name()); err != nil || !strings.HasPrefix(l, "socket:") {
			continue
		}
		pn, err := syscall.Getpeername(fd)
		if err != nil {
			continue
		}
		pip, pport, ok := bpSockaddr(pn)
		if !ok || pport != peer.Port || !pip.Equal(peer.IP) {
			continue
		}
		sn, err := syscall.Getsockname(fd)
		if err != nil {
			continue
		}
		if _, lport, ok := bpSockaddr(sn); ok && lport == serverPort {
			return fd, true
		}
	}
	return 0, false
}
