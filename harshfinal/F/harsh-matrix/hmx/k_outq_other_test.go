//go:build !linux

package hmx

import (
	"net"
	"time"
)

func waitSendQueueEmpty(c net.Conn, max time.Duration) {}
