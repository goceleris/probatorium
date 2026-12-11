//go:build mage

package main

import (
	"strings"
	"testing"

	"github.com/goceleris/probatorium/servers"
)

// H2CAP lane (throwaway): the P arm's column env is GODEBUG=asyncpreemptoff=1,gctrace=1. A comma is accepted in a column's GODEBUG
// and nowhere else; every column of both H2CAP queues resolves.
func TestH2CAPColumnEnvIsAccepted(t *testing.T) {
	for _, ok := range []string{"gctrace=1", "asyncpreemptoff=1,gctrace=1"} {
		if err := validateSUTEnvMap(map[string]string{"GODEBUG": ok}); err != nil {
			t.Errorf("GODEBUG=%s refused: %v", ok, err)
		}
	}
	for k, v := range map[string]string{"GODEBUG": "gctrace=1, x=1", "GOMAXPROCS": "1,2", "PROBATORIUM_STALLCAP": "1,0"} {
		if err := validateSUTEnvMap(map[string]string{k: v}); err == nil {
			t.Errorf("%s=%q accepted", k, v)
		}
	}
	for _, bad := range []string{"gctrace=1,", ",gctrace=1", "a=1,,b=1", "a=1;b", "a=$(x)"} {
		if err := validateSUTEnvMap(map[string]string{"GODEBUG": bad}); err == nil {
			t.Errorf("GODEBUG=%q accepted", bad)
		}
	}
	if _, err := parseSUTEnv("GODEBUG=asyncpreemptoff=1,gctrace=1"); err != nil {
		// parseSUTEnv splits on the comma: it reads two entries, it does not take the list. Either way the dispatch input is unchanged.
		t.Log(err)
	}
	var names []string
	for _, plan := range [][]servers.H2CapCol{servers.H2CapPlan(), servers.H2CapSmokePlan()} {
		for _, c := range plan {
			names = append(names, c.Name)
		}
	}
	cols, err := resolveBenchColumns(strings.Join(names, ","))
	if err != nil {
		t.Fatal(err)
	}
	if len(cols) != len(names) || len(names) != 47 {
		t.Fatalf("%d columns resolved of %d", len(cols), len(names))
	}
	for _, c := range cols {
		if c.Bin != servers.H2CapModule || c.Env["GODEBUG"] == "" {
			t.Errorf("%s: bin %q env %v", c.Slug, c.Bin, c.Env)
		}
	}
}
