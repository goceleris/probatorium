package servers

import "fmt"

// TRACE COLUMNS (throwaway lane branch ab/trace-X-771ab508-*, not for merge; evidence CUT/WS-ECHO-TRACE-*.md).
//
// One column per engine that carries the scheduler trace of the measured window of ws-echo: celeris-<E>-ztr1-tp, the SAME binary and handler as celeris-<E> (X = 771ab508 in
// servers/celeris, the only difference from the plain column is the column env below), with PROBATORIUM_CELERIS_TRACE=1: servers/celeris/cpuprofile.go starts runtime/trace when the
// measured window opens (10 s after the first ws upgrade) and stops it after PROBATORIUM_CELERIS_TRACE_MS (500 ms), and writes the trace to the server log as one
// TRACE-BEGIN .. TRACE-END block after the window closed. No CPU profile and no window counters on these columns (nothing else perturbs the trace).
// The trace columns are NOT a measurement of messages per second: tracing costs throughput. They show where a message waits.
const (
	TraceEnv       = "PROBATORIUM_CELERIS_TRACE"
	TraceMSEnv     = "PROBATORIUM_CELERIS_TRACE_MS"
	TraceColumnEnv = "PROBATORIUM_CELERIS_PROBE_COLUMN"
)

// TraceEngines are the engines that get a trace column (the loop engine pair under study, the io_uring one, and std as the reference).
var TraceEngines = []string{"epoll-h1-async", "iouring-h1-async", "std-h1"}

// TraceName is the trace column name of an engine.
func TraceName(engine string) string { return fmt.Sprintf("celeris-%s-ztr1-tp", engine) }

func init() {
	for _, e := range TraceEngines {
		n := "celeris-" + e
		a, ok := Registry[n]
		if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
			panic("trace arms: " + n + " is not a registered main celeris engine column")
		}
		c := a
		c.Name = TraceName(e)
		c.SUTEnv = map[string]string{TraceEnv: "1", TraceMSEnv: "500", TraceColumnEnv: c.Name}
		if _, dup := Registry[c.Name]; dup {
			panic("trace arms: duplicate column " + c.Name)
		}
		Registry[c.Name] = c
	}
}
