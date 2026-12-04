//go:build linux

package main

// Linux half of the window counters (see counters.go; byte-identical in servers/celeris and servers/celeris_v1511).

import (
	"os"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

// soBusyPoll is SO_BUSY_POLL (asm-generic/socket.h, 46), which the standard library's syscall package does not name.
const soBusyPoll = 46

// ctrBusyPollReadback reads SO_BUSY_POLL back with getsockopt from every socket descriptor the process holds right now (listeners included) and returns the
// distribution as "socket_fds=<n> values=<v>:<count>,..." (v in microseconds; 0 = off). It is how the lane shows from the run itself which build had busy poll
// on its accepted sockets, instead of trusting the source. Taken after the window's end snapshot, so it is not inside the counters.
func ctrBusyPollReadback() string {
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return "n/a"
	}
	dist, socks := map[int]int{}, 0
	for _, e := range ents {
		fd, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if l, err := os.Readlink("/proc/self/fd/" + e.Name()); err != nil || !strings.HasPrefix(l, "socket:") {
			continue
		}
		v, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, soBusyPoll)
		if err != nil {
			continue
		}
		socks++
		dist[v]++
	}
	keys := make([]int, 0, len(dist))
	for k := range dist {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, strconv.Itoa(k)+":"+strconv.Itoa(dist[k]))
	}
	return "socket_fds=" + strconv.Itoa(socks) + " values=" + strings.Join(parts, ",")
}
