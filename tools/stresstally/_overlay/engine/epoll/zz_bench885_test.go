//go:build linux

package epoll

// BENCH (lane LANE885, celeris#885 box 1), evidence only. This file is never in a PR: probatorium's lane branch carries it
// under tools/stresstally/_overlay and cluster-host.sh copies it, untracked, into every arm's checkout before the arm's test
// binary is built, so the arms (v1.5.11, the commit before #960, main) run THE SAME BYTES of this file against their own
// engine code. The one thing that cannot be the same bytes is the engine constructor: it names packages that moved with
// celeris#443 (engine/epoll uses resource and protocol/h2/stream, internal/engine/epoll uses internal/resource and
// internal/protocol/h2/stream), so each layout has a small adapter file, zz_bench885_adapter_test.go, that defines
// bench885NewEngine. Nothing else differs.
//
// What it measures. celeris#960 made closeConn clear the connection-table slot under the WRITE lock of Loop.driverMu (before
// it, v1.5.11 wrote the slot bare and the commit before #960 took only read locks at the top of closeConn). A driver
// connection's Write calls lookupDriver, which takes the READ lock of the same mutex. Nothing measured the two together.
// BenchmarkCloseWithContendedDriverWrite runs, on one epoll loop:
//   - a churn of N real TCP connections: the clients dial and close, the loop accepts each (acceptAll) and closes each when it
//     reads the EOF (closeConn). One op is one connection through accept and close, as in BenchmarkCloseChurn.
//   - K driver goroutines, each with its OWN driver connection registered on that loop (a socketpair, RegisterConn), each
//     calling Loop.Write(fd, nil) in a tight loop for the whole churn: a zero-length write does lookupDriver (the read lock),
//     takes the driver conn's own lock and returns, with no system call. It is the lock path and nothing else, flat out: the
//     worst case of the read side, not a driver's real request rate.
// The sub-benchmarks are K=0 (no driver goroutine: the baseline), K=1 and K=4. Metrics: ns/op (a) is the time per closed
// connection of the whole churn (the clock runs until the engine has counted every close); ns/write (b) is the time per
// driver Write, from the driver goroutines' own clocks (K >= 1); writes/close how many writes ran per close; write-errs and
// dial-retries are integrity counters that must be 0. The kernel's connect and close are in (a): it is read against an A/A twin.
//
// Placement control inside the benchmark. v1.5.11 and the commit before #960 pin a loop thread to CPU number i of
// DistributeWorkers (CPU 0 for loop 0), whatever the process's CPU set, while main plans from the allowed set. Under a
// taskset that would move the loop thread to a different CPU in the older arms. After the engine is up this file moves every
// thread whose affinity is the one CPU of the loop's cpuID (when that is not the process's own mask) to the first CPU of the
// process's startup mask, in every arm, and logs what it found and moved.
//
// Each run logs, through the b.Logf of the K=0 sub-benchmark (a parent benchmark's own output is printed only under -test.v;
// a leaf's always is, after its result line), lines that start with "bench885 ": setup, the pin outcome, and the reflect layout
// of Loop and driverConn as this very binary has them, and the address of the Loop and of driverMu modulo 64; each cell adds
// one line of its own. The driver goroutines yield the processor after every batch (outside their clock), so that the loop
// thread, which needs a P back after every blocking system call, is not starved by spinners holding every P for a scheduler
// quantum: what is measured is the lock, not the Go scheduler.

import (
	"net"
	"os"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	bench885Dialers = 4   // client goroutines dialling and closing
	bench885Batch   = 256 // driver Writes between two reads of the clock
)

func bench885Layout(t reflect.Type) string {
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

func bench885CPUs(s *unix.CPUSet) string {
	var sb strings.Builder
	for c := range 1024 {
		if s.IsSet(c) {
			if sb.Len() > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString(strconv.Itoa(c))
		}
	}
	if sb.Len() == 0 {
		return "none"
	}
	return sb.String()
}

func bench885First(s *unix.CPUSet) int {
	for c := range 1024 {
		if s.IsSet(c) {
			return c
		}
	}
	return -1
}

// bench885Pin moves the loop thread to the first CPU of the process's startup mask when the engine pinned it to another one.
// It returns the line to log. It only touches threads whose whole affinity is the single CPU l.cpuID.
func bench885Pin(l *Loop, startup unix.CPUSet) string {
	target := bench885First(&startup)
	cpuID := l.cpuID
	head := "bench885 pin startup_mask=" + bench885CPUs(&startup) + " cpuID=" + strconv.Itoa(cpuID) + " target=" + strconv.Itoa(target)
	if cpuID < 0 || target < 0 {
		return head + " moved=0 reason=loop_unpinned_or_no_mask"
	}
	if startup.Count() == 1 && startup.IsSet(cpuID) {
		return head + " moved=0 reason=cpuID_is_the_only_CPU_of_the_startup_mask"
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		moved := 0
		ents, err := os.ReadDir("/proc/self/task")
		if err != nil {
			return head + " moved=0 reason=" + strconv.Quote(err.Error())
		}
		for _, e := range ents {
			tid, err := strconv.Atoi(e.Name())
			if err != nil {
				continue
			}
			var m unix.CPUSet
			if unix.SchedGetaffinity(tid, &m) != nil || m.Count() != 1 || !m.IsSet(cpuID) {
				continue
			}
			var want unix.CPUSet
			want.Zero()
			want.Set(target)
			if unix.SchedSetaffinity(tid, &want) == nil {
				moved++
			}
		}
		if moved > 0 {
			return head + " moved=" + strconv.Itoa(moved) + " reason=ok"
		}
		if time.Now().After(deadline) {
			return head + " moved=0 reason=no_thread_with_the_cpuID_mask"
		}
		time.Sleep(20 * time.Millisecond)
	}
}

type bench885Driver struct {
	local, peer int
	n, ns, errs int64
}

func bench885Socketpair(b *testing.B) (int, int) {
	b.Helper()
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		b.Fatalf("socketpair: %v", err)
	}
	for _, fd := range fds {
		if err := unix.SetNonblock(fd, true); err != nil {
			b.Fatalf("setnonblock: %v", err)
		}
	}
	return fds[0], fds[1]
}

// bench885Src is the source address of the i-th dial: rotating 127.0.x.y keeps the loopback's TIME_WAIT sockets from
// exhausting the ephemeral ports of one address over tens of thousands of connections per observation.
func bench885Src(i uint64) *net.TCPAddr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, byte(1+(i/250)%200), byte(1+i%250))}
}

var (
	bench885Seq  atomic.Uint64
	bench885Hdr  []string // the setup, pin and layout lines, set by the parent before its sub-benchmarks run
	bench885Once [8]sync.Once
)

func bench885Churn(b *testing.B, eng *Engine, k int) {
	l := eng.loops[0]
	bench885Once[k].Do(func() {
		if k == 0 {
			for _, h := range bench885Hdr {
				b.Logf("%s", h)
			}
		}
		b.Logf("bench885 cell K=%d loops=%d dialers=%d N_first=%d", k, len(eng.loops), bench885Dialers, b.N)
	})
	addr := eng.Addr().String()
	closes := l.closeCount
	drivers := make([]*bench885Driver, k)
	for i := range drivers {
		d := &bench885Driver{}
		d.local, d.peer = bench885Socketpair(b)
		if err := l.RegisterConn(d.local, func([]byte) {}, func(error) {}); err != nil {
			b.Fatalf("RegisterConn: %v", err)
		}
		drivers[i] = d
	}
	var stop atomic.Bool
	var wg, ready sync.WaitGroup
	for _, d := range drivers {
		wg.Add(1)
		ready.Add(1)
		go func() {
			defer wg.Done()
			first := true
			for !stop.Load() {
				t0 := time.Now()
				for range bench885Batch {
					if l.Write(d.local, nil) != nil {
						d.errs++
					}
				}
				d.ns += int64(time.Since(t0))
				d.n += bench885Batch
				runtime.Gosched()
				if first {
					first = false
					ready.Done()
				}
			}
		}()
	}
	ready.Wait()
	base := closes.Load()
	var retries atomic.Int64
	var dialFailed atomic.Bool
	b.ReportAllocs()
	b.ResetTimer()
	var dw sync.WaitGroup
	next := make(chan struct{}, 256)
	for range bench885Dialers {
		dw.Add(1)
		go func() {
			defer dw.Done()
			for range next {
				// After a failure every dialer keeps taking tokens and does nothing, so that the feeder below never
				// blocks on a full channel.
				for try := 0; !dialFailed.Load(); try++ {
					d := net.Dialer{LocalAddr: bench885Src(bench885Seq.Add(1))}
					c, err := d.Dial("tcp", addr)
					if err == nil {
						_ = c.Close()
						break
					}
					retries.Add(1)
					if try >= 100 {
						dialFailed.Store(true)
						break
					}
					time.Sleep(time.Millisecond)
				}
			}
		}()
	}
	for range b.N {
		if dialFailed.Load() {
			break
		}
		next <- struct{}{}
	}
	close(next)
	dw.Wait()
	deadline := time.Now().Add(30 * time.Second)
	short := false
	for closes.Load()-base < uint64(b.N) {
		if dialFailed.Load() || time.Now().After(deadline) {
			short = true
			break
		}
		time.Sleep(50 * time.Microsecond)
	}
	b.StopTimer()
	stop.Store(true)
	wg.Wait()
	var n, ns, errs int64
	for _, d := range drivers {
		n += d.n
		ns += d.ns
		errs += d.errs
		_ = l.UnregisterConn(d.local)
		_ = unix.Close(d.local)
		_ = unix.Close(d.peer)
	}
	if k > 0 && n > 0 {
		b.ReportMetric(float64(ns)/float64(n), "ns/write")
		b.ReportMetric(float64(n)/float64(b.N), "writes/close")
	}
	b.ReportMetric(float64(errs), "write-errs")
	b.ReportMetric(float64(retries.Load()), "dial-retries")
	if short {
		b.Fatalf("the engine closed %d of %d connections (dial failed: %t)", closes.Load()-base, b.N, dialFailed.Load())
	}
}

func BenchmarkCloseWithContendedDriverWrite(b *testing.B) {
	var startup unix.CPUSet
	if err := unix.SchedGetaffinity(0, &startup); err != nil {
		startup.Zero()
	}
	eng, stop := bench885NewEngine(b)
	defer stop()
	l := eng.loops[0]
	rl := reflect.TypeFor[Loop]()
	bench885Hdr = []string{
		"bench885 setup goarch=" + runtime.GOARCH + " loops=" + strconv.Itoa(len(eng.loops)) + " GOMAXPROCS=" + strconv.Itoa(runtime.GOMAXPROCS(0)) + " NumCPU=" + strconv.Itoa(runtime.NumCPU()) +
			" cpuID=" + strconv.Itoa(l.cpuID) + " sizeof_Loop=" + strconv.FormatUint(uint64(rl.Size()), 10) + " sizeof_driverConn=" + strconv.FormatUint(uint64(reflect.TypeFor[driverConn]().Size()), 10) +
			" Loop_addr_mod64=" + strconv.FormatUint(uint64(uintptr(unsafe.Pointer(l))&63), 10) + " driverMu_addr_mod64=" + strconv.FormatUint(uint64(uintptr(unsafe.Pointer(&l.driverMu))&63), 10) +
			" driverMu_off=" + strconv.FormatUint(uint64(unsafe.Offsetof(l.driverMu)), 10),
		bench885Pin(l, startup),
		"bench885 layout " + bench885Layout(rl),
		"bench885 layout " + bench885Layout(reflect.TypeFor[driverConn]()),
	}
	for _, k := range []int{0, 1, 4} {
		b.Run("K="+strconv.Itoa(k), func(b *testing.B) { bench885Churn(b, eng, k) })
	}
}
