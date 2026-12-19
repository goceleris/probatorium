//go:build linux

package iouring

// BENCH (lane 884BOX2, celeris#884 box 2 / PR #813), evidence only. This file is never in a PR: probatorium's lane
// branch carries it under tools/stresstally/_overlay and cluster-host.sh copies it, untracked, into every arm's checkout
// before the arm's test binary is built, so the three trees (v1.5.11, the commit before #813, main) run THE SAME BYTES
// of this file against their own engine code.
//
// What #813 adds to the paths that run when nothing is held, which is all a server ever runs unless a peer stalls
// mid-SEND_ZC past the closing drain and the release backstop: a closed connection's accounting. noteClosedInflight
// registers the closed identity (on main it also counts a SEND_ZC apart, zcSendOwed, and the ops that name the
// descriptor, fdOps), and the stale terminal CQE (staleConnCQE, through noteStaleTerminalOp) retires it (on main:
// the zcOwed decrement and a length check of Worker.zcHolds).
//   BenchmarkCloseRetireRecv     a closed connection whose recv is owed (every server-side close with a recv armed):
//                                the identity registered by noteClosedInflight and retired by the recv's cancelled CQE.
//   BenchmarkCloseRetireZCNotif  a closed connection whose SEND_ZC notification is owed: registered, then retired by
//                                the notification (the case #812 is about, when the notification comes before the
//                                backstop).
// The design is celeris-stress row 63's (TestBench813 of measure/812-zc-base and measure/812-zc-fix, 2 Oct 2026) with
// two changes: real benchmark functions (the cluster's bench mode runs go test -bench), and the setup of the two
// fields that only some trees have goes through reflection, outside the timed loop (v1.5.11 has no handoffLossStats and
// no connState.sendIsZC; every other name below exists in all three trees). The send shapes of row 63 are not here: the
// box is about the close path, and v1.5.11 has no sendZC gate to compare them with.
//
// r3 (19 Dec 2026): the timed loop is bench884b2Loop of zz_bench884box2_loop_test.go, a second overlay file whose default (noteClosedInflight,
// as every old arm's close path calls it) every arm gets and which the Fix arm alone replaces with the close path's selection.
//
// The first benchmark that runs logs the layout of Worker and connState as this binary has it (name@offset+size per
// field, from reflect) and which optional fields the setup found; it appears in the observation's log as a BENCH block.

import (
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

// bench884b2Field returns the settable field name of the struct pointed to by p, or the zero Value when this tree's
// struct has no such field.
func bench884b2Field(p any, name string) reflect.Value {
	f := reflect.ValueOf(p).Elem().FieldByName(name)
	if !f.IsValid() {
		return f
	}
	return reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
}

func bench884b2Layout(t reflect.Type) string {
	var sb strings.Builder
	sb.WriteString("type=" + t.Name() + " size=" + strconv.FormatUint(uint64(t.Size()), 10) + " align=" + strconv.Itoa(t.Align()) + " fields=")
	for i := range t.NumField() {
		f := t.Field(i)
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(f.Name + "@" + strconv.FormatUint(uint64(f.Offset), 10) + "+" + strconv.FormatUint(uint64(f.Type.Size()), 10))
	}
	return sb.String()
}

var (
	bench884b2Once      sync.Once
	bench884b2ShapeOnce [2]sync.Once
)

func bench884b2CloseRetire(b *testing.B, zcNotif bool) {
	w := &Worker{conns: make([]*connState, 16)}
	const fd, gen = 2, 1 << 31
	cs := &connState{fd: fd, generation: gen}
	hl := bench884b2Field(w, "handoffLoss")
	if hl.IsValid() && hl.Kind() == reflect.Pointer {
		hl.Set(reflect.New(hl.Type().Elem()))
	}
	c := &completionEntry{UserData: encodeUserDataGen(udRecv, fd, gen), Res: -int32(unix.ECANCELED)}
	shape, zcSet := 0, false
	if zcNotif {
		shape = 1
		// The SEND_ZC's first CQE came before the close; its notification is owed.
		cs.zcNotifPending = true
		if f := bench884b2Field(cs, "sendIsZC"); f.IsValid() {
			f.SetBool(true)
			zcSet = true
		}
		c = &completionEntry{UserData: encodeUserDataGen(udSend, fd, gen), Flags: cqeFNotif}
	} else {
		cs.recvArmed = true
	}
	bench884b2Once.Do(func() {
		b.Logf("bench884b2 setup goarch=%s sizeof_Worker=%d sizeof_connState=%d handoffLoss_set=%t", runtime.GOARCH,
			unsafe.Sizeof(Worker{}), unsafe.Sizeof(connState{}), hl.IsValid())
		b.Logf("bench884b2 layout %s", bench884b2Layout(reflect.TypeFor[Worker]()))
		b.Logf("bench884b2 layout %s", bench884b2Layout(reflect.TypeFor[connState]()))
	})
	bench884b2ShapeOnce[shape].Do(func() {
		b.Logf("bench884b2 shape=%s sendIsZC_set=%t recvArmed_set=%t", [2]string{"Recv", "ZCNotif"}[shape], zcSet, !zcNotif)
	})
	b.ReportAllocs()
	b.ResetTimer()
	bench884b2Loop(b, w, cs, c, fd)
	b.StopTimer()
	if _, ok := w.closedOps[encodeConnOpKey(fd, gen)]; ok {
		b.Fatal("the identity was not retired")
	}
}

func BenchmarkCloseRetireRecv(b *testing.B)    { bench884b2CloseRetire(b, false) }
func BenchmarkCloseRetireZCNotif(b *testing.B) { bench884b2CloseRetire(b, true) }
