#!/usr/bin/env python3
"""pair-read-step.py: the reader of the streaming-cost step runs (DECLARATION-STEP.md).
usage: python3 -I pair-read-step.py [--expected FILE] [--repeat RUNDIR]... LABEL HOST RUNDIR
LABEL names arms-LABEL.json (base, s1, s2...); HOST is msr1 or msa2-server. --repeat names the run of a repeat queue.
exit: 0 read, every judged engine x cell has a reading and none asks for more; 1 NO STEP (halve) or a step CARRIES; 3 VOID, REPEAT PENDING or NOT RESOLVED; 2 REFUSED."""
import glob, json, os, re, statistics, sys

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import step_common as s

FLOOR, UNRESOLVED_ABOVE, ERR_MAX = 0.02, 0.05, 0.001
SMALL_MIN = 0.01
LAYOUT_RE = re.compile(r"swpair layout seed=(\S+) StreamWriter=(0x[0-9a-f]+) String=(0x[0-9a-f]+) WriteHeader=(0x[0-9a-f]+) Write=(0x[0-9a-f]+) Close=(0x[0-9a-f]+)")


class Refused(Exception):
    pass


def harness_kill(txt, bad):
    """v1.5.11 does not exit on SIGTERM, the harness SIGKILLs it. That one line, after the signal line, is not a respawn (PAIR1770 addendum 5)."""
    lines = [l for l in txt.splitlines() if l.startswith("[respawn]")]
    sig = txt.find("celeris: signal received, shutting down")
    if len(lines) == 1 and lines[0].startswith("[respawn] SUT exited rc=137 (attempt 0)") and 0 <= sig < txt.find(lines[0]):
        return [b for b in bad if b != "server respawned (rc=137 attempt 0)"]
    return bad


def log_facts(path, host, arm, spec):
    """(go, reasons it is invalid, loops said, layout line)"""
    txt = open(path, errors="replace").read()
    mod = re.search(r"swpair module github\.com/goceleris/celeris (\S+)", txt)
    mod = mod and mod.group(1)
    go = re.search(r"celeris: built with (\S+) (\S+)", txt)
    bad = []
    if re.search(r"(?m)^panic:|\bpanic: |fatal error:", txt):
        bad.append("panic in server.log")
    for rc, attempt in re.findall(r"\[respawn\] SUT exited rc=(-?\d+) \(attempt (\d+)\)", txt):
        if rc != "0" or attempt != "0":
            bad.append("server respawned (rc=%s attempt %s)" % (rc, attempt))
    if spec["pin"] == "v1.5.11":
        bad = harness_kill(txt, bad)
        ok = mod == spec["pin"]
    else:
        ok = bool(mod) and (mod == spec["pin"] or mod.endswith("-" + spec["pin"].rsplit("-", 1)[1]))
    if not ok:
        bad.append("module line %r, want %s" % (mod, spec["pin"]))
    said = {}
    for k, v in re.findall(r"\b(pinned|loops|workers)=(\d+)", txt):
        said.setdefault(k, set()).add(int(v))
    counts = said.get("loops", set()) | said.get("workers", set())
    if host == "msr1":
        if counts != {12}:
            bad.append("log states loops/workers %s, want 12" % sorted(counts))
        if spec.get("diag") is not False and spec["allcpu"] and "DIAGNOSTIC allcpu" not in txt:
            bad.append("no DIAGNOSTIC allcpu line")
        if spec["allcpu"] and "SO_ATTACH_REUSEPORT_CBPF" in txt:
            bad.append("capacity weighting line in an all-CPU arm")
    elif not counts:
        bad.append("log states no loop count")
    m = LAYOUT_RE.search(txt)
    said = "; ".join("%s=%s" % (k, ",".join(map(str, sorted(v)))) for k, v in said.items())
    return go and go.group(1), bad, said, m and (m.group(1), list(m.groups()[1:]))


def load(cfg, host, d, gos, lgs, out):
    raws = [p for p in glob.glob(os.path.join(glob.escape(d), "**", "raw", "*.json"), recursive=True) if "cluster-rescued" not in p and "host-sampler" not in p]
    if len(raws) != 1:
        raise Refused("%s: %d raw/<host>.json files, want 1" % (d, len(raws)))
    raw = json.load(open(raws[0]))
    if raw.get("host") != host or os.path.basename(raws[0]) != host + ".json":
        raise Refused("%s: the run names host %r, the read is for %r" % (d, raw.get("host"), host))
    bench = os.path.dirname(os.path.dirname(raws[0]))
    known = {c["name"]: c for c in s.columns(cfg, host)}
    name_re = re.compile(r"(?<![a-z])(sw[vz]-(?:arm64|amd64)-\d\d-(?:ep|ad)-(?:w[123]|p[a-z0-9]+)-[a-z0-9]+)$")
    logs, obs, layout = {}, {}, {}
    for p in glob.glob(os.path.join(glob.escape(bench), "**", "server.log"), recursive=True):
        m = name_re.search(os.path.basename(os.path.dirname(p)))
        if not m:
            continue
        col = m.group(1)
        if col not in known:
            raise Refused("%s: %s is not a column of %s's queue %s" % (d, col, host, cfg["label"]))
        if col in logs:
            raise Refused("%s: two server.log files for column %s" % (d, col))
        c = known[col]
        if c["profile"]:
            continue
        spec = cfg["hosts"][host]["arms"][c["arm"]]
        logs[col] = log_facts(p, host, c["arm"], spec)
        if spec["kind"] == "ctl":
            layout[col] = (c["arm"], spec["seed"], logs[col][3])
    for cell_rec in raw.get("cells", []):
        col = str(cell_rec.get("competitor"))
        m = name_re.search(col)
        cell = cell_rec.get("scenario")
        if not m:
            continue
        col = m.group(1)
        if col not in known:
            raise Refused("%s: %s is not a column of %s's queue %s" % (d, col, host, cfg["label"]))
        c = known[col]
        if c["profile"]:
            continue
        if cell not in c["cells"]:
            raise Refused("%s: column %s has no cell %s" % (d, col, cell))
        key = (c["eng"], cell, c["arm"], c["window"])
        if key in obs:
            raise Refused("%s: two observations of %s in %s" % (d, col, cell))
        lg = cell_rec.get("loadgen") or {}
        go, bad, said, _ = logs.get(col, (None, ["no server.log"], "", None))
        why = list(bad)
        reqs, errs, rate = lg.get("requests") or 0, lg.get("errors") or 0, lg.get("requests_per_sec")
        if cell_rec.get("status") != "ok":
            why.append("status %r" % cell_rec.get("status"))
        if reqs <= 0 or not rate:
            why.append("no requests")
        elif errs > ERR_MAX * reqs:
            why.append("errors %d of %d" % (errs, reqs))
        if col in logs:
            gos.add(go)
        if lg.get("loadgen_version"):
            lgs.add(lg["loadgen_version"])
        cpu = ((cell_rec.get("scenario_resources") or {}).get("summary") or {}).get("sut_process_cpu_pct")
        lat = lg.get("latency") or {}
        obs[key] = dict(rate=rate, p99=lat.get("p99"), max=lat.get("max"), cpu=(cpu / (rate / 1000.0) if cpu and rate else None), why=why, col=col, said=said, rep=False)
    out("run %s: celeris(raw) %s, %d observations" % (os.path.basename(os.path.normpath(d)), raw.get("celeris_version"), len(obs)))
    return obs, layout


def check_layout(layout, expected, arch, out):
    """DECLARATION-STEP.md section 3: every layout control logs its seed; one binary one set of addresses; two seeds differ; none is the unseeded build"""
    seen = {}
    for col, (arm, seed, got) in sorted(layout.items()):
        if got is None:
            raise Refused("column %s: no layout line in server.log" % col)
        if got[0] != str(seed):
            raise Refused("column %s: seed %s, want %s: the linker flag did not reach this binary" % (col, got[0], seed))
        if seen.setdefault(arm, got[1]) != got[1]:
            raise Refused("column %s: the addresses differ from another column of %s" % (col, arm))
        if got[1] == expected.get(arch):
            raise Refused("column %s: the addresses of the build WITHOUT -randlayout" % col)
    if len({tuple(a) for a in seen.values()}) != len(seen):
        raise Refused("two seeds show the same addresses: %s" % seen)
    out("layout: %d columns of %d layout controls, each with its seed, pairwise different, none the unseeded build" % (len(layout), len(seen)))


def broken(obs, eng, cell, arm):
    v = {w: obs[(eng, cell, arm, w)]["rate"] for w in (1, 2, 3) if (eng, cell, arm, w) in obs and not obs[(eng, cell, arm, w)]["why"]}
    if len(v) < 3:
        return set()
    return {w for w in v if v[w] < 0.5 * statistics.median([v[x] for x in v if x != w])}


def usable(obs, eng, cell, arm, q="rate"):
    br = broken(obs, eng, cell, arm)
    out = {w: obs[(eng, cell, arm, w)][q] for w in (1, 2, 3) if (eng, cell, arm, w) in obs and not obs[(eng, cell, arm, w)]["why"] and w not in br and obs[(eng, cell, arm, w)][q]}
    return out if len(out) >= 3 - min(len(br), 1) else None


def paired(obs, eng, cell, x, y):
    """(median over the common windows of rate(x)/rate(y) - 1, the per-window values) or None with fewer than two common windows"""
    a, b = usable(obs, eng, cell, x), usable(obs, eng, cell, y)
    if not a or not b:
        return None
    r = [a[w] / b[w] - 1 for w in sorted(a) if w in b]
    return (statistics.median(r), r) if len(r) >= 2 else None


def pc(x):
    return "%+.2f %%" % (x * 100)


def f(v, scale, fm):
    return "-" if v is None else fm % (v * scale)


def judge(cfg, host, obs, eng, cell, R, S, B, out):
    """DECLARATION-STEP.md section 5; returns the state line"""
    arms = cfg["hosts"][host]["arms"]
    if B > UNRESOLVED_ABOVE + 1e-12:
        return "NOT RESOLVED (band %.2f %%)" % (B * 100)
    G = 1 - R["main"]
    if G <= B:
        return "NO GAP (main %s of v1.5.11, inside the band %.2f %%)" % (pc(-G), B * 100)
    n = max(S, SMALL_MIN)
    T = G - n
    moves = {a: paired(obs, eng, cell, a, "main") for a, v in arms.items() if v["kind"] == "ctl"}
    if any(m is None for m in moves.values()):
        return "VOID (a layout control has no figure)"
    far = max(moves, key=lambda a: abs(moves[a][0]))
    X = abs(moves[far][0])
    out("layout controls against main: %s; largest %.2f %% (%s), gap G %.2f %%, line %.2f %%" % (", ".join("%s %s" % (a, pc(m[0])) for a, m in moves.items()), X * 100, far, G * 100, T * 100))
    parts = []
    carries = []
    for st in cfg["steps"]:
        if not st.get("before"):
            continue
        d = paired(obs, eng, cell, st["after"], st["before"])
        if d is None:
            return "VOID (step %s has no figure)" % st["name"]
        down = all(x < 0 for x in d[1])
        kind = "CARRIES" if down and d[0] <= -max(G / 3, n) + 1e-12 else "SMALL" if down and d[0] <= -n + 1e-12 else "NONE"
        out("step %s (%s): %s/%s %s per window [%s] -> %s (CARRIES at %s, SMALL at %s); R before %.3f, after %.3f; share of G %.0f %%" % (
            st["name"], st["sha"][:8], st["after"], st["before"], pc(d[0]), " ".join(pc(x) for x in d[1]), kind, pc(-max(G / 3, n)), pc(-n),
            R[st["before"]], R[st["after"]], -d[0] / G * 100))
        parts.append("%s %s %s" % (st["name"], kind, pc(d[0])))
        if kind == "CARRIES":
            carries.append(st["name"])
    if X >= T - 1e-12:
        return "PLACEMENT (%s moves %.2f %% with placement alone, the gap is %.2f %%: nobody changes code for it)%s" % (far, X * 100, G * 100, "; printed, not acted on: " + ", ".join(parts) if parts else "")
    if carries:
        return "STEP %s CARRIES (gap %.2f %%, layout moves at most %.2f %%; %s)" % (" and ".join(carries), G * 100, X * 100, ", ".join(parts))
    return "NO STEP (gap %.2f %%, layout moves at most %.2f %%; %s): halve" % (G * 100, X * 100, ", ".join(parts) or "no step arms in this round")


def halving_next(cfg, R, line, out):
    """the next halving interval: between neighbouring measured points of the history the one with the largest fall of R"""
    h = cfg.get("halving")
    if not h:
        return
    seq = [(h["lo"], h.get("lo_arm", "v1511"))] + [(p["pos"], p["arm"]) for p in h["points"]] + [(h["hi"], h.get("hi_arm", "main"))]
    falls = [(R[a] - R[b], lo, hi) for (lo, a), (hi, b) in zip(seq, seq[1:]) if a in R and b in R]
    if len(falls) != len(seq) - 1:
        out("halving: a point has no figure, no next interval")
        return
    fall, lo, hi = max(falls)
    if fall < line - 1e-12:
        out("halving: R along the history %s; SPREAD: the largest fall %.3f is under the line %.3f (max of G / 3 and n): halving stops, the figures go to the coordinator"
            % (", ".join("%d(%s) %.3f" % (p, a, R[a]) for p, a in seq), fall, line))
        return
    out("halving: R along the history %s; the largest fall %.3f is between positions %d and %d%s" % (
        ", ".join("%d(%s) %.3f" % (p, a, R[a]) for p, a in seq), fall, lo, hi,
        ": ONE MERGE, the step is position %d" % hi if hi - lo <= 1 else ": next round  bash add-step.sh --halve %d %d" % (lo, hi)))


def read(label, host, run, repeats, expected_path, out=print):
    cfg = s.load_config(label)
    arms = list(cfg["hosts"][host]["arms"])
    gos, lgs = set(), set()
    obs, layout = load(cfg, host, run, gos, lgs, out)
    if not obs:
        raise Refused("no observation of a lane column in %s" % run)
    cells, engines = s.HOSTS[host]["cells"], s.HOSTS[host]["engines"]
    flagged = {obs[(e, c, a, w)]["col"] for e in engines for c in cells for a in arms for w in broken(obs, e, c, a)}
    done = set()
    for d in repeats:
        again, lay2 = load(cfg, host, d, gos, lgs, out)
        cols = {o["col"] for o in again.values()}
        if cols - flagged:
            raise Refused("%s repeats columns that have no broken window: %s" % (d, sorted(cols - flagged)))
        if cols & done:
            raise Refused("a column is repeated twice: %s" % sorted(cols & done))
        done |= cols
        layout.update(lay2)
        for k, o in again.items():
            obs[k] = dict(o, rep=True)
        for k, o in list(obs.items()):
            if o["col"] in cols and k not in again:
                obs[k] = dict(o, why=o["why"] + ["missing in the repeat"])
    if len(gos) > 1:
        raise Refused("columns disagree on the Go toolchain: %s" % sorted(map(str, gos)))
    if len(lgs) > 1:
        raise Refused("columns disagree on the loadgen version: %s" % sorted(lgs))
    if not os.path.exists(expected_path):
        raise Refused("%s is missing: it is written by the validity run" % expected_path)
    check_layout(layout, json.load(open(expected_path)), s.HOSTS[host]["arch"], out)
    out("toolchain %s, loadgen %s; repeated columns: %s" % (sorted(map(str, gos)), sorted(lgs), sorted(done) or "none"))
    pending, summary = set(), []
    for eng in engines:
        for cell in cells:
            out("\n=== %s %s %s   (* broken window: under half the other two; r repeated)" % (host, s.ENGINES[eng], cell))
            out("%-6s %-26s %-21s %-21s %-21s %-34s %s" % ("arm", "rate k/s (w1 w2 w3)", "CPU %/1000 rps", "p99 ms", "longest ms", "server log", "invalid"))
            waiting = []
            for a in arms:
                v = [obs.get((eng, cell, a, w)) for w in (1, 2, 3)]
                br = broken(obs, eng, cell, a)
                waiting += [v[w - 1]["col"] for w in br if v[w - 1]["col"] not in done]
                why = ["w%d: %s" % (i + 1, "; ".join(o["why"]) if o else "missing") for i, o in enumerate(v) if o is None or o["why"]]
                marks = [("*" if i + 1 in br else "") + ("r" if o and o["rep"] else "") for i, o in enumerate(v)]
                out("%-6s %-26s %-21s %-21s %-21s %-34s %s" % (a, " ".join(f(o and o["rate"], 1e-3, "%.1f") + m for o, m in zip(v, marks)), " ".join(f(o and o["cpu"], 1, "%.2f") for o in v),
                    " ".join(f(o and o["p99"], 1e-6, "%.2f") for o in v), " ".join(f(o and o["max"], 1e-6, "%.0f") for o in v), next((o["said"] for o in v if o), "-"), " | ".join(why)))
            pending |= set(waiting)
            six = [usable(obs, eng, cell, a) for a in ("v1511", "twin")]
            if waiting:
                summary.append((eng, cell, "REPEAT PENDING"))
                continue
            if None in six:
                summary.append((eng, cell, "VOID (v1.5.11 or its twin has no figure)"))
                continue
            R = {}
            base = statistics.median([x for u in six for x in u.values()])
            for q in ("rate", "cpu", "p99"):
                qs = [usable(obs, eng, cell, a, q) for a in ("v1511", "twin")]
                if None in qs:
                    continue
                qb = statistics.median([x for u in qs for x in u.values()])
                for a in arms:
                    u = usable(obs, eng, cell, a, q)
                    if u:
                        R.setdefault(a, {})[q] = statistics.mean(u.values()) / qb
            out("base = median of the v1.5.11 and twin windows: %.1f k/s" % (base / 1e3))
            for a in arms:
                out("R %-6s %s" % (a, "   ".join("%s %s" % (q, "%.3f" % R[a][q] if q in R.get(a, {}) else "-") for q in ("rate", "cpu", "p99"))))
            S = max(abs(six[1][w] / six[0][w] - 1) for w in six[0] if w in six[1])
            B = max(FLOOR, S)
            out("twin band %.2f %% (twin spread %.2f %%)" % (B * 100, S * 100))
            p9 = [usable(obs, eng, cell, a, "p99") for a in ("v1511", "twin")]
            if None not in p9:
                out("p99 twin spread %.2f %% (p99 is judged by no rule)" % (max(abs(p9[1][w] / p9[0][w] - 1) for w in p9[0] if w in p9[1]) * 100))
            rr = {a: v["rate"] for a, v in R.items() if "rate" in v}
            if any(a not in rr for a in arms):
                summary.append((eng, cell, "VOID (no figure: %s)" % ", ".join(a for a in arms if a not in rr)))
                continue
            state = judge(cfg, host, obs, eng, cell, rr, S, B, out)
            out("READING %s %s: %s" % (s.ENGINES[eng], cell, state))
            halving_next(cfg, rr, max((1 - rr["main"]) / 3, max(S, SMALL_MIN)), out)
            summary.append((eng, cell, state))
    out("\n=== SUMMARY %s %s" % (host, label))
    for eng, cell, state in summary:
        out("%-24s %-12s %s" % (s.ENGINES[eng], cell, state))
    if pending:
        out("BROKEN WINDOWS: run these columns again, once:\n  python3 -I %s %s %s %s" % (os.path.join(HERE, "mk-step-repeat.py"), label, host, " ".join(sorted(pending))))
    if any(x[2].startswith(("VOID", "REPEAT", "NOT RESOLVED")) for x in summary):
        return 3
    return 1 if any(x[2].startswith(("STEP", "NO STEP")) for x in summary) else 0


def main(argv):
    repeats, expected = [], None
    while argv[:1] in (["--repeat"], ["--expected"]):
        if argv[0] == "--repeat":
            repeats.append(argv[1])
        else:
            expected = argv[1]
        argv = argv[2:]
    if len(argv) != 3 or argv[1] not in s.HOSTS:
        print(__doc__)
        return 2
    try:
        return read(argv[0], argv[1], argv[2], repeats, expected or os.path.join(HERE, "layout-expected-%s.json" % argv[0]))
    except Refused as e:
        print("REFUSED: %s" % e)
        return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
