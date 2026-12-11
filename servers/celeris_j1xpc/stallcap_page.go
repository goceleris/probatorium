package main

// H2CAP, the HTTP/2 all-streams stall capture (celeris#1688; throwaway lane ab/h2cap-20261211, not for merge).
// Design: CUT/H2-STALL-CAPTURE-20261211/DESIGN.md.
//
// This module is servers/celeris_j1x (celeris ed45d14e, #1581) plus the stallcap*.go files; server.go is changed only in lines that
// name stallcap (servers/h2cap_arms_test.go checks both). The old in-process watchdog is NOT here: during a stall nothing inside the
// stalled Go runtime gets to run, so detection and capture are in a second process (this same binary in helper mode, as root).
//
// The two processes share one 4 KiB page, a file in the cell folder, mapped MAP_SHARED:
//
//	SUT writes     magic, pid, start times, a text anchor, seen (handlers), conns / engine_reqs (every 100 ms)
//	helper writes  epoch
//
// Request path: after the handler returns, two atomic loads, and one store by the first handler to return in each helper tick. No
// read-modify-write, no lock, no allocation.

import (
	"errors"
	"sync/atomic"
	"unsafe"

	"github.com/goceleris/celeris"
)

const (
	stallcapEnv         = "PROBATORIUM_STALLCAP"               // "1": page, stamp and flight recorder on
	stallcapFRMBEnv     = "PROBATORIUM_STALLCAP_FR_MB"         // flight recorder MaxBytes in MiB
	stallcapDirEnv      = "PROBATORIUM_STALLCAP_DIR"           // tests and manual runs; the bench never sets it
	stallcapColumnEnv   = "PROBATORIUM_CELERIS_SF_COLUMN"      // the column name, set by the registry
	stallcapPageName    = "stallcap.page"                      // in the cell folder
	stallcapPageSize    = 4096                                 // one page
	stallcapMagic       = uint64(0x31504143_4c4c5453)          // "STLLCAP1", little endian
	stallcapFRDefaultMB = 128                                  // used only when the column does not set stallcapFRMBEnv
	stallcapCtlTraceEnv = "PROBATORIUM_STALLCAP_CONTROL_TRACE" // read by the harness task, passed to the helper as -control-trace
)

// Offsets into the page. The two words the request path touches (epoch, seen) each have their own 128-byte span.
const (
	scOffMagic       = 0
	scOffPid         = 8
	scOffStartMono   = 16
	scOffStartUnix   = 24
	scOffFRState     = 32 // 1: the flight recorder is running
	scOffAnchor      = 40 // the text address of stallcapAnchor in the SUT; the fold step compares it with its own
	scOffEpoch       = 128
	scOffSeen        = 256
	scOffConns       = 384
	scOffEngineReqs  = 392
	scOffMetricsMono = 400
)

// stallcapPage is a view of the shared page.
type stallcapPage struct{ b []byte }

func newStallcapPage(b []byte) (stallcapPage, error) {
	if len(b) < stallcapPageSize {
		return stallcapPage{}, errors.New("stallcap: page is short")
	}
	if uintptr(unsafe.Pointer(&b[0]))%8 != 0 {
		return stallcapPage{}, errors.New("stallcap: page is not 8-byte aligned")
	}
	return stallcapPage{b: b}, nil
}

func (p stallcapPage) word(off int) *uint64    { return (*uint64)(unsafe.Pointer(&p.b[off])) }
func (p stallcapPage) load(off int) uint64     { return atomic.LoadUint64(p.word(off)) }
func (p stallcapPage) store(off int, v uint64) { atomic.StoreUint64(p.word(off), v) }
func (p stallcapPage) conns() int64            { return int64(p.load(scOffConns)) }
func (p stallcapPage) setMetrics(c int64, r uint64, mono int64) {
	p.store(scOffConns, uint64(c))
	p.store(scOffEngineReqs, r)
	p.store(scOffMetricsMono, uint64(mono))
}

// tick is the helper's side of one tick: busy when a handler returned since the epoch was last moved; a busy tick moves it. A tick that
// comes late therefore reads busy (handlers had all the time to stamp), so a late helper cannot invent a stall.
func (p stallcapPage) tick() bool {
	e := p.load(scOffEpoch)
	if p.load(scOffSeen) != e {
		return false
	}
	p.store(scOffEpoch, e+1)
	return true
}

// stallcapSUT is the SUT's side; nil means the capture is off and every handler is registered as it is.
type stallcapSUT struct {
	epoch, seen *uint64
}

func newStallcapSUT(p stallcapPage) *stallcapSUT {
	return &stallcapSUT{epoch: p.word(scOffEpoch), seen: p.word(scOffSeen)}
}

// stamp is the request path's whole cost.
func (s *stallcapSUT) stamp() {
	e := atomic.LoadUint64(s.epoch)
	if atomic.LoadUint64(s.seen) != e {
		atomic.StoreUint64(s.seen, e)
	}
}

// Wrap returns h followed by the completion stamp. A nil receiver returns h unchanged (the twin and the P arm).
func (s *stallcapSUT) Wrap(h celeris.HandlerFunc) celeris.HandlerFunc {
	if s == nil {
		return h
	}
	return func(c *celeris.Context) error {
		err := h(c)
		s.stamp()
		return err
	}
}

// stallcapState is set by main before the routes are registered.
var stallcapState *stallcapSUT

// stallcapRegistrar registers GET and POST routes with their handler followed by the stamp (identity when the capture is off).
type stallcapRegistrar struct{ srv *celeris.Server }

func (r stallcapRegistrar) GET(path string, h celeris.HandlerFunc) {
	r.srv.GET(path, stallcapState.Wrap(h))
}
func (r stallcapRegistrar) POST(path string, h celeris.HandlerFunc) {
	r.srv.POST(path, stallcapState.Wrap(h))
}

// stallcapColumn is the column name for file names, restricted to [A-Za-z0-9._-].
func stallcapColumn(raw string) string {
	b := []byte(raw)
	for i, c := range b {
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-'
		if !ok {
			b[i] = '_'
		}
	}
	if len(b) == 0 {
		return "col"
	}
	return string(b)
}
