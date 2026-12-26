package servers

// Columns of the chain and short-stream repeat (throwaway branch ab/satchain-*,
// not for merge), written by mk-chain.py: v1.5.11, main 4772004e and main
// 5ced55f19aae, four link seeds each, and one A/A twin, on the adaptive engine.

var satcColumns = []struct{ name, module, pin string }{
	{"satc-amd64-001-ad-w1-p1", "servers/celeris_swkm1", "v1.5.12-0.20261225134938-5ced55f19aae"},
	{"satc-amd64-002-ad-w1-v1", "servers/celeris_swkv1", "v1.5.11"},
	{"satc-amd64-003-ad-w1-t1", "servers/celeris_swkv1", "v1.5.11"},
	{"satc-amd64-004-ad-w1-m1", "servers/celeris_satwm1", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satc-amd64-005-ad-w1-v2", "servers/celeris_swkv2", "v1.5.11"},
	{"satc-amd64-006-ad-w1-m2", "servers/celeris_satwm2", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satc-amd64-007-ad-w1-p2", "servers/celeris_swkm2", "v1.5.12-0.20261225134938-5ced55f19aae"},
	{"satc-amd64-008-ad-w1-m3", "servers/celeris_satwm3", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satc-amd64-009-ad-w1-p3", "servers/celeris_swkm3", "v1.5.12-0.20261225134938-5ced55f19aae"},
	{"satc-amd64-010-ad-w1-v3", "servers/celeris_swkv3", "v1.5.11"},
	{"satc-amd64-011-ad-w1-p4", "servers/celeris_swkm4", "v1.5.12-0.20261225134938-5ced55f19aae"},
	{"satc-amd64-012-ad-w1-v4", "servers/celeris_swkv4", "v1.5.11"},
	{"satc-amd64-013-ad-w1-m4", "servers/celeris_satwm4", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satc-amd64-014-ad-w2-m2", "servers/celeris_satwm2", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satc-amd64-015-ad-w2-p2", "servers/celeris_swkm2", "v1.5.12-0.20261225134938-5ced55f19aae"},
	{"satc-amd64-016-ad-w2-v2", "servers/celeris_swkv2", "v1.5.11"},
	{"satc-amd64-017-ad-w2-p3", "servers/celeris_swkm3", "v1.5.12-0.20261225134938-5ced55f19aae"},
	{"satc-amd64-018-ad-w2-v3", "servers/celeris_swkv3", "v1.5.11"},
	{"satc-amd64-019-ad-w2-m3", "servers/celeris_satwm3", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satc-amd64-020-ad-w2-v4", "servers/celeris_swkv4", "v1.5.11"},
	{"satc-amd64-021-ad-w2-m4", "servers/celeris_satwm4", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satc-amd64-022-ad-w2-p4", "servers/celeris_swkm4", "v1.5.12-0.20261225134938-5ced55f19aae"},
	{"satc-amd64-023-ad-w2-t1", "servers/celeris_swkv1", "v1.5.11"},
	{"satc-amd64-024-ad-w2-v1", "servers/celeris_swkv1", "v1.5.11"},
	{"satc-amd64-025-ad-w2-m1", "servers/celeris_satwm1", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satc-amd64-026-ad-w2-p1", "servers/celeris_swkm1", "v1.5.12-0.20261225134938-5ced55f19aae"},
	{"satc-amd64-027-ad-w3-v3", "servers/celeris_swkv3", "v1.5.11"},
	{"satc-amd64-028-ad-w3-m3", "servers/celeris_satwm3", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satc-amd64-029-ad-w3-p3", "servers/celeris_swkm3", "v1.5.12-0.20261225134938-5ced55f19aae"},
	{"satc-amd64-030-ad-w3-m4", "servers/celeris_satwm4", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satc-amd64-031-ad-w3-p4", "servers/celeris_swkm4", "v1.5.12-0.20261225134938-5ced55f19aae"},
	{"satc-amd64-032-ad-w3-v4", "servers/celeris_swkv4", "v1.5.11"},
	{"satc-amd64-033-ad-w3-m1", "servers/celeris_satwm1", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satc-amd64-034-ad-w3-p1", "servers/celeris_swkm1", "v1.5.12-0.20261225134938-5ced55f19aae"},
	{"satc-amd64-035-ad-w3-v1", "servers/celeris_swkv1", "v1.5.11"},
	{"satc-amd64-036-ad-w3-t1", "servers/celeris_swkv1", "v1.5.11"},
	{"satc-amd64-037-ad-w3-p2", "servers/celeris_swkm2", "v1.5.12-0.20261225134938-5ced55f19aae"},
	{"satc-amd64-038-ad-w3-v2", "servers/celeris_swkv2", "v1.5.11"},
	{"satc-amd64-039-ad-w3-m2", "servers/celeris_satwm2", "v1.5.12-0.20261225221213-4772004ebba4"},
}

func init() {
	for _, c := range satcColumns {
		base, ok := Registry["celeris-adaptive-auto+upg-async"]
		if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
			panic("satc arms: the adaptive celeris column is not registered")
		}
		col := base
		col.Name = c.name
		col.Framework = "celeris-satc"
		col.FrameworkVersion = c.pin
		col.Bin = GoBinary{ModuleDir: c.module}
		if _, dup := Registry[col.Name]; dup {
			panic("satc arms: duplicate column " + col.Name)
		}
		Registry[col.Name] = col
	}
}
