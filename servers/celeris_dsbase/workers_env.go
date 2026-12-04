package main

// The bench SUT's opt-in loop count (celeris#1301, the loop reserve).
//
// celeris.Config.Workers == 0 (the library default) starts GOMAXPROCS - max(1, GOMAXPROCS/8) event loops on a
// Linux host of alike CPUs since #1301 (the "loop reserve"); Config.Workers = runtime.GOMAXPROCS(0) starts one
// loop per P as before. The adapter exposes the choice through ONE environment variable so a lane can build a
// variant column that opts out of the reserve (per-column Adapter.SUTEnv) without touching any other column:
//
//	PROBATORIUM_CELERIS_WORKERS unset, empty or "0" -> Config.Workers = 0 (the library default, reserve applied)
//	PROBATORIUM_CELERIS_WORKERS = "gomaxprocs"      -> Config.Workers = runtime.GOMAXPROCS(0) (no reserve)
//	PROBATORIUM_CELERIS_WORKERS = N (N > 0)         -> Config.Workers = N
//	anything else (non-integer, negative)           -> the adapter refuses to start
//
// It lives in the same drift-guard markers as the GC option (servers/baseline_test.go strips the "gc-option"
// blocks): the frozen v1.5.11 fork carries none of it and every other column leaves the variable unset.

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
)

// workersEnv names the adapter's switch for celeris.Config.Workers.
const workersEnv = "PROBATORIUM_CELERIS_WORKERS"

// gomaxprocs is runtime.GOMAXPROCS(0), a variable so the test does not depend on the machine.
var gomaxprocs = func() int { return runtime.GOMAXPROCS(0) }

// workersFromEnv parses the adapter switch. getenv is os.Getenv in main.
func workersFromEnv(getenv func(string) string) (int, error) {
	raw := strings.ToLower(strings.TrimSpace(getenv(workersEnv)))
	switch raw {
	case "", "0":
		return 0, nil
	case "gomaxprocs":
		return gomaxprocs(), nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s=%q: not an integer or \"gomaxprocs\": %w", workersEnv, raw, err)
	}
	if n < 0 {
		return 0, fmt.Errorf("%s=%d: must be 0 (library default), \"gomaxprocs\" or a positive loop count", workersEnv, n)
	}
	return n, nil
}
