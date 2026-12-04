package main

import "testing"

func TestDisableDeferAcceptFromEnv(t *testing.T) {
	get := func(v string) func(string) string {
		return func(k string) string {
			if k == deferAcceptEnv {
				return v
			}
			return ""
		}
	}
	for _, c := range []struct {
		in   string
		want bool
		bad  bool
	}{{"", false, false}, {" 0 ", false, false}, {"1", true, false}, {" 1 ", true, false}, {"true", false, true}, {"2", false, true}, {"-1", false, true}, {"off", false, true}} {
		got, err := disableDeferAcceptFromEnv(get(c.in))
		if (err != nil) != c.bad || got != c.want {
			t.Errorf("%q: got %v, %v; want %v bad=%v", c.in, got, err, c.want, c.bad)
		}
	}
}
