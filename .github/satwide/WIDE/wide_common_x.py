"""wide_common_x.py: a copy of wide_common_ep2.py (coordinator msg_145155b335a4 item 2, msg_18e1a7e9c9e7) with the three-arm column set of the loop-count split on msr1 epoll: v1.5.11, main as it starts (8 loops on msr1) and main with Workers = 12 (arm x, the same binary as main started with the engine name epoll-auto+upg-async-w12). tri_columns and write_tri are new; nothing else differs. wide_common_ep2.py: a copy of wide_common_ad2.py (coordinator msg_145155b335a4) whose CELLS also holds get-simple-512c and get-simple-1024c (their scenarios exist in the lane, scenarios/concurrency.go); nothing else differs. wide_common_ad2.py: a copy of wide_common.py for the msa2-server link-order repeat SATXamd64-rep-ad2 (coordinator msg_7efa5f8928de): msa2 seeds (5,6,7,8), and repeat_columns(host, seeds) names the seeds of a run. Else unchanged. Original: wide_common.py, cells, arms, columns and queues of the Saturday wide look (DECLARATION-WIDE.md). The lane maker, the readers, the repeat maker and the
hosted validity all use it."""
import hashlib, os

HERE = os.path.dirname(os.path.abspath(__file__))
REF = "ab/satwide-96196bb0-20261226"
MAIN = "96196bb0ef47ef81ca274535857743f6e42b49ef"
MAIN_PIN = "v1.5.12-0.20261226181206-96196bb0ef47"
CELLS = ("get-simple-256c", "get-json", "post-4k", "chain-fullstack-get-json", "get-json-h2", "churn-close", "ws-echo", "sw-short",
         "driver-pg-read", "driver-redis-get", "driver-redis-pipeline", "get-simple-512c", "get-simple-1024c")
ENGINES = {"ad": "adaptive-auto+upg-async", "ep": "epoll-auto+upg-async", "io": "iouring-auto+upg-async"}
WINDOWS = (1, 2, 3)
HOSTS = {"msa2-server": dict(arch="amd64", seeds=(5, 6, 7, 8), min_seeds=4), "msr1": dict(arch="arm64", seeds=(1, 2, 3, 4, 5, 6, 7, 8), min_seeds=6)}
# queue groups, in insertion order: Adaptive on both hosts first
GROUPS = {"ad": ("ad",), "ei": ("ep", "io")}
QUEUE_ORDER = (("msa2-server", "ad"), ("msr1", "ad"), ("msa2-server", "ei"), ("msr1", "ei"))
ARMS = ("v", "m", "t")  # v1.5.11, main 96196bb0, and v1.5.11's binary again (the A/A twin)
# first pass: a Latin square over the three windows
ROWS = {1: ("v", "m", "t"), 2: ("m", "t", "v"), 3: ("t", "v", "m")}


def tag(host, group):
    return "SATX%s-%s" % (HOSTS[host]["arch"], group)


def module(arm, seed=None):
    """first pass (seed None): the two modules as linked; repeats: the seeded ones"""
    if seed is None:
        return "celeris_satwm" if arm == "m" else "celeris_swv1511"
    return "celeris_satwm%d" % seed if arm == "m" else "celeris_swkv%d" % seed


def pin(arm):
    return MAIN_PIN if arm == "m" else "v1.5.11"


def columns(host):
    """first pass: [dict(name, group, eng, window, arm, module, pin)] in run order"""
    out, seq = [], 0
    for group in ("ad", "ei"):
        for w in WINDOWS:
            engines = GROUPS[group] if w % 2 else GROUPS[group][::-1]
            for eng in engines:
                for arm in ROWS[w]:
                    seq += 1
                    out.append(dict(name="satw-%s-%03d-%s-w%d-%s" % (HOSTS[host]["arch"], seq, eng, w, arm), group=group, eng=eng, window=w, arm=arm,
                                    module=module(arm), pin=pin(arm)))
    assert [c["name"] for c in out] == sorted(c["name"] for c in out)
    return out


def repeat_columns(host, seeds=None):
    """link-order repeats: per engine and window the seed blocks, v and m of one seed side by side, the order turning with seed and window"""
    h, out, seq = HOSTS[host], [], 0
    seeds = tuple(seeds) if seeds else h["seeds"]
    for eng in ENGINES:
        for w in WINDOWS:
            cut = (w - 1) * len(seeds) // len(WINDOWS)
            for k in seeds[cut:] + seeds[:cut]:
                for arm in (("v", "m") if (k + w) % 2 else ("m", "v")):
                    seq += 1
                    out.append(dict(name="satr-%s-%03d-%s-w%d-%s%d" % (h["arch"], seq, eng, w, arm, k), eng=eng, window=w, arm=arm, seed=k, module=module(arm, k), pin=pin(arm)))
    assert [c["name"] for c in out] == sorted(c["name"] for c in out)
    return out


TRI_ARMS = ("v", "m", "x")
TRI_FIRST = 145  # the arm64 repeat table of the lane holds seq 001 to 144 (three engines of 48)
XARG = "-w12"


def tri_columns(host="msr1", eng="ep"):
    """the split run: per window the seed blocks, the three arms of one seed side by side, their order turning with seed and window"""
    h, out, seq = HOSTS[host], [], TRI_FIRST - 1
    seeds = h["seeds"]
    for w in WINDOWS:
        cut = (w - 1) * len(seeds) // len(WINDOWS)
        for k in seeds[cut:] + seeds[:cut]:
            r = (k + w) % 3
            for arm in TRI_ARMS[r:] + TRI_ARMS[:r]:
                seq += 1
                out.append(dict(name="satr-%s-%03d-%s-w%d-%s%d" % (h["arch"], seq, eng, w, arm, k), eng=eng, window=w, arm=arm, seed=k,
                                module=module("m" if arm == "x" else arm, k), pin=pin("m" if arm == "x" else arm), engine_arg=(ENGINES[eng] + XARG) if arm == "x" else ENGINES[eng]))
    assert [c["name"] for c in out] == sorted(c["name"] for c in out)
    return out


def write_tri(host, cells, out_dir=HERE):
    assert cells and all(c in CELLS for c in cells), cells
    base = "SATX%s-rep-%sx" % (HOSTS[host]["arch"], "ep")
    n = 1
    while os.path.exists(os.path.join(out_dir, "PAIRED-queue-%s%d.tsv" % (base, n))):
        n += 1
    return write_line("%s%d" % (base, n), host, tri_columns(host), cells, out_dir)


def sidecar(path):
    d = hashlib.sha256(open(path, "rb").read()).hexdigest()
    open(path + ".sha256", "w").write("%s  %s\n" % (d, os.path.basename(path)))
    return d


def checked(path):
    if hashlib.sha256(open(path, "rb").read()).hexdigest() != open(path + ".sha256").read().split()[0]:
        raise SystemExit("REFUSED: %s does not match its sidecar" % path)
    return path


def write_line(tag_, host, cols, cells, out_dir):
    checked(os.path.join(HERE, "DECLARATION-WIDE.md"))
    pairs = ["%s/%s" % (cell, c["name"]) for c in cols for cell in cells]
    mods = ",".join(sorted({c["module"] for c in cols}))
    line = "\t".join([tag_, REF, "benchmark-tier.yml", "-f profile=fast -f target=%s -f baseline=false -f competitors=all -f deploy_competitors=%s -f publish=false -f cells=%s"
                      % (host, mods, ",".join(pairs))]) + "\n"
    path = os.path.join(out_dir, "PAIRED-queue-%s.tsv" % tag_)
    if os.path.exists(path):
        raise SystemExit("REFUSED: %s exists" % path)
    open(path, "w").write(line)
    sidecar(path)
    print(tag_, len(cols), "columns", len(pairs), "cells", len(line), "bytes", path)
    return path


def write_queue(host, group, out_dir=HERE):
    return write_line(tag(host, group), host, [c for c in columns(host) if c["group"] == group], CELLS, out_dir)


def write_repeat(host, eng, cells, out_dir=HERE):
    assert cells and all(c in CELLS for c in cells), cells
    cols = [c for c in repeat_columns(host) if c["eng"] == eng]
    base = "SATX%s-rep-%s" % (HOSTS[host]["arch"], eng)
    n = 1
    while os.path.exists(os.path.join(out_dir, "PAIRED-queue-%s%d.tsv" % (base, n))):
        n += 1
    return write_line("%s%d" % (base, n), host, cols, cells, out_dir)
