#!/usr/bin/env python3
"""pair-read-cc-synth-test.py FRESH_DIR: pair-read-cc.py on made-up runs. No real data. Runs on the hosted runner."""
import contextlib, importlib.util, io, json, os, sys

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location("rd", os.path.join(HERE, "pair-read-cc.py"))
rd = importlib.util.module_from_spec(spec)
spec.loader.exec_module(rd)
cc = rd.cc
top = sys.argv[1]
os.mkdir(top)


def make(name, rate, drop=(), badkey=(), seeds=None, noise=0.002):
    bench = os.path.join(top, name, "benchmark-tier-results-1", "r")
    os.makedirs(os.path.join(bench, "raw"))
    cells = []
    for i, c in enumerate(cc.columns()):
        if c["arm"] in drop:
            continue
        a, k = cc.letter(c["arm"]), cc.seed(c["arm"])
        bin_ = "v" if a in "vw" else "m"
        sd = (seeds or {}).get(c["arm"], k)
        addr = ["0x%x" % ((ord(bin_) << 24) + (sd << 12) + j) for j in range(5)]
        key = "default" if c["arm"] in badkey else cc.KEY[a]
        lines = ["celeris: built with go1.27.4 linux/amd64", "celeris: swpair module github.com/goceleris/celeris %s" % c["pin"],
                 "celeris: chaincount engine=%s ratelimit_key=%s burst=1000000" % (c["arg"], key), "engine listening loops=16",
                 "celeris: swpair layout seed=%s StreamWriter=%s String=%s WriteHeader=%s Write=%s Close=%s" % ((sd,) + tuple(addr)),
                 "celeris: signal received, shutting down", "[respawn] SUT exited rc=%d (attempt 0) at 00:00:00" % (137 if bin_ == "v" else 0)]
        cd = os.path.join(bench, "x", "%03d-%s" % (i, c["name"]))
        os.makedirs(cd)
        open(os.path.join(cd, "server.log"), "w").write("\n".join(lines) + "\n")
        r = 100000.0 * rate[a] * (1 + (noise * (1 if k % 2 else -1) if a != "v" else 0))
        cells.append({"competitor": c["name"], "scenario": cc.CELL, "status": "ok", "loadgen": {"requests": 1000000, "errors": 0, "requests_per_sec": r, "loadgen_version": "v1.4.16"}})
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


rc, t = run(make("bucket", {"v": 1.0, "w": 1.0, "m": 0.94, "k": 0.99}, noise=0.0))
want("shared bucket: share +5.32 %, left -1.00 %, gap -6.00 %, control 0", rc == 0 and "+5.32 %" in s(t) and "-1.00 %" in s(t) and "-6.00 %" in s(t) and "what is left: CLEARED" in t and "+89 % of the as-shipped gap" in t, t)
rc, t = run(make("nobucket", {"v": 1.0, "w": 1.0, "m": 0.94, "k": 0.94}))
want("no share: left -6 % is a LOSS", rc == 0 and "what is left: LOSS" in t, t)
rc, t = run(make("void", {"v": 1.0, "w": 1.0, "m": 0.94, "k": 0.99}, drop=("k2",)))
want("a link order missing: VOID for the pairs with k only", rc == 3 and s(t).count("VOID") == 2, t)
rc, t = run(make("key", {"v": 1.0, "w": 1.0, "m": 0.94, "k": 0.99}, badkey=("k3",)))
want("a k column that says the default key is invalid", rc == 3 and "chaincount line" in t, t)
rc, t = run(make("seed", {"v": 1.0, "w": 1.0, "m": 1.0, "k": 1.0}, seeds={"m2": 3}))
want("a wrong seed: REFUSED", rc == 2 and "did not reach" in t, t)
cols = cc.columns()
ok = len(cols) == 51 and len({c["module"] for c in cols}) == 8 and all((c["arg"].endswith("-rlpeer")) == (cc.letter(c["arm"]) in "wk") for c in cols)
ok &= cc.module("v2") == cc.module("w2") and cc.module("m3") == cc.module("k3")
for w in cc.WINDOWS:
    row = [c["arm"] for c in cols if c["window"] == w]
    ok &= abs(row.index("t1") - row.index("v1")) == 1
    for k in cc.SEEDS:
        i = [row.index("%s%d" % (x, k)) for x in cc.ARMS]
        ok &= max(i) - min(i) <= 4
want("51 columns, 8 binaries, v/w and m/k one binary a seed, the arms of a link order together", ok)
print("SYNTH failed=%d" % len(fails))
sys.exit(1 if fails else 0)
