package scenarios

import (
	"reflect"
	"testing"

	"github.com/goceleris/probatorium/servers"
)

// TestMixedRowsRegistered: the two YMIX rows exist, carry the reference rows' workloads byte for byte (primary = ws-echo,
// companion = get-simple / driver-pg-read), are heavy, and are in MixedScenarioNames; rows without a companion report none.
func TestMixedRowsRegistered(t *testing.T) {
	const target = "http://127.0.0.1:8080"
	for name, comp := range map[string]string{MixWSGetSimple: "get-simple", MixWSPGRead: "driver-pg-read"} {
		s := findScenario(t, name)
		if s.Category() != CategoryWS {
			t.Errorf("%s: category %q, want ws", name, s.Category())
		}
		if got, want := s.Workload(target), findScenario(t, "ws-echo").Workload(target); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: primary workload %+v, want ws-echo's %+v", name, got, want)
		}
		cn, cfg, ok := CompanionWorkload(s, target)
		if !ok || cn != comp {
			t.Fatalf("%s: companion %q %v, want %q", name, cn, ok, comp)
		}
		if want := findScenario(t, comp).Workload(target); !reflect.DeepEqual(cfg, want) {
			t.Errorf("%s: companion workload %+v, want %s's %+v", name, cfg, comp, want)
		}
		if cfg.Connections != 128 {
			t.Errorf("%s: companion Connections %d, want 128", name, cfg.Connections)
		}
		cs, _ := CompanionOf(s)
		if cs.Category() != findScenario(t, comp).Category() {
			t.Errorf("%s: companion category %q", name, cs.Category())
		}
		if ClientLoadOf(name) != LoadHeavy {
			t.Errorf("%s: not heavy", name)
		}
		found := false
		for _, n := range MixedScenarioNames {
			found = found || n == name
		}
		if !found {
			t.Errorf("%s missing from MixedScenarioNames", name)
		}
	}
	for _, n := range []string{"ws-echo", "get-simple", "driver-pg-read"} {
		if _, _, ok := CompanionWorkload(findScenario(t, n), target); ok {
			t.Errorf("%s has a companion", n)
		}
	}
}

// TestMixedRowsApplicable: a mixed row runs only where BOTH halves do (the pg row needs WS and Drivers and HTTP1).
func TestMixedRowsApplicable(t *testing.T) {
	all := servers.FeatureSet{HTTP1: true, WS: true, Drivers: true}
	for _, c := range []struct {
		name string
		fs   servers.FeatureSet
		want bool
	}{
		{MixWSGetSimple, all, true},
		{MixWSPGRead, all, true},
		{MixWSGetSimple, servers.FeatureSet{HTTP1: true, WS: true}, true},
		{MixWSPGRead, servers.FeatureSet{HTTP1: true, WS: true}, false},
		{MixWSPGRead, servers.FeatureSet{HTTP1: true, Drivers: true}, false},
		{MixWSGetSimple, servers.FeatureSet{HTTP1: true, Drivers: true}, false},
		{MixWSGetSimple, servers.FeatureSet{WS: true, Drivers: true}, false},
	} {
		if got := findScenario(t, c.name).Applicable(c.fs); got != c.want {
			t.Errorf("%s Applicable(%+v) = %v, want %v", c.name, c.fs, got, c.want)
		}
	}
}
