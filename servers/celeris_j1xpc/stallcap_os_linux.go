//go:build linux

package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// stallcapMono is CLOCK_MONOTONIC in ns: the clock of perf record -k CLOCK_MONOTONIC and of the Go execution trace.
func stallcapMono() int64 {
	var ts syscall.Timespec
	_, _, e := syscall.RawSyscall(syscall.SYS_CLOCK_GETTIME, 1 /* CLOCK_MONOTONIC */, uintptr(unsafe.Pointer(&ts)), 0)
	if e != 0 {
		return 0
	}
	return ts.Nano()
}

// stallcapMapFile maps the page file MAP_SHARED; create makes (or truncates) it 0644 at one page.
func stallcapMapFile(path string, create bool) ([]byte, error) {
	flag := os.O_RDWR
	if create {
		flag |= os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(path, flag, 0o644)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if create {
		if err := f.Truncate(stallcapPageSize); err != nil {
			return nil, err
		}
	} else if st, err := f.Stat(); err != nil || st.Size() < stallcapPageSize {
		return nil, fmt.Errorf("stallcap: %s is not a page file yet", path)
	}
	return syscall.Mmap(int(f.Fd()), 0, stallcapPageSize, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
}
