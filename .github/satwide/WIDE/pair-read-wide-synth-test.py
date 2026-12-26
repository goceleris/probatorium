#!/usr/bin/env python3
"""pair-read-wide-synth-test.py FRESH_DIR: pair-read-wide.py on made-up runs. No real data. Runs on the hosted runner."""
import contextlib, importlib.util, io, json, os, sys

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location("rd", os.path.join(HERE, "pair-read-wide.py"))
rd = importlib.util.module_from_spec(spec)
spec.loader.exec_module(rd)
wc = rd.wc
top = sys.argv[1]
os.mkdir(top)
M, R = "msa2-server", "msr1"


def make(name, host, f, repeat=False, group=None, cells=None, engines=None, errs=(), loops=None, go="go1.27.4", seeds=None):
    """f(eng, cell, arm, seed, window) = rate / 100k; errs = set of (eng, cell, arm, window) with 1 % errors"""
    bench = os.path.join(top, name, "benchmark-tier-results-1", "r")
    os.makedirs(os.path.join(bench, "raw"))
    cols = wc.repeat_columns(host) if repeat else wc.columns(host)
    out = []
    for i, c in enumerate(cols):
        if (group and c.get("group") != group) or (engines and c["eng"] not in engines):
            continue
        k = c.get("seed", 0)
        n = (loops or {}).get(c["arm"], 16 if host == M else {"v": 12, "t": 12, "m": 8}[c["arm"]])
        lines = ["celeris: built with %s linux/x" % go, "celeris: swpair module github.com/goceleris/celeris %s" % c["pin"], "engine listening loops=%d" % n]
        if repeat:
            a = ["0x%x" % ((ord(c["arm"]) << 24) + ((seeds or {}).get(c["name"], k) << 12) + j) for j in range(5)]
            lines.append("celeris: swpair layout seed=%s StreamWriter=%s String=%s WriteHeader=%s Write=%s Close=%s" % (((seeds or {}).get(c["name"], k),) + tuple(a)))
        lines += ["celeris: signal received, shutting down", "[respawn] SUT exited rc=%d (attempt 0) at 00:00:00" % (137 if c["arm"] != "m" else 0)]
        cd = os.path.join(bench, "x", "%03d-%s" % (i, c["name"]))
        os.makedirs(cd)
        open(os.path.join(cd, "server.log"), "w").write("\n".join(lines) + "\n")
        for cell in cells or wc.CELLS:
            rate = 100000.0 * f(c["eng"], cell, c["arm"], k, c["window"])
            e = 10000 if (c["eng"], cell, c["arm"], c["window"]) in errs else 0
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
want("no difference: rc 0, 33 engine x cell rows, nothing to repeat", rc == 0 and nolosses(t) == 33 and "REPEAT" not in t, t)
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
want("the Adaptive run alone reads", rc == 0 and nolosses(t) == 11, t)
rc, t = run(M, make("a2", M, world(), group="ad"), make("e2", M, world(), group="ei"))
want("both runs of a host together", rc == 0 and nolosses(t) == 33, t)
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


def rworld(gain, noise):
    def f(eng, cell, arm, k, w):
        return 1.0 if arm == "v" else (1.0 + gain) * (1 + noise * (1 if k % 2 else -1))
    return f


for name, gain, noise, what, rc_want in (("loss", -0.05, 0.005, "LOSS", 1), ("clear", -0.005, 0.005, "CLEARED", 0), ("untold", -0.022, 0.02, "NOT TOLD", 1)):
    rc, t = run("--repeat", M, make("r" + name, M, rworld(gain, noise), repeat=True, engines=("ad",), cells=("ws-echo",)))
    want("repeat msa2: %s" % what, rc == rc_want and what in summary(t) and "n 4" in summary(t), t)
rc, t = run("--repeat", R, make("r8", R, rworld(-0.05, 0.01), repeat=True, engines=("ad",), cells=("ws-echo",)))
want("repeat msr1: n 8, t = 2.365: -5.00 %, range -5.85 % to -4.15 %", "LOSS  -5.00 %, 95 % range -5.85 % to -4.15 %, n 8" in t, t)
col = next(c["name"] for c in wc.repeat_columns(M) if c["eng"] == "ad" and c["seed"] == 2)
rc, t = run("--repeat", M, make("rseed", M, rworld(0, 0), repeat=True, engines=("ad",), cells=("ws-echo",), seeds={col: 3}))
want("repeat: a wrong seed is REFUSED", rc == 2 and "did not reach" in t, t)

ok = True
for host in wc.HOSTS:
    cols = wc.columns(host)
    ok &= len(cols) == 27 and len([c for c in cols if c["group"] == "ad"]) == 9
    for eng in wc.ENGINES:
        ok &= sorted("".join(c["arm"] for c in cols if c["eng"] == eng and c["window"] == w) for w in wc.WINDOWS) == ["mtv", "tvm", "vmt"]
    ok &= all(c["module"] == ("celeris_satwm" if c["arm"] == "m" else "celeris_swv1511") for c in cols)
    ok &= len(wc.repeat_columns(host)) == 3 * 3 * 2 * len(wc.HOSTS[host]["seeds"])
want("columns: 27 a host (9 Adaptive), a Latin square per engine, the twin on v1.5.11's module", ok)
print("SYNTH failed=%d" % len(fails))
sys.exit(1 if fails else 0)
