package main

import (
	"errors"
	"slices"
	"testing"
)

func sepEnv(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestSepPlanConfig(t *testing.T) {
	if set, err := sepPlanConfig(sepEnv(nil)); set != nil || err != nil {
		t.Fatalf("unset: %v %v", set, err)
	}
	good := map[string]string{sepPlanEnv: "0-5+10-11", workersEnv: "8", "GOMAXPROCS": "12"}
	set, err := sepPlanConfig(sepEnv(good))
	if err != nil || formatCPUs(set) != "0-5,10-11" || len(set) != 8 {
		t.Fatalf("good: %v %v", formatCPUs(set), err)
	}
	with := func(k, v string) map[string]string {
		m := map[string]string{}
		for kk, vv := range good {
			m[kk] = vv
		}
		m[k] = v
		return m
	}
	for name, env := range map[string]map[string]string{
		"workers unset":       with(workersEnv, ""),
		"workers 12":          with(workersEnv, "12"),
		"workers not a count": with(workersEnv, "eight"),
		"no GOMAXPROCS":       with("GOMAXPROCS", ""),
		"process mask too":    with(sutCPUsEnv, "0-5+10-11"),
		"bad list":            with(sepPlanEnv, "0-x"),
	} {
		if set, err := sepPlanConfig(sepEnv(env)); err == nil {
			t.Fatalf("%s: accepted %v", name, set)
		}
	}
}

// TestSepPlanApplyOrder: the lock comes before the mask, and a mask the kernel did not take is an error.
func TestSepPlanApplyOrder(t *testing.T) {
	set := map[int]bool{0: true, 1: true, 2: true}
	var calls []string
	tid, err := sepPlanApply(set, func() { calls = append(calls, "lock") }, func(s map[int]bool) (int, map[int]bool, error) {
		calls = append(calls, "narrow "+formatCPUs(s))
		return 7, s, nil
	})
	if err != nil || tid != 7 || !slices.Equal(calls, []string{"lock", "narrow 0-2"}) {
		t.Fatalf("%d %v %v", tid, err, calls)
	}
	if _, err := sepPlanApply(set, func() {}, func(map[int]bool) (int, map[int]bool, error) { return 7, map[int]bool{0: true}, nil }); err == nil {
		t.Fatal("a different mask read back was accepted")
	}
	boom := errors.New("boom")
	if _, err := sepPlanApply(set, func() {}, func(map[int]bool) (int, map[int]bool, error) { return 7, nil, boom }); !errors.Is(err, boom) {
		t.Fatalf("error lost: %v", err)
	}
}
