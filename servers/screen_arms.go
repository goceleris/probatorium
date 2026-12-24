package servers

import "fmt"

// LOOP-COUNT ARMS for the #1036 read of 24 Dec 2026: throwaway branch ab/loops1036-20261224, not for
// merge. One column per cell, so that the runner starts one server process for each. For each engine,
// connection level and window, four columns that sort, and so run, in this order:
//
//	<E>-c<conn>r<w>a  celeris v1.5.11 (servers/celeris_v1511)
//	<E>-c<conn>r<w>b  celeris main (servers/celeris)
//	<E>-c<conn>r<w>c  celeris main with Config.Workers = 12
//	<E>-c<conn>r<w>d  the SAME v1.5.11 binary again
func init() {
	for _, e := range []string{"epoll-h1-async", "iouring-h1-async", "adaptive-h1-async"} {
		n := "celeris-" + e
		a, ok := Registry[n]
		if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
			panic("loop arms: " + n + " is not a registered main celeris engine column")
		}
		for _, conn := range []int{256, 512, 1024} {
			for w := 1; w <= 3; w++ {
				stem := fmt.Sprintf("%s-c%04dr%d", n, conn, w)
				for _, sfx := range []string{"a", "d"} {
					b := a
					b.Name = stem + sfx
					b.Framework = "celeris-baseline"
					b.FrameworkVersion = BaselineCelerisVersion
					b.Bin = GoBinary{ModuleDir: BaselineModule}
					Registry[b.Name] = b
				}
				m := a
				m.Name = stem + "b"
				Registry[m.Name] = m
				x := a
				x.Name = stem + "c"
				x.Engine = e + "-w12"
				Registry[x.Name] = x
			}
		}
	}
}
