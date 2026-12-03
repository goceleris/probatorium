#!/usr/bin/env python3
"""Table generator for the harsh matrix: one line per CELL (driver / path / mode / kind).
usage: table.py <outdir with the *.log of cell.sh> [--tree "<sha + note>"] [--min-calls N ...] > HARSH-MATRIX-<TREE>.md
Verdict: FAIL when WRONG, panics, hangs or counted DATA RACE reports are > 0 in either run of the cell;
INCONCLUSIVE when a run is missing or below the minimum calls / failed calls; else CLEAN.
R1 (drainWithError vs execManyCore) is listed, not counted (v1.6.1, standing rule)."""
import re, sys, glob, os, argparse, collections

ap = argparse.ArgumentParser()
ap.add_argument("out")
ap.add_argument("--tree", default="")
ap.add_argument("--min-calls", type=int, default=1000000)
ap.add_argument("--min-failed", type=int, default=10000)
ap.add_argument("--min-calls-race", type=int, default=200000)
ap.add_argument("--min-failed-race", type=int, default=2000)
ap.add_argument("--min-calls-slow", type=int, default=200000)
ap.add_argument("--min-failed-slow", type=int, default=2000)
ap.add_argument("--min-calls-race-slow", type=int, default=50000)
ap.add_argument("--min-failed-race-slow", type=int, default=500)
ap.add_argument("--slow-kinds", default=r"^(rows-stream|rows-small|hang|batch|tx|m-.*|copyto|copyfrom|resetsession|watch|pipe-twice|pubsub-slow)$")
a = ap.parse_args()
slow_re = re.compile(a.slow_kinds)

def kv(line):
    return dict(re.findall(r'(\w+)=(\S+)', line))

class Run:
    pass

def is_harness_race(block):
    sides = re.findall(r'^(?:Write|Read|Previous write|Previous read|Atomic write|Previous atomic write) at 0x[0-9a-f]+ by [^\n]*\n((?:  [^\n]*\n      [^\n]*\n)+)', block, flags=re.M)
    if not sides: return False
    for sd in sides:
        fr = [f for f in re.findall(r'^  (\S[^\n]*)\n', sd, flags=re.M) if not f.startswith(("runtime.", "sync.", "sync/"))]
        if not fr or "/hmx." not in fr[0]: return False
    return True


runs = []
for f in sorted(glob.glob(a.out + "/*.log")):
    name = os.path.basename(f)[:-4]
    if not (name.endswith("-norace") or name.endswith("-race")):
        continue
    r = Run()
    r.name = name
    r.build = "race" if name.endswith("-race") else "norace"
    base = name[: -len("-" + r.build)]
    r.base = base
    r.txt = open(f, errors="replace").read()
    r.rc = (re.search(r'^rc=(\d+)', r.txt, re.M) or [None, None])[1] if re.search(r'^rc=(\d+)', r.txt, re.M) else None
    r.kinds = {}
    for l in r.txt.splitlines():
        if l.startswith("HMKIND "):
            d = kv(l)
            r.kinds[d["kind"]] = d
            r.drv, r.mode = d["driver"], d["mode"]
    summ = [l for l in r.txt.splitlines() if l.startswith("HM driver=")]
    r.summary = kv(summ[-1]) if summ else {}
    r.engine = r.summary.get("engine", "")
    p = base.split("-")
    if base.startswith("redis-"):
        r.srv, r.path, r.mode_n, r.grp = p[1], "redis/" + p[1], p[2], p[3]
    elif base.startswith("rediscluster-"):
        r.srv, r.path, r.mode_n, r.grp = "redis", "rediscluster", p[1], p[2]
    elif base.startswith("mc-"):
        r.srv, r.path, r.mode_n, r.grp = "memcached", "memcached-" + p[1], p[2], "-"
    elif base.startswith("pg-"):
        r.srv, r.path, r.mode_n, r.grp = "postgres", "pg-" + p[1], p[2], p[3]
    else:
        continue
    # races
    r.races = []
    r.artifacts = 0
    blocks = re.split(r'^==================\n', r.txt, flags=re.M)
    for b in blocks:
        if b.startswith("WARNING: DATA RACE"):
            if is_harness_race(b):  # a race between two harness frames (setup, end-of-run counters), not a driver race
                r.artifacts += 1
                continue
            r.races.append(b)
    # wrong samples: kind -> list
    r.wrong = collections.defaultdict(list)
    r.slowlines = collections.defaultdict(list)
    r.hangs_lines = [l for l in r.txt.splitlines() if l.startswith("HM HANG")]
    r.errclass = collections.defaultdict(list)
    r.canary = [l for l in r.txt.splitlines() if l.startswith("HM canary:")]
    live = [l for l in r.txt.splitlines() if l.startswith("HM canary-live")]
    if not r.canary and live: r.canary = ["HM canary (last live line, the run hung and exited):" + live[-1][len("HM canary-live:"):]]
    for l in r.txt.splitlines():
        if l.startswith("HM wrong: SLOW ["):
            m = re.match(r'HM wrong: SLOW \[([\w-]+) ', l)
            if m: r.slowlines[m.group(1)].append(l[9:])
        elif l.startswith("HM wrong: PANIC ["):
            m = re.match(r'HM wrong: PANIC \[([\w-]+) ', l)
            if m: r.wrong[m.group(1)].append(l[9:])
        elif l.startswith("HM wrong: [verify]"):
            t = l[19:]
            ks = ["batch"] if t.startswith("batch") else ["tx"] if t.startswith("tx") else ["m-insert-select", "m-select-insert"] if t.startswith("multi-statement") else ["resetsession"]
            for k in ks: r.wrong[k].append("[verify] " + t)
        elif l.startswith("HM wrong: [copyfrom-verify"):
            r.wrong["copyfrom"].append(l[9:])
        elif l.startswith("HM wrong: ["):
            m = re.match(r'HM wrong: \[([\w-]+) ', l)
            if m: r.wrong[m.group(1)].append(l[9:])
        elif l.startswith("HM errclass ["):
            m = re.match(r'HM errclass \[([\w-]+)\] (\d+) x (.*)', l)
            if m: r.errclass[m.group(1)].append((int(m.group(2)), m.group(3)))
    runs.append(r)

def race_sig(block):
    """Distinct signature of a race report: the first celeris frame of each side (function and file:line)."""
    sides = []
    for m in re.finditer(r'^(Write|Read|Previous write|Previous read|Atomic write|Previous atomic write) at 0x[0-9a-f]+ by [^\n]*\n((?:  [^\n]*\n      [^\n]*\n)+)', block, flags=re.M):
        fr = re.findall(r'^  ([^\n]+)\n      ([^\n]+?) \+0x', m.group(2), flags=re.M)
        pick = [f for f in fr if "goceleris/celeris/" in f[0] and "/hmx." not in f[0]][:2]
        sides.append(m.group(1).lower().replace("previous ", "prev ") + ": " + " <- ".join(re.sub(r'github.com/goceleris/celeris/', '', f[0]) + " (" + os.path.basename(f[1]) + ")" for f in pick))
    return " || ".join(sides)

def race_tag(block):
    if "drainWithError" in block and "execManyCore" in block: return "R1"
    if "Client).Watch" in block and "getRequest" in block: return "FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release"
    if "resetRequests" in block: return "R2 (resetRequests vs dispatch/extractDirect)"
    if re.search(r'\(\*Pipeline\)\.Exec', block) and re.search(r'dispatch|extractDirect', block): return "R3 (retry slab init in Exec vs dispatch/extractDirect)"
    return ""

def race_kinds(r, block):
    ks = list(r.kinds)
    low = block
    if r.path == "pg-native" or r.path.startswith("pg-"):
        if re.search(r'copyTo|CopyTo', low): return [k for k in ks if k == "copyto"] or ks
        if re.search(r'copyFrom|CopyFrom', low): return [k for k in ks if k == "copyfrom"] or ks
        return ks
    if r.path.startswith("redis") or r.path == "rediscluster":
        if "Client).Watch" in low: return [k for k in ks if k == "watch"] or ks
        if re.search(r'Pipeline', low): return [k for k in ks if k.startswith("pipe") or k == "pipeline"] or ks
        if re.search(r'PubSub|pubsub', low): return [k for k in ks if k.startswith("pubsub")] or ks
        if re.search(r'\(\*Tx\)|\.Tx\b|ClusterTx', low): return [k for k in ks if k in ("tx", "watch")] or ks
        return ks
    return ks

def proposed(path, kind):
    """Proposed lower minimums (calls, failed, calls-race, failed-race), from the throughput of ~100 s / 80 s runs; to be ratified."""
    if path.startswith("redis/"): return (5000, 1000, 1000, 300)
    if path == "rediscluster": return (9000, 3000, 3000, 1300)
    if path.startswith("memcached"): return (6000, 700, 1800, 380)
    if kind in ("simple", "ext-cached", "ext-unnamed"): return (3500, 30, 2500, 30)
    if kind in ("rows-stream", "hang", "copyfrom"): return (100, 25, 50, 20)
    return (800, 40, 600, 40)

cells = collections.OrderedDict()
r1_listed = []
for r in runs:
    for k, d in r.kinds.items():
        key = (r.path, r.mode_n, k)
        c = cells.setdefault(key, {"nr": None, "r": None, "races": [], "r1": [], "engine": r.engine, "runs": []})
        c["nr" if r.build == "norace" else "r"] = (r, d)
        c["runs"].append(r)
    for b in r.races:
        is_r1 = "drainWithError" in b and "execManyCore" in b
        for k in race_kinds(r, b):
            key = (r.path, r.mode_n, k)
            c = cells.setdefault(key, {"nr": None, "r": None, "races": [], "r1": [], "engine": r.engine, "runs": []})
            (c["r1"] if is_r1 else c["races"]).append((r, b))
    if not r.kinds:  # run produced no result at all
        key = (r.path, r.mode_n, "(" + r.grp + ": no result)")
        c = cells.setdefault(key, {"nr": None, "r": None, "races": [], "r1": [], "engine": "", "runs": [r]})
        c["crash"] = (r.build, r.rc)

def num(d, k):
    try: return int(d.get(k, 0))
    except: return 0

out = []
P = out.append
P("# HARSH MATRIX: results\n")
if a.tree: P(f"**Tree:** {a.tree}\n")
P(f"**Minimums used for the verdict** (calls / failed): fast kinds {a.min_calls} / {a.min_failed} without -race, {a.min_calls_race} / {a.min_failed_race} with -race; slow kinds ({a.slow_kinds}) {a.min_calls_slow} / {a.min_failed_slow} and {a.min_calls_race_slow} / {a.min_failed_race_slow}. A cell below its minimum is INCONCLUSIVE.\n")
P("Columns: calls and failed are from the run without -race; `race run` is calls/failed of the -race run of the same cell; WRONG, panics, hangs are the sums of both runs; SLOW = calls that returned more than 1 s after their deadline (both runs); races = DATA RACE reports attributed to the cell (R1 listed separately).\n")
P("| cell (path / mode / kind) | calls | failed | WRONG | panics | hangs | SLOW | race run (calls/failed) | races | verdict | verdict at the proposed figures |")
P("|---|---|---|---|---|---|---|---|---|---|---|")
fails = []; verd = collections.Counter()
for key, c in cells.items():
    path, mode, kind = key
    slow = bool(slow_re.match(kind))
    mc, mf, rc_, rf_ = ((a.min_calls_slow, a.min_failed_slow, a.min_calls_race_slow, a.min_failed_race_slow) if slow else (a.min_calls, a.min_failed, a.min_calls_race, a.min_failed_race))
    nr = c["nr"][1] if c["nr"] else None
    rr = c["r"][1] if c["r"] else None
    calls = num(nr, "calls") if nr else 0; failed = num(nr, "failed") if nr else 0
    rcalls = num(rr, "calls") if rr else 0; rfailed = num(rr, "failed") if rr else 0
    wrong = sum(num(x, "WRONG") for x in (nr, rr) if x)
    panics = sum(num(x, "panics") for x in (nr, rr) if x)
    hangs = sum(num(x, "hangs") for x in (nr, rr) if x)
    slows = sum(num(x, "slow") for x in (nr, rr) if x)
    # stored-data verification findings count as WRONG for the kind
    for rb, rbuild in ((c["nr"], "nr"), (c["r"], "r")):
        if rb:
            n_ver = len([w for w in rb[0].wrong.get(kind, []) if w.startswith("[verify]") or w.startswith("[copyfrom-verify")])
            if n_ver and wrong == 0: wrong += n_ver
    nraces = len(c["races"])
    if kind == "pipe-twice" and nr is not None:
        v = "REFERENCE (not a gate)"
    elif c.get("crash") and c["crash"][1] is None:
        v = "NOT RUN (no finished log yet)"
    elif c.get("crash"):
        v = "FAIL (run crashed/no result: rc=%s)" % c["crash"][1]
    elif wrong or panics or hangs or nraces:
        v = "FAIL"
    elif not c["nr"] or not c["r"] or calls < mc or failed < mf or rcalls < rc_ or rfailed < rf_:
        v = "INCONCLUSIVE"
    else:
        v = "CLEAN"
    pm = proposed(path, kind)
    if v.startswith("INCONCLUSIVE"):
        v2 = "CLEAN" if (c["nr"] and c["r"] and calls >= pm[0] and failed >= pm[1] and rcalls >= pm[2] and rfailed >= pm[3]) else "INCONCLUSIVE"
    else:
        v2 = v.split(" (")[0] if not v.startswith("FAIL") else "FAIL"
    cells[key]["verdict"] = v
    verd[v.split()[0]] += 1
    cells[key]["vals"] = (calls, failed, wrong, panics, hangs, slows, rcalls, rfailed, nraces)
    P(f"| {path} / {mode} / {kind} | {calls} | {failed} | {wrong} | {panics} | {hangs} | {slows} | {rcalls}/{rfailed} | {nraces}{(' (+R1 ' + str(len(c['r1'])) + ')') if c['r1'] else ''} | **{v}** | {v2} |")
    if v.startswith("FAIL"): fails.append(key)
P("")
P("Verdict count: " + ", ".join(f"{k} {n}" for k, n in verd.items()) + "\n")

P("## FAIL cells: what failed (first 3 wrong values verbatim)\n")
for key in fails:
    c = cells[key]; path, mode, kind = key
    P(f"### {path} / {mode} / {kind}")
    ws = []
    for rb in (c["nr"], c["r"]):
        if rb: ws += [(rb[0].build, w) for w in rb[0].wrong.get(kind, [])]
    for b, w in ws[:3]:
        P(f"- ({b}) `{w[:400]}`")
    for rb in (c["nr"], c["r"]):
        if rb:
            hl = [h for h in rb[0].hangs_lines if f"kind={kind}:" in h]
            if hl:
                P(f"- hang ({rb[0].build}): {len(hl)} call(s) did not return within 5 s after their deadline, e.g. `{hl[0]}`; goroutine dump `hang-stack-{rb[0].name}.txt`")
    sigs = collections.Counter()
    for (r, b) in c["races"]:
        sigs[(race_tag(b), race_sig(b))] += 1
    for (tag, sg), n in sigs.most_common(3):
        P(f"- DATA RACE x{n} [{tag or 'untagged'}] {sg[:600]}")
    if c.get("crash"):
        P(f"- run `{c['runs'][0].name}` produced no result (rc={c['crash'][1]})")
P("")
r1 = [(key, c) for key, c in cells.items() if c["r1"]]
if r1:
    P("## R1 (drainWithError vs execManyCore): listed, not counted\n")
    for key, c in r1: P(f"- {key[0]} / {key[1]} / {key[2]}: {len(c['r1'])} report(s) in {sorted(set(r.name for r, _ in c['r1']))}")
    P("")
P("## SLOW calls (> 1 s after the deadline), first lines\n")
seen = set()
for r in runs:
    for k, ls in r.slowlines.items():
        if (r.base, k) in seen: continue
        seen.add((r.base, k)); P(f"- `{r.name}` kind {k}: {len(ls)} sampled; e.g. `{ls[0][:200]}`")
P("")
P("## Latency of cancelled calls: overshoot past the deadline in ms (p50 / p90 / p99 / max), no-race run\n")
P("| cell | failed | p50 | p90 | p99 | max |")
P("|---|---|---|---|---|---|")
for key, c in cells.items():
    if c["nr"] and re.match(r'^(rows-stream|hang|copyfrom|copyto|pipe-.*|pubsub.*|tx|watch)$', key[2]):
        d = c["nr"][1]
        P(f"| {key[0]} / {key[1]} / {key[2]} | {d.get('failed')} | {d.get('overshoot_ms_p50','')} | {d.get('p90','')} | {d.get('p99','')} | {d.get('max','')} |")
P("")
P("## Same-worker canary (hang-class runs: a generous-deadline SELECT on the same worker while the others are cancelled)\n")
for r in runs:
    for l in r.canary: P(f"- `{r.name}`: {l[10:]}")
P("")
P("## Outcome signatures and error classes (top per kind)\n")
for r in runs:
    if r.build != "norace": continue
    for k, ls in r.errclass.items():
        for n, s in sorted(ls, reverse=True)[:3]:
            P(f"- `{r.base}` [{k}] {n} x {s}")
P("")
P("## Runs\n")
P("| run | rc | engine | calls | secs | harness-artifact races excluded |")
P("|---|---|---|---|---|---|")
for r in runs:
    P(f"| {r.name} | {r.rc} | {r.engine} | {r.summary.get('calls','')} | {r.summary.get('secs','')} | {r.artifacts} |")
print("\n".join(out))
