package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"runtime/pprof"
)

// CPU profile arm of the streaming-cost step run (throwaway branch ab/swstep-*,
// not for merge). Only the servers/celeris_swprof* modules hold this file; the
// judged binaries do not. The profile runs from the start of the process to the
// stop signal and is written to stderr (the column's server.log) as base64.
var swprofBuf bytes.Buffer

func init() {
	if err := pprof.StartCPUProfile(&swprofBuf); err != nil {
		fmt.Fprintf(os.Stderr, "swprof: start: %v\n", err)
		return
	}
	fmt.Fprintln(os.Stderr, "swprof: cpu profile started")
}

func swprofStop() {
	pprof.StopCPUProfile()
	b := swprofBuf.Bytes()
	s := base64.StdEncoding.EncodeToString(b)
	fmt.Fprintf(os.Stderr, "swprof: BEGIN bytes=%d sha256=%x\n", len(b), sha256.Sum256(b))
	for len(s) > 0 {
		n := min(len(s), 120)
		fmt.Fprintf(os.Stderr, "swprof:%s\n", s[:n])
		s = s[n:]
	}
	fmt.Fprintln(os.Stderr, "swprof: END")
}
