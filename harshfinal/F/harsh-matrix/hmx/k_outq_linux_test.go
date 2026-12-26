//go:build linux

package hmx

import (
	"net"
	"syscall"
	"time"
	"unsafe"
)

// waitSendQueueEmpty blocks until the kernel send queue of c is empty (TIOCOUTQ == 0: every byte written was acknowledged by
// the peer's kernel), bounded by max. It is the OBSERVED event that makes "the whole reply, then an RST" true: an RST sent
// while bytes are still unacknowledged discards them, which is a cut and not a close after the completion.
func waitSendQueueEmpty(c net.Conn, max time.Duration) {
	tc, ok := c.(*net.TCPConn)
	if !ok {
		return
	}
	rc, err := tc.SyscallConn()
	if err != nil {
		return
	}
	deadline := time.Now().Add(max)
	for time.Now().Before(deadline) {
		var n int32 = -1
		_ = rc.Control(func(fd uintptr) {
			if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, 0x5411 /* TIOCOUTQ */, uintptr(unsafe.Pointer(&n))); e != 0 {
				n = -1
			}
		})
		if n == 0 || n == -1 {
			return
		}
		time.Sleep(time.Millisecond) // poll interval of the observation
	}
}
