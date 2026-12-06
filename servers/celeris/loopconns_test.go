package main

import (
	"strings"
	"testing"
	"time"
)

func TestLcWindows(t *testing.T) {
	var w lcWindows
	t0 := time.Unix(1000, 0)
	at := func(s float64) time.Time { return t0.Add(time.Duration(s * float64(time.Second))) }
	// a health probe (1 connection) opens nothing
	if s, win := w.step(at(0), 1); s != 0 || win != 0 {
		t.Fatalf("probe opened a window: %d %d", s, win)
	}
	// 128 connections: window 1 opens at t=1
	if s, win := w.step(at(1), 128); s != 0 || win != 1 {
		t.Fatalf("open: %d %d", s, win)
	}
	var got [][3]float64
	for tt := 1.5; tt < 60; tt += 0.5 {
		if s, win := w.step(at(tt), 128); s != 0 {
			got = append(got, [3]float64{float64(win), float64(s), tt - 1})
		}
	}
	if len(got) != 2 || got[0] != [3]float64{1, 1, 15} || got[1] != [3]float64{1, 2, 40} {
		t.Fatalf("samples %v, want window 1 sample 1 at 15 s and sample 2 at 40 s after the open", got)
	}
	// the cell ends: closes; the next cell is window 2 with its own two samples
	if s, _ := w.step(at(61), 0); s != 0 || w.open {
		t.Fatal("window did not close at 0 connections")
	}
	w.step(at(70), 128)
	n := 0
	for tt := 70.5; tt < 130; tt += 0.5 {
		if s, win := w.step(at(tt), 128); s != 0 {
			n++
			if win != 2 {
				t.Fatalf("second cell sample in window %d", win)
			}
		}
	}
	if n != 2 {
		t.Fatalf("second window: %d samples", n)
	}
}

func TestLcLine(t *testing.T) {
	l := lcLine(2, 1, 15*time.Second, []int{16, 15, 17, 16, 16, 16, 16, 16}, 128, nil)
	if l != "LOOPCONNS window=2 loops=[16 15 17 16 16 16 16 16] sample=1 t=15.0 total=128 active=128" {
		t.Fatal(l)
	}
	if !strings.HasPrefix(lcLine(1, 2, 40*time.Second, nil, 0, errTest{}), "LOOPCONNS window=1 loops=[] sample=2 t=40.0 unavailable=") {
		t.Fatal("unavailable format")
	}
}

type errTest struct{}

func (errTest) Error() string { return "x" }
