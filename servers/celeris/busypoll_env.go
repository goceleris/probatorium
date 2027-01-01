package main

// The bench SUT's opt-in SO_BUSY_POLL switch (celeris#1227, BP direct test; throwaway lane branch, not for merge). Reused on the CTL branch
// ab/ctl-20261231 (throwaway, not for merge): the -bp-a and -vbp-b columns of servers/ctl_columns.go carry it.
//
// celeris.Config.SocketBusyPoll is a default-off library option (#1227): zero leaves SO_BUSY_POLL and
// SO_PREFER_BUSY_POLL untouched on the accepted sockets of the epoll, io_uring and adaptive engines. The adapter
// exposes it through ONE environment variable so a lane can build a column of the SAME binary that turns it on
// (per-column Adapter.SUTEnv, the mechanism of the -wgomaxprocs arm) without a second module:
//
//	PROBATORIUM_CELERIS_BUSY_POLL_US unset, empty or "0" -> Config.SocketBusyPoll = 0 (the library default: off)
//	PROBATORIUM_CELERIS_BUSY_POLL_US = N (N > 0)         -> Config.SocketBusyPoll = N microseconds
//	anything else (non-integer, negative)                -> the adapter refuses to start
//
// It lives in the same drift-guard markers as the GC option (servers/baseline_test.go strips the "gc-option"
// blocks): the frozen v1.5.11 fork carries none of it (v1.5.11 busy-polls with a hardcoded 50 us, no field).

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// busyPollEnv names the adapter's switch for celeris.Config.SocketBusyPoll.
const busyPollEnv = "PROBATORIUM_CELERIS_BUSY_POLL_US"

// busyPollFromEnv parses the adapter switch (microseconds). getenv is os.Getenv in main.
func busyPollFromEnv(getenv func(string) string) (time.Duration, error) {
	raw := strings.TrimSpace(getenv(busyPollEnv))
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s=%q: not an integer: %w", busyPollEnv, raw, err)
	}
	if n < 0 {
		return 0, fmt.Errorf("%s=%d: must be 0 (off) or a positive number of microseconds", busyPollEnv, n)
	}
	return time.Duration(n) * time.Microsecond, nil
}
