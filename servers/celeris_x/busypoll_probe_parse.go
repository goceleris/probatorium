package main

// BP direct test readback, part 1 of 2 (platform independent helpers). IDENTICAL file in servers/celeris and
// servers/celeris_v1511 (throwaway lane branch, not for merge); see busypoll_probe_linux.go for what it is for.

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// bpBindArg returns the value of the -bind flag in args (the forms -bind X, --bind X, -bind=X, --bind=X), or the
// adapter's default when absent.
func bpBindArg(args []string) string {
	bind := "0.0.0.0:8080"
	for i := 0; i < len(args); i++ {
		a := args[i]
		for _, p := range []string{"--bind", "-bind"} {
			switch {
			case a == p && i+1 < len(args):
				bind = args[i+1]
			case strings.HasPrefix(a, p+"="):
				bind = a[len(p)+1:]
			}
		}
	}
	return bind
}

// bpNetstatCounter reads one counter of one group ("TcpExt") out of the text of /proc/net/netstat (a name line and a
// value line per group). ok is false when the group or the name is absent.
func bpNetstatCounter(text, group, name string) (v uint64, ok bool) {
	lines := strings.Split(text, "\n")
	for i := 0; i+1 < len(lines); i++ {
		if !strings.HasPrefix(lines[i], group+":") || !strings.HasPrefix(lines[i+1], group+":") {
			continue
		}
		names, vals := strings.Fields(lines[i]), strings.Fields(lines[i+1])
		for j := 1; j < len(names) && j < len(vals); j++ {
			if names[j] == name {
				n, err := strconv.ParseUint(vals[j], 10, 64)
				return n, err == nil
			}
		}
	}
	return 0, false
}

// bpReadTrim returns the trimmed text of a small file, or "ERR(<error>)".
func bpReadTrim(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "ERR(" + err.Error() + ")"
	}
	return strings.TrimSpace(string(b))
}

// bpDriverTuneFromEnv parses the HD treatment switch PROBATORIUM_CELERIS_DRIVER_BUSY_POLL_US (microseconds): unset, empty or "0" is off (0); N > 0 is
// N; anything else is an error (the adapter refuses to start). The probe reads it in every column; only the HD column sets it.
func bpDriverTuneFromEnv(getenv func(string) string) (int, error) {
	raw := strings.TrimSpace(getenv("PROBATORIUM_CELERIS_DRIVER_BUSY_POLL_US"))
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("PROBATORIUM_CELERIS_DRIVER_BUSY_POLL_US=%q: not an integer: %w", raw, err)
	}
	if n < 0 {
		return 0, fmt.Errorf("PROBATORIUM_CELERIS_DRIVER_BUSY_POLL_US=%d: must be 0 (off) or a positive number of microseconds", n)
	}
	return n, nil
}
