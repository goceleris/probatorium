package main

import (
	"testing"
	"time"
)

func TestBusyPollFromEnv(t *testing.T) {
	get := func(v string) func(string) string {
		return func(k string) string {
			if k == busyPollEnv {
				return v
			}
			return ""
		}
	}
	for _, c := range []struct {
		in   string
		want time.Duration
		bad  bool
	}{{"", 0, false}, {" 0 ", 0, false}, {"50", 50 * time.Microsecond, false}, {" 37 ", 37 * time.Microsecond, false},
		{"-1", 0, true}, {"x", 0, true}, {"1.5", 0, true}, {"50us", 0, true}} {
		got, err := busyPollFromEnv(get(c.in))
		if (err != nil) != c.bad || got != c.want {
			t.Errorf("%q: got %v, %v; want %v bad=%v", c.in, got, err, c.want, c.bad)
		}
	}
}
