package servers

// Columns of the chain-cell rate-limit-key run (throwaway branch
// ab/chaincount-*, not for merge), written by mk-cc.py. arg is the -engine value.

var satkColumns = []struct{ name, arg, module, pin string }{
	{"satk-amd64-001-ad-w1-m1", "adaptive-auto+upg-async", "servers/celeris_ccm1", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-002-ad-w1-k1", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccm1", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-003-ad-w1-v1", "adaptive-auto+upg-async", "servers/celeris_ccv1", "v1.5.11"},
	{"satk-amd64-004-ad-w1-t1", "adaptive-auto+upg-async", "servers/celeris_ccv1", "v1.5.11"},
	{"satk-amd64-005-ad-w1-w1", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccv1", "v1.5.11"},
	{"satk-amd64-006-ad-w1-k2", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccm2", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-007-ad-w1-v2", "adaptive-auto+upg-async", "servers/celeris_ccv2", "v1.5.11"},
	{"satk-amd64-008-ad-w1-w2", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccv2", "v1.5.11"},
	{"satk-amd64-009-ad-w1-m2", "adaptive-auto+upg-async", "servers/celeris_ccm2", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-010-ad-w1-v3", "adaptive-auto+upg-async", "servers/celeris_ccv3", "v1.5.11"},
	{"satk-amd64-011-ad-w1-w3", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccv3", "v1.5.11"},
	{"satk-amd64-012-ad-w1-m3", "adaptive-auto+upg-async", "servers/celeris_ccm3", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-013-ad-w1-k3", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccm3", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-014-ad-w1-w4", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccv4", "v1.5.11"},
	{"satk-amd64-015-ad-w1-m4", "adaptive-auto+upg-async", "servers/celeris_ccm4", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-016-ad-w1-k4", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccm4", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-017-ad-w1-v4", "adaptive-auto+upg-async", "servers/celeris_ccv4", "v1.5.11"},
	{"satk-amd64-018-ad-w2-v2", "adaptive-auto+upg-async", "servers/celeris_ccv2", "v1.5.11"},
	{"satk-amd64-019-ad-w2-w2", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccv2", "v1.5.11"},
	{"satk-amd64-020-ad-w2-m2", "adaptive-auto+upg-async", "servers/celeris_ccm2", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-021-ad-w2-k2", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccm2", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-022-ad-w2-w3", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccv3", "v1.5.11"},
	{"satk-amd64-023-ad-w2-m3", "adaptive-auto+upg-async", "servers/celeris_ccm3", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-024-ad-w2-k3", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccm3", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-025-ad-w2-v3", "adaptive-auto+upg-async", "servers/celeris_ccv3", "v1.5.11"},
	{"satk-amd64-026-ad-w2-m4", "adaptive-auto+upg-async", "servers/celeris_ccm4", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-027-ad-w2-k4", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccm4", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-028-ad-w2-v4", "adaptive-auto+upg-async", "servers/celeris_ccv4", "v1.5.11"},
	{"satk-amd64-029-ad-w2-w4", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccv4", "v1.5.11"},
	{"satk-amd64-030-ad-w2-k1", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccm1", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-031-ad-w2-t1", "adaptive-auto+upg-async", "servers/celeris_ccv1", "v1.5.11"},
	{"satk-amd64-032-ad-w2-v1", "adaptive-auto+upg-async", "servers/celeris_ccv1", "v1.5.11"},
	{"satk-amd64-033-ad-w2-w1", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccv1", "v1.5.11"},
	{"satk-amd64-034-ad-w2-m1", "adaptive-auto+upg-async", "servers/celeris_ccm1", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-035-ad-w3-m3", "adaptive-auto+upg-async", "servers/celeris_ccm3", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-036-ad-w3-k3", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccm3", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-037-ad-w3-v3", "adaptive-auto+upg-async", "servers/celeris_ccv3", "v1.5.11"},
	{"satk-amd64-038-ad-w3-w3", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccv3", "v1.5.11"},
	{"satk-amd64-039-ad-w3-k4", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccm4", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-040-ad-w3-v4", "adaptive-auto+upg-async", "servers/celeris_ccv4", "v1.5.11"},
	{"satk-amd64-041-ad-w3-w4", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccv4", "v1.5.11"},
	{"satk-amd64-042-ad-w3-m4", "adaptive-auto+upg-async", "servers/celeris_ccm4", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-043-ad-w3-v1", "adaptive-auto+upg-async", "servers/celeris_ccv1", "v1.5.11"},
	{"satk-amd64-044-ad-w3-t1", "adaptive-auto+upg-async", "servers/celeris_ccv1", "v1.5.11"},
	{"satk-amd64-045-ad-w3-w1", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccv1", "v1.5.11"},
	{"satk-amd64-046-ad-w3-m1", "adaptive-auto+upg-async", "servers/celeris_ccm1", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-047-ad-w3-k1", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccm1", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-048-ad-w3-w2", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccv2", "v1.5.11"},
	{"satk-amd64-049-ad-w3-m2", "adaptive-auto+upg-async", "servers/celeris_ccm2", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-050-ad-w3-k2", "adaptive-auto+upg-async-rlpeer", "servers/celeris_ccm2", "v1.5.12-0.20261225221213-4772004ebba4"},
	{"satk-amd64-051-ad-w3-v2", "adaptive-auto+upg-async", "servers/celeris_ccv2", "v1.5.11"},
}

func init() {
	for _, c := range satkColumns {
		base, ok := Registry["celeris-adaptive-auto+upg-async"]
		if !ok || base.Category != "celeris" || base.Framework != "celeris" || base.Baseline {
			panic("satk arms: the adaptive celeris column is not registered")
		}
		col := base
		col.Name = c.name
		col.Framework = "celeris-satk"
		col.FrameworkVersion = c.pin
		col.Engine = c.arg
		col.Bin = GoBinary{ModuleDir: c.module}
		if _, dup := Registry[col.Name]; dup {
			panic("satk arms: duplicate column " + col.Name)
		}
		Registry[col.Name] = col
	}
}
