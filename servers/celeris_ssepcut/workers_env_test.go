package main

import "testing"

func TestWorkersFromEnv(t *testing.T) {
	get := func(v string) func(string) string {
		return func(k string) string {
			if k == workersEnv {
				return v
			}
			return ""
		}
	}
	for _, c := range []struct {
		in   string
		want int
		bad  bool
	}{{"", 0, false}, {" 0 ", 0, false}, {"gomaxprocs", 16, false}, {"GOMAXPROCS", 16, false}, {"7", 7, false}, {"-1", 0, true}, {"x", 0, true}, {"1.5", 0, true}} {
		gomaxprocs = func() int { return 16 }
		got, err := workersFromEnv(get(c.in))
		if (err != nil) != c.bad || got != c.want {
			t.Errorf("%q: got %d, %v; want %d bad=%v", c.in, got, err, c.want, c.bad)
		}
	}
}
