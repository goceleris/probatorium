// sockcheck SERVER ENGINE ADDR: validity step of the busy-poll runs (DECLARATION-BUSYPOLL.md section 7). Starts the server, holds one keep-alive
// connection that has had a response, and reads the socket options of the SERVER's accepted socket: its descriptors are duplicated with pidfd_getfd
// and the one whose peer is our own port is asked with getsockopt. Linux only (syscall numbers of amd64 and arm64).
//
//go:build linux

package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	sysPidfdOpen  = 434
	sysPidfdGetfd = 438

	soBusyPoll       = 46
	soPreferBusyPoll = 69
	soBusyPollBudget = 70
)

func die(cmd *exec.Cmd, format string, a ...any) {
	fmt.Printf("SOCKCHECK FAILED: "+format+"\n", a...)
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}
	os.Exit(1)
}

func main() {
	if len(os.Args) != 4 {
		die(nil, "usage: sockcheck SERVER ENGINE ADDR")
	}
	bin, engine, addr := os.Args[1], os.Args[2], os.Args[3]
	cmd := exec.Command(bin, "-bind", addr, "-engine", engine)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Start(); err != nil {
		die(nil, "start: %v", err)
	}
	var c net.Conn
	var err error
	for i := 0; i < 50; i++ {
		if c, err = net.DialTimeout("tcp", addr, time.Second); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		die(cmd, "dial: %v", err)
	}
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := fmt.Fprint(c, "GET /sw-short HTTP/1.1\r\nHost: x\r\n\r\n"); err != nil {
		die(cmd, "write: %v", err)
	}
	var got []byte
	buf := make([]byte, 4096)
	for !strings.HasSuffix(string(got), "0\r\n\r\n") {
		n, err := c.Read(buf)
		if err != nil {
			die(cmd, "read: %v after %q", err, got)
		}
		got = append(got, buf[:n]...)
	}
	local := c.LocalAddr().(*net.TCPAddr).Port
	pidfd, _, errno := syscall.Syscall(sysPidfdOpen, uintptr(cmd.Process.Pid), 0, 0)
	if errno != 0 {
		die(cmd, "pidfd_open: %v", errno)
	}
	dir := fmt.Sprintf("/proc/%d/fd", cmd.Process.Pid)
	ents, err := os.ReadDir(dir)
	if err != nil {
		die(cmd, "%v", err)
	}
	found := 0
	for _, e := range ents {
		link, err := os.Readlink(dir + "/" + e.Name())
		if err != nil || !strings.HasPrefix(link, "socket:") {
			continue
		}
		n, _ := strconv.Atoi(e.Name())
		fd, _, errno := syscall.Syscall(sysPidfdGetfd, pidfd, uintptr(n), 0)
		if errno != 0 {
			die(cmd, "pidfd_getfd: %v", errno)
		}
		sa, err := syscall.Getpeername(int(fd))
		if err != nil {
			continue // a listener or an unconnected socket
		}
		port := 0
		switch a := sa.(type) {
		case *syscall.SockaddrInet4:
			port = a.Port
		case *syscall.SockaddrInet6:
			port = a.Port
		}
		if port != local {
			continue
		}
		var v [3]int
		for i, opt := range []int{soBusyPoll, soPreferBusyPoll, soBusyPollBudget} {
			if v[i], err = syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, opt); err != nil {
				if opt == soBusyPoll || err != syscall.ENOPROTOOPT {
					die(cmd, "getsockopt %d: %v", opt, err)
				}
				v[i] = -1 // the kernel has no getter for this option (SO_BUSY_POLL_BUDGET)
			}
		}
		fmt.Printf("SOCKCHECK engine=%s SO_BUSY_POLL=%d SO_PREFER_BUSY_POLL=%d SO_BUSY_POLL_BUDGET=%d\n", engine, v[0], v[1], v[2])
		found++
	}
	_ = c.Close()
	_ = cmd.Process.Kill()
	_, _ = cmd.Process.Wait()
	if found != 1 {
		die(nil, "%d accepted sockets with peer port %d, want 1", found, local)
	}
}
