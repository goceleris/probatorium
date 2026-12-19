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
// BenchmarkCloseWithContendedDriverWrite runs, on the engine's loops (two: config validation refuses fewer, resource.MinWorkers):
//   - a churn of N real TCP connections: the clients dial and close, the loop accepts each (acceptAll) and closes each when it
//     reads the EOF (closeConn). One op is one connection through accept and close, as in BenchmarkCloseChurn.
//   - K driver goroutines PER LOOP, each with its OWN driver connection registered on its loop (a socketpair, RegisterConn), each
//     calling Loop.Write(fd, nil) in a tight loop for the whole churn: a zero-length write does lookupDriver (the read lock),
//     takes the driver conn's own lock and returns, with no system call. It is the lock path and nothing else, flat out: the
//     worst case of the read side, not a driver's real request rate.
// The sub-benchmarks are K=0 (no driver goroutine: the baseline), K=1 and K=2 per loop (two and four goroutines in all). Metrics: ns/op (a) is the time per closed
// connection of the whole churn (the clock runs until the engine has counted every close); ns/write (b) is the time per
// driver Write, from the driver goroutines' own clocks (K >= 1); writes/close how many writes ran per close; write-errs and
// dial-retries are integrity counters that must be 0. The kernel's connect and close are in (a): it is read against an A/A twin.
//
// Placement control inside the benchmark. v1.5.11 and the commit before #960 pin a loop thread to CPU number i of
// DistributeWorkers (CPU 0 for loop 0), whatever the process's CPU set, while main plans from the allowed set. Under a
// taskset that would move the loop thread to a different CPU in the older arms. After the engine is up this file moves every
// thread whose affinity is the one CPU of a loop's cpuID to the i-th CPU of the
// process's startup mask (loop i), in every arm, and logs what it found and moved.
//
// Each run logs, through the b.Logf of the K=0 sub-benchmark (a parent benchmark's own output is printed only under -test.v;
// a leaf's always is, after its result line), lines that start with "bench885 ": setup, the pin outcome, and the reflect layout
// of Loop and driverConn as this very binary has them, and the address of the Loop and of driverMu modulo 64; each cell adds
// one line of its own. The driver goroutines sleep after every batch of 256 writes (outside their clock): flat out they would hold
// every P of a four-CPU process (GOMAXPROCS) and the loop threads, which need a P back after each blocking system call, would
// starve; in an arm that takes no write lock on the close and accept path (v1.5.11) nothing makes the readers wait, and a first
// container run showed it (close of 2.3 ms against 25 microseconds in the arms that do take one). The writers are therefore a
// duty cycle of a few tens of percent of a CPU each, with the lock taken in bursts of 256 reads: what is measured is the lock, not
// the Go scheduler.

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
	bench885Dialers = 4                     // client goroutines dialling and closing
	bench885Batch   = 256                   // driver Writes between two reads of the clock
	bench885Gap     = 20 * time.Microsecond // a driver goroutine sleeps this long (a timer slack of tens of microseconds more) after each batch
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

func bench885CPUList(s *unix.CPUSet) []int {
	var l []int
	for c := range 1024 {
		if s.IsSet(c) {
			l = append(l, c)
		}
	}
	return l
}

// bench885Pin moves the thread of loop i, when the engine pinned it to one CPU (l.cpuID), to the i-th CPU of the process's startup
// mask, the same rule in every arm (v1.5.11 and fe7600a5 pin loop i to CPU number i whatever the process's CPU set; main plans from the
// allowed set). It touches only a thread whose whole affinity is the single CPU l.cpuID, one thread per loop. It returns one line per loop.
func bench885Pin(loops []*Loop, startup unix.CPUSet) []string {
	cpus := bench885CPUList(&startup)
	used := map[int]bool{}
	var out []string
	for i, l := range loops {
		cpuID := l.cpuID
		target := -1
		if len(cpus) > 0 {
			target = cpus[i%len(cpus)]
		}
		head := "bench885 pin loop=" + strconv.Itoa(i) + " startup_mask=" + bench885CPUs(&startup) + " cpuID=" + strconv.Itoa(cpuID) + " target=" + strconv.Itoa(target)
		if cpuID < 0 || target < 0 {
			out = append(out, head+" moved=0 reason=loop_unpinned_or_no_mask")
			continue
		}
		deadline := time.Now().Add(2 * time.Second)
		for {
			found, moved := 0, 0
			ents, err := os.ReadDir("/proc/self/task")
			if err != nil {
				out = append(out, head+" moved=0 reason="+strconv.Quote(err.Error()))
				break
			}
			for _, e := range ents {
				tid, err := strconv.Atoi(e.Name())
				if err != nil || used[tid] {
					continue
				}
				var m unix.CPUSet
				if unix.SchedGetaffinity(tid, &m) != nil || m.Count() != 1 || !m.IsSet(cpuID) {
					continue
				}
				used[tid] = true
				found++
				if cpuID != target {
					var want unix.CPUSet
					want.Zero()
					want.Set(target)
					if unix.SchedSetaffinity(tid, &want) == nil {
						moved++
					}
				}
				break
			}
			if found > 0 {
				switch {
				case moved > 0:
					out = append(out, head+" moved="+strconv.Itoa(moved)+" reason=ok")
				case cpuID == target:
					out = append(out, head+" moved=0 reason=already_on_target")
				default:
					out = append(out, head+" moved=0 reason=setaffinity_failed")
				}
				break
			}
			if time.Now().After(deadline) {
				out = append(out, head+" moved=0 reason=no_thread_with_the_cpuID_mask")
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	return out
}

type bench885Driver struct {
	l           *Loop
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
	nl := len(eng.loops)
	bench885Once[k].Do(func() {
		if k == 0 {
			for _, h := range bench885Hdr {
				b.Logf("%s", h)
			}
		}
		b.Logf("bench885 cell K=%d writers_per_loop=%d loops=%d dialers=%d N_first=%d", k, k, nl, bench885Dialers, b.N)
	})
	addr := eng.Addr().String()
	closes := l.closeCount
	// K driver goroutines PER LOOP, each with its own driver conn on its loop: with two loops (the engine's minimum) the churn's
	// connections are spread over both by SO_REUSEPORT, so every close happens on a loop whose driverMu has K readers.
	var drivers []*bench885Driver
	for _, lp := range eng.loops {
		for range k {
			d := &bench885Driver{l: lp}
			d.local, d.peer = bench885Socketpair(b)
			if err := lp.RegisterConn(d.local, func([]byte) {}, func(error) {}); err != nil {
				b.Fatalf("RegisterConn: %v", err)
			}
			drivers = append(drivers, d)
		}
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
					if d.l.Write(d.local, nil) != nil {
						d.errs++
					}
				}
				d.ns += int64(time.Since(t0))
				d.n += bench885Batch
				time.Sleep(bench885Gap)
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
		_ = d.l.UnregisterConn(d.local)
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
	rl := reflect.TypeFor[Loop]()
	var addrs, mus []string
	var cpuIDs []string
	for _, l := range eng.loops {
		addrs = append(addrs, strconv.FormatUint(uint64(uintptr(unsafe.Pointer(l))&63), 10))
		mus = append(mus, strconv.FormatUint(uint64(uintptr(unsafe.Pointer(&l.driverMu))&63), 10))
		cpuIDs = append(cpuIDs, strconv.Itoa(l.cpuID))
	}
	bench885Hdr = []string{
		"bench885 setup goarch=" + runtime.GOARCH + " loops=" + strconv.Itoa(len(eng.loops)) + " GOMAXPROCS=" + strconv.Itoa(runtime.GOMAXPROCS(0)) + " NumCPU=" + strconv.Itoa(runtime.NumCPU()) +
			" cpuID=" + strings.Join(cpuIDs, ",") + " sizeof_Loop=" + strconv.FormatUint(uint64(rl.Size()), 10) + " sizeof_driverConn=" + strconv.FormatUint(uint64(reflect.TypeFor[driverConn]().Size()), 10) +
			" Loop_addr_mod64=" + strings.Join(addrs, ",") + " driverMu_addr_mod64=" + strings.Join(mus, ",") +
			" driverMu_off=" + strconv.FormatUint(uint64(unsafe.Offsetof(eng.loops[0].driverMu)), 10),
	}
	bench885Hdr = append(bench885Hdr, bench885Pin(eng.loops, startup)...)
	bench885Hdr = append(bench885Hdr, "bench885 layout "+bench885Layout(rl), "bench885 layout "+bench885Layout(reflect.TypeFor[driverConn]()))
	for _, k := range []int{0, 1, 2} {
		b.Run("K="+strconv.Itoa(k), func(b *testing.B) { bench885Churn(b, eng, k) })
	}
}
