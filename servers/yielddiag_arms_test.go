package servers

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"testing"
)

func TestYieldDiagColumnsRegistered(t *testing.T) {
	if len(YieldDiagConfigs) != 5 || YieldDiagSlots != 6 {
		t.Fatalf("lane shape: %d configs, %d slots, want 5 and 6", len(YieldDiagConfigs), YieldDiagSlots)
	}
	for _, e := range YieldDiagEngines {
		base := Registry["celeris-"+e]
		var all []string
		for _, c := range YieldDiagConfigs {
			var names []string
			for slot := 1; slot <= YieldDiagSlots; slot++ {
				n := YieldDiagName(e, c, slot)
				names = append(names, n)
				col, ok := Registry[n]
				if !ok {
					t.Fatalf("column %s not registered", n)
				}
				if col.Framework != base.Framework || col.Engine != base.Engine || col.Category != base.Category || col.Baseline {
					t.Errorf("%s differs from its base column", n)
				}
				wantYield := "0"
				if slot%2 == 0 {
					wantYield = "1"
				}
				want := map[string]string{YieldDiagColumnEnv: n, YieldDiagYieldEnv: wantYield, "GOMAXPROCS": strconv.Itoa(c.GOMAXPROCS)}
				if c.Burn > 0 {
					want[YieldDiagBurnEnv] = strconv.Itoa(c.Burn)
				}
				if len(col.SUTEnv) != len(want) {
					t.Errorf("%s: env %v, want exactly %v", n, col.SUTEnv, want)
				}
				for k, v := range want {
					if col.SUTEnv[k] != v {
						t.Errorf("%s: %s=%q, want %q", n, k, col.SUTEnv[k], v)
					}
				}
				if err := checkSUTEnvCharset(col.SUTEnv); err != nil {
					t.Errorf("%s: env not valid for the harness: %v", n, err)
				}
			}
			// within a config the sorted order is the slot order: off, on, off, on, off, on
			var got []string
			for _, n := range Names() {
				if slices.Contains(names, n) {
					got = append(got, n)
				}
			}
			if !slices.Equal(got, names) {
				t.Errorf("%s config %s: sorted order %v, want slot order %v", e, c.Letter, got, names)
			}
			all = append(all, names...)
		}
		// and the whole engine block is contiguous in sorted order: config a, b, c, d, e, no other column between its first and last
		var seen []string
		for _, n := range Names() {
			if slices.Contains(all, n) {
				seen = append(seen, n)
			}
		}
		first, last := slices.Index(Names(), all[0]), slices.Index(Names(), all[len(all)-1])
		if !slices.Equal(seen, all) || last-first+1 != len(all) {
			t.Errorf("%s: the 30 columns are not one contiguous sorted block (first %d, last %d)", e, first, last)
		}
	}
	// the control carries no burn variable; the burn configs carry 8 and 16
	for _, e := range YieldDiagEngines {
		for _, c := range YieldDiagConfigs {
			_, has := Registry[YieldDiagName(e, c, 1)].SUTEnv[YieldDiagBurnEnv]
			if has != (c.Burn > 0) {
				t.Errorf("%s config %s: burn variable present=%v, want %v", e, c.Letter, has, c.Burn > 0)
			}
		}
	}
}

// checkSUTEnvCharset repeats the harness rules of mage_bench_window.go (validateSUTEnvMap), which the servers package cannot import: key and value charsets, no forbidden key.
func checkSUTEnvCharset(env map[string]string) error {
	key, val := regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`), regexp.MustCompile(`^[A-Za-z0-9_./:@+=-]*$`)
	for k, v := range env {
		if !key.MatchString(k) || !val.MatchString(v) {
			return fmt.Errorf("%s=%q outside the BENCH_SUT_ENV charset", k, v)
		}
		if slices.Contains([]string{"PATH", "LD_PRELOAD", "LD_LIBRARY_PATH", "LD_AUDIT", "HOME", "PROBATORIUM_DEBUG_ADDR"}, k) {
			return fmt.Errorf("%s is a forbidden key", k)
		}
	}
	return nil
}
