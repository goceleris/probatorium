//go:build linux

package iouring

import "testing"

// bench884b2Loop is the timed loop of BenchmarkCloseRetireRecv and BenchmarkCloseRetireZCNotif (lane CRFIX, celeris#884 box 2,
// evidence only, never in a PR). THIS is the default file, copied into every arm: the registration of the closed identity is
// noteClosedInflight, the call every close path made at v1.5.11, at the control and on main. The Fix arm's overlay
// (arm-Fix/zz_bench884box2_loop_test.go, copied over this file for that arm alone) makes the registration the way the fix's
// close paths make it. Everything else of the benchmark is the shared file, the same bytes on all five arms.
func bench884b2Loop(b *testing.B, w *Worker, cs *connState, c *completionEntry, fd int) {
	for range b.N {
		cs.kernelInflight = 1
		w.noteClosedInflight(cs)
		w.staleConnCQE(c, fd, c.UserData)
	}
}
