#!/usr/bin/env python3
"""pair-read-wide-x-synth-test.py FRESH_DIR: pair-read-wide-x.py (seeds given as SEEDS@RUNDIR) on made-up runs, for SATXamd64-rep-ad2 (DECLARATION-WIDE-AD2.md). No real data. Runs on the hosted runner."""
import contextlib, importlib.util, io, json, os, sys

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location("rd", os.path.join(HERE, "pair-read-wide-x.py"))
rd = importlib.util.module_from_spec(spec)
spec.loader.exec_module(rd)
wc = rd.wc
top = sys.argv[1]
os.mkdir(top)
M, R = "msa2-server", "msr1"


def make(name, host, f, repeat=False, group=None, cells=None, engines=None, errs=(), loops=None, go="go1.27.4", seeds=None, seedset=None, badseeds=(), tri=False):
    """f(eng, cell, arm, seed, window) = rate / 100k; errs = set of (eng, cell, arm, window) with 1 % errors"""
    bench = os.path.join(top, name, "benchmark-tier-results-1", "r")
    os.makedirs(os.path.join(bench, "raw"))
    cols = wc.tri_columns(host) if tri else wc.repeat_columns(host, seedset) if repeat else wc.columns(host)
    out = []
    for i, c in enumerate(cols):
        if (group and c.get("group") != group) or (engines and c["eng"] not in engines):
            continue
        k = c.get("seed", 0)
        n = (loops or {}).get(c["arm"], 16 if host == M else {"v": 12, "t": 12, "m": 8, "x": 12}[c["arm"]])
        lines = ["celeris: built with %s linux/x" % go, "celeris: swpair module github.com/goceleris/celeris %s" % c["pin"], "engine listening loops=%d" % n]
        if repeat:
            a = ["0x%x" % ((ord(c["arm"]) << 24) + ((seeds or {}).get(c["name"], k) << 12) + j) for j in range(5)]
            lines.append("celeris: swpair layout seed=%s StreamWriter=%s String=%s WriteHeader=%s Write=%s Close=%s" % (((seeds or {}).get(c["name"], k),) + tuple(a)))
        lines += ["celeris: signal received, shutting down", "[respawn] SUT exited rc=%d (attempt 0) at 00:00:00" % (137 if c["arm"] not in ("m", "x") else 0)]
        cd = os.path.join(bench, "x", "%03d-%s" % (i, c["name"]))
        os.makedirs(cd)
        open(os.path.join(cd, "server.log"), "w").write("\n".join(lines) + "\n")
        for cell in cells or wc.CELLS:
            rate = 100000.0 * f(c["eng"], cell, c["arm"], k, c["window"])
            e = 10000 if (c["eng"], cell, c["arm"], c["window"]) in errs or (c["arm"] == "m" and k in badseeds) else 0
            out.append({"competitor": c["name"], "scenario": cell, "status": "ok", "loadgen": {"requests": 1000000, "errors": e, "requests_per_sec": rate, "loadgen_version": "v1.4.16",
                                                                                           "latency": {"p99": 600000}}})
    json.dump({"host": host, "celeris_version": "x", "cells": out}, open(os.path.join(bench, "raw", host + ".json"), "w"))
    return os.path.join(top, name)


def run(*argv):
    b = io.StringIO()
    with contextlib.redirect_stdout(b):
        rc = rd.main(list(argv))
    return rc, b.getvalue()


fails = []


def want(what, ok, text=""):
    print("%s %s" % ("ok  " if ok else "FAIL", what))
    if not ok:
        fails.append(what)
        print(text[-2500:])


def world(loss=None, twin=0.0, cellm=None):
    """main = v x (1 + loss[(eng, cell)]); the twin is off by +/- twin"""
    loss = loss or {}

    def f(eng, cell, arm, k, w):
        if arm == "m":
            return 1.0 + loss.get((eng, cell), 0.0)
        if arm == "t":
            return 1.0 + twin * (1 if w % 2 else -1)
        return 1.0
    return f


def nolosses(t):
    return summary(t).count("no loss over 2 %") + summary(t).count("not below its bar")


def summary(t):
    return t.split("=== SUMMARY")[1] if "=== SUMMARY" in t else ""


rc, t = run(M, make("flat", M, world()))
want("no difference: rc 0, 39 engine x cell rows (13 cells x 3 engines), nothing to repeat", rc == 0 and nolosses(t) == 39 and "REPEAT" not in t, t)
rc, t = run(M, make("flag", M, world({("ad", "ws-echo"): -0.05, ("io", "driver-pg-read"): -0.021, ("ep", "post-4k"): -0.019, ("ep", "get-json"): 0.08})))
s = summary(t)
want("-5 % and -2.1 % flagged, -1.9 % and a gain not", rc == 1 and s.count("REPEAT: loss") == 2 and "REPEAT: loss -5.00 %" in s and "REPEAT: loss -2.10 %" in s, t)
want("the repeat commands name engine and cells", "mk-wide-repeat.py msa2-server ad ws-echo" in t and "mk-wide-repeat.py msa2-server io driver-pg-read" in t and "mk-wide-repeat.py msa2-server ep" not in t, t)
rc, t = run(M, make("twin", M, world({("ad", "ws-echo"): -0.03}, twin=0.06)))
want("a loss inside the twin's spread is still repeated, and said", rc == 1 and "inside the twin's spread 6.00 %" in t, t)
d = make("fails", M, world(), errs={("ad", "get-json-h2", "m", 1), ("ad", "get-json-h2", "m", 2), ("ad", "get-json-h2", "m", 3)})
rc, t = run(M, d)
want("errors on main only: MAIN FAILS, to repeat", rc == 1 and "MAIN FAILS" in t and "mk-wide-repeat.py msa2-server ad get-json-h2" in t, t)
d = make("void", M, world(), errs={("ep", "sw-short", a, w) for a in "vtm" for w in (1, 2)})
rc, t = run(M, d)
want("two windows bad on every arm: VOID, listed for the repeat", rc == 3 and "VOID" in summary(t) and "mk-wide-repeat.py msa2-server ep sw-short" in t, t)
rc, t = run(M, make("onlyad", M, world(), group="ad"))
want("the Adaptive run alone reads", rc == 0 and nolosses(t) == 13, t)
rc, t = run(M, make("a2", M, world(), group="ad"), make("e2", M, world(), group="ei"))
want("both runs of a host together", rc == 0 and nolosses(t) == 39, t)
rc, t = run(R, make("loops", R, world(), group="ad", loops={"m": 12}))
want("msr1: main stating 12 loops is invalid", "want [8]" in t and rc != 0, t)
rc, t = run(R, make("msr1", R, world(), group="ad"))
want("msr1 reads", rc == 0, t)
# the bars are RATIOS: 0.934 is D below -6.6 %, 1.00 is D below 0 %; one case on each side of each, and a cell without a bar keeps -2.00 %
for host, cell, d, flagged in ((M, "sw-short", -0.060, False), (M, "sw-short", -0.070, True), (M, "get-json", -0.060, True), (M, "get-json", -0.015, False),
                               (R, "sw-short", 0.0, False), (R, "sw-short", -0.001, True), (R, "sw-short", 0.002, False),
                               (R, "get-simple-256c", 0.0, False), (R, "get-simple-256c", -0.001, True), (R, "get-simple-256c", 0.002, False),
                               (R, "get-json", -0.015, False), (R, "get-json", -0.025, True), (M, "get-simple-256c", -0.001, False)):
    nm = "bar-%s-%s-%s" % ("m" if host == M else "r", cell, "%+.3f" % d)
    rc, t = run(host, make(nm, host, world({("ad", cell): d}), group="ad"))
    cmd = "mk-wide-repeat.py %s ad %s" % (host, cell)
    want("bar: %s %s D %+.1f %% is %s" % (host, cell, d * 100, "repeated" if flagged else "not repeated"),
         (cmd in t and rc == 1 and summary(t).count("REPEAT: loss") == 1) if flagged else ("mk-wide-repeat.py" not in t and rc == 0 and "REPEAT" not in t), t)
rc, t = run(M, make("go", M, world(), go="go1.27.5"))
want("another toolchain: REFUSED", rc == 2 and "toolchain" in t, t)



OLD, NEW = (1, 2, 3, 4), (5, 6, 7, 8)
CELL = ("chain-fullstack-get-json",)


def gw(old, new, noise=0.0):
    """main over v1.5.11: gain `old` for seeds 1..4, `new` for seeds 5..8; noise alternates by seed parity"""
    def f(eng, cell, arm, k, w):
        return 1.0 if arm == "v" else (1.0 + (old if k <= 4 else new)) * (1 + noise * (1 if k % 2 else -1))
    return f


def mk(name, gain, seedset, **kw):
    return make(name, M, gain, repeat=True, engines=("ad",), cells=CELL, seedset=seedset, **kw)


def arg(seeds, d):
    return "".join(map(str, seeds)) + "@" + d


A = mk("A", gw(-0.05, -0.01), OLD)
B = mk("B", gw(-0.05, -0.01), NEW)
for what, gain, noise, rc_want in (("LOSS", -0.05, 0.005, 1), ("CLEARED", -0.005, 0.005, 0), ("NOT TOLD", -0.022, 0.02, 1)):
    rc, t = run("--repeat", M, arg(OLD, mk("o" + what, gw(gain, gain, noise), OLD)))
    want("seeds 1..4 alone: %s, n 4" % what, rc == rc_want and what in summary(t) and "n 4" in summary(t), t)
    rc, t = run("--repeat", M, arg(NEW, mk("n" + what, gw(gain, gain, noise), NEW)))
    want("seeds 5..8 alone: %s, n 4" % what, rc == rc_want and what in summary(t) and "n 4" in summary(t), t)
rc, t = run("--repeat", M, arg(OLD, A), arg(NEW, B))
want("all 8: main -5 % on seeds 1..4 and -1 % on 5..8: D -3.00 %, 95 % range -4.79 % to -1.21 %, n 8, LOSS", rc == 1 and "LOSS  -3.00 %, 95 % range -4.79 % to -1.21 %, n 8" in t, t)
rc, t = run("--repeat", M, arg(NEW, B))
want("the 4 new alone, the same data: -1.00 %, CLEARED, n 4", rc == 0 and "CLEARED  -1.00 %" in t and "n 4" in t, t)
rc, t = run("--repeat", M, arg(OLD, A))
want("the 4 old alone, the same data: -5.00 %, LOSS, n 4", rc == 1 and "LOSS  -5.00 %" in t and "n 4" in t, t)
rc, t = run("--repeat", M, arg(NEW, B), arg(OLD, A))
want("all 8, the runs in the other order: the same answer", rc == 1 and "LOSS  -3.00 %, 95 % range -4.79 % to -1.21 %, n 8" in t, t)
two = mk("two", gw(-0.03, -0.03), NEW, badseeds=(7, 8))
rc, t = run("--repeat", M, arg(OLD, mk("Ab", gw(-0.03, -0.03), OLD)), arg(NEW, two))
want("all 8, two link orders with no usable window: 6 of 8 count, -3.00 %, LOSS (t = 2.571)", rc == 1 and "n 6" in t and "LOSS  -3.00 %" in t, t)
three = mk("three", gw(-0.03, -0.03), NEW, badseeds=(6, 7, 8))
rc, t = run("--repeat", M, arg(OLD, mk("Ac", gw(-0.03, -0.03), OLD)), arg(NEW, three))
want("all 8, three link orders with no usable window: 5 of 8, VOID (want 6), rc 3", rc == 3 and "VOID (5 link orders count, want 6)" in t, t)
rc, t = run("--repeat", M, arg(NEW, mk("one", gw(-0.03, -0.03), NEW, badseeds=(8,))))
want("the 4 new alone, one link order with no usable window: VOID (want 4), rc 3", rc == 3 and "VOID (3 link orders count, want 4)" in t, t)
rc, t = run("--repeat", M, arg(OLD, A), arg(OLD, A))
want("a seed given twice: REFUSED", rc == 2 and "REFUSED" in t, t)
rc, t = run("--repeat", M, arg(OLD, A), arg((4, 5, 6, 7), B))
want("seed 4 given twice across runs: REFUSED", rc == 2 and "REFUSED" in t, t)
rc, t = run("--repeat", M, arg(NEW, A))
want("run A (seeds 1..4) given as seeds 5..8: REFUSED", rc == 2 and "REFUSED" in t, t)
rc, t = run("--repeat", M, arg(OLD, B))
want("run B (seeds 5..8) given as seeds 1..4: REFUSED", rc == 2 and "REFUSED" in t, t)
rc, t = run("--repeat", M, A)
want("a repeat run without SEEDS@: REFUSED", rc == 2 and "SEEDS@RUNDIR" in t, t)
rc, t = run("--repeat", M, arg((1, 2, 3, 4, 5, 6), A))
want("six seeds in all: REFUSED", rc == 2 and "REFUSED" in t, t)
col = next(c["name"] for c in wc.repeat_columns(M, NEW) if c["eng"] == "ad" and c["seed"] == 6)
rc, t = run("--repeat", M, arg(NEW, mk("rseed", gw(0, 0), NEW, seeds={col: 7})))
want("a wrong seed in a layout line: REFUSED", rc == 2 and "did not reach" in t, t)
rc, t = run(M, make("first", M, world()))
want("the first-pass read is unchanged: rc 0", rc == 0 and nolosses(t) == 39, t)
ok = all(c["module"] in ("celeris_satwm%d" % c["seed"], "celeris_swkv%d" % c["seed"]) for c in wc.repeat_columns(M, NEW))
ok &= len(wc.repeat_columns(M, NEW)) == 3 * 3 * 2 * 4 and wc.HOSTS[M]["seeds"] == NEW and wc.HOSTS[R]["seeds"] == tuple(range(1, 9))
want("columns: seeds 5..8 name satwm5..8 and swkv5..8, 72 columns for 3 engines, msr1 unchanged", ok)

# the added bar: msr1 epoll get-simple-256c 0.95, repeat over 8 link orders (seeds 1..8, at least 6 count)
SEEDS8 = tuple(range(1, 9))
def ep8(name, gain, noise=0.0, **kw):
    def f(eng, cell, arm, k, w):
        return 1.0 if arm == "v" else (1.0 + gain) * (1 + noise * (1 if k % 2 else -1))
    return make(name, R, f, repeat=True, engines=("ep",), cells=("get-simple-256c",), seedset=SEEDS8, **kw)
for name, gain, noise, what, rc_want in (("epl", -0.06, 0.002, "LOSS", 1), ("epc", -0.03, 0.002, "CLEARED", 0), ("epn", -0.05, 0.02, "NOT TOLD", 1), ("epb", -0.049, 0.0, "CLEARED", 0), ("epd", -0.051, 0.0, "LOSS", 1)):
    rc, t = run("--repeat", R, arg(SEEDS8, ep8(name, gain, noise)))
    want("msr1 epoll get-simple-256c, bar 0.95, D %+.1f %%: %s, n 8" % (gain * 100, what), rc == rc_want and what in summary(t) and "n 8" in summary(t), t)
rc, t = run("--repeat", R, arg(SEEDS8, ep8("ep6", -0.06, 0.002, badseeds=(7, 8))))
want("msr1 epoll, two link orders without a usable window: 6 of 8 count, LOSS", rc == 1 and "n 6" in t and "LOSS" in t, t)
rc, t = run("--repeat", R, arg(SEEDS8, ep8("ep5", -0.06, 0.002, badseeds=(6, 7, 8))))
want("msr1 epoll, three without: 5 of 8, VOID (want 6), rc 3", rc == 3 and "VOID (5 link orders count, want 6)" in t, t)
want("the bar table holds msr1 epoll get-simple-256c 0.95 and the three of before and the 512 and 1,024 connection bars", rd.BARS == {("msa2-server", "ad", "sw-short"): 0.934, ("msr1", "ad", "sw-short"): 1.00, ("msr1", "ad", "get-simple-256c"): 1.00, ("msr1", "ep", "get-simple-256c"): 0.95, ("msr1", "ep", "get-simple-512c"): 0.92, ("msr1", "ep", "get-simple-1024c"): 0.90})

# the two added bars: msr1 epoll get-simple-512c 0.92 (D -8.00 %) and get-simple-1024c 0.90 (D -10.00 %), 8 link orders
def epc(name, cell, gain, noise=0.0, **kw):
    def f(eng, cc, arm, k, w):
        return 1.0 if arm == "v" else (1.0 + gain) * (1 + noise * (1 if k % 2 else -1))
    return make(name, R, f, repeat=True, engines=("ep",), cells=(cell,), seedset=SEEDS8, **kw)
for cell, cases in (("get-simple-512c", ((-0.09, "LOSS", 1), (-0.081, "LOSS", 1), (-0.079, "CLEARED", 0), (-0.05, "CLEARED", 0))), ("get-simple-1024c", ((-0.11, "LOSS", 1), (-0.101, "LOSS", 1), (-0.099, "CLEARED", 0), (-0.07, "CLEARED", 0)))):
    for i, (gain, what, rc_want) in enumerate(cases):
        rc, t = run("--repeat", R, arg(SEEDS8, epc("e2%s%d" % (cell[-5:-1], i), cell, gain)))
        want("msr1 epoll %s, D %+.1f %%: %s, n 8" % (cell, gain * 100, what), rc == rc_want and what in summary(t) and "n 8" in summary(t), t)
rc, t = run("--repeat", R, arg(SEEDS8, epc("e2both", "get-simple-512c", -0.09, 0.002)))
want("a run with one cell reports only that cell", "get-simple-1024c" not in summary(t), t)
want("the bar table holds the 512 and 1,024 connection bars", rd.BARS[("msr1", "ep", "get-simple-512c")] == 0.92 and rd.BARS[("msr1", "ep", "get-simple-1024c")] == 0.90 and ("get-simple-512c" in wc.CELLS and "get-simple-1024c" in wc.CELLS))

# the three-arm loop-count split on msr1 epoll (--tri)
def tri(name, gm, gx, noise=0.0, **kw):
    def f(eng, cell, arm, k, w):
        g = {"v": 0.0, "m": gm, "x": gx}[arm]
        return (1.0 + g) * (1 + noise * (1 if k % 2 else -1)) if arm != "v" else 1.0
    return make(name, R, f, repeat=True, engines=("ep",), cells=("get-simple-256c",), tri=True, **kw)
rc, t = run("--tri", R, tri("t1", -0.076, -0.04))
want("split: main-8 -7.6 % LOSS (bar line -5.00 %), main-12 -4.00 % against v1.5.11, main-12 +3.90 % against main-8, n 8, exit 1",
     rc == 1 and "LOSS  -7.60 %" in t and "(bar line -5.00 %)" in t and "main-12 against v1.5.11" in t and "reported, no bar  -4.00 %" in t and "reported, no bar  +3.90 %" in t and t.count("n 8") == 3, t)
rc, t = run("--tri", R, tri("t2", -0.03, -0.01))
want("split: main-8 -3.0 % CLEARED, exit 0", rc == 0 and "CLEARED  -3.00 %" in t, t)
rc, t = run("--tri", R, tri("t3", -0.076, -0.04, 0.01))
want("split with noise: three ranges printed, a range is not a point", t.count("95 % range") == 3 and "LOSS" in t, t)
rc, t = run("--tri", R, tri("t4", -0.076, -0.04, badseeds=(7, 8)))
want("split, two link orders of main with no usable window: main-8 lines n 6, main-12 against v1.5.11 n 8", "n 6" in t and "n 8" in t and rc == 1, t)
rc, t = run("--tri", R, tri("t5", -0.076, -0.04, badseeds=(6, 7, 8)))
want("split, three of main bad: VOID (want 6), exit 3", "VOID (5 link orders count, want 6)" in t and rc == 3, t)
rc, t = run("--tri", R, tri("t6", -0.076, -0.04, loops={"x": 8}))
want("split, the x arm says 8 loops: its windows are not valid, the two x lines are VOID", t.count("VOID (0 link orders count, want 6)") == 2, t)
rc, t = run("--tri", R, tri("t7", -0.076, -0.04))
want("the placement limit is named in the read", "PLACEMENT LIMIT: main with Workers 12 runs 12 loops wrapped over main's 8 fast cores" in t and "main-8 against main-12 isolates the loop count" in t, t)
cols = wc.tri_columns(R)
want("tri columns: 72, names sorted, each arm 24, x shares main's module", len(cols) == 72 and [c["name"] for c in cols] == sorted(c["name"] for c in cols) and all(c["module"] == ("celeris_swkv%d" if c["arm"] == "v" else "celeris_satwm%d") % c["seed"] for c in cols), "")
want("tri columns: x names the -w12 engine, v and m do not", all((c["engine_arg"].endswith("-w12")) == (c["arm"] == "x") for c in cols), "")
want("tri columns: each arm is first, second and third in a seed block 8 times", all(sum(1 for q in cols if q["arm"] == a and [z["arm"] for z in cols if z["seed"] == q["seed"] and z["window"] == q["window"]].index(a) == pos) == 8 for a in "vmx" for pos in range(3)), "")
print("SYNTH failed=%d" % len(fails))
sys.exit(1 if fails else 0)
