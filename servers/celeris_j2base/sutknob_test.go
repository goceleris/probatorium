package main

import (
	"strings"
	"testing"
)

func TestParseCPUList(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"0-1+6-11", "0-1,6-11"},
		{"0-1.6-11", "0-1,6-11"},
		{"0,1,6,7,8,9,10,11", "0-1,6-11"},
		{" 3 ", "3"},
		{"2-5", "2-5"},
	} {
		set, err := parseCPUList(tc.in)
		if err != nil {
			t.Fatalf("%q: %v", tc.in, err)
		}
		if got := formatCPUs(set); got != tc.want {
			t.Fatalf("%q: got %s want %s", tc.in, got, tc.want)
		}
	}
	if set, err := parseCPUList(""); err != nil || set != nil {
		t.Fatalf("empty: %v %v", set, err)
	}
	for _, bad := range []string{"x", "3-1", "1-", "-1", "+", "1024", "0-2000"} {
		if _, err := parseCPUList(bad); err == nil {
			t.Fatalf("%q: no error", bad)
		}
	}
}

func TestSUTKnobConfigNeedsGOMAXPROCS(t *testing.T) {
	env := map[string]string{sutCPUsEnv: "0-1+6-11"}
	get := func(k string) string { return env[k] }
	if _, err := sutKnobConfig(get); err == nil || !strings.Contains(err.Error(), "GOMAXPROCS") {
		t.Fatalf("mask without GOMAXPROCS: err %v", err)
	}
	env["GOMAXPROCS"] = "12"
	set, err := sutKnobConfig(get)
	if err != nil || formatCPUs(set) != "0-1,6-11" {
		t.Fatalf("mask with GOMAXPROCS: %v %v", set, err)
	}
	env = map[string]string{}
	if set, err := sutKnobConfig(get); err != nil || set != nil {
		t.Fatalf("unset: %v %v", set, err)
	}
}
