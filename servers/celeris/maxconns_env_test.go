package main

import "testing"

func TestMaxConnsFromEnv(t *testing.T) {
	get := func(v string) func(string) string {
		return func(k string) string {
			if k == maxConnsEnv {
				return v
			}
			return ""
		}
	}
	for _, c := range []struct {
		in   string
		want int
		bad  bool
	}{{"", 0, false}, {" ", 0, false}, {"0", 0, false}, {" 1048576 ", 1048576, false}, {"7", 7, false}, {"-1", 0, true}, {"x", 0, true}, {"1.5", 0, true}} {
		got, err := maxConnsFromEnv(get(c.in))
		if (err != nil) != c.bad || got != c.want {
			t.Errorf("%q: got %d, %v; want %d bad=%v", c.in, got, err, c.want, c.bad)
		}
	}
}
