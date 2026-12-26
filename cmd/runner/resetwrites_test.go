package main

import (
	"context"
	"errors"
	"testing"

	"github.com/goceleris/probatorium/scenarios"
	"github.com/goceleris/probatorium/services"
)

type fakeResetter struct {
	calls int
	err   error
}

func (f *fakeResetter) ResetWrites(context.Context) error {
	f.calls++
	return f.err
}

// Every cell that writes bench_writes starts from an empty table, repeats
// included; no other cell touches it (probatorium#589).
func TestResetWritesBeforeOnlyTheWriteScenario(t *testing.T) {
	f := &fakeResetter{}
	for _, sc := range []string{"get-json", scenarios.DriverPG, scenarios.DriverPGUpdateTx, scenarios.DriverPGReadRange} {
		if err := resetWritesBefore(context.Background(), f, sc); err != nil {
			t.Fatalf("%s: %v", sc, err)
		}
	}
	if f.calls != 0 {
		t.Fatalf("a scenario that does not write bench_writes reset it %d time(s)", f.calls)
	}
	for run := 1; run <= 3; run++ {
		if err := resetWritesBefore(context.Background(), f, scenarios.DriverPGWrite); err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		if f.calls != run {
			t.Fatalf("run %d of driver-pg-write: %d resets, want %d", run, f.calls, run)
		}
	}
}

func TestResetWritesBeforeReportsAFailure(t *testing.T) {
	want := errors.New("boom")
	if err := resetWritesBefore(context.Background(), &fakeResetter{err: want}, scenarios.DriverPGWrite); !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

// On the cluster the runner starts no services and holds a nil *Handles.
func TestResetWritesBeforeWithoutLocalServices(t *testing.T) {
	var handles *services.Handles
	if err := resetWritesBefore(context.Background(), handles, scenarios.DriverPGWrite); err != nil {
		t.Fatalf("nil handles: %v", err)
	}
}
