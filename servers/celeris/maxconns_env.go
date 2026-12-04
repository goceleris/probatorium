package main

// The bench SUT's opt-in server-wide connection limit (the cost lane of the router, timeout and MaxConns changes).
//
// celeris.Config.MaxConns == 0 (the library default) is no limit. The adapter exposes the field through ONE environment variable
// so a lane can build a column that sets a limit far above the load (per-column Adapter.SUTEnv) without touching any other column:
//
//	PROBATORIUM_CELERIS_MAXCONNS unset, empty or "0" -> Config.MaxConns = 0 (no limit, the library default)
//	PROBATORIUM_CELERIS_MAXCONNS = N (N > 0)         -> Config.MaxConns = N
//	anything else (non-integer, negative)            -> the adapter refuses to start
//
// On a celeris build where the field is accepted and ignored (before the server-wide limit) the setting is harmless. It lives in
// the same drift-guard markers as the GC option (servers/baseline_test.go strips the "gc-option" blocks): the frozen v1.5.11 fork
// carries none of it and every other column leaves the variable unset.

import (
	"fmt"
	"strconv"
	"strings"
)

// maxConnsEnv names the adapter's switch for celeris.Config.MaxConns.
const maxConnsEnv = "PROBATORIUM_CELERIS_MAXCONNS"

// maxConnsFromEnv parses the adapter switch. getenv is os.Getenv in main.
func maxConnsFromEnv(getenv func(string) string) (int, error) {
	raw := strings.TrimSpace(getenv(maxConnsEnv))
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s=%q: not an integer: %w", maxConnsEnv, raw, err)
	}
	if n < 0 {
		return 0, fmt.Errorf("%s=%d: must be 0 (no limit) or a positive limit", maxConnsEnv, n)
	}
	return n, nil
}
