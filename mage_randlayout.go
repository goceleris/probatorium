//go:build mage

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// randLayoutArgs is the throwaway lane's random-layout hook (branch ab/swrl*,
// not for merge). A server module that holds a randlayout.seed file is linked
// with -randlayout=<seed>, and the same seed is set in main.swpairLayoutSeed so
// that the server can log it. The argument repeats crossCompileGoBinary's
// "-s -w": go build takes the last -ldflags. No file, no argument.
func randLayoutArgs(module string) ([]string, error) {
	b, err := os.ReadFile(filepath.Join(module, "randlayout.seed"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	seed, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil || seed <= 0 {
		return nil, fmt.Errorf("%s/randlayout.seed: %q is not a positive integer", module, b)
	}
	return []string{fmt.Sprintf("-ldflags=-s -w -randlayout=%d -X main.swpairLayoutSeed=%d", seed, seed)}, nil
}
