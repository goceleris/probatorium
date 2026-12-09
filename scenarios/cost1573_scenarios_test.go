package scenarios

import (
	"bytes"
	"testing"
)

// post-4k-512c is post-4k with 512 connections and nothing else different.
func TestPost4K512cIsPost4KAt512(t *testing.T) {
	a, b := findScenario(t, "post-4k").(*StaticScenario), findScenario(t, "post-4k-512c").(*StaticScenario)
	if b.Method != a.Method || b.Path != a.Path || !bytes.Equal(a.Body, b.Body) || b.DisableKeepAlive || b.HTTP2 {
		t.Fatalf("post-4k-512c differs from post-4k beyond the connection count: %+v vs %+v", b, a)
	}
	if b.Connections != 512 || a.Connections != 128 {
		t.Fatalf("connections: post-4k %d, post-4k-512c %d", a.Connections, b.Connections)
	}
	if b.Category() != CategoryStatic {
		t.Fatalf("category %q", b.Category())
	}
}
