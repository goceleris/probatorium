//go:build linux

package iouring

import "testing"

// bench884b2Loop of the FIX arm (lane CRFIX, celeris#884 box 2, evidence only, never in a PR): the file arm-Fix/ of the overlay,
// copied over the default loop file for the Fix arm alone. The registration is the selection of finishClose and
// finishCloseDetached in the fix (worker.go), the same four lines: a conn that closedInflightIdle accepts (Recv: only recvArmed
// is set) is registered by the inlined noteClosedInflightIdle, any other (ZCNotif: sendIsZC and zcNotifPending are set) by
// noteClosedInflight. So the Recv cells measure the fix as production runs it, and ZCNotif the call it keeps.
func bench884b2Loop(b *testing.B, w *Worker, cs *connState, c *completionEntry, fd int) {
	for range b.N {
		cs.kernelInflight = 1
		if closedInflightIdle(cs) {
			w.noteClosedInflightIdle(cs)
		} else {
			w.noteClosedInflight(cs)
		}
		w.staleConnCQE(c, fd, c.UserData)
	}
}
