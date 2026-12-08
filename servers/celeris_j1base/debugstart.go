package main

// Job 1 gate lane (throwaway branch ab/job1gate-*, not for merge). Identical in servers/celeris_j1x, celeris_j1base, celeris_j1base2 and
// celeris_j1c2.
//
// PROBATORIUM_CELERIS_DEBUG_START=1 gives celeris a Config.Logger at Debug level for the first debugStartFor of the process, so the plan
// lines celeris logs while it starts (loops, pins, and whether a capacity-weighting program is attached: capweight.Register logs at Debug
// only on a host whose CPUs export no capacity, most x86 hosts) reach server.log. After debugStartFor the level is Info for the rest of
// the column. Unset (every other column): nil, so Config.Logger stays the library default and the process is exactly as before.
// Any other value refuses to start.

import (
	"fmt"
	"log"
	"log/slog"
	"os"
	"strings"
	"time"
)

const (
	debugStartEnv = "PROBATORIUM_CELERIS_DEBUG_START"
	debugStartFor = 5 * time.Second
)

// debugStartLevel parses the switch: nil when unset, a LevelVar at Debug when "1".
func debugStartLevel(getenv func(string) string) (*slog.LevelVar, error) {
	switch v := strings.TrimSpace(getenv(debugStartEnv)); v {
	case "":
		return nil, nil
	case "1":
		lv := new(slog.LevelVar)
		lv.Set(slog.LevelDebug)
		return lv, nil
	default:
		return nil, fmt.Errorf("%s=%q: only 1 or unset", debugStartEnv, v)
	}
}

// debugStartLogger is the Config.Logger of main: nil unless the switch is on.
func debugStartLogger(getenv func(string) string) *slog.Logger {
	lv, err := debugStartLevel(getenv)
	if err != nil {
		log.Fatalf("celeris: %v", err)
	}
	if lv == nil {
		return nil
	}
	log.Printf("celeris: %s=1: Config.Logger at Debug for %s, then Info", debugStartEnv, debugStartFor)
	time.AfterFunc(debugStartFor, func() {
		lv.Set(slog.LevelInfo)
		log.Printf("celeris: %s: Config.Logger at Info from now", debugStartEnv)
	})
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: lv}))
}
