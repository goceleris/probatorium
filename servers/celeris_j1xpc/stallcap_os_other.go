//go:build !linux

package main

// The capture runs on Linux only. These stubs let the module build and its portable tests run elsewhere.

import (
	"errors"
	"fmt"
	"os"
	"time"
)

var stallcapProcessStart = time.Now()

func stallcapMono() int64 { return int64(time.Since(stallcapProcessStart)) + 1 }

func stallcapMapFile(string, bool) ([]byte, error) {
	return nil, errors.New("stallcap: the shared page needs linux")
}

func stallcapHelper([]string) int {
	fmt.Fprintln(os.Stderr, "stallcap: the helper needs linux")
	return 2
}
