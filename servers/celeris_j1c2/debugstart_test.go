package main

import (
	"log/slog"
	"testing"
)

func TestDebugStartLevel(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == debugStartEnv {
				return v
			}
			return ""
		}
	}
	if lv, err := debugStartLevel(env("")); lv != nil || err != nil {
		t.Fatalf("unset: %v %v, want nil nil", lv, err)
	}
	lv, err := debugStartLevel(env("1"))
	if err != nil || lv == nil || lv.Level() != slog.LevelDebug {
		t.Fatalf("1: %v %v, want a Debug level", lv, err)
	}
	if _, err := debugStartLevel(env("true")); err == nil {
		t.Fatal("true: accepted, want refused")
	}
	if l := debugStartLogger(env("")); l != nil {
		t.Fatal("unset: a logger, want nil (the library default)")
	}
}
