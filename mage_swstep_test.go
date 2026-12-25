//go:build mage

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The deploy step's competitor selection finds every module of the column
// table; a module with a randlayout.seed gets the linker flag and no other one
// does. With SWSTEP_OUT set, every module is built for linux/arm64 by the deploy
// step's own function.
func TestSwStepBuild(t *testing.T) {
	b, err := os.ReadFile("swstep_modules.txt")
	if err != nil {
		t.Fatal(err)
	}
	mods := strings.Fields(string(b))
	got, err := selectGoCompetitors(strings.Join(mods, ","))
	want := slices.Clone(mods)
	slices.Sort(want)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("selectGoCompetitors: %v, %v", got, err)
	}
	out := os.Getenv("SWSTEP_OUT")
	for _, m := range mods {
		a, err := randLayoutArgs(filepath.Join("servers", m))
		_, noSeed := os.Stat(filepath.Join("servers", m, "randlayout.seed"))
		if err != nil || (len(a) == 1) != (noSeed == nil) {
			t.Fatalf("%s: %q, %v", m, a, err)
		}
		if out != "" {
			if err := crossCompileGoBinary(filepath.Join("servers", m), ".", filepath.Join(out, m), "arm64", a...); err != nil {
				t.Fatalf("%s: %v", m, err)
			}
		}
	}
}
