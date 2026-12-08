package servers

// JOB 2 cause lane columns (8 Dec 2026; declaration CUT/LPCAUSE/job2-20261208/JOB2-DECLARATION-20261208.md); throwaway branch
// ab/job2cause-*, not for merge. msr1, epoll only.
//
// QUEUE JOB2CAUSE (h1 columns, copies of celeris-epoll-h1-async; cells ws-echo, driver-mc-get, driver-redis-get), eight arms:
//
//	main      celeris d0dca668527c (servers/celeris_j2base): 8 loops on the big CPUs 0-1,6-11, GOMAXPROCS 12
//	main2     the same binary and environment again (the twin that gives the noise band)
//	mainmask  main, every thread masked to 0-1,6-11 (PROBATORIUM_SUT_CPUS), GOMAXPROCS=12 fixed, Workers=8 (the masked planner sees
//	          alike CPUs and would otherwise start GOMAXPROCS loops): loops unchanged, no CPU left free of a loop for the process
//	mainp8    main with GOMAXPROCS=8 and Workers=8: loops unchanged, no P left free of a loop, the little CPUs still free
//	plan      celeris 20612b7132e0 (#1581, servers/celeris_j2lp): 12 loops, one per CPU, GOMAXPROCS 12
//	weighted  celeris e2201b13bad8 (servers/celeris_j2lpw): the plan + new connections shared out by CPU capacity
//	wp16      weighted with GOMAXPROCS=16 and Workers=12: loops unchanged, four Ps free of a loop
//	wnodrv    weighted with the drivers opened WITHOUT WithEngine (PROBATORIUM_SUT_DRIVERS_NOENGINE=1)
//
// 24 slots in three windows of eight: rows 1-3 of the 8x8 Williams square whose first row is 0 1 7 2 6 3 5 4 over J2CArms; each arm sits
// in three different positions, once per window. Names pjc-<slot>-<arm>, so the sorted name is the run order.
//
// QUEUE JOB2WORST (the diag builds, -tags lpcause: per-loop LPCAUSE lines), three arms dmain (servers/celeris_j2dbase, celeris
// d0dca668527c + diag), dplan (servers/celeris_j2dlp, 20612b7132e0 + diag), dweighted (servers/celeris_j2dlpw, e2201b13bad8 + diag);
// 9 slots in three windows of three (a 3x3 Latin square); each slot is an h1 column (ws-echo, driver-mc-get, driver-redis-get) and its
// h2 sibling (a copy of celeris-epoll-auto+upg-async, get-json-h2). Names pjw-<slot>-<h1|h2>-<arm>.
//
// Framework is never "celeris". Every column carries PROBATORIUM_CELERIS_SF_COLUMN=<its name> beside its arm's environment.

import "fmt"

// J2Arm is one arm: its module, celeris pin, build tags and environment (beside the SF column variable).
type J2Arm struct {
	Dir  string
	Pin  string
	Tags []string
	Env  map[string]string
}

const (
	j2PinMain     = "v1.5.12-0.20261207084440-d0dca668527c"
	j2PinPlan     = "v1.5.12-0.20261207102928-20612b7132e0"
	j2PinWeighted = "v1.5.12-0.20261207150137-e2201b13bad8"
)

// J2Arms maps an arm to its module, pin, tags and environment.
var J2Arms = map[string]J2Arm{
	"main":     {Dir: "servers/celeris_j2base", Pin: j2PinMain},
	"main2":    {Dir: "servers/celeris_j2base", Pin: j2PinMain},
	"mainmask": {Dir: "servers/celeris_j2base", Pin: j2PinMain, Env: map[string]string{"PROBATORIUM_SUT_CPUS": "0-1+6-11", "GOMAXPROCS": "12", "PROBATORIUM_CELERIS_WORKERS": "8"}},
	"mainp8":   {Dir: "servers/celeris_j2base", Pin: j2PinMain, Env: map[string]string{"GOMAXPROCS": "8", "PROBATORIUM_CELERIS_WORKERS": "8"}},
	"plan":     {Dir: "servers/celeris_j2lp", Pin: j2PinPlan},
	"weighted": {Dir: "servers/celeris_j2lpw", Pin: j2PinWeighted},
	"wp16":     {Dir: "servers/celeris_j2lpw", Pin: j2PinWeighted, Env: map[string]string{"GOMAXPROCS": "16", "PROBATORIUM_CELERIS_WORKERS": "12"}},
	"wnodrv":   {Dir: "servers/celeris_j2lpw", Pin: j2PinWeighted, Env: map[string]string{"PROBATORIUM_SUT_DRIVERS_NOENGINE": "1"}},

	"dmain":     {Dir: "servers/celeris_j2dbase", Pin: "v1.5.12-0.20261208012840-27fc351e6464", Tags: []string{"lpcause"}},
	"dplan":     {Dir: "servers/celeris_j2dlp", Pin: "v1.5.12-0.20261208012840-28b1adcfa061", Tags: []string{"lpcause"}},
	"dweighted": {Dir: "servers/celeris_j2dlpw", Pin: "v1.5.12-0.20261208012840-332674545b00", Tags: []string{"lpcause"}},
}

// J2CArms is the arm order the Williams square indexes.
var J2CArms = [8]string{"main", "mainmask", "plan", "mainp8", "weighted", "wp16", "main2", "wnodrv"}

// j2WilliamsRow0 is the first row of the 8x8 Williams square; row r is (row0 + r) mod 8.
var j2WilliamsRow0 = [8]int{0, 1, 7, 2, 6, 3, 5, 4}

// J2CRotation is the arm of each JOB2CAUSE slot (1-based slot = index+1).
var J2CRotation = func() (r [24]string) {
	for w := 0; w < 3; w++ {
		for p := 0; p < 8; p++ {
			r[8*w+p] = J2CArms[(j2WilliamsRow0[p]+w)%8]
		}
	}
	return r
}()

// J2WRotation is the arm of each JOB2WORST slot: dmain dplan dweighted | dplan dweighted dmain | dweighted dmain dplan.
var J2WRotation = [9]string{"dmain", "dplan", "dweighted", "dplan", "dweighted", "dmain", "dweighted", "dmain", "dplan"}

// J2CName is the JOB2CAUSE column of slot k (1..24).
func J2CName(k int) string { return fmt.Sprintf("pjc-%02d-%s", k, J2CRotation[k-1]) }

// J2WName is the JOB2WORST column of slot k (1..9), protocol p (h1 or h2).
func J2WName(k int, p string) string { return fmt.Sprintf("pjw-%02d-%s-%s", k, p, J2WRotation[k-1]) }

func j2Register(baseName, name, arm string) {
	base, ok := Registry[baseName]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("j2 arms: " + baseName + " is not a registered main celeris column")
	}
	a, ok := J2Arms[arm]
	if !ok {
		panic("j2 arms: unknown arm " + arm)
	}
	c := base
	c.Name = name
	c.Framework = "celeris-j2-" + arm
	c.FrameworkVersion = a.Pin
	c.Bin = GoBinary{ModuleDir: a.Dir, BuildTags: a.Tags}
	env := map[string]string{SFColumnEnv: name}
	for k, v := range a.Env {
		env[k] = v
	}
	c.SUTEnv = env
	if _, dup := Registry[name]; dup {
		panic("j2 arms: duplicate column " + name)
	}
	Registry[name] = c
}

func init() {
	for k := 1; k <= len(J2CRotation); k++ {
		j2Register("celeris-epoll-h1-async", J2CName(k), J2CRotation[k-1])
	}
	for k := 1; k <= len(J2WRotation); k++ {
		j2Register("celeris-epoll-h1-async", J2WName(k, "h1"), J2WRotation[k-1])
		j2Register("celeris-epoll-auto+upg-async", J2WName(k, "h2"), J2WRotation[k-1])
	}
}
