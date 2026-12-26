"""chain_common.py: arms, columns and the queue of the msa2-server Adaptive repeat of the chain and short-stream cells (DECLARATION-CHAIN.md)."""
import hashlib, os

HERE = os.path.dirname(os.path.abspath(__file__))
REF, TAG, HOST, ARCH = "ab/satchain-20261226", "SATCamd64-ad1", "msa2-server", "amd64"
ENGINE = "adaptive-auto+upg-async"
CELLS = ("chain-fullstack-get-json", "sw-short")
SEEDS, WINDOWS = (1, 2, 3, 4), (1, 2, 3)
ARMS = {"v": ("celeris_swkv", "v1.5.11"), "m": ("celeris_satwm", "v1.5.12-0.20261225221213-4772004ebba4"), "p": ("celeris_swkm", "v1.5.12-0.20261225134938-5ced55f19aae")}
NAMES = {"v": "v1.5.11", "m": "main 4772004e", "p": "main 5ced55f19aae"}


def binary(arm):
    """(arm letter, seed) of the binary an arm runs; t1 is v1 again"""
    return ("v", 1) if arm == "t1" else (arm[0], int(arm[1:]))


def module(arm):
    a, k = binary(arm)
    return "%s%d" % (ARMS[a][0], k)


def pin(arm):
    return ARMS[binary(arm)[0]][1]


def columns():
    """per window one seed block per link order, the three arms of a seed side by side (the twin next to v1); arm order turns with seed and window"""
    out, seq, ls = [], 0, list("vmp")
    for w in WINDOWS:
        for k in SEEDS[w - 1:] + SEEDS[:w - 1]:
            r = (k + w) % 3
            row = ["%s%d" % (x, k) for x in ls[r:] + ls[:r]]
            if k == 1:
                i = row.index("v1")
                row.insert(i + 1 if w % 2 else i, "t1")
            for arm in row:
                seq += 1
                out.append(dict(name="satc-%s-%03d-ad-w%d-%s" % (ARCH, seq, w, arm), window=w, arm=arm, module=module(arm), pin=pin(arm)))
    assert [c["name"] for c in out] == sorted(c["name"] for c in out)
    return out


def sidecar(path):
    d = hashlib.sha256(open(path, "rb").read()).hexdigest()
    open(path + ".sha256", "w").write("%s  %s\n" % (d, os.path.basename(path)))


def checked(path):
    if hashlib.sha256(open(path, "rb").read()).hexdigest() != open(path + ".sha256").read().split()[0]:
        raise SystemExit("REFUSED: %s does not match its sidecar" % path)


def write_queue(out_dir=HERE):
    checked(os.path.join(HERE, "DECLARATION-CHAIN.md"))
    cols = columns()
    cells = ["%s/%s" % (cell, c["name"]) for c in cols for cell in CELLS]
    line = "\t".join([TAG, REF, "benchmark-tier.yml", "-f profile=fast -f target=%s -f baseline=false -f competitors=all -f deploy_competitors=%s -f publish=false -f cells=%s"
                      % (HOST, ",".join(sorted({c["module"] for c in cols})), ",".join(cells))]) + "\n"
    path = os.path.join(out_dir, "PAIRED-queue-%s.tsv" % TAG)
    if os.path.exists(path):
        raise SystemExit("REFUSED: %s exists" % path)
    open(path, "w").write(line)
    sidecar(path)
    print(TAG, len(cols), "columns", len(cells), "cells", path)
