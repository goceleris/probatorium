#!/usr/bin/env python3
"""pair-read-cc.py: the reader of the chain-cell rate-limit-key run on msa2-server Adaptive (DECLARATION-CC.md).
usage: python3 -I pair-read-cc.py RUNDIR
exit: 0 read; 3 a figure is VOID; 2 REFUSED."""
import glob, importlib.util, json, math, os, re, statistics, sys

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import cc_common as cc

common = os.path.join(HERE, "..", "..", "STREAMCOST-20261225", "common")
if not os.path.isdir(common):
    common = os.path.join(HERE, "..", "common")
spec_ = importlib.util.spec_from_file_location("step", os.path.join(common, "pair-read-step.py"))
step = importlib.util.module_from_spec(spec_)
spec_.loader.exec_module(step)  # log_facts (module line, respawn rule keyed on the pin, panic, loop count, layout line), ERR_MAX, Refused
Refused = step.Refused

LOSS, T4, TOOLCHAIN = -0.02, 3.182, "go1.27.4"
NAME = re.compile(r"(?<![a-z])(satk-amd64-\d{3}-ad-w[123]-(?:[vwmk][1-4]|t1))$")\nKEYLINE = re.compile(r"celeris: chaincount engine=(\S+) ratelimit_key=(\S+) burst=(\d+)")


def load(d, out):
    raws = [p for p in glob.glob(os.path.join(glob.escape(d), "**", "raw", "*.json"), recursive=True) if "cluster-rescued" not in p and "host-sampler" not in p]
    if len(raws) != 1:
        raise Refused("%s: %d raw/<host>.json files, want 1" % (d, len(raws)))
    raw = json.load(open(raws[0]))
    if raw.get("host") != cc.HOST or os.path.basename(raws[0]) != cc.HOST + ".json":
        raise Refused("%s: the run names host %r" % (d, raw.get("host")))
    bench = os.path.dirname(os.path.dirname(raws[0]))
    known = {c["name"]: c for c in cc.columns()}
    logs, obs, gos, lgs, seen = {}, {}, set(), set(), {}
    for p in glob.glob(os.path.join(glob.escape(bench), "**", "server.log"), recursive=True):
        m = NAME.search(os.path.basename(os.path.dirname(p)))
        if not m:
            continue
        col = m.group(1)
        if col not in known or col in logs:
            raise Refused("column %s is not of this run, or has two server.log files" % col)
        c = known[col]
        go, bad, said, lay = step.log_facts(p, cc.HOST, c["arm"], dict(pin=c["pin"], allcpu=False, kind="ctl"))
        txt = open(p, errors="replace").read()
        if "DIAGNOSTIC" in txt:
            bad.append("a DIAGNOSTIC line")
        want_key = [(c["arg"], cc.KEY[cc.letter(c["arm"])], "1000000")]
        if KEYLINE.findall(txt) != want_key:
            bad.append("chaincount line %s, want %s" % (KEYLINE.findall(txt) or "missing", want_key))
        logs[col] = (go, bad)
        arm, seed = ("v" if cc.letter(c["arm"]) in "vw" else "m"), cc.seed(c["arm"])
        if lay is None:
            raise Refused("column %s: no layout line" % col)
        if lay[0] != str(seed):
            raise Refused("column %s: seed %s, want %d: the linker flag did not reach this binary" % (col, lay[0], seed))
        if seen.setdefault((arm, seed), lay[1]) != lay[1]:
            raise Refused("column %s: the addresses differ from another column of the same binary" % col)
    for arm in "vm":
        a = [tuple(x) for (l, _), x in seen.items() if l == arm]
        if len(set(a)) != len(a):
            raise Refused("two seeds of arm %s show the same addresses" % arm)
    for rec in raw.get("cells", []):
        m = NAME.search(str(rec.get("competitor")))
        cell = rec.get("scenario")
        if not m or cell != cc.CELL:
            continue
        col = m.group(1)
        if col not in known:
            raise Refused("%s is not a column of this run" % col)
        c = known[col]
        key = (cell, c["arm"], c["window"])
        if key in obs:
            raise Refused("two observations of %s in %s" % (col, cell))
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
    if not obs:
        raise Refused("no observation of a column of this run")
    if gos != {TOOLCHAIN}:
        raise Refused("toolchain %s, declared %s" % (sorted(map(str, gos)), TOOLCHAIN))
    if len(lgs) > 1:
        raise Refused("columns disagree on the loadgen version: %s" % sorted(lgs))
    out("run %s: celeris(raw) %s, %d observations, %d binaries, toolchain %s, loadgen %s" % (os.path.basename(os.path.normpath(d)), raw.get("celeris_version"), len(obs), len(seen), TOOLCHAIN, sorted(lgs)))
    return obs


def usable(obs, cell, arm, q="rate"):
    v = {w: obs[(cell, arm, w)] for w in cc.WINDOWS if (cell, arm, w) in obs and not obs[(cell, arm, w)]["why"]}
    r = {w: o["rate"] for w, o in v.items()}
    br = {w for w in r if len(r) == 3 and r[w] < 0.5 * statistics.median([r[x] for x in r if x != w])}
    return {w: o[q] for w, o in v.items() if w not in br and o[q]}


def against(obs, cell, x, y, q="rate"):
    """(mean, half-width, {seed: d}) of arm x against arm y over the four link orders, or None"""
    d = {}
    for k in cc.SEEDS:
        a, b = usable(obs, cell, "%s%d" % (x, k), q), usable(obs, cell, "%s%d" % (y, k), q)
        r = [a[w] / b[w] - 1 for w in a if w in b]
        if len(r) >= 2:
            d[k] = statistics.median(r)
    if len(d) < len(cc.SEEDS):
        return None
    return statistics.mean(d.values()), T4 * statistics.stdev(d.values()) / math.sqrt(len(d)), d


def pc(x):
    return "%+.2f %%" % (x * 100)


def rng(r):
    return "%s, 95 %% range %s to %s" % (pc(r[0]), pc(r[0] - r[1]), pc(r[0] + r[1]))


PAIRS = (("k", "m", "THE SHARED BUCKET'S SHARE: main keyed per connection against main as shipped"),
         ("k", "w", "WHAT IS LEFT: the KeyFunc pair, main against v1.5.11"),
         ("m", "v", "as shipped: main against v1.5.11"),
         ("w", "v", "control: v1.5.11 with the KeyFunc against v1.5.11 as shipped (both key per connection)"))


def read(run, out=print):
    obs = load(run, out)
    cell, code, summary = cc.CELL, 0, []
    out("\n=== %s %s %s   (w1 w2 w3)" % (cc.HOST, cc.ENGINE, cell))
    for arm in sorted({c["arm"] for c in cc.columns()}):
        o = [obs.get((cell, arm, w)) for w in cc.WINDOWS]
        out("%-3s k/s %s   %s" % (arm, " ".join("-" if not x or not x["rate"] else "%.1f" % (x["rate"] / 1e3) for x in o),
                                  " | ".join("w%d: %s" % (w, "; ".join(x["why"]) if x else "missing") for w, x in zip(cc.WINDOWS, o) if x is None or x["why"])))
    res = {}
    for x, y, title in PAIRS:
        r = against(obs, cell, x, y)
        res[(x, y)] = r
        if r is None:
            summary.append((title, "VOID (fewer than 4 counting link orders)"))
            code = 3
            continue
        out("%s (rate): %s, n 4; link orders %s" % (title, rng(r), " ".join(pc(r[2][k]) for k in sorted(r[2]))))
        for q, what in (("cpu", "server CPU per request"), ("p99", "p99")):
            c = against(obs, cell, x, y, q)
            if c:
                out("   %s: %s (reported)" % (what, rng(c)))
        summary.append((title, rng(r)))
    t, v = usable(obs, cell, "t1"), usable(obs, cell, "v1")
    out("twin (v1.5.11 link order 1 again), per window: %s" % " ".join(pc(t[w] / v[w] - 1) for w in t if w in v))
    out("\n=== SUMMARY %s Adaptive %s, 4 link orders, rate" % (cc.HOST, cell))
    for title, what in summary:
        out("%-92s %s" % (title, what))
    left, gap, share = res.get(("k", "w")), res.get(("m", "v")), res.get(("k", "m"))
    if left:
        mean, half = left[0], left[1]
        out("what is left: %s" % ("LOSS" if mean <= LOSS + 1e-12 and mean + half < 0 else "CLEARED" if mean - half > LOSS else "NOT TOLD"))
    if gap and share and gap[0] + gap[1] < 0:
        out("for scale: the share is %+.0f %% of the as-shipped gap of %.2f %% (point figures, no range)" % (share[0] / -gap[0] * 100, -gap[0] * 100))
    return code


def main(argv, out=print):
    if len(argv) != 1:
        print(__doc__)
        return 2
    try:
        return read(argv[0], out)
    except Refused as e:
        print("REFUSED: %s" % e)
        return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
