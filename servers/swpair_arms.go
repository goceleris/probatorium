package servers

// Columns of the link-order spread run (throwaway branch ab/swspread-*, not for
// merge), written by mk-spread.py: v1.5.11 and celeris main d6494fc3, four
// -randlayout seeds each (servers/celeris_swsp{v,m}<seed>), and one A/A twin.

var swSpreadColumns = []struct{ name, engine, module, pin string }{
	{"swr-amd64-01-ep-w1-t1", "epoll-auto+upg-async", "servers/celeris_swspv1", "v1.5.11"},
	{"swr-amd64-02-ep-w1-v1", "epoll-auto+upg-async", "servers/celeris_swspv1", "v1.5.11"},
	{"swr-amd64-03-ep-w1-m1", "epoll-auto+upg-async", "servers/celeris_swspm1", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-04-ep-w1-m2", "epoll-auto+upg-async", "servers/celeris_swspm2", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-05-ep-w1-v2", "epoll-auto+upg-async", "servers/celeris_swspv2", "v1.5.11"},
	{"swr-amd64-06-ep-w1-v3", "epoll-auto+upg-async", "servers/celeris_swspv3", "v1.5.11"},
	{"swr-amd64-07-ep-w1-m3", "epoll-auto+upg-async", "servers/celeris_swspm3", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-08-ep-w1-m4", "epoll-auto+upg-async", "servers/celeris_swspm4", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-09-ep-w1-v4", "epoll-auto+upg-async", "servers/celeris_swspv4", "v1.5.11"},
	{"swr-amd64-10-ad-w1-t1", "adaptive-auto+upg-async", "servers/celeris_swspv1", "v1.5.11"},
	{"swr-amd64-11-ad-w1-v1", "adaptive-auto+upg-async", "servers/celeris_swspv1", "v1.5.11"},
	{"swr-amd64-12-ad-w1-m1", "adaptive-auto+upg-async", "servers/celeris_swspm1", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-13-ad-w1-m2", "adaptive-auto+upg-async", "servers/celeris_swspm2", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-14-ad-w1-v2", "adaptive-auto+upg-async", "servers/celeris_swspv2", "v1.5.11"},
	{"swr-amd64-15-ad-w1-v3", "adaptive-auto+upg-async", "servers/celeris_swspv3", "v1.5.11"},
	{"swr-amd64-16-ad-w1-m3", "adaptive-auto+upg-async", "servers/celeris_swspm3", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-17-ad-w1-m4", "adaptive-auto+upg-async", "servers/celeris_swspm4", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-18-ad-w1-v4", "adaptive-auto+upg-async", "servers/celeris_swspv4", "v1.5.11"},
	{"swr-amd64-19-ad-w2-m3", "adaptive-auto+upg-async", "servers/celeris_swspm3", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-20-ad-w2-v3", "adaptive-auto+upg-async", "servers/celeris_swspv3", "v1.5.11"},
	{"swr-amd64-21-ad-w2-v4", "adaptive-auto+upg-async", "servers/celeris_swspv4", "v1.5.11"},
	{"swr-amd64-22-ad-w2-m4", "adaptive-auto+upg-async", "servers/celeris_swspm4", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-23-ad-w2-m1", "adaptive-auto+upg-async", "servers/celeris_swspm1", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-24-ad-w2-v1", "adaptive-auto+upg-async", "servers/celeris_swspv1", "v1.5.11"},
	{"swr-amd64-25-ad-w2-t1", "adaptive-auto+upg-async", "servers/celeris_swspv1", "v1.5.11"},
	{"swr-amd64-26-ad-w2-v2", "adaptive-auto+upg-async", "servers/celeris_swspv2", "v1.5.11"},
	{"swr-amd64-27-ad-w2-m2", "adaptive-auto+upg-async", "servers/celeris_swspm2", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-28-ep-w2-m3", "epoll-auto+upg-async", "servers/celeris_swspm3", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-29-ep-w2-v3", "epoll-auto+upg-async", "servers/celeris_swspv3", "v1.5.11"},
	{"swr-amd64-30-ep-w2-v4", "epoll-auto+upg-async", "servers/celeris_swspv4", "v1.5.11"},
	{"swr-amd64-31-ep-w2-m4", "epoll-auto+upg-async", "servers/celeris_swspm4", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-32-ep-w2-m1", "epoll-auto+upg-async", "servers/celeris_swspm1", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-33-ep-w2-v1", "epoll-auto+upg-async", "servers/celeris_swspv1", "v1.5.11"},
	{"swr-amd64-34-ep-w2-t1", "epoll-auto+upg-async", "servers/celeris_swspv1", "v1.5.11"},
	{"swr-amd64-35-ep-w2-v2", "epoll-auto+upg-async", "servers/celeris_swspv2", "v1.5.11"},
	{"swr-amd64-36-ep-w2-m2", "epoll-auto+upg-async", "servers/celeris_swspm2", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-37-ep-w3-v2", "epoll-auto+upg-async", "servers/celeris_swspv2", "v1.5.11"},
	{"swr-amd64-38-ep-w3-m2", "epoll-auto+upg-async", "servers/celeris_swspm2", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-39-ep-w3-v3", "epoll-auto+upg-async", "servers/celeris_swspv3", "v1.5.11"},
	{"swr-amd64-40-ep-w3-m3", "epoll-auto+upg-async", "servers/celeris_swspm3", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-41-ep-w3-v4", "epoll-auto+upg-async", "servers/celeris_swspv4", "v1.5.11"},
	{"swr-amd64-42-ep-w3-m4", "epoll-auto+upg-async", "servers/celeris_swspm4", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-43-ep-w3-m1", "epoll-auto+upg-async", "servers/celeris_swspm1", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-44-ep-w3-v1", "epoll-auto+upg-async", "servers/celeris_swspv1", "v1.5.11"},
	{"swr-amd64-45-ep-w3-t1", "epoll-auto+upg-async", "servers/celeris_swspv1", "v1.5.11"},
	{"swr-amd64-46-ad-w3-v2", "adaptive-auto+upg-async", "servers/celeris_swspv2", "v1.5.11"},
	{"swr-amd64-47-ad-w3-m2", "adaptive-auto+upg-async", "servers/celeris_swspm2", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-48-ad-w3-v3", "adaptive-auto+upg-async", "servers/celeris_swspv3", "v1.5.11"},
	{"swr-amd64-49-ad-w3-m3", "adaptive-auto+upg-async", "servers/celeris_swspm3", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-50-ad-w3-v4", "adaptive-auto+upg-async", "servers/celeris_swspv4", "v1.5.11"},
	{"swr-amd64-51-ad-w3-m4", "adaptive-auto+upg-async", "servers/celeris_swspm4", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-52-ad-w3-m1", "adaptive-auto+upg-async", "servers/celeris_swspm1", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swr-amd64-53-ad-w3-v1", "adaptive-auto+upg-async", "servers/celeris_swspv1", "v1.5.11"},
	{"swr-amd64-54-ad-w3-t1", "adaptive-auto+upg-async", "servers/celeris_swspv1", "v1.5.11"},
}

func init() {
	for _, c := range swSpreadColumns {
		base, ok := Registry["celeris-"+c.engine]
		if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
			panic("swspread arms: celeris-" + c.engine + " is not a registered main celeris column")
		}
		col := base
		col.Name = c.name
		col.Framework = "celeris-sw-spread"
		col.FrameworkVersion = c.pin
		col.Bin = GoBinary{ModuleDir: c.module}
		if _, dup := Registry[col.Name]; dup {
			panic("swspread arms: duplicate column " + col.Name)
		}
		Registry[col.Name] = col
	}
}
