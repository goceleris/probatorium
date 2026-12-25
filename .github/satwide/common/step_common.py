"""step_common.py: the one source of the step runs' arms and column order. The queue writer, the Go column table (stepgen.py), the reader and the
validity check all read the arms file (arms-<label>.json) and compute the columns here."""
import hashlib, json, os

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
REF = "ab/swstep-20261225"
MAIN, MAIN_PIN = "d6494fc3fe26c3356793f2f0e75b28c00ee609bf", "v1.5.12-0.20261224031452-d6494fc3fe26"
ALL, ALL_PIN = "2145c15e4976a52ad8026b0bc72345852629846c", "v1.5.12-0.20261225003454-2145c15e4976"
ENGINES = {"ep": "epoll-auto+upg-async", "ad": "adaptive-auto+upg-async"}
SHORT = {"sw-short": "short", "sw-mw4-echo": "mw4"}
HOSTS = {
    "msr1": dict(arch="arm64", dir="msr1", queue="STEParm64", engines=["ep"], cells=["sw-short"], seeds=[1, 2, 3]),
    "msa2-server": dict(arch="amd64", dir="msa2", queue="STEPamd64", engines=["ep", "ad"], cells=["sw-short", "sw-mw4-echo"], seeds=[1, 2]),
}


def base_arms(host):
    """{arm: {module, pin, kind}}; kind: v1511 | main | ctl | step. allcpu says the arm carries the all-CPU loop plan (msr1)."""
    v = dict(module="celeris_swv1511", pin="v1.5.11", kind="v1511", allcpu=False)
    m = dict(module="celeris_swallcpu", pin=ALL_PIN, kind="main", allcpu=True) if host == "msr1" else dict(module="celeris_swmain", pin=MAIN_PIN, kind="main", allcpu=False)
    arms = {"v1511": v, "main": m}
    for k in HOSTS[host]["seeds"]:
        arms["ctl%d" % k] = dict(m, module="celeris_swctl%s%d" % ("ac" if host == "msr1" else "", k), kind="ctl", seed=k)
    arms["twin"] = dict(v)
    prof = {"v1511": dict(v, module="celeris_swprofv"), "main": dict(m, module="celeris_swprofac" if host == "msr1" else "celeris_swprofm")}
    return arms, prof


def config(label, steps=None, step_arms=None):
    """the arms file of one round: steps = [{name, before, after, sha}] (before may be None), step_arms = {host: {arm: spec}}"""
    cfg = {"label": label, "steps": steps or [], "hosts": {}}
    for host in HOSTS:
        arms, prof = base_arms(host)
        twin = arms.pop("twin")
        arms.update((step_arms or {}).get(host, {}))
        arms["twin"] = twin
        cfg["hosts"][host] = {"arms": arms, "prof": prof}
    return cfg


def columns(cfg, host):
    """[dict(name, eng, window, arm, module, pin, cells, profile)] in run order. Judged columns swv-...: windows 1..3; in every window the engines'
    blocks, in a block v1511 first, the twin last, the other arms between them rotated from window to window (a step's two arms move as one unit and
    swap in window 2). Profile columns swz-... (one cell each,
    one process each) sort after every judged column."""
    h, spec = HOSTS[host], cfg["hosts"][host]
    arms = list(spec["arms"])
    assert arms[0] == "v1511" and arms[-1] == "twin", arms
    # the rotated units between v1511 and the twin: a single arm, or a named step's (before, after), which stay neighbours
    pairs = {st["before"]: st["after"] for st in cfg.get("steps", []) if st.get("before")}
    units = [[a, pairs[a]] if a in pairs else [a] for a in arms[1:-1] if a not in pairs.values()]
    assert sorted(x for u in units for x in u) == sorted(arms[1:-1]), units
    out, seq = [], 0
    for w in (1, 2, 3):
        engines = h["engines"] if w != 2 else h["engines"][::-1]
        cut = (len(units) * (w - 1) + 1) // 3
        for eng in engines:
            row = ["v1511"] + [a for u in units[cut:] + units[:cut] for a in (u[::-1] if w == 2 else u)] + ["twin"]
            for arm in row:
                seq += 1
                a = spec["arms"][arm]
                out.append(dict(name="swv-%s-%02d-%s-w%d-%s" % (h["arch"], seq, eng, w, arm), eng=eng, window=w, arm=arm, module=a["module"], pin=a["pin"], cells=list(h["cells"]), profile=False))
    seq = 0
    for eng in h["engines"]:
        for cell in h["cells"]:
            for arm, a in spec["prof"].items():
                seq += 1
                out.append(dict(name="swz-%s-%02d-%s-p%s-%s" % (h["arch"], seq, eng, SHORT[cell], arm), eng=eng, window=0, arm=arm, module=a["module"], pin=a["pin"], cells=[cell], profile=True))
    assert [c["name"] for c in out] == sorted(c["name"] for c in out) and len({c["name"] for c in out}) == len(out)
    return out


def arms_path(label):
    return os.path.join(HERE, "arms-%s.json" % label)


def sidecar(path):
    d = hashlib.sha256(open(path, "rb").read()).hexdigest()
    open(path + ".sha256", "w").write("%s  %s\n" % (d, os.path.basename(path)))
    return d


def checked(path):
    if hashlib.sha256(open(path, "rb").read()).hexdigest() != open(path + ".sha256").read().split()[0]:
        raise SystemExit("REFUSED: %s does not match its sidecar" % path)
    return path


def load_config(label):
    return json.load(open(checked(arms_path(label))))


def ref(label):
    """each round has its own lane branch: a queue runs the branch head, and a later round's column table no longer holds an earlier round's columns"""
    return REF if label in ("base", "s1") else "%s-%s" % (REF, label)


def queue_label(label, host):
    return "%s-%s" % (HOSTS[host]["queue"], label)


def write_queue(cfg, host, names=None, suffix=""):
    """the queue file of one host (all columns, or the named ones for a repeat); never overwrites"""
    h = HOSTS[host]
    cols = [c for c in columns(cfg, host) if names is None or c["name"] in names]
    assert cols and (names is None or len(cols) == len(set(names))), names
    tag = queue_label(cfg["label"], host) + suffix
    cells = ["%s/%s" % (cell, c["name"]) for c in cols for cell in c["cells"]]
    mods = ",".join(sorted({c["module"] for c in cols}))
    line = "\t".join([tag, ref(cfg["label"]), "benchmark-tier.yml", "-f profile=fast -f target=%s -f baseline=false -f competitors=all -f deploy_competitors=%s -f publish=false -f cells=%s"
                      % (host, mods, ",".join(cells))]) + "\n"
    path = os.path.join(ROOT, h["dir"], "PAIRED-queue-%s.tsv" % tag)
    if os.path.exists(path):
        raise SystemExit("REFUSED: %s exists" % path)
    open(path, "w").write(line)
    sidecar(path)
    print(tag, len(cols), "columns", len(cells), "cells", len(line), "bytes", path)
    return path
