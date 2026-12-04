package servers

import (
	"slices"
	"testing"
)

func TestSFColumns(t *testing.T) {
	var want []string
	for _, s := range SFSlots {
		n := SFName(s)
		want = append(want, n)
		c, ok := Registry[n]
		if !ok {
			t.Fatalf("column %s not registered", n)
		}
		gb, _ := c.Bin.(GoBinary)
		wantMod := s.Module
		if wantMod == "" {
			wantMod = BaselineModule
		}
		if gb.ModuleDir != wantMod {
			t.Errorf("%s: module %q, want %q", n, gb.ModuleDir, wantMod)
		}
		if c.SUTEnv[SFColumnEnv] != n {
			t.Errorf("%s: %s=%q", n, SFColumnEnv, c.SUTEnv[SFColumnEnv])
		}
		if got := c.SUTEnv[SFBusyPollEnv]; got != s.BusyUS {
			t.Errorf("%s: %s=%q, want %q", n, SFBusyPollEnv, got, s.BusyUS)
		}
		if (s.Module == "") != (c.Framework == "celeris-baseline") {
			t.Errorf("%s: framework %q", n, c.Framework)
		}
	}
	// the run order is the sorted order: v1.5.11, main, idle, loop12, bp50, main2
	var got []string
	for _, n := range Names() {
		if slices.Contains(want, n) {
			got = append(got, n)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("sorted order %v, want %v", got, want)
	}
	// main and main2 are the same module and the same env except the column name; bp50 is the main module with the busy-poll variable only
	m, m2, bp := Registry[SFName(SFSlots[1])], Registry[SFName(SFSlots[5])], Registry[SFName(SFSlots[4])]
	if !slices.Equal([]string{m.Bin.(GoBinary).ModuleDir}, []string{m2.Bin.(GoBinary).ModuleDir}) || m.Bin.(GoBinary).ModuleDir != bp.Bin.(GoBinary).ModuleDir {
		t.Error("main, main2 and bp50 must be the same module")
	}
}
