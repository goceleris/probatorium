#!/usr/bin/env python3
"""pair-read-wide-x.py: a copy of pair-read-wide-ep2.py (coordinator msg_18e1a7e9c9e7) on wide_common_x, with a third mode for the loop-count split on msr1 epoll: python3 -I pair-read-wide-x.py --tri msr1 RUNDIR reads the three arms v1.5.11 (v), main as it starts (m) and main with Workers = 12 (x). The first two modes are unchanged (--repeat takes SEEDS@RUNDIR as before). pair-read-wide-ep2.py: a copy of pair-read-wide-ep.py (coordinator msg_145155b335a4) on wide_common_ep2 (two more cells) with two more bars, msr1 epoll get-simple-512c 0.92 and get-simple-1024c 0.90 (item 108, AMENDMENT-L05-F7Z-20261226.md section 4). Else unchanged. pair-read-wide-ep.py: a copy of pair-read-wide-ad2.py (coordinator msg_e5371f303fdd) with one more bar, msr1 epoll get-simple-256c 0.95 (item 108, AMENDMENT-L05-F7Z-20261226.md section 4). Else unchanged. pair-read-wide-ad2.py: a copy of pair-read-wide.py (coordinator msg_7efa5f8928de). In --repeat mode every RUNDIR carries its seeds: SEEDS@RUNDIR, SEEDS the digits, e.g. 1234@dir 5678@dir2. The seeds of all runs are read together (4 of 4, or 6 of 8). Else the same rule and bars. Original: pair-read-wide.py.
pair-read-wide.py: the readers of the Saturday wide look (DECLARATION-WIDE.md).
usage: python3 -I pair-read-wide.py HOST RUNDIR...              first pass (the SATX<arch>-ad runs, one or both)
       python3 -I pair-read-wide.py --repeat HOST RUNDIR...     link-order repeats (SATX<arch>-rep-* runs)
HOST: msa2-server or msr1. exit: 0 nothing flagged (repeat: nothing confirmed or untold); 1 a cell to repeat (repeat: a LOSS or NOT TOLD);
3 nothing flagged but a cell is VOID; 2 REFUSED."""
import glob, importlib.util, json, math, os, re, statistics, sys

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import wide_common_x as wc

spec_ = importlib.util.spec_from_file_location("step", os.path.join(os.path.dirname(HERE), "common", "pair-read-step.py"))
step = importlib.util.module_from_spec(spec_)
spec_.loader.exec_module(step)  # log_facts (module line, respawn rule keyed on the pin, panic, loop count, layout line), ERR_MAX, Refused
Refused = step.Refused

LOSS = -0.02
# A bar is the lowest accepted ratio main / v1.5.11 of a cell (DECLARATION-WIDE.md section 4); a cell is repeated when its median reads BELOW it.
# Without a bar: the earlier rule, D <= -2.00 %. Bars: item 133 (the short stream) and item 108 (arm64 plain GET at 256 connections), Adaptive only tonight.
BARS = {("msa2-server", "ad", "sw-short"): 0.934, ("msr1", "ad", "sw-short"): 1.00, ("msr1", "ad", "get-simple-256c"): 1.00, ("msr1", "ep", "get-simple-256c"): 0.95, ("msr1", "ep", "get-simple-512c"): 0.92, ("msr1", "ep", "get-simple-1024c"): 0.90}


def below(host, eng, cell, D):
    """(is it a loss to repeat, the label of a cell that is not)"""
    b = BARS.get((host, eng, cell))
    if b is None:
        return D <= LOSS + 1e-12, "no loss over 2 %"
    return D < b - 1 - 1e-12, "not below its bar %.3f" % b
TOOLCHAIN = "go1.27.4"
LOOPS_MSR1 = {"v": {12}, "t": {12}, "m": {8}, "x": {12}}
MIN_N = {4: 4, 8: 6}  # link orders that must count, by link orders run
T95 = {4: 3.182, 6: 2.571, 7: 2.447, 8: 2.365}
NAME = {False: re.compile(r"(?<![a-z])(satw-(?:amd64|arm64)-\d{3}-(?:ad|ep|io)-w[123]-[vmt])$"),
        True: re.compile(r"(?<![a-z])(satr-(?:amd64|arm64)-\d{3}-(?:ad|ep|io)-w[123]-[vmx][1-8])$")}


def load(host, d, repeat, gos, lgs, out, obs, layout, seen, seeds=None, tri=False):
    raws = [p for p in glob.glob(os.path.join(glob.escape(d), "**", "raw", "*.json"), recursive=True) if "cluster-rescued" not in p and "host-sampler" not in p]
    if len(raws) != 1:
        raise Refused("%s: %d raw/<host>.json files, want 1" % (d, len(raws)))
    raw = json.load(open(raws[0]))
    if raw.get("host") != host or os.path.basename(raws[0]) != host + ".json":
        raise Refused("%s: the run names host %r, the read is for %r" % (d, raw.get("host"), host))
    bench = os.path.dirname(os.path.dirname(raws[0]))
    known = {c["name"]: c for c in (wc.tri_columns(host) if tri else wc.repeat_columns(host, seeds) if repeat else wc.columns(host))}
    logs = {}
    for p in glob.glob(os.path.join(glob.escape(bench), "**", "server.log"), recursive=True):
        m = NAME[repeat].search(os.path.basename(os.path.dirname(p)))
        if not m:
            continue
        col = m.group(1)
        if col not in known or col in seen:
            raise Refused("%s: column %s is not of %s's run, or has two server.log files" % (d, col, host))
        seen.add(col)
        c = known[col]
        go, bad, said, lay = step.log_facts(p, "msa2-server", c["arm"], dict(pin=c["pin"], allcpu=False, kind="ctl"))  # any loop count here, msr1's below
        txt = open(p, errors="replace").read()
        if "DIAGNOSTIC" in txt:
            bad.append("a DIAGNOSTIC line in an as-shipped arm")
        if host == "msr1":
            n = {int(x) for x in re.findall(r"\b(?:loops|workers)=(\d+)", txt)}
            if n and n != LOOPS_MSR1[c["arm"]]:
                bad.append("log states loops/workers %s, want %s" % (sorted(n), sorted(LOOPS_MSR1[c["arm"]])))
        logs[col] = (go, bad)
        layout[os.path.basename(os.path.normpath(d)) + "/" + col] = (c, lay)
    n = 0
    for rec in raw.get("cells", []):
        m = NAME[repeat].search(str(rec.get("competitor")))
        cell = rec.get("scenario")
        if not m or cell not in wc.CELLS:
            continue
        col = m.group(1)
        if col not in known:
            raise Refused("%s: %s is not a column of %s's run" % (d, col, host))
        c = known[col]
        key = (c["eng"], cell, c["arm"], c.get("seed", 0), c["window"])
        if key in obs:
            raise Refused("%s: two observations of %s in %s" % (d, col, cell))
        lg = rec.get("loadgen") or {}
        go, bad = logs.get(col, (None, ["no server.log"]))
        why = list(bad)
        reqs, errs, rate = lg.get("requests") or 0, lg.get("errors") or 0, lg.get("requests_per_sec")
        if rec.get("status") != "ok":
            why.append("status %r" % rec.get("status"))
        if reqs <= 0 or not rate:
            why.append("no requests")
        elif errs > step.ERR_MAX * reqs:
            why.append("errors %d of %d" % (errs, reqs))
        if col in logs:
            gos.add(go)
        if lg.get("loadgen_version"):
            lgs.add(lg["loadgen_version"])
        cpu = ((rec.get("scenario_resources") or {}).get("summary") or {}).get("sut_process_cpu_pct")
        lat = lg.get("latency") or {}
        obs[key] = dict(rate=rate, p99=lat.get("p99"), cpu=(cpu / (rate / 1000.0) if cpu and rate else None), why=why)
        n += 1
    out("run %s: celeris(raw) %s, %d observations" % (os.path.basename(os.path.normpath(d)), raw.get("celeris_version"), n))


def usable(obs, eng, cell, arm, seed, q="rate"):
    """{window: value} of the windows that are valid and not BROKEN (under half the median of the same column arm's other windows)"""
    v = {w: obs[(eng, cell, arm, seed, w)] for w in wc.WINDOWS if (eng, cell, arm, seed, w) in obs and not obs[(eng, cell, arm, seed, w)]["why"]}
    r = {w: o["rate"] for w, o in v.items()}
    br = {w for w in r if len(r) == 3 and r[w] < 0.5 * statistics.median([r[x] for x in r if x != w])}
    return {w: o[q] for w, o in v.items() if w not in br and o[q]}


def ratios(obs, eng, cell, q):
    """per window: main over the mean of v1.5.11 and its twin (the first pass)"""
    v, t, m = (usable(obs, eng, cell, a, 0, q) for a in ("v", "t", "m"))
    out = {}
    for w in m:
        base = [x[w] for x in (v, t) if w in x]
        if base:
            out[w] = m[w] / statistics.mean(base) - 1
    return out, v, t, m


def pc(x):
    return "%+.2f %%" % (x * 100)


def first_cell(obs, eng, cell, host):
    """(state, D or None, twin spread or None)"""
    d, v, t, m = ratios(obs, eng, cell, "rate")
    s = max((abs(t[w] / v[w] - 1) for w in t if w in v), default=None)
    bad = {a: sum(1 for w in wc.WINDOWS if (eng, cell, a, 0, w) not in obs or obs[(eng, cell, a, 0, w)]["why"]) for a in ("v", "t", "m")}
    if bad["m"] >= 2 and bad["v"] == 0 and bad["t"] == 0:
        return "REPEAT: MAIN FAILS (%d of 3 windows invalid on main, none on v1.5.11)" % bad["m"], None, s
    if len(d) < 2:
        return "VOID (fewer than 2 usable windows)", None, s
    D = statistics.median(d.values())
    lost, label = below(host, eng, cell, D)
    if lost:
        inside = s is not None and -D <= s
        return "REPEAT: loss %s%s" % (pc(D), " (inside the twin's spread %.2f %%)" % (s * 100) if inside else ""), D, s
    return label, D, s


def read_first(host, obs, out):
    summary, flagged, void = [], {}, {}
    for eng in wc.ENGINES:
        for cell in wc.CELLS:
            if not any(k[0] == eng and k[1] == cell for k in obs):
                if any(k[0] == eng for k in obs):
                    summary.append((eng, cell, "VOID (no observation)", None, None))
                    void.setdefault(eng, []).append(cell)
                continue
            state, D, s = first_cell(obs, eng, cell, host)
            summary.append((eng, cell, state, D, s))
            out("\n=== %s %s %s   (w1 w2 w3)" % (host, wc.ENGINES[eng], cell))
            for a in ("v", "t", "m"):
                o = [obs.get((eng, cell, a, 0, w)) for w in wc.WINDOWS]
                out("%-2s k/s %s   %s" % (a, " ".join("-" if not x or not x["rate"] else "%.1f" % (x["rate"] / 1e3) for x in o),
                                          " | ".join("w%d: %s" % (w, "; ".join(x["why"]) if x else "missing") for w, x in zip(wc.WINDOWS, o) if x is None or x["why"])))
            for q, what in (("cpu", "server CPU per request"), ("p99", "p99")):
                r = ratios(obs, eng, cell, q)[0]
                if r:
                    out("   %s, main against v1.5.11: %s (reported, median of windows)" % (what, pc(statistics.median(r.values()))))
            if state.startswith("REPEAT"):
                flagged.setdefault(eng, []).append(cell)
            elif state.startswith("VOID"):
                void.setdefault(eng, []).append(cell)
    if not summary:
        raise Refused("no observation")
    out("\n=== SUMMARY %s: main 96196bb0 against v1.5.11, rate, first pass (one link order each, as linked)" % host)
    out("%-24s %-26s %-10s %-10s %s" % ("engine", "cell", "main/v1", "twin", "state"))
    for eng, cell, state, D, s in summary:
        out("%-24s %-26s %-10s %-10s %s" % (wc.ENGINES[eng], cell, "-" if D is None else pc(D), "-" if s is None else "%.2f %%" % (s * 100), state))
    again = {e: flagged.get(e, []) + void.get(e, []) for e in wc.ENGINES if flagged.get(e) or void.get(e)}
    if again:
        out("REPEAT WITH LINK ORDERS (today):")
        for eng, cells in again.items():
            out("  python3 -I %s %s %s %s" % (os.path.join(HERE, "mk-wide-repeat.py"), host, eng, ",".join(cells)))
    return 1 if flagged else 3 if void else 0


def read_repeat(host, obs, layout, out, seeds):
    seen = {}
    for col, (c, got) in sorted(layout.items()):
        if got is None:
            raise Refused("column %s: no layout line in server.log" % col)
        if got[0] != str(c["seed"]):
            raise Refused("column %s: seed %s, want %d: the linker flag did not reach this binary" % (col, got[0], c["seed"]))
        if seen.setdefault((c["arm"], c["seed"]), got[1]) != got[1]:
            raise Refused("column %s: the addresses differ from another column of the same binary" % col)
    for arm in ("v", "m"):
        a = [tuple(x) for (l, _), x in seen.items() if l == arm]
        if len(set(a)) != len(a):
            raise Refused("two seeds of arm %s show the same addresses" % arm)
    out("layout: %d columns, %d binaries, seeds as named, pairwise different within an arm" % (len(layout), len(seen)))
    h, summary, code = wc.HOSTS[host], [], 0
    need = MIN_N[len(seeds)]
    for eng in wc.ENGINES:
        for cell in wc.CELLS:
            if not any(k[0] == eng and k[1] == cell for k in obs):
                continue
            d = {}
            for k in seeds:
                v, m = usable(obs, eng, cell, "v", k), usable(obs, eng, cell, "m", k)
                r = [m[w] / v[w] - 1 for w in m if w in v]
                if len(r) >= 2:
                    d[k] = statistics.median(r)
            if len(d) < need:
                summary.append((eng, cell, "VOID (%d link orders count, want %d)" % (len(d), need)))
                code = code or 3
                continue
            D, half = statistics.mean(d.values()), T95[len(d)] * statistics.stdev(d.values()) / math.sqrt(len(d))
            lost, _ = below(host, eng, cell, D)
            thr = BARS.get((host, eng, cell), 1 + LOSS) - 1
            what = "LOSS" if lost and D + half < 0 else "CLEARED" if D - half > thr else "NOT TOLD"
            code = 1 if what != "CLEARED" else code
            summary.append((eng, cell, "%s  %s, 95 %% range %s to %s, n %d" % (what, pc(D), pc(D - half), pc(D + half), len(d))))
    if not summary:
        raise Refused("no observation")
    out("\n=== SUMMARY %s: main 96196bb0 against v1.5.11 over link orders (rate)" % host)
    for eng, cell, state in summary:
        out("%-24s %-26s %s" % (wc.ENGINES[eng], cell, state))
    return code


PLACEMENT = ("PLACEMENT LIMIT: main with Workers 12 runs 12 loops wrapped over main's 8 fast cores (celeris config.go: a Workers above the non-little CPUs wraps loops over them), "
             "not v1.5.11's 12 loops over all 12 cores, and the pin policy of #973 differs too. So main-8 against main-12 isolates the loop count under main's placement; "
             "v1.5.11 against main-12 still holds the placement difference and the per-request cost together.")


def read_tri(host, obs, layout, out):
    seen = {}
    for col, (c, got) in sorted(layout.items()):
        if got is None:
            raise Refused("column %s: no layout line in server.log" % col)
        if got[0] != str(c["seed"]):
            raise Refused("column %s: seed %s, want %d: the linker flag did not reach this binary" % (col, got[0], c["seed"]))
        if seen.setdefault((c["arm"], c["seed"]), got[1]) != got[1]:
            raise Refused("column %s: the addresses differ from another column of the same binary" % col)
    for arm in ("v", "m", "x"):
        a = [tuple(x) for (l, _), x in seen.items() if l == arm]
        if len(set(a)) != len(a):
            raise Refused("two seeds of arm %s show the same addresses" % arm)
    out("layout: %d columns, arms v, m, x, seeds as named, pairwise different within an arm" % len(layout))
    h, need, code, summary = wc.HOSTS[host], 6, 0, []
    for eng in wc.ENGINES:
        for cell in wc.CELLS:
            if not any(k[0] == eng and k[1] == cell for k in obs):
                continue
            for what, a, b in (("main-8 against v1.5.11", "m", "v"), ("main-12 against v1.5.11", "x", "v"), ("main-12 against main-8", "x", "m")):
                d = {}
                for k in h["seeds"]:
                    num, den = usable(obs, eng, cell, a, k), usable(obs, eng, cell, b, k)
                    r = [num[w] / den[w] - 1 for w in num if w in den]
                    if len(r) >= 2:
                        d[k] = statistics.median(r)
                if len(d) < need:
                    summary.append((eng, cell, what, "VOID (%d link orders count, want %d)" % (len(d), need)))
                    code = code or 3
                    continue
                D, half = statistics.mean(d.values()), T95[len(d)] * statistics.stdev(d.values()) / math.sqrt(len(d))
                line = "%s, 95 %% range %s to %s, n %d" % (pc(D), pc(D - half), pc(D + half), len(d))
                if a == "m" and b == "v":
                    lost, _ = below(host, eng, cell, D)
                    thr = BARS.get((host, eng, cell), 1 + LOSS) - 1
                    label = "LOSS" if lost and D + half < 0 else "CLEARED" if D - half > thr else "NOT TOLD"
                    code = 1 if label != "CLEARED" else code
                    line = "%s  %s (bar line %s)" % (label, line, pc(thr))
                else:
                    line = "reported, no bar  " + line
                summary.append((eng, cell, what, line))
    if not summary:
        raise Refused("no observation")
    out("\n=== SUMMARY %s: loop-count split, rate, link orders" % host)
    for eng, cell, what, line in summary:
        out("%-24s %-18s %-26s %s" % (wc.ENGINES[eng], cell, what, line))
    out("\n" + PLACEMENT)
    return code


def main(argv, out=print):
    tri = argv[:1] == ["--tri"]
    repeat = tri or argv[:1] == ["--repeat"]
    if repeat:
        argv = argv[1:]
    if len(argv) < 2 or argv[0] not in wc.HOSTS:
        print(__doc__)
        return 2
    host = argv[0]
    try:
        gos, lgs, obs, layout = set(), set(), {}, {}
        allseeds = []
        for a in argv[1:]:
            if tri:
                load(host, a, True, gos, lgs, out, obs, layout, set(), None, True)
            elif repeat:
                if "@" not in a or not a.split("@", 1)[0].isdigit():
                    raise Refused("repeat read: give every run as SEEDS@RUNDIR, got %r" % a)
                sd, d = a.split("@", 1)
                sd = tuple(int(x) for x in sd)
                allseeds += sd
                load(host, d, repeat, gos, lgs, out, obs, layout, set(), sd)
            else:
                load(host, a, repeat, gos, lgs, out, obs, layout, set())
        if repeat and not tri and (len(set(allseeds)) != len(allseeds) or len(allseeds) not in MIN_N):
            raise Refused("seeds %s: each seed once, 4 or 8 in all" % allseeds)
        if gos != {TOOLCHAIN}:
            raise Refused("toolchain %s, declared %s for every column" % (sorted(map(str, gos)), TOOLCHAIN))
        if len(lgs) > 1:
            raise Refused("columns disagree on the loadgen version: %s" % sorted(lgs))
        out("toolchain %s, loadgen %s" % (TOOLCHAIN, sorted(lgs)))
        return read_tri(host, obs, layout, out) if tri else read_repeat(host, obs, layout, out, tuple(sorted(allseeds))) if repeat else read_first(host, obs, out)
    except Refused as e:
        print("REFUSED: %s" % e)
        return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
