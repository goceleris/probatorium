package servers

// GOMAXPROCS sweep lane (8 Dec 2026; bot msg_42f677d19345, corrected by msg_e9a5698a62d2; declaration CUT/LPCAUSE/gprocs-20261208/GPROCS-DECLARATION-20261208.md).
// Question: on a host whose loops hold every P, does goroutine-handled work (WebSocket echo, the hub, the drivers) gain from Ps left free of
// loops, and do the loop-handled cells lose? One module, servers/celeris_gpmain, celeris main 25be65567975 (as shipped), copied from
// servers/celeris_j2base (SUTKNOB lines log GOMAXPROCS and the loop CPUs at start, after start and at shutdown).
// The loops are held at the host's default count in every raised arm (PROBATORIUM_CELERIS_WORKERS), because with Workers unset the loop
// count follows GOMAXPROCS.
//
// msa2-server (amd64; the server sees 16 CPUs: every December run there logs loops=16), columns pga-<slot>-<arm>:
//	main   as shipped (GOMAXPROCS 16, 16 loops)      main2  the same again (the twin)
//	w16    Workers=16 set, GOMAXPROCS unset (the base of the raised arms: setting Workers alone)
//	p18 p20 p24 p32   GOMAXPROCS 18, 20, 24, 32, Workers=16
// msr1 (arm64, 8 big + 4 little CPUs; main starts 8 loops on the big CPUs with GOMAXPROCS 12), columns pgr-<slot>-<arm>:
//	main main2   as shipped (GOMAXPROCS 12, 8 loops)
//	w8     Workers=8 set, GOMAXPROCS unset
//	p14 p16 p20 p24   GOMAXPROCS 14, 16, 20, 24, Workers=8
//
// 21 slots per host in three windows of seven: rows 1-3 of the cyclic 7x7 square whose first row is 0 1 6 2 5 3 4; each arm sits in three
// different positions, and over the three rows no arm follows the same arm twice. The sorted name is the run order.
// Framework is never "celeris". Every column carries PROBATORIUM_CELERIS_SF_COLUMN=<its name> beside its arm's environment.

import "fmt"

const gpPinMain = "v1.5.12-0.20261208035250-25be65567975"

// GPArm is one arm: its environment beside the SF column variable (the module and pin are the same for every arm).
type GPArm struct {
	Env map[string]string
}

func gpEnv(gomaxprocs, workers string) map[string]string {
	e := map[string]string{}
	if gomaxprocs != "" {
		e["GOMAXPROCS"] = gomaxprocs
	}
	if workers != "" {
		e["PROBATORIUM_CELERIS_WORKERS"] = workers
	}
	return e
}

// GPArmsAmd64 and GPArmsArm64 are the arms per host, in the order the square indexes.
var (
	GPOrderAmd64 = [7]string{"main", "w16", "p18", "p20", "p24", "p32", "main2"}
	GPOrderArm64 = [7]string{"main", "w8", "p14", "p16", "p20", "p24", "main2"}
	GPArmsAmd64  = map[string]GPArm{
		"main": {}, "main2": {}, "w16": {gpEnv("", "16")},
		"p18": {gpEnv("18", "16")}, "p20": {gpEnv("20", "16")}, "p24": {gpEnv("24", "16")}, "p32": {gpEnv("32", "16")},
	}
	GPArmsArm64 = map[string]GPArm{
		"main": {}, "main2": {}, "w8": {gpEnv("", "8")},
		"p14": {gpEnv("14", "8")}, "p16": {gpEnv("16", "8")}, "p20": {gpEnv("20", "8")}, "p24": {gpEnv("24", "8")},
	}
)

var gpRow0 = [7]int{0, 1, 6, 2, 5, 3, 4}

func gpRotation(order [7]string) (r [21]string) {
	for w := 0; w < 3; w++ {
		for p := 0; p < 7; p++ {
			r[7*w+p] = order[(gpRow0[p]+w)%7]
		}
	}
	return r
}

// GPRotationAmd64 and GPRotationArm64 give the arm of each slot (1-based slot = index+1).
var (
	GPRotationAmd64 = gpRotation(GPOrderAmd64)
	GPRotationArm64 = gpRotation(GPOrderArm64)
)

// GPName is the column of slot k (1..21) on a host: prefix pga (amd64) or pgr (arm64).
func GPName(prefix string, k int, rot [21]string) string {
	return fmt.Sprintf("%s-%02d-%s", prefix, k, rot[k-1])
}

func gpRegister(name string, a GPArm) {
	base, ok := Registry["celeris-epoll-h1-async"]
	if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
		panic("gp arms: celeris-epoll-h1-async is not a registered main celeris column")
	}
	c := base
	c.Name = name
	c.Framework = "celeris-gp"
	c.FrameworkVersion = gpPinMain
	c.Bin = GoBinary{ModuleDir: "servers/celeris_gpmain"}
	env := map[string]string{SFColumnEnv: name}
	for k, v := range a.Env {
		env[k] = v
	}
	c.SUTEnv = env
	if _, dup := Registry[name]; dup {
		panic("gp arms: duplicate column " + name)
	}
	Registry[name] = c
}

func init() {
	for k := 1; k <= 21; k++ {
		gpRegister(GPName("pga", k, GPRotationAmd64), GPArmsAmd64[GPRotationAmd64[k-1]])
		gpRegister(GPName("pgr", k, GPRotationArm64), GPArmsArm64[GPRotationArm64[k-1]])
	}
}
