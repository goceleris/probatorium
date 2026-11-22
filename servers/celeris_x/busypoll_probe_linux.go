//go:build linux

package main

// PG1511 readback + the HD treatment (throwaway lane branch, not for merge). IDENTICAL file in servers/celeris, servers/celeris_x and
// servers/celeris_v1511, so every column of the run (H, HD, X, V) runs the same instrumentation at the same cadence and answers the same
// two questions from inside the benched binary: "what SO_BUSY_POLL does the socket the engine ACCEPTED carry?" and "what SO_BUSY_POLL do the
// driver's OUTBOUND Postgres sockets carry?" (the way the maintainer's P2 arms and #1227's tests read it: getsockopt on the descriptor itself,
// found in /proc/self/fd).
//
// It runs only when PROBATORIUM_DEBUG_ADDR is set (the bench cell sets it; unit tests do not), or when the treatment env is set, in ONE goroutine
// started from init (no change to any drift-guarded file):
//
//  1. "[bp-probe] start": the configured switches, the host sysctls net.core.busy_read / busy_poll, SO_BUSY_POLL of a fresh unrelated TCP socket
//     ("fresh"), the TcpExt counter BusyPollRxPackets (host wide);
//  2. "[bp-probe] accepted-socket-probe": one loopback dial to the server's own port before any load, the server-side accepted socket found in
//     /proc/self/fd (peer = the dial's local address), SO_BUSY_POLL / SO_PREFER_BUSY_POLL read back; the probe connection is closed at once;
//  3. every 200 ms (the same in every column) a scan of /proc/self/fd: every TCP socket whose peer is the Postgres address of PROBATORIUM_PG_DSN is
//     an outbound driver socket (the Pool's and the database/sql pool's alike). The scan logs "[bp-probe] outbound phase=change" whenever the SET of
//     such sockets changes (with the value each new socket had when first seen: first_seen=fd:value), "phase=tick" every 15 s and "phase=signal" at
//     SIGTERM/SIGINT: count, min, max, the value histogram, every fd:value, tuned_total;
//  4. the TREATMENT (HD column only, only when PROBATORIUM_CELERIS_DRIVER_BUSY_POLL_US=N>0 is in the process env): the scan also sets
//     SO_BUSY_POLL=N on every outbound socket that does not carry it. celeris has no option for this: the Pool never tunes a direct connection
//     (dialDirectConn) and Connector.WithSocketBusyPoll only reaches a connection registered on an event loop. The setsockopt is the one call the
//     driver's own tuneConnSocket makes (SOL_SOCKET SO_BUSY_POLL, whole microseconds), made up to 200 ms after the dial instead of at it. Without
//     the env the scan only reads;
//  5. "[bp-probe] netstat": the host-wide TcpExt BusyPollRxPackets at start, after the probe, every 15 s and at the signal.
//
// All lines go to the process log, i.e. into the column's server.log in the run artifact. Nothing here touches the request path; the probe never
// fails the process (a bad treatment value does: log.Fatalf at init, like the other adapter switches).

import (
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"os/signal"
	"sort"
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
	bpDriverEnvName    = "PROBATORIUM_CELERIS_DRIVER_BUSY_POLL_US"
	bpScanEvery        = 200 * time.Millisecond
	bpLogEvery         = 15 * time.Second
)

func init() {
	tune, err := bpDriverTuneFromEnv(os.Getenv)
	if err != nil {
		log.Fatalf("celeris: %v", err)
	}
	if os.Getenv("PROBATORIUM_DEBUG_ADDR") == "" && tune == 0 {
		return
	}
	go bpRun(bpBindArg(os.Args[1:]), tune)
}

func bpRun(bind string, tuneUS int) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[bp-probe] probe panicked: %v", r)
		}
	}()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	pgIP, pgPort, pgNote := bpPGPeer(os.Getenv("PROBATORIUM_PG_DSN"))
	log.Printf("[bp-probe] start pid=%d bind=%s cfg_env=%s=%q driver_cfg_env=%s=%q net.core.busy_read=%s net.core.busy_poll=%s fresh_socket_so_busy_poll=%s",
		os.Getpid(), bind, bpEnvName, os.Getenv(bpEnvName), bpDriverEnvName, os.Getenv(bpDriverEnvName), bpReadTrim("/proc/sys/net/core/busy_read"), bpReadTrim("/proc/sys/net/core/busy_poll"), bpFreshSocketBusyPoll())
	log.Printf("[bp-probe] outbound-config peer=%s tune_us=%d scan_interval_ms=%d log_interval_s=%d", pgNote, tuneUS, bpScanEvery.Milliseconds(), int(bpLogEvery.Seconds()))
	bpLogCounter("start")
	serverPort := 0
	if _, p, err := net.SplitHostPort(bind); err == nil {
		serverPort, _ = strconv.Atoi(p)
	}
	st := &bpScanState{seen: map[int]bool{}}
	if !bpProbe(bind, sig) {
		bpLogCounter("signal")
		st.scanAndLog("signal", pgIP, pgPort, serverPort, tuneUS)
		return
	}
	scan := time.NewTicker(bpScanEvery)
	defer scan.Stop()
	tick := time.NewTicker(bpLogEvery)
	defer tick.Stop()
	for {
		select {
		case <-scan.C:
			st.scanAndLog("change", pgIP, pgPort, serverPort, tuneUS)
		case <-tick.C:
			bpLogCounter("tick")
			st.scanAndLog("tick", pgIP, pgPort, serverPort, tuneUS)
		case <-sig:
			bpLogCounter("signal")
			st.scanAndLog("signal", pgIP, pgPort, serverPort, tuneUS)
			return
		}
	}
}

// bpScanState remembers which outbound fds were seen (a change of the set is logged) and how many sockets the treatment tuned.
type bpScanState struct {
	seen  map[int]bool
	tuned int
}

// scanAndLog scans once. phase "change" logs only when the set of outbound fds changed; "tick" and "signal" always log.
func (s *bpScanState) scanAndLog(phase string, pgIP net.IP, pgPort, serverPort, tuneUS int) {
	if pgIP == nil {
		if phase != "change" {
			log.Printf("[bp-probe] outbound phase=%s disabled (no usable PROBATORIUM_PG_DSN)", phase)
		}
		return
	}
	socks, tunedNow := bpScanOutbound(pgIP, pgPort, serverPort, tuneUS)
	s.tuned += tunedNow
	changed := len(socks) != len(s.seen)
	var fresh []string
	cur := map[int]bool{}
	for _, k := range socks {
		cur[k.FD] = true
		if !s.seen[k.FD] {
			changed = true
			fresh = append(fresh, fmt.Sprintf("%d:%d", k.FD, k.First))
		}
	}
	s.seen = cur
	if phase == "change" && !changed {
		return
	}
	log.Printf("[bp-probe] outbound phase=%s t=%d %s tuned_total=%d first_seen=%s", phase, time.Now().Unix(), bpSummarize(socks), s.tuned, strings.Join(fresh, ","))
}

// bpSock is one outbound driver socket: its fd, the SO_BUSY_POLL it carries after the scan, and the value it had when the scan first read it.
type bpSock struct {
	FD    int
	Value int
	First int
}

// bpScanOutbound finds the TCP sockets of this process whose peer is pgIP:pgPort (and whose local port is not serverPort), reads SO_BUSY_POLL, and,
// when tuneUS > 0, sets it to tuneUS on those that do not carry it. tunedNow is the number it set in this scan. A failed getsockopt skips the socket.
func bpScanOutbound(pgIP net.IP, pgPort, serverPort, tuneUS int) (socks []bpSock, tunedNow int) {
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return nil, 0
	}
	for _, e := range ents {
		fd, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		pn, err := syscall.Getpeername(fd)
		if err != nil {
			continue // not a connected socket (ENOTSOCK, ENOTCONN, EBADF: the ReadDir handle itself)
		}
		pip, pport, ok := bpSockaddr(pn)
		if !ok || pport != pgPort || !pip.Equal(pgIP) {
			continue
		}
		if sn, err := syscall.Getsockname(fd); err == nil {
			if _, lport, ok := bpSockaddr(sn); ok && lport == serverPort {
				continue
			}
		}
		v, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, bpSoBusyPoll)
		if err != nil {
			continue
		}
		k := bpSock{FD: fd, Value: v, First: v}
		if tuneUS > 0 && v != tuneUS {
			if err := syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, bpSoBusyPoll, tuneUS); err == nil {
				if nv, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, bpSoBusyPoll); err == nil {
					k.Value = nv
				}
				tunedNow++
			}
		}
		socks = append(socks, k)
	}
	sort.Slice(socks, func(i, j int) bool { return socks[i].FD < socks[j].FD })
	return socks, tunedNow
}

// bpSummarize renders count, min, max, the value histogram and every fd:value of a scan.
func bpSummarize(socks []bpSock) string {
	if len(socks) == 0 {
		return "count=0 min=- max=- values= fds="
	}
	min, max := socks[0].Value, socks[0].Value
	hist := map[int]int{}
	fds := make([]string, 0, len(socks))
	for _, k := range socks {
		if k.Value < min {
			min = k.Value
		}
		if k.Value > max {
			max = k.Value
		}
		hist[k.Value]++
		fds = append(fds, fmt.Sprintf("%d:%d", k.FD, k.Value))
	}
	vals := make([]int, 0, len(hist))
	for v := range hist {
		vals = append(vals, v)
	}
	sort.Ints(vals)
	hs := make([]string, 0, len(vals))
	for _, v := range vals {
		hs = append(hs, fmt.Sprintf("%d:%d", v, hist[v]))
	}
	return fmt.Sprintf("count=%d min=%d max=%d values=%s fds=%s", len(socks), min, max, strings.Join(hs, ","), strings.Join(fds, ","))
}

// bpPGPeer returns the IP and port of the Postgres address in a postgres:// DSN, and a printable form. A DSN that is empty, not a URL or has a
// host that does not resolve gives a nil IP.
func bpPGPeer(dsn string) (net.IP, int, string) {
	if dsn == "" {
		return nil, 0, "none"
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Hostname() == "" {
		return nil, 0, "unparsable"
	}
	port := 5432
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err == nil {
			port = n
		}
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil {
		if ips, err := net.LookupIP(u.Hostname()); err == nil && len(ips) > 0 {
			ip = ips[0]
		}
	}
	if ip == nil {
		return nil, 0, "unresolved:" + u.Hostname()
	}
	return ip, port, net.JoinHostPort(ip.String(), strconv.Itoa(port))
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
