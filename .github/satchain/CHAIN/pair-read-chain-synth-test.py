#!/usr/bin/env python3
"""pair-read-chain-synth-test.py FRESH_DIR: pair-read-chain.py on made-up runs. No real data. Runs on the hosted runner."""
import contextlib, importlib.util, io, json, os, sys

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location("rd", os.path.join(HERE, "pair-read-chain.py"))
rd = importlib.util.module_from_spec(spec)
spec.loader.exec_module(rd)
cc = rd.cc
top = sys.argv[1]
os.mkdir(top)


def make(name, gain_m=0.0, gain_p=0.0, noise=0.003, drop=(), seeds=None, go="go1.27.4"):
    bench = os.path.join(top, name, "benchmark-tier-results-1", "r")
    os.makedirs(os.path.join(bench, "raw"))
    cells = []
    for i, c in enumerate(cc.columns()):
        if c["arm"] in drop:
            continue
        a, k = cc.binary(c["arm"])
        seed = (seeds or {}).get(c["arm"], k)
        addr = ["0x%x" % ((ord(a) << 24) + (seed << 12) + j) for j in range(5)]
        lines = ["celeris: built with %s linux/amd64" % go, "celeris: swpair module github.com/goceleris/celeris %s" % c["pin"], "engine listening loops=16",
                 "celeris: swpair layout seed=%s StreamWriter=%s String=%s WriteHeader=%s Write=%s Close=%s" % ((seed,) + tuple(addr)),
                 "celeris: signal received, shutting down", "[respawn] SUT exited rc=%d (attempt 0) at 00:00:00" % (137 if a == "v" else 0)]
        cd = os.path.join(bench, "x", "%03d-%s" % (i, c["name"]))
        os.makedirs(cd)
        open(os.path.join(cd, "server.log"), "w").write("\n".join(lines) + "\n")
        for cell in cc.CELLS:
            g = {"v": 0.0, "m": gain_m, "p": gain_p}[a]
            rate = 100000.0 * (1 + g) * (1 + (noise * (1 if k % 2 else -1) if a != "v" else 0))
            cells.append({"competitor": c["name"], "scenario": cell, "status": "ok", "loadgen": {"requests": 1000000, "errors": 0, "requests_per_sec": rate, "loadgen_version": "v1.4.16"}})
    json.dump({"host": "msa2-server", "celeris_version": "x", "cells": cells}, open(os.path.join(bench, "raw", "msa2-server.json"), "w"))
    return os.path.join(top, name)


def run(d):
    b = io.StringIO()
    with contextlib.redirect_stdout(b):
        rc = rd.main([d])
    return rc, b.getvalue()


fails = []


def want(what, ok, text=""):
    print("%s %s" % ("ok  " if ok else "FAIL", what))
    if not ok:
        fails.append(what)
        print(text[-2500:])


def s(t):
    return t.split("=== SUMMARY")[1] if "=== SUMMARY" in t else ""


rc, t = run(make("added", gain_m=-0.06, gain_p=-0.01))
want("m -6 %, p -1 %: m LOSS, p CLEARED, ADDED LOSS, rc 1", rc == 1 and s(t).count("LOSS  -6.00 %") == 2 and s(t).count("CLEARED  -1.00 %") == 2 and s(t).count("ADDED LOSS  -5.05 %") == 2, t)
rc, t = run(make("both", gain_m=-0.05, gain_p=-0.05, noise=0.0))
want("both -5 %: both LOSS, no added loss told", rc == 1 and s(t).count("LOSS  -5.00 %") == 4 and s(t).count("no added loss told  +0.00 %") == 2, t)
rc, t = run(make("flat", gain_m=-0.005, gain_p=-0.005))
want("-0.5 %: CLEARED, rc 0", rc == 0 and s(t).count("CLEARED") == 4, t)
rc, t = run(make("untold", gain_m=-0.022, noise=0.02))
want("-2.2 % noisy: NOT TOLD", rc == 1 and "NOT TOLD" in s(t), t)
rc, t = run(make("void", drop=("m3",)))
want("a link order missing: VOID for m, p against v still read", rc == 3 and s(t).count("VOID") == 4 and "CLEARED" in s(t), t)
rc, t = run(make("seed", seeds={"p2": 3}))
want("a wrong seed: REFUSED", rc == 2 and "did not reach" in t, t)
rc, t = run(make("go", go="go1.27.5"))
want("another toolchain: REFUSED", rc == 2 and "toolchain" in t, t)
cols = cc.columns()
ok = len(cols) == 39 and len({c["name"] for c in cols}) == 39 and len({c["module"] for c in cols}) == 12
for w in cc.WINDOWS:
    row = [c["arm"] for c in cols if c["window"] == w]
    ok &= abs(row.index("t1") - row.index("v1")) == 1
    for k in cc.SEEDS:
        i = [row.index("%s%d" % (x, k)) for x in "vmp"]
        ok &= max(i) - min(i) <= 3
want("39 columns, 12 binaries, the arms of a link order together, the twin beside v1", ok)
print("SYNTH failed=%d" % len(fails))
sys.exit(1 if fails else 0)
