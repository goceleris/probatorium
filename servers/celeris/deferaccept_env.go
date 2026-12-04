package main

// The bench SUT's opt-in TCP_DEFER_ACCEPT switch (CHURN lane, 4 Dec 2026; throwaway lane branch, not for merge).
//
// celeris.Config.DisableDeferAccept (celeris main, absent from v1.5.11, which sets TCP_DEFER_ACCEPT on its epoll and io_uring listen sockets without a switch) turns the option off on
// the epoll and io_uring engines' listen sockets; the library default is false (the option stays on). The adapter exposes it through ONE environment variable so a lane can build a
// column of the SAME binary that turns it off (per-column Adapter.SUTEnv) without touching any other column:
//
//	PROBATORIUM_CELERIS_DISABLE_DEFER_ACCEPT unset, empty or "0" -> Config.DisableDeferAccept = false (the library default: TCP_DEFER_ACCEPT on)
//	PROBATORIUM_CELERIS_DISABLE_DEFER_ACCEPT = "1"               -> Config.DisableDeferAccept = true
//	anything else                                                -> the adapter refuses to start
//
// It lives in the same drift-guard markers as the GC option (servers/baseline_test.go strips the "gc-option" blocks): the frozen v1.5.11 fork carries none of it.

import (
	"fmt"
	"strings"
)

// deferAcceptEnv names the adapter's switch for celeris.Config.DisableDeferAccept.
const deferAcceptEnv = "PROBATORIUM_CELERIS_DISABLE_DEFER_ACCEPT"

// disableDeferAcceptFromEnv parses the adapter switch. getenv is os.Getenv in main.
func disableDeferAcceptFromEnv(getenv func(string) string) (bool, error) {
	switch raw := strings.TrimSpace(getenv(deferAcceptEnv)); raw {
	case "", "0":
		return false, nil
	case "1":
		return true, nil
	default:
		return false, fmt.Errorf("%s=%q: must be unset, \"0\" (TCP_DEFER_ACCEPT stays on) or \"1\" (off)", deferAcceptEnv, raw)
	}
}
