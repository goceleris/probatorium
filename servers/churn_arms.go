package servers

// CHURN COLUMN (throwaway lane branch ab/churn-X-eeeef6c4-20261204, not for merge): ONE extra column for the churn-close lane on celeris main eeeef6c4.
//
//	celeris-epoll-h1-async-zc1-nodefer   the SAME servers/celeris binary and -engine as celeris-epoll-h1-async (A1), with Config.DisableDeferAccept = true (TCP_DEFER_ACCEPT off on the
//	                                     epoll listen sockets), switched by the column's SUTEnv PROBATORIUM_CELERIS_DISABLE_DEFER_ACCEPT=1 (servers/celeris/deferaccept_env.go).
//
// X only: v1.5.11 sets TCP_DEFER_ACCEPT unconditionally (engine/epoll/loop.go, engine/iouring/worker.go), it has no switch, so there is no v1.5.11 twin. The name sorts after
// -v1511-b1 -v1511-b2 -vmain -wgomaxprocs (the A1 B1 B2 A2 contiguity of servers/screen_arms.go is untouched) and before the PROF2 zq7 columns.
const (
	ChurnNoDeferName = "celeris-epoll-h1-async-zc1-nodefer"
	ChurnNoDeferEnv  = "PROBATORIUM_CELERIS_DISABLE_DEFER_ACCEPT"
)

func init() {
	a, ok := Registry["celeris-epoll-h1-async"]
	if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
		panic("churn arms: celeris-epoll-h1-async is not a registered main celeris engine column")
	}
	c := a
	c.Name = ChurnNoDeferName
	c.SUTEnv = map[string]string{ChurnNoDeferEnv: "1"}
	if _, dup := Registry[c.Name]; dup {
		panic("churn arms: duplicate column " + c.Name)
	}
	Registry[c.Name] = c
}
