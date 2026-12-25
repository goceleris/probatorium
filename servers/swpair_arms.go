package servers

// Columns of the streaming-cost step run (throwaway branch ab/swstep-*, not for
// merge), written by stepgen.py from arms-base.json. swv-*: judged windows.
// swz-*: CPU profile windows, one cell each, judged by nothing. One column is
// one server process; the runner runs columns in name order.

var swStepColumns = []struct{ name, engine, arm, module, pin string }{
	{"swv-arm64-01-ep-w1-v1511", "epoll-auto+upg-async", "v1511", "servers/celeris_swv1511", "v1.5.11"},
	{"swv-arm64-02-ep-w1-main", "epoll-auto+upg-async", "main", "servers/celeris_swallcpu", "v1.5.12-0.20261225003454-2145c15e4976"},
	{"swv-arm64-03-ep-w1-ctl1", "epoll-auto+upg-async", "ctl1", "servers/celeris_swctlac1", "v1.5.12-0.20261225003454-2145c15e4976"},
	{"swv-arm64-04-ep-w1-ctl2", "epoll-auto+upg-async", "ctl2", "servers/celeris_swctlac2", "v1.5.12-0.20261225003454-2145c15e4976"},
	{"swv-arm64-05-ep-w1-ctl3", "epoll-auto+upg-async", "ctl3", "servers/celeris_swctlac3", "v1.5.12-0.20261225003454-2145c15e4976"},
	{"swv-arm64-06-ep-w1-twin", "epoll-auto+upg-async", "twin", "servers/celeris_swv1511", "v1.5.11"},
	{"swv-arm64-07-ep-w2-v1511", "epoll-auto+upg-async", "v1511", "servers/celeris_swv1511", "v1.5.11"},
	{"swv-arm64-08-ep-w2-ctl1", "epoll-auto+upg-async", "ctl1", "servers/celeris_swctlac1", "v1.5.12-0.20261225003454-2145c15e4976"},
	{"swv-arm64-09-ep-w2-ctl2", "epoll-auto+upg-async", "ctl2", "servers/celeris_swctlac2", "v1.5.12-0.20261225003454-2145c15e4976"},
	{"swv-arm64-10-ep-w2-ctl3", "epoll-auto+upg-async", "ctl3", "servers/celeris_swctlac3", "v1.5.12-0.20261225003454-2145c15e4976"},
	{"swv-arm64-11-ep-w2-main", "epoll-auto+upg-async", "main", "servers/celeris_swallcpu", "v1.5.12-0.20261225003454-2145c15e4976"},
	{"swv-arm64-12-ep-w2-twin", "epoll-auto+upg-async", "twin", "servers/celeris_swv1511", "v1.5.11"},
	{"swv-arm64-13-ep-w3-v1511", "epoll-auto+upg-async", "v1511", "servers/celeris_swv1511", "v1.5.11"},
	{"swv-arm64-14-ep-w3-ctl3", "epoll-auto+upg-async", "ctl3", "servers/celeris_swctlac3", "v1.5.12-0.20261225003454-2145c15e4976"},
	{"swv-arm64-15-ep-w3-main", "epoll-auto+upg-async", "main", "servers/celeris_swallcpu", "v1.5.12-0.20261225003454-2145c15e4976"},
	{"swv-arm64-16-ep-w3-ctl1", "epoll-auto+upg-async", "ctl1", "servers/celeris_swctlac1", "v1.5.12-0.20261225003454-2145c15e4976"},
	{"swv-arm64-17-ep-w3-ctl2", "epoll-auto+upg-async", "ctl2", "servers/celeris_swctlac2", "v1.5.12-0.20261225003454-2145c15e4976"},
	{"swv-arm64-18-ep-w3-twin", "epoll-auto+upg-async", "twin", "servers/celeris_swv1511", "v1.5.11"},
	{"swz-arm64-01-ep-pshort-v1511", "epoll-auto+upg-async", "v1511", "servers/celeris_swprofv", "v1.5.11"},
	{"swz-arm64-02-ep-pshort-main", "epoll-auto+upg-async", "main", "servers/celeris_swprofac", "v1.5.12-0.20261225003454-2145c15e4976"},
	{"swv-amd64-01-ep-w1-v1511", "epoll-auto+upg-async", "v1511", "servers/celeris_swv1511", "v1.5.11"},
	{"swv-amd64-02-ep-w1-main", "epoll-auto+upg-async", "main", "servers/celeris_swmain", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swv-amd64-03-ep-w1-ctl1", "epoll-auto+upg-async", "ctl1", "servers/celeris_swctl1", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swv-amd64-04-ep-w1-ctl2", "epoll-auto+upg-async", "ctl2", "servers/celeris_swctl2", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swv-amd64-05-ep-w1-twin", "epoll-auto+upg-async", "twin", "servers/celeris_swv1511", "v1.5.11"},
	{"swv-amd64-06-ad-w1-v1511", "adaptive-auto+upg-async", "v1511", "servers/celeris_swv1511", "v1.5.11"},
	{"swv-amd64-07-ad-w1-main", "adaptive-auto+upg-async", "main", "servers/celeris_swmain", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swv-amd64-08-ad-w1-ctl1", "adaptive-auto+upg-async", "ctl1", "servers/celeris_swctl1", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swv-amd64-09-ad-w1-ctl2", "adaptive-auto+upg-async", "ctl2", "servers/celeris_swctl2", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swv-amd64-10-ad-w1-twin", "adaptive-auto+upg-async", "twin", "servers/celeris_swv1511", "v1.5.11"},
	{"swv-amd64-11-ad-w2-v1511", "adaptive-auto+upg-async", "v1511", "servers/celeris_swv1511", "v1.5.11"},
	{"swv-amd64-12-ad-w2-ctl1", "adaptive-auto+upg-async", "ctl1", "servers/celeris_swctl1", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swv-amd64-13-ad-w2-ctl2", "adaptive-auto+upg-async", "ctl2", "servers/celeris_swctl2", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swv-amd64-14-ad-w2-main", "adaptive-auto+upg-async", "main", "servers/celeris_swmain", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swv-amd64-15-ad-w2-twin", "adaptive-auto+upg-async", "twin", "servers/celeris_swv1511", "v1.5.11"},
	{"swv-amd64-16-ep-w2-v1511", "epoll-auto+upg-async", "v1511", "servers/celeris_swv1511", "v1.5.11"},
	{"swv-amd64-17-ep-w2-ctl1", "epoll-auto+upg-async", "ctl1", "servers/celeris_swctl1", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swv-amd64-18-ep-w2-ctl2", "epoll-auto+upg-async", "ctl2", "servers/celeris_swctl2", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swv-amd64-19-ep-w2-main", "epoll-auto+upg-async", "main", "servers/celeris_swmain", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swv-amd64-20-ep-w2-twin", "epoll-auto+upg-async", "twin", "servers/celeris_swv1511", "v1.5.11"},
	{"swv-amd64-21-ep-w3-v1511", "epoll-auto+upg-async", "v1511", "servers/celeris_swv1511", "v1.5.11"},
	{"swv-amd64-22-ep-w3-ctl2", "epoll-auto+upg-async", "ctl2", "servers/celeris_swctl2", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swv-amd64-23-ep-w3-main", "epoll-auto+upg-async", "main", "servers/celeris_swmain", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swv-amd64-24-ep-w3-ctl1", "epoll-auto+upg-async", "ctl1", "servers/celeris_swctl1", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swv-amd64-25-ep-w3-twin", "epoll-auto+upg-async", "twin", "servers/celeris_swv1511", "v1.5.11"},
	{"swv-amd64-26-ad-w3-v1511", "adaptive-auto+upg-async", "v1511", "servers/celeris_swv1511", "v1.5.11"},
	{"swv-amd64-27-ad-w3-ctl2", "adaptive-auto+upg-async", "ctl2", "servers/celeris_swctl2", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swv-amd64-28-ad-w3-main", "adaptive-auto+upg-async", "main", "servers/celeris_swmain", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swv-amd64-29-ad-w3-ctl1", "adaptive-auto+upg-async", "ctl1", "servers/celeris_swctl1", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swv-amd64-30-ad-w3-twin", "adaptive-auto+upg-async", "twin", "servers/celeris_swv1511", "v1.5.11"},
	{"swz-amd64-01-ep-pshort-v1511", "epoll-auto+upg-async", "v1511", "servers/celeris_swprofv", "v1.5.11"},
	{"swz-amd64-02-ep-pshort-main", "epoll-auto+upg-async", "main", "servers/celeris_swprofm", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swz-amd64-03-ep-pmw4-v1511", "epoll-auto+upg-async", "v1511", "servers/celeris_swprofv", "v1.5.11"},
	{"swz-amd64-04-ep-pmw4-main", "epoll-auto+upg-async", "main", "servers/celeris_swprofm", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swz-amd64-05-ad-pshort-v1511", "adaptive-auto+upg-async", "v1511", "servers/celeris_swprofv", "v1.5.11"},
	{"swz-amd64-06-ad-pshort-main", "adaptive-auto+upg-async", "main", "servers/celeris_swprofm", "v1.5.12-0.20261224031452-d6494fc3fe26"},
	{"swz-amd64-07-ad-pmw4-v1511", "adaptive-auto+upg-async", "v1511", "servers/celeris_swprofv", "v1.5.11"},
	{"swz-amd64-08-ad-pmw4-main", "adaptive-auto+upg-async", "main", "servers/celeris_swprofm", "v1.5.12-0.20261224031452-d6494fc3fe26"},
}

func init() {
	for _, c := range swStepColumns {
		base, ok := Registry["celeris-"+c.engine]
		if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
			panic("swstep arms: celeris-" + c.engine + " is not a registered main celeris column")
		}
		col := base
		col.Name = c.name
		col.Framework = "celeris-sw-" + c.arm
		col.FrameworkVersion = c.pin
		col.Bin = GoBinary{ModuleDir: c.module}
		if _, dup := Registry[col.Name]; dup {
			panic("swstep arms: duplicate column " + col.Name)
		}
		Registry[col.Name] = col
	}
}
