//go:build linux

package main

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

// parseTfds returns the descriptor numbers of the "tfd:" lines of an epoll /proc/<pid>/fdinfo/<fd> text:
//
//	tfd:       12 events:     2019 data:     7ffe pos:0 ino:1a2b sdev:8
func parseTfds(s string) []int {
	var out []int
	for _, ln := range strings.Split(s, "\n") {
		if !strings.HasPrefix(ln, "tfd:") {
			continue
		}
		f := strings.Fields(ln)
		if len(f) < 2 {
			continue
		}
		if n, err := strconv.Atoi(f[1]); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// sampleLoopConns returns the connection count of each epoll loop of this process, in the order of the loops' epoll descriptors (creation order): for each epoll instance that has a listen
// socket bound to port registered, the number of registered sockets that are not listening. The Go runtime's own netpoller instance and the side listener's have no listen socket on port and
// are skipped.
func sampleLoopConns(port int) ([]int, error) {
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return nil, err
	}
	var eps []int
	for _, e := range ents {
		n, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if tgt, err := os.Readlink("/proc/self/fd/" + e.Name()); err == nil && tgt == "anon_inode:[eventpoll]" {
			eps = append(eps, n)
		}
	}
	sort.Ints(eps)
	var out []int
	for _, ep := range eps {
		b, err := os.ReadFile(fmt.Sprintf("/proc/self/fdinfo/%d", ep))
		if err != nil {
			continue
		}
		conns, listens := 0, false
		for _, fd := range parseTfds(string(b)) {
			tgt, err := os.Readlink(fmt.Sprintf("/proc/self/fd/%d", fd))
			if err != nil || !strings.HasPrefix(tgt, "socket:") {
				continue
			}
			acc, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_ACCEPTCONN)
			if err != nil {
				continue
			}
			if acc != 0 {
				if sa, err := syscall.Getsockname(fd); err == nil && sockPort(sa) == port {
					listens = true
				}
				continue
			}
			conns++
		}
		if listens {
			out = append(out, conns)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no epoll instance has a listen socket on the server port (not an epoll engine?)")
	}
	return out, nil
}

func sockPort(sa syscall.Sockaddr) int {
	switch a := sa.(type) {
	case *syscall.SockaddrInet4:
		return a.Port
	case *syscall.SockaddrInet6:
		return a.Port
	}
	return -1
}
