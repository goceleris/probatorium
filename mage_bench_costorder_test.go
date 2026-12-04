//go:build mage

package main

import (
	"slices"
	"testing"
)

// COST LANE XM ARM: mage Bench's column list for the 14 columns of the cost lane runs the limit columns first in every engine block.
func TestResolveBenchColumnsCostLimitFirst(t *testing.T) {
	csv := "celeris-adaptive-auto+upg-async,celeris-adaptive-auto+upg-async-v1511-b1,celeris-adaptive-auto+upg-async-zmcfar," +
		"celeris-epoll-h1-async,celeris-epoll-h1-async-v1511-b1,celeris-epoll-h1-async-zmcfar,celeris-epoll-h1-async-zmcnear," +
		"celeris-iouring-h1-async,celeris-iouring-h1-async-v1511-b1,celeris-iouring-h1-async-zmcfar,celeris-iouring-h1-async-zmcnear," +
		"celeris-std-h1,celeris-std-h1-v1511-c1,celeris-std-h1-zmcfar"
	cols, err := resolveBenchColumns(csv)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range cols {
		got = append(got, c.Slug)
	}
	want := []string{
		"celeris-adaptive-auto+upg-async-zmcfar", "celeris-adaptive-auto+upg-async", "celeris-adaptive-auto+upg-async-v1511-b1",
		"celeris-epoll-h1-async-zmcfar", "celeris-epoll-h1-async-zmcnear", "celeris-epoll-h1-async", "celeris-epoll-h1-async-v1511-b1",
		"celeris-iouring-h1-async-zmcfar", "celeris-iouring-h1-async-zmcnear", "celeris-iouring-h1-async", "celeris-iouring-h1-async-v1511-b1",
		"celeris-std-h1-zmcfar", "celeris-std-h1", "celeris-std-h1-v1511-c1",
	}
	if !slices.Equal(got, want) {
		t.Errorf("column order\n got %v\nwant %v", got, want)
	}
}
