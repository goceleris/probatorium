package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"runtime/trace"

	"github.com/goceleris/celeris"
)

func scTestPage(t *testing.T) stallcapPage {
	t.Helper()
	w := make([]uint64, stallcapPageSize/8)
	p, err := newStallcapPage(unsafe.Slice((*byte)(unsafe.Pointer(&w[0])), stallcapPageSize))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStallcapPageLayout(t *testing.T) {
	// the two words of the request path each have their own 128-byte span
	offs := []int{scOffMagic, scOffPid, scOffStartMono, scOffStartUnix, scOffFRState, scOffAnchor, scOffEpoch, scOffSeen, scOffConns, scOffEngineReqs, scOffMetricsMono}
	seen := map[int]bool{}
	for _, o := range offs {
		if o%8 != 0 || o+8 > stallcapPageSize || seen[o] {
			t.Fatalf("offset %d", o)
		}
		seen[o] = true
		if o != scOffEpoch && o/128 == scOffEpoch/128 || o != scOffSeen && o/128 == scOffSeen/128 {
			t.Fatalf("offset %d shares a hot span", o)
		}
	}
	if _, err := newStallcapPage(make([]byte, 100)); err == nil {
		t.Fatal("a short page was accepted")
	}
}

func TestStallcapStampAndTick(t *testing.T) {
	p := scTestPage(t)
	p.store(scOffEpoch, 1)
	s := newStallcapSUT(p)
	if p.tick() {
		t.Fatal("busy before any request")
	}
	s.stamp()
	s.stamp()
	if !p.tick() {
		t.Fatal("not busy after a request")
	}
	if p.tick() {
		t.Fatal("busy twice from one request")
	}
	// a late tick: the request came long ago, the epoch has not moved, so it still reads busy
	s.stamp()
	time.Sleep(5 * time.Millisecond)
	if !p.tick() {
		t.Fatal("a late tick lost the stamp")
	}
	if n := testing.AllocsPerRun(1000, func() { s.stamp(); p.tick() }); n != 0 {
		t.Fatalf("the stamp allocates: %v", n)
	}
}

func TestStallcapWrap(t *testing.T) {
	var off *stallcapSUT
	h := func(*celeris.Context) error { return nil }
	if reflect.ValueOf(off.Wrap(h)).Pointer() != reflect.ValueOf(h).Pointer() {
		t.Fatal("capture off: the handler must be registered as it is")
	}
	p := scTestPage(t)
	p.store(scOffEpoch, 7)
	calls := 0
	w := newStallcapSUT(p).Wrap(func(*celeris.Context) error {
		calls++
		if p.load(scOffSeen) == 7 {
			t.Fatal("stamped before the handler returned")
		}
		return nil
	})
	if err := w(nil); err != nil || calls != 1 || p.load(scOffSeen) != 7 {
		t.Fatalf("calls %d seen %d", calls, p.load(scOffSeen))
	}
}

func TestStallcapOffUnlessAsked(t *testing.T) {
	for _, v := range []string{"", "0", "true"} {
		if s := startStallcapSUT(nil, func(k string) string { return map[string]string{stallcapEnv: v}[k] }); s != nil {
			t.Fatalf("%q turned the capture on", v)
		}
	}
}

func TestStallcapEnvReading(t *testing.T) {
	env := func(v string) func(string) string { return func(string) string { return v } }
	for in, want := range map[string]int{"": 128, "64": 64, "0": 128, "x": 128, "4096": 128, "256": 256} {
		if got := stallcapFRMB(env(in)); got != want {
			t.Errorf("FR_MB %q = %d, want %d", in, got, want)
		}
	}
	rl := func(m map[string]string) func(string) (string, error) {
		return func(p string) (string, error) {
			if v, ok := m[p]; ok {
				return v, nil
			}
			return "", os.ErrNotExist
		}
	}
	none := env("")
	if d := stallcapDirFrom(none, rl(map[string]string{"/proc/self/fd/1": "/a/00-col/server.log"})); d != "/a/00-col" {
		t.Error(d)
	}
	if d := stallcapDirFrom(none, rl(map[string]string{"/proc/self/fd/1": "pipe:[1]", "/proc/self/fd/2": "/dev/pts/1"})); d != "" {
		t.Error(d)
	}
	if c := stallcapColumn("ph2c-001-epoll-l2-xpc"); c != "ph2c-001-epoll-l2-xpc" {
		t.Error(c)
	}
	if c := stallcapColumn("a b/c"); c != "a_b_c" {
		t.Error(c)
	}
	if c := scColumnFromCell("/x/y/00-ph2c-001-epoll-l2-xpc"); c != "ph2c-001-epoll-l2-xpc" {
		t.Error(c)
	}
}

// TestStallcapFlightRecorderDump: a signal writes a Go execution trace that starts with the trace header, and logs its size.
// With STALLCAP_FIXTURE_TRACE set it also keeps a copy (the reader's trace fixture is made from it).
func TestStallcapFlightRecorderDump(t *testing.T) {
	fr := trace.NewFlightRecorder(trace.FlightRecorderConfig{MinAge: 10 * time.Second, MaxBytes: 4 << 20})
	if err := fr.Start(); err != nil {
		t.Skip("another trace consumer is active:", err)
	}
	defer fr.Stop()
	dir := t.TempDir()
	sig := make(chan os.Signal, 1)
	var log bytes.Buffer
	done := make(chan struct{})
	go func() {
		stallcapDumpLoop(sig, func(w io.Writer) (int64, error) { return fr.WriteTo(w) }, dir, "col", func(f string, a ...any) {
			log.WriteString(strings.TrimSpace(f) + "\n")
		})
		close(done)
	}()
	var keep [][]byte
	for i := 0; i < 200; i++ {
		keep = append(keep, make([]byte, 64<<10))
	}
	runtime.GC()
	runtime.KeepAlive(keep)
	sig <- syscall.SIGUSR1
	close(sig)
	<-done
	b, err := os.ReadFile(filepath.Join(dir, "trace-col-1.trace"))
	if err != nil || len(b) < 100 || !bytes.HasPrefix(b, []byte("go 1.")) {
		t.Fatalf("trace: %v, %d bytes", err, len(b))
	}
	if !strings.Contains(log.String(), "fr-dump n=%d bytes=%d") {
		t.Fatal(log.String())
	}
	if p := os.Getenv("STALLCAP_FIXTURE_TRACE"); p != "" {
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStallcapPerfCommandLines(t *testing.T) {
	over := strings.Join(scRecordArgs(scModeOverwrite, "/c/stallcap-perf"), " ")
	want := "record -a -e cpu-clock -F 299 -g -k CLOCK_MONOTONIC -m 2M --overwrite --tail-synthesize --switch-output=signal --switch-max-files=16 -N -o /c/stallcap-perf/perf.data"
	if over != want {
		t.Errorf("overwrite:\n got %s\nwant %s", over, want)
	}
	roll := strings.Join(scRecordArgs(scModeRolling, "/c/stallcap-perf"), " ")
	if strings.Contains(roll, "--overwrite") || !strings.Contains(roll, "--switch-output=5s --switch-max-files=6 -N") {
		t.Error("rolling:", roll)
	}
	st := scStatArgs(42, "/c/"+scPerfStatName)
	if !slices.Equal(st[:7], []string{"stat", "-I", "100", "-x", ",", "-p", "42"}) || !slices.Contains(st, "sig == 23") || !slices.Contains(st, "signal:signal_deliver") {
		t.Error("stat:", st)
	}
	soft := strings.Join(scStatSoftwareArgs(42, "/c/"+scPerfStatName), " ")
	if strings.Contains(soft, "signal:") || !strings.Contains(soft, "context-switches") {
		t.Error("software-only stat:", soft)
	}
	// every command line carries the marker the teardown looks for
	for _, line := range []string{over, roll, strings.Join(st, " "), soft} {
		if !strings.Contains(line, "stallcap-perf") {
			t.Error("no marker in", line)
		}
	}
	env := scPerfEnv([]string{"HOME=/root", "PATH=/usr/bin", "TMPDIR=/tmp", "PERF_BUILDID_DIR=/root/.debug"}, "/c/stallcap-perf")
	for _, kv := range []string{"HOME=/c/stallcap-perf/home", "PERF_BUILDID_DIR=/c/stallcap-perf/buildid", "TMPDIR=/c/stallcap-perf/tmp", "PATH=/usr/bin"} {
		if !slices.Contains(env, kv) {
			t.Error("env lacks", kv, env)
		}
	}
	if slices.Contains(env, "HOME=/root") || slices.Contains(env, "TMPDIR=/tmp") {
		t.Error("root's home or /tmp is still in", env)
	}
}

func TestStallcapProcParsing(t *testing.T) {
	f := make([]string, 50)
	for i := range f {
		f[i] = "0"
	}
	f[0], f[11], f[12], f[36] = "R", "111", "222", "3"
	task, err := scParseStat("1240 (celeris (loop)) " + strings.Join(f, " "))
	if err != nil || task.Tid != 1240 || task.Comm != "celeris (loop)" || task.State != "R" || task.UTime != 111 || task.STime != 222 || task.CPU != 3 {
		t.Fatalf("%+v %v", task, err)
	}
	got := scStatusFields("Name:\tx\nSigPnd:\t0000000000400000\nShdPnd:\t0000000000000000\nSigBlk:\tfffffffe7ffbfeff\nvoluntary_ctxt_switches:\t5\nnonvoluntary_ctxt_switches:\t7\n")
	if !strings.HasPrefix(got, "sigpnd=23 shdpnd=- sigblk=1,2,3,4,5,6,7,8,10,") || !strings.HasSuffix(got, " vol=5 invol=7") || got != scRedact(got) {
		t.Fatal(got)
	}
	// /proc/<tid>/syscall: the number only; the arguments hold values such as -1, which print as sixteen f
	if n := scSyscallNumber("22 0x4 0x4000 0x400 0xffffffffffffffff 0x0 0x8 0xffffc0 0x4a1b20"); n != "22" {
		t.Fatal(n)
	}
	if scSyscallNumber("running") != "running" || scSyscallNumber("") != "?" {
		t.Fatal("syscall words")
	}
	if !scTracefsMounted("sysfs /sys sysfs rw 0 0\ntracefs /sys/kernel/tracing tracefs rw 0 0\n") ||
		scTracefsMounted("debugfs /sys/kernel/debug debugfs rw 0 0\nsysfs /sys sysfs rw 0 0\n") || scTracefsMounted("") {
		t.Fatal("tracefs detection")
	}
	if n := scNewFiles([]string{"a"}, []string{"a", "b"}); !slices.Equal(n, []string{"b"}) {
		t.Fatal(n)
	}
}
