//go:build linux

package epoll

// BENCH (lane ISO885, the isolation lane of celeris#885 box 1, 19 Dec 2026; r4's fixed-schedule benchmark with the batch size a
// parameter of the cell), evidence only. This file is never in a PR: probatorium's lane branch carries it
// under tools/stresstally/_overlay and cluster-host.sh copies it, untracked, into every arm's checkout before the arm's test
// binary is built, so the arms (main, c4827204 = #960's merge commit, its parent fe7600a5 twice) run THE SAME BYTES of this file
// against their own engine code. The one thing that cannot be the same bytes is the engine constructor: it names packages that moved with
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
//     calling Loop.Write(fd, nil): a zero-length write does lookupDriver (the read lock), takes the driver conn's own lock and
//     returns, with no system call. It is the lock path and nothing else. The writers follow a FIXED SCHEDULE, the same in every
//     arm: a batch of the cell's batch size (2048 or 200 writes) at the start of each bench885Period slot, the slots computed from the writer's start
//     time (staggered over the period between writers), the wait for a slot a sleep of a millisecond or more and a yield-spin
//     below that (a shorter sleep is rounded up by the runtime). The OFFERED load is therefore equal in every arm as long as a
//     batch fits in its period; a batch that ends after its slot is LATE: it is counted (late-batches), the slots it overran
//     are skipped (skipped-slots, no catch-up burst) and the schedule resumes on the grid. In an arm whose write lock throttles
//     the readers (Pre, Main) late batches mean the offered load was NOT met, which is itself a result about the lock; the
//     rate achieved is printed (writes/s per writer). The load is deliberately well below what v1.5.11 can do flat out (flat out
//     the writers hold every P of the four-CPU process and starve the loop threads: a container run showed 2.3 ms per close).
// The sub-benchmarks (the cells) are K=0 (no driver goroutine: the baseline), K=1 and K=2 per loop (two and four goroutines in all)
// at 512 thousand writes per second per writer (a batch of 2048 per 4 ms slot: a STRESS rate, K=1@512k and K=2@512k, as in r4), and
// K=1 and K=2 per loop at 50 thousand writes per second per writer (a batch of 200 per 4 ms slot: the rate a real driver conn
// reaches, K=1@50k and K=2@50k). The name of a cell carries its rate and the cell's log line names its batch.
// Metrics: ns/op (a) is the pipeline's time per closed connection: the clock runs until the engine has counted every close, the
// two loops work in parallel and four dialers feed them, so it is neither one loop's cost nor half of it, but valid as a ratio
// between arms; ns/write (b) is the time per driver Write, from the writers' own clocks (K >= 1), the lock's cost to a driver;
// writes/s is the achieved rate per writer, writes/close, batches, late-batches and skipped-slots describe the schedule;
// write-errs, dial-retries and feeder-waits are integrity counters (the first two must be 0). The churn is bounded: the feeder
// sends a connection only while sent minus closed (the engine-wide closeCount) is at most bench885Window, so the listen
// backlog cannot fill and a SYN retransmit stall cannot enter ns/op. The kernel's connect and close are in (a): it is read
// against an A/A twin.
//
// Placement control inside the benchmark. v1.5.11 and the commit before #960 pin a loop thread to CPU number i of
// DistributeWorkers (CPU 0 for loop 0), whatever the process's CPU set, while main plans from the allowed set. Under a
// taskset that would move the loop thread to a different CPU in the older arms. After the engine is up this file moves every
// thread whose affinity is the one CPU of a loop's cpuID to the i-th CPU of the process's startup mask (loop i), in every arm,
// re-reads the thread's affinity after the move, and logs what it found, moved and read back.
//
// Each run logs, through the b.Logf of the K=0 sub-benchmark (a parent benchmark's own output is printed only under -test.v;
// a leaf's always is, after its result line), lines that start with "bench885 ": setup, the pin outcome, and the reflect layout
// of Loop and driverConn as this very binary has them, and the address of the Loop and of driverMu modulo 64; each cell adds
// one line of its own.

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
	bench885Dialers = 4                    // client goroutines dialling and closing
	bench885Period  = 4 * time.Millisecond // the slot of a writer's schedule
	bench885Window  = 1024                 // the feeder keeps sent minus closed at or below this
)

// bench885Cell is one sub-benchmark: k driver goroutines per loop, each doing a batch of batch zero-length Writes per slot.
// 2048 per 4 ms is 512 thousand writes per second per writer (stress); 200 per 4 ms is 50 thousand (a driver conn's real rate).
type bench885Cell struct {
	name  string
	k     int
	batch int
	rate  int // offered writes per second per writer
}

var bench885Cells = []bench885Cell{
	{"K=0", 0, 0, 0},
	{"K=1@512k", 1, 2048, 512000},
	{"K=2@512k", 2, 2048, 512000},
	{"K=1@50k", 1, 200, 50000},
	{"K=2@50k", 2, 200, 50000},
}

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
				var after unix.CPUSet
				if unix.SchedGetaffinity(tid, &after) != nil {
					after.Zero()
				}
				head += " tid=" + strconv.Itoa(tid) + " after=" + bench885CPUs(&after)
				if after.Count() != 1 || !after.IsSet(target) {
					moved = -1
				}
				break
			}
			if found > 0 {
				switch {
				case moved < 0:
					out = append(out, head+" moved=0 reason=affinity_not_applied")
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
	l                      *Loop
	local, peer            int
	n, ns, errs            int64
	batches, late, skipped int64
	start, end             time.Time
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

// bench885Src is the source address of the n-th dial of this process (n from 1). The loopback's TIME_WAIT sockets last 60 s and
// bench885Seq is a package variable, so it restarts at 1 in every observation's process: a counter alone would start every
// observation on the same low addresses as the block before it. So the counter is added to a base that depends on the wall
// clock second the process started in: base = (unix seconds mod 160) * 103000, and the index maps to 127.a.b.c with a in 1..254,
// b in 0..255, c in 1..254 (never a .0 or .255 host), 254*256*254 = 16,516,096 addresses. One process dials 100,005 times
// (five cells of 20000 and one calibration dial each) plus its dial retries, so its slot is 103,000 addresses, not 100,000: with 100,000
// the five extra dials would reach into the slot of a process started one second later; two processes within 160 s start
// in different 103,000-address slots, so within the 60 s of a TIME_WAIT (and within a window of 96 processes) no address is reused
// by a later process, and one process never uses an address twice. TestBench885SrcRotation covers it.
const (
	bench885SrcSlot  = 103000
	bench885SrcSeeds = 160
	bench885SrcTotal = 254 * 256 * 254
)

func bench885SrcBase(unixSec int64) uint64 { return uint64(unixSec%bench885SrcSeeds) * bench885SrcSlot }

func bench885SrcOctets(i uint64) (a, b, c byte) {
	i %= bench885SrcTotal
	c = byte(1 + i%254)
	i /= 254
	return byte(1 + i/256), byte(i % 256), c
}

var bench885Base = bench885SrcBase(time.Now().Unix())

// The kernel's connection bookkeeping, logged around every cell, OUTSIDE the timed region, by plain reads of /proc files (a file that is
// absent prints "-"): the connection-tracking table (nf_conntrack_count against nf_conntrack_max), the TCP socket counts (sockstat
// tw, alloc, inuse), TcpExt counters of /proc/net/netstat (ListenOverflows, ListenDrops, TCPReqQFullDrop, TCPReqQFullDoCookies, TW,
// TWRecycled, TWKilled, TCPTimeWaitOverflow, TCPSynRetrans, TCPTimeouts) and Tcp counters of /proc/net/snmp (ActiveOpens, PassiveOpens,
// AttemptFails, EstabResets, RetransSegs, OutRsts). The line "bench885 net <cell> ..." carries the DELTAS over the cell (d<Name>), the
// conntrack count after the cell against its maximum, and the socket counts after it. It is evidence for a stalled observation (a
// dropped SYN waits 1, 2, 4 ... s) and changes nothing the cell does.
type bench885Net struct {
	ct, ctMax string
	sock      map[string]string
	ctr       map[string]int64
}

func bench885Read(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "-"
	}
	s := strings.Join(strings.Fields(string(b)), "-")
	if s == "" {
		return "-"
	}
	return s
}

// bench885Pairs reads the name line and value line pairs of /proc/net/netstat and /proc/net/snmp ("Tcp: Name ..." then "Tcp: 1 2 ...").
func bench885Pairs(path, prefix string, into map[string]int64) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	lines := strings.Split(string(b), "\n")
	for i := 0; i+1 < len(lines); i++ {
		if !strings.HasPrefix(lines[i], prefix+":") || !strings.HasPrefix(lines[i+1], prefix+":") {
			continue
		}
		names, vals := strings.Fields(lines[i])[1:], strings.Fields(lines[i+1])[1:]
		for j := range names {
			if j < len(vals) {
				if v, err := strconv.ParseInt(vals[j], 10, 64); err == nil {
					into[names[j]] = v
				}
			}
		}
		i++
	}
}

func bench885NetSnap() bench885Net {
	s := bench885Net{ct: bench885Read("/proc/sys/net/netfilter/nf_conntrack_count"), ctMax: bench885Read("/proc/sys/net/netfilter/nf_conntrack_max"), sock: map[string]string{}, ctr: map[string]int64{}}
	bench885Pairs("/proc/net/netstat", "TcpExt", s.ctr)
	snmp := map[string]int64{}
	bench885Pairs("/proc/net/snmp", "Tcp", snmp)
	for k, v := range snmp {
		s.ctr["Tcp."+k] = v
	}
	if b, err := os.ReadFile("/proc/net/sockstat"); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if f := strings.Fields(l); len(f) > 1 && f[0] == "TCP:" {
				for j := 1; j+1 < len(f); j += 2 {
					s.sock[f[j]] = f[j+1]
				}
			}
		}
	}
	return s
}

func bench885NetLine(cell string, before, after bench885Net) string {
	get := func(m map[string]string, k string) string {
		if v, ok := m[k]; ok {
			return v
		}
		return "-"
	}
	d := func(k string) string {
		a, ok1 := after.ctr[k]
		b, ok2 := before.ctr[k]
		if !ok1 || !ok2 {
			return "-"
		}
		return strconv.FormatInt(a-b, 10)
	}
	return "bench885 net " + cell + " conntrack=" + after.ct + "/" + after.ctMax + " conntrack_before=" + before.ct + " tw=" + get(after.sock, "tw") + " alloc=" + get(after.sock, "alloc") + " inuse=" + get(after.sock, "inuse") +
		" dListenOverflows=" + d("ListenOverflows") + " dListenDrops=" + d("ListenDrops") + " dReqQFullDrop=" + d("TCPReqQFullDrop") + " dReqQFullDoCookies=" + d("TCPReqQFullDoCookies") +
		" dTW=" + d("TW") + " dTWRecycled=" + d("TWRecycled") + " dTWKilled=" + d("TWKilled") + " dTimeWaitOverflow=" + d("TCPTimeWaitOverflow") + " dSynRetrans=" + d("TCPSynRetrans") + " dTimeouts=" + d("TCPTimeouts") +
		" dActiveOpens=" + d("Tcp.ActiveOpens") + " dPassiveOpens=" + d("Tcp.PassiveOpens") + " dAttemptFails=" + d("Tcp.AttemptFails") + " dEstabResets=" + d("Tcp.EstabResets") + " dRetransSegs=" + d("Tcp.RetransSegs") + " dOutRsts=" + d("Tcp.OutRsts")
}

func bench885SysctlLine() string {
	return "bench885 sysctl nf_conntrack_max=" + bench885Read("/proc/sys/net/netfilter/nf_conntrack_max") + " nf_conntrack_tcp_timeout_time_wait=" + bench885Read("/proc/sys/net/netfilter/nf_conntrack_tcp_timeout_time_wait") +
		" tcp_max_tw_buckets=" + bench885Read("/proc/sys/net/ipv4/tcp_max_tw_buckets") + " tcp_tw_reuse=" + bench885Read("/proc/sys/net/ipv4/tcp_tw_reuse") + " ip_local_port_range=" + bench885Read("/proc/sys/net/ipv4/ip_local_port_range") +
		" somaxconn=" + bench885Read("/proc/sys/net/core/somaxconn") + " tcp_max_syn_backlog=" + bench885Read("/proc/sys/net/ipv4/tcp_max_syn_backlog") + " tcp_syncookies=" + bench885Read("/proc/sys/net/ipv4/tcp_syncookies")
}

func bench885Src(n uint64) *net.TCPAddr {
	a, b, c := bench885SrcOctets(bench885Base + n - 1)
	return &net.TCPAddr{IP: net.IPv4(127, a, b, c)}
}

var (
	bench885Seq  atomic.Uint64
	bench885Hdr  []string // the setup, pin and layout lines, set by the parent before its sub-benchmarks run
	bench885Once [8]sync.Once
)

func bench885Churn(b *testing.B, eng *Engine, ci int) {
	c := bench885Cells[ci]
	k := c.k
	netBefore := bench885NetSnap() // outside the timed region: before the cell's writers and dialers exist
	l := eng.loops[0]
	nl := len(eng.loops)
	bench885Once[ci].Do(func() {
		if ci == 0 {
			for _, h := range bench885Hdr {
				b.Logf("%s", h)
			}
		}
		b.Logf("bench885 cell %s writers_per_loop=%d batch=%d period_us=%d offered_per_writer=%d loops=%d dialers=%d N_first=%d", c.name, k, c.batch, bench885Period.Microseconds(), c.rate, nl, bench885Dialers, b.N)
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
	for i, d := range drivers {
		wg.Add(1)
		ready.Add(1)
		go func() {
			defer wg.Done()
			d.start = time.Now()
			slot := d.start.Add(time.Duration(i) * bench885Period / time.Duration(len(drivers)))
			first := true
			for !stop.Load() {
				if wait := time.Until(slot); wait >= time.Millisecond {
					time.Sleep(wait)
				} else {
					for time.Now().Before(slot) && !stop.Load() {
						runtime.Gosched()
					}
				}
				t0 := time.Now()
				for range c.batch {
					if d.l.Write(d.local, nil) != nil {
						d.errs++
					}
				}
				end := time.Now()
				d.ns += int64(end.Sub(t0))
				d.n += int64(c.batch)
				d.batches++
				slot = slot.Add(bench885Period)
				if end.After(slot) {
					d.late++
					for !slot.After(end) {
						slot = slot.Add(bench885Period)
						d.skipped++
					}
				}
				if first {
					first = false
					ready.Done()
				}
			}
			d.end = time.Now()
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
	var sent, waits int64
	startWait := time.Now()
	for range b.N {
		if dialFailed.Load() {
			break
		}
		for sent-int64(closes.Load()-base) > bench885Window && !dialFailed.Load() {
			waits++
			// A feeder that has waited for the closes for 30 s ends the cell (a Fatalf below) instead of the test timeout ending
			// the process: a healthy cell takes about a second.
			if waits%2000 == 0 && time.Since(startWait) > 30*time.Second {
				dialFailed.Store(true)
				break
			}
			time.Sleep(100 * time.Microsecond)
		}
		sent++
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
	var n, ns, errs, batches, late, skipped int64
	var secs float64
	for _, d := range drivers {
		n += d.n
		ns += d.ns
		errs += d.errs
		batches += d.batches
		late += d.late
		skipped += d.skipped
		secs += d.end.Sub(d.start).Seconds()
		_ = d.l.UnregisterConn(d.local)
		_ = unix.Close(d.local)
		_ = unix.Close(d.peer)
	}
	if b.N > 1 {
		b.Logf("%s", bench885NetLine(c.name, netBefore, bench885NetSnap())) // after StopTimer: outside the timed region
	}
	if k > 0 && n > 0 {
		b.ReportMetric(float64(ns)/float64(n), "ns/write")
		b.ReportMetric(float64(n)/float64(b.N), "writes/close")
		b.ReportMetric(float64(n)/secs, "writes/s")
		b.ReportMetric(float64(batches), "batches")
		b.ReportMetric(float64(late), "late-batches")
		b.ReportMetric(float64(skipped), "skipped-slots")
	}
	b.ReportMetric(float64(waits), "feeder-waits")
	b.ReportMetric(float64(bench885Seq.Load()), "src-dials") // source addresses this process has used so far, one per dial try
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
	sa, sb, sc := bench885SrcOctets(bench885Base)
	bench885Hdr = append(bench885Hdr, "bench885 src base="+strconv.FormatUint(bench885Base, 10)+" first=127."+strconv.Itoa(int(sa))+"."+strconv.Itoa(int(sb))+"."+strconv.Itoa(int(sc))+" slot="+strconv.Itoa(bench885SrcSlot)+" addresses="+strconv.Itoa(bench885SrcTotal))
	bench885Hdr = append(bench885Hdr, bench885SysctlLine())
	bench885Hdr = append(bench885Hdr, bench885Pin(eng.loops, startup)...)
	bench885Hdr = append(bench885Hdr, "bench885 layout "+bench885Layout(rl), "bench885 layout "+bench885Layout(reflect.TypeFor[driverConn]()))
	for ci, c := range bench885Cells {
		b.Run(c.name, func(b *testing.B) { bench885Churn(b, eng, ci) })
	}
}

// TestBench885SrcRotation: one process never repeats a source address, every address is a 127.a.b.c host with a in 1..254 and
// c in 1..254, the index-to-address map is injective over the whole range (it round-trips), and processes that start 15 s apart
// (or any number of seconds apart under 160) use disjoint slots. Run with -test.run '^TestBench885SrcRotation$' (the cluster job
// runs the benchmark only).
func TestBench885SrcRotation(t *testing.T) {
	const dials = bench885SrcSlot // a process's 100,005 dials plus up to 2,995 retries must stay inside its slot
	decode := func(a, b, c byte) uint64 { return (uint64(a)-1)*256*254 + uint64(b)*254 + (uint64(c) - 1) }
	for i := range uint64(bench885SrcTotal) {
		a, b, c := bench885SrcOctets(i)
		if a < 1 || a > 254 || c < 1 || c > 254 || decode(a, b, c) != i {
			t.Fatalf("index %d maps to 127.%d.%d.%d, which does not round-trip or is a .0 or .255 host", i, a, b, c)
		}
	}
	base := bench885SrcBase(1_700_000_003)
	seen := make(map[[3]byte]struct{}, dials)
	for n := uint64(1); n <= dials; n++ {
		a, b, c := bench885SrcOctets(base + n - 1)
		k := [3]byte{a, b, c}
		if _, dup := seen[k]; dup {
			t.Fatalf("dial %d repeats source address 127.%d.%d.%d inside one process", n, a, b, c)
		}
		seen[k] = struct{}{}
	}
	for s := int64(1_700_000_000); s < 1_700_000_000+3*bench885SrcSeeds; s++ {
		b1, b2 := bench885SrcBase(s), bench885SrcBase(s+15)
		if b1+dials > b2 && b2+dials > b1 {
			t.Fatalf("processes started at %d and %d s overlap: slots %d and %d", s, s+15, b1, b2)
		}
		if b1+dials > bench885SrcTotal {
			t.Fatalf("the slot of %d (%d) runs past the %d addresses", s, b1, bench885SrcTotal)
		}
	}
	for s := int64(0); s < bench885SrcSeeds; s++ {
		for d := int64(1); d < bench885SrcSeeds; d++ {
			b1, b2 := bench885SrcBase(s), bench885SrcBase(s+d)
			if b1 == b2 {
				t.Fatalf("seeds %d and %d share a slot", s, s+d)
			}
		}
	}
}
