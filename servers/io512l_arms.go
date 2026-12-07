// Code generated for the IO512L lane; throwaway branch ab/io512l-263903d7-20261207, not for merge.

package servers

import "fmt"

// IO512L COLUMNS (7 Dec 2026; declaration CUT/IO512L-IDLECPU-DECLARATION-20261207.md, cell 2): the arm64 io_uring 512-connection stall cell (get-simple-512c, 90 s after a 20 s warm-up, requests of one second or more),
// arm x = servers/celeris (celeris main 263903d7, busy polling off), arm l = servers/celeris_iol12 (main + one loop per allowed CPU for io_uring, 12 on CPUs 0-11 on msr1; busy polling off), 16 reps per arm, the leader
// alternating by rep. Column pio512l-<seq>-r<rep>-<x|l>: the sorted name is the execution order. Framework is NOT "celeris" (report builders stamp the main pin on Framework==celeris rows).

func init() {
	type arm struct{ module, framework, version string }
	arms := map[string]arm{
		"x": {"servers/celeris", "celeris-io512l-x", "v1.5.12-0.20261205175826-263903d7c3a8"},
		"l": {"servers/celeris_iol12", "celeris-io512l-l", "v1.5.12-0.20261207060340-ed9893520a74"},
	}
	add := func(seq, rep int, armKey string) {
		base, ok := Registry["celeris-iouring-h1-async"]
		if !ok || base.Framework != "celeris" {
			panic("io512l_arms: no celeris base column celeris-iouring-h1-async")
		}
		a := arms[armKey]
		v := base
		v.Name = fmt.Sprintf("pio512l-%03d-r%d-%s", seq, rep, armKey)
		v.Framework = a.framework
		v.FrameworkVersion = a.version
		v.Bin = GoBinary{ModuleDir: a.module}
		v.SUTEnv = nil
		Registry[v.Name] = v
	}
	add(1, 1, "x")
	add(2, 1, "l")
	add(3, 2, "l")
	add(4, 2, "x")
	add(5, 3, "x")
	add(6, 3, "l")
	add(7, 4, "l")
	add(8, 4, "x")
	add(9, 5, "x")
	add(10, 5, "l")
	add(11, 6, "l")
	add(12, 6, "x")
	add(13, 7, "x")
	add(14, 7, "l")
	add(15, 8, "l")
	add(16, 8, "x")
	add(17, 9, "x")
	add(18, 9, "l")
	add(19, 10, "l")
	add(20, 10, "x")
	add(21, 11, "x")
	add(22, 11, "l")
	add(23, 12, "l")
	add(24, 12, "x")
	add(25, 13, "x")
	add(26, 13, "l")
	add(27, 14, "l")
	add(28, 14, "x")
	add(29, 15, "x")
	add(30, 15, "l")
	add(31, 16, "l")
	add(32, 16, "x")
}
