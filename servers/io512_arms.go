// Code generated for the IO512 lane; throwaway branch ab/io512-X-eeeef6c4-20261204, not for merge.

package servers

import "fmt"

// IO512 COLUMNS (4 Dec 2026). The arm64 io512 stall cell of 25 Oct (celeris#1036: get-simple-512c on io_uring, 90 s runs after a 20 s warm-up, requests of one second or more) measured on
// the release candidate: arm x = servers/celeris (celeris main eeeef6c4, busy polling off), arm b = servers/celeris_v1511 (v1.5.11), 16 reps per arm, the leader alternating by rep
// (x b, b x, x b ...), so each arm leads eight times and runs last eight times. Block i = iouring-h1-async, block e = epoll-h1-async (the epoll block is a second dispatch). The
// column name carries the execution order (columns run in sorted-name order): pio512<i|e>-<seq>-r<rep>-<x|b>. Framework is NOT "celeris" (report builders stamp the main pin
// on Framework==celeris rows). The windows (90 s measured, 20 s warm-up) come from BENCH_DURATION / BENCH_WARMUP in the workflow env.

func init() {
	type arm struct{ module, framework, version string }
	arms := map[string]arm{
		"x": {"servers/celeris", "celeris-io512-x", "v1.5.12-0.20261204123611-eeeef6c4f296"},
		"b": {"servers/celeris_v1511", "celeris-io512-b", "v1.5.11"},
	}
	add := func(blk, engine string, seq, rep int, armKey string) {
		base, ok := Registry["celeris-"+engine]
		if !ok || base.Framework != "celeris" {
			panic("io512_arms: no celeris base column celeris-" + engine)
		}
		a := arms[armKey]
		v := base
		v.Name = fmt.Sprintf("pio512%s-%03d-r%d-%s", blk, seq, rep, armKey)
		v.Framework = a.framework
		v.FrameworkVersion = a.version
		v.Bin = GoBinary{ModuleDir: a.module}
		v.SUTEnv = nil
		Registry[v.Name] = v
	}
	add("i", "iouring-h1-async", 1, 1, "x")
	add("i", "iouring-h1-async", 2, 1, "b")
	add("i", "iouring-h1-async", 3, 2, "b")
	add("i", "iouring-h1-async", 4, 2, "x")
	add("i", "iouring-h1-async", 5, 3, "x")
	add("i", "iouring-h1-async", 6, 3, "b")
	add("i", "iouring-h1-async", 7, 4, "b")
	add("i", "iouring-h1-async", 8, 4, "x")
	add("i", "iouring-h1-async", 9, 5, "x")
	add("i", "iouring-h1-async", 10, 5, "b")
	add("i", "iouring-h1-async", 11, 6, "b")
	add("i", "iouring-h1-async", 12, 6, "x")
	add("i", "iouring-h1-async", 13, 7, "x")
	add("i", "iouring-h1-async", 14, 7, "b")
	add("i", "iouring-h1-async", 15, 8, "b")
	add("i", "iouring-h1-async", 16, 8, "x")
	add("i", "iouring-h1-async", 17, 9, "x")
	add("i", "iouring-h1-async", 18, 9, "b")
	add("i", "iouring-h1-async", 19, 10, "b")
	add("i", "iouring-h1-async", 20, 10, "x")
	add("i", "iouring-h1-async", 21, 11, "x")
	add("i", "iouring-h1-async", 22, 11, "b")
	add("i", "iouring-h1-async", 23, 12, "b")
	add("i", "iouring-h1-async", 24, 12, "x")
	add("i", "iouring-h1-async", 25, 13, "x")
	add("i", "iouring-h1-async", 26, 13, "b")
	add("i", "iouring-h1-async", 27, 14, "b")
	add("i", "iouring-h1-async", 28, 14, "x")
	add("i", "iouring-h1-async", 29, 15, "x")
	add("i", "iouring-h1-async", 30, 15, "b")
	add("i", "iouring-h1-async", 31, 16, "b")
	add("i", "iouring-h1-async", 32, 16, "x")
	add("e", "epoll-h1-async", 1, 1, "x")
	add("e", "epoll-h1-async", 2, 1, "b")
	add("e", "epoll-h1-async", 3, 2, "b")
	add("e", "epoll-h1-async", 4, 2, "x")
	add("e", "epoll-h1-async", 5, 3, "x")
	add("e", "epoll-h1-async", 6, 3, "b")
	add("e", "epoll-h1-async", 7, 4, "b")
	add("e", "epoll-h1-async", 8, 4, "x")
	add("e", "epoll-h1-async", 9, 5, "x")
	add("e", "epoll-h1-async", 10, 5, "b")
	add("e", "epoll-h1-async", 11, 6, "b")
	add("e", "epoll-h1-async", 12, 6, "x")
	add("e", "epoll-h1-async", 13, 7, "x")
	add("e", "epoll-h1-async", 14, 7, "b")
	add("e", "epoll-h1-async", 15, 8, "b")
	add("e", "epoll-h1-async", 16, 8, "x")
	add("e", "epoll-h1-async", 17, 9, "x")
	add("e", "epoll-h1-async", 18, 9, "b")
	add("e", "epoll-h1-async", 19, 10, "b")
	add("e", "epoll-h1-async", 20, 10, "x")
	add("e", "epoll-h1-async", 21, 11, "x")
	add("e", "epoll-h1-async", 22, 11, "b")
	add("e", "epoll-h1-async", 23, 12, "b")
	add("e", "epoll-h1-async", 24, 12, "x")
	add("e", "epoll-h1-async", 25, 13, "x")
	add("e", "epoll-h1-async", 26, 13, "b")
	add("e", "epoll-h1-async", 27, 14, "b")
	add("e", "epoll-h1-async", 28, 14, "x")
	add("e", "epoll-h1-async", 29, 15, "x")
	add("e", "epoll-h1-async", 30, 15, "b")
	add("e", "epoll-h1-async", 31, 16, "b")
	add("e", "epoll-h1-async", 32, 16, "x")
}
