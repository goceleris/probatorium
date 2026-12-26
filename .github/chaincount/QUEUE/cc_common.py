"""cc_common.py: arms, columns and the queue of the chain-cell rate-limit-key run on msa2-server Adaptive (DECLARATION-CC.md). Arms v and w are one binary per
link seed (v1.5.11), m and k one binary (main 4772004e); w and k are started with the engine value that sets ratelimit's KeyFunc."""
import hashlib, os

HERE = os.path.dirname(os.path.abspath(__file__))
REF, TAG, HOST = "ab/chaincount-20261226", "CCKEYamd64-ad1", "msa2-server"
ENGINE, SUFFIX, CELL = "adaptive-auto+upg-async", "-rlpeer", "chain-fullstack-get-json"
SEEDS, WINDOWS = (1, 2, 3, 4), (1, 2, 3)
MAIN_PIN = "v1.5.12-0.20261225221213-4772004ebba4"
ARMS = ("v", "w", "m", "k")
NAMES = {"v": "v1.5.11 as shipped", "w": "v1.5.11 with KeyFunc RemoteAddr", "m": "main 4772004e as shipped", "k": "main 4772004e with KeyFunc RemoteAddr"}
KEY = {"v": "default", "w": "remote-addr", "m": "default", "k": "remote-addr"}


def letter(arm):
    return "v" if arm == "t1" else arm[0]


def seed(arm):
    return 1 if arm == "t1" else int(arm[1:])


def module(arm):
    return "celeris_cc%s%d" % ("v" if letter(arm) in "vw" else "m", seed(arm))


def pin(arm):
    return "v1.5.11" if letter(arm) in "vw" else MAIN_PIN


def engine_arg(arm):
    return ENGINE + (SUFFIX if KEY[letter(arm)] == "remote-addr" else "")


def columns():
    """per window one seed block per link order, the four arms of a seed side by side (the twin next to v1); arm order turns with seed and window"""
    out, n, ls = [], 0, list(ARMS)
    for w in WINDOWS:
        for k in SEEDS[w - 1:] + SEEDS[:w - 1]:
            r = (k + w) % 4
            row = ["%s%d" % (x, k) for x in ls[r:] + ls[:r]]
            if k == 1:
                i = row.index("v1")
                row.insert(i + 1 if w % 2 else i, "t1")
            for arm in row:
                n += 1
                out.append(dict(name="satk-amd64-%03d-ad-w%d-%s" % (n, w, arm), window=w, arm=arm, module=module(arm), pin=pin(arm), arg=engine_arg(arm)))
    assert [c["name"] for c in out] == sorted(c["name"] for c in out)
    return out


def sidecar(path):
    d = hashlib.sha256(open(path, "rb").read()).hexdigest()
    open(path + ".sha256", "w").write("%s  %s\n" % (d, os.path.basename(path)))


def checked(path):
    if hashlib.sha256(open(path, "rb").read()).hexdigest() != open(path + ".sha256").read().split()[0]:
        raise SystemExit("REFUSED: %s does not match its sidecar" % path)


def write_queue(out_dir=HERE):
    checked(os.path.join(HERE, "DECLARATION-CC.md"))
    cols = columns()
    cells = ["%s/%s" % (CELL, c["name"]) for c in cols]
    line = "\t".join([TAG, REF, "benchmark-tier.yml", "-f profile=fast -f target=%s -f baseline=false -f competitors=all -f deploy_competitors=%s -f publish=false -f cells=%s"
                      % (HOST, ",".join(sorted({c["module"] for c in cols})), ",".join(cells))]) + "\n"
    path = os.path.join(out_dir, "PAIRED-queue-%s.tsv" % TAG)
    if os.path.exists(path):
        raise SystemExit("REFUSED: %s exists" % path)
    open(path, "w").write(line)
    sidecar(path)
    print(TAG, len(cols), "columns", len(cells), "cells", path)
