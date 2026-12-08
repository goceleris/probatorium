package servers

// YGP COLUMNS (8 Dec 2026, the lead; bot msg_75b4bb182319; throwaway branch ab/ygp-*, not for merge): the yield of celeris #1563 beside the GOMAXPROCS sweep
// (declaration CUT/LPCAUSE/gprocs-20261208/GPROCS-DECLARATION-20261208.md, addendum YGP). Does a P left free of loops replace the yield, add to it, or neither?
// Arms, modules, tags and pins are those of servers/ygate_arms.go (YGateArms: on = celeris_ygate -tags yieldnop, off = celeris_ygoff -tags yieldoff,
// main = celeris_ygmain). Six arms on epoll-h1-async: on16 off16 main16 at GOMAXPROCS 16 (msa2-server's default), on20 off20 main20 at GOMAXPROCS 20 (four Ps free
// of a loop); PROBATORIUM_CELERIS_WORKERS=16 in every column, so the loops are 16 in all. 18 columns in three windows of six: rows 1-3 of the 6x6 Williams square
// whose first row is 0 1 5 2 4 3 (each arm in three positions; no arm follows the same arm twice). Names pygp-<slot>-<arm>; the sorted name is the run order.

import "fmt"

// YGPArm is one arm: the yield arm and its GOMAXPROCS.
type YGPArm struct {
	Yield      string
	GOMAXPROCS string
}

// YGPOrder is the arm order the square indexes.
var YGPOrder = [6]string{"on16", "off16", "main16", "on20", "off20", "main20"}

// YGPArms maps an arm to its yield arm and GOMAXPROCS.
var YGPArms = map[string]YGPArm{
	"on16": {"on", "16"}, "off16": {"off", "16"}, "main16": {"main", "16"},
	"on20": {"on", "20"}, "off20": {"off", "20"}, "main20": {"main", "20"},
}

var ygpRow0 = [6]int{0, 1, 5, 2, 4, 3}

// YGPRotation is the arm of each slot (1-based slot = index+1).
var YGPRotation = func() (r [18]string) {
	for w := 0; w < 3; w++ {
		for p := 0; p < 6; p++ {
			r[6*w+p] = YGPOrder[(ygpRow0[p]+w)%6]
		}
	}
	return r
}()

// YGPName is the column of slot k (1..18).
func YGPName(k int) string { return fmt.Sprintf("pygp-%02d-%s", k, YGPRotation[k-1]) }

func init() {
	base, ok := Registry["celeris-epoll-h1-async"]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("ygp arms: celeris-epoll-h1-async is not a registered main celeris engine column")
	}
	for k := 1; k <= 18; k++ {
		arm := YGPArms[YGPRotation[k-1]]
		a := YGateArms[arm.Yield]
		v := base
		v.Name = YGPName(k)
		v.Framework = "celeris-ygate-" + arm.Yield
		v.FrameworkVersion = a.Version
		v.Bin = GoBinary{ModuleDir: a.Module, BuildTags: a.Tags}
		v.SUTEnv = map[string]string{YGateColumnEnv: v.Name, "GOMAXPROCS": arm.GOMAXPROCS, "PROBATORIUM_CELERIS_WORKERS": "16"}
		if _, dup := Registry[v.Name]; dup {
			panic("ygp arms: duplicate column " + v.Name)
		}
		Registry[v.Name] = v
	}
}
