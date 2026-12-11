package main

// The SUT side of the capture: the shared page, the connection counts, and the Go flight recorder that SIGUSR1 writes out.

import (
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"runtime/trace"
	"strconv"
	"syscall"
	"time"

	"github.com/goceleris/celeris"
)

// stallcapAnchor exists to have a text address that both processes can compare.
//
//go:noinline
func stallcapAnchor() {}

func stallcapAnchorPC() uint64 { return uint64(reflect.ValueOf(stallcapAnchor).Pointer()) }

// stallcapDirFrom resolves the cell folder: the override, else the folder of the server.log that stdout or stderr points at.
func stallcapDirFrom(getenv func(string) string, readlink func(string) (string, error)) string {
	if d := getenv(stallcapDirEnv); d != "" {
		return d
	}
	for _, fd := range []string{"/proc/self/fd/1", "/proc/self/fd/2"} {
		p, err := readlink(fd)
		if err == nil && filepath.Base(p) == "server.log" && filepath.IsAbs(p) {
			return filepath.Dir(p)
		}
	}
	return ""
}

func stallcapFRMB(getenv func(string) string) int {
	n, err := strconv.Atoi(getenv(stallcapFRMBEnv))
	if err != nil || n < 1 || n > 1024 {
		return stallcapFRDefaultMB
	}
	return n
}

// startStallcapSUT is called by main before the routes are registered. It returns nil (capture off) unless PROBATORIUM_STALLCAP=1.
// A failure to set up logs a STALLCAP line and leaves the server running without the capture.
func startStallcapSUT(srv *celeris.Server, getenv func(string) string) *stallcapSUT {
	if getenv(stallcapEnv) != "1" {
		return nil
	}
	dir := stallcapDirFrom(getenv, os.Readlink)
	if dir == "" {
		log.Printf("STALLCAP at=start role=sut error=%q", "no cell folder: stdout and stderr are not a server.log")
		return nil
	}
	path := filepath.Join(dir, stallcapPageName)
	mem, err := stallcapMapFile(path, true)
	if err != nil {
		log.Printf("STALLCAP at=start role=sut error=%q", err.Error())
		return nil
	}
	page, err := newStallcapPage(mem)
	if err != nil {
		log.Printf("STALLCAP at=start role=sut error=%q", err.Error())
		return nil
	}
	mono, now := stallcapMono(), time.Now()
	page.store(scOffPid, uint64(os.Getpid()))
	page.store(scOffStartMono, uint64(mono))
	page.store(scOffStartUnix, uint64(now.UnixNano()))
	page.store(scOffAnchor, stallcapAnchorPC())
	page.store(scOffEpoch, 1)
	page.store(scOffSeen, 0)

	col := stallcapColumn(getenv(stallcapColumnEnv))
	mb := stallcapFRMB(getenv)
	fr := trace.NewFlightRecorder(trace.FlightRecorderConfig{MinAge: 10 * time.Second, MaxBytes: uint64(mb) << 20})
	frState := "on"
	sig := make(chan os.Signal, 4)
	// Notify before anything can signal: the default action of SIGUSR1 would end the process.
	signal.Notify(sig, syscall.SIGUSR1)
	if err := fr.Start(); err != nil {
		frState = "failed: " + err.Error()
	} else {
		page.store(scOffFRState, 1)
	}
	go stallcapDumpLoop(sig, fr.WriteTo, dir, col, log.Printf)
	// The magic goes last: the helper reads the page only once it is there.
	page.store(scOffMagic, stallcapMagic)
	log.Printf("STALLCAP at=start role=sut page=%s fr=%q fr_mb=%d fr_min_age_s=10 pid=%d mono_ns=%d unix_ns=%d utc=%s anchor=0x%x",
		path, frState, mb, os.Getpid(), mono, now.UnixNano(), stallcapUTC(now), stallcapAnchorPC())

	go func() {
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		for range t.C {
			if info := srv.EngineInfo(); info != nil {
				page.setMetrics(info.Metrics.ActiveConnections, info.Metrics.RequestCount, stallcapMono())
			}
		}
	}()
	return newStallcapSUT(page)
}

// stallcapDumpLoop writes the flight recorder's window to trace-<column>-<n>.trace on each signal.
func stallcapDumpLoop(sig <-chan os.Signal, writeTo func(io.Writer) (int64, error), dir, col string, logf func(string, ...any)) {
	n := 0
	for range sig {
		n++
		name := "trace-" + col + "-" + strconv.Itoa(n) + ".trace"
		begin, mono := time.Now(), stallcapMono()
		var bytes int64
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err == nil {
			bytes, err = writeTo(f)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
		}
		e := ""
		if err != nil {
			e = err.Error()
		}
		logf("STALLCAP fr-dump n=%d bytes=%d file=%s mono_ns=%d utc=%s took_ms=%d error=%q",
			n, bytes, name, mono, stallcapUTC(begin), time.Since(begin).Milliseconds(), e)
	}
}

func stallcapUTC(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000000Z") }
