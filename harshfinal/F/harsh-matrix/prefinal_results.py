#!/usr/bin/env python3
"""Pre-final / FINAL results assembler: rebuilds the master file after every lane (run it whenever you like; it only reads).
usage: prefinal_results.py <results dir> <lists dir> <out master .md> [--tree "<text>"] [--main-table <main table.md>]
Per lane: a results table and a verdict CLEAN / FAIL / INCONCLUSIVE by the definition's rules (HARSH-MATRIX-DEFINITION.md):
 harsh cells (table.py): FAIL = WRONG, panics, hangs or counted DATA RACE > 0 in either build; the SIZE RULE gives CLEAN only when the
   failure-condition calls (failed calls) of each build reach the need: 1,000 per build for a cell that was CLEAN on main (and for D cells),
   max(300, 30/p)/2 per build for a cell that FAILED on main at p (p = failures per failed call); else INCONCLUSIVE by name with its numbers.
 K cut cells: FAIL = WRONG or hangs > 0; INCONCLUSIVE = trigger not observed (noReplyObserved > 0), undelivered > 0 or fewer than 1,000 cut calls.
 K close-after (IMMEDIATE) cells, Postgres: the BOUND: FAIL above 1 percent of the cell's calls in false errors (FIN + RST), above 1 percent of the
   kind commit or exec, or any hang / next-call failure / wrong result; otherwise CLEAN with the count listed (insert-returning named separately).
 nested-query program: the default arm (streaming=false) must have ok == runs and stalled == 0; the WithStreaming arm is RECORDED (documented limit).
LOAD RULE, CORRECTED (release bot ruling msg_0c2a4f1f77ed, 2026-11-26 21:08Z): SLOW is only RECORDED (its count is in the table, with the cell's load); it is NOT a verdict and NOT
 an INCONCLUSIVE. A wrong value, a panic, a false success, a data race or a next-call failure counts at ANY load (FAIL). Only a HANG (watchdog) recorded while the cell's own load
 reading (the max of the 1-min load average at the start and at the end of the cell's run, load.log) was above 7 is INCONCLUSIVE (not FAIL) and the cell is listed in RERUN-ALONE.txt (cell lines, `prefinal_run.py ... RERUN-ALONE.txt --workers 1` re-runs them alone into a new results dir, given back with
 --rerun-dir); a hang that repeats alone (load <= 7 in the rerun) is a FAIL (a finding). Every table has a `load` column (max of the cell's readings, `*` when above 7).
The load average (1 min) per lane is the min / mean / max over the cell start and end lines of load.log for the cells of the lane."""
import re, sys, glob, os, subprocess, tempfile, collections, argparse, statistics

ap = argparse.ArgumentParser()
ap.add_argument("res"); ap.add_argument("lists"); ap.add_argument("out")
ap.add_argument("--tree", default="")
ap.add_argument("--rerun-dir", default="")
ap.add_argument("--load-limit", type=float, default=7.0)
ap.add_argument("--main-table", default=os.path.join(os.path.dirname(os.path.abspath(__file__)), "main-a0509cb", "table.md"))
ap.add_argument("--scratch", default=os.environ.get("HM_S") or "/laptop-path-removed/scratchpad/hm")
if "--selftest" in sys.argv: a = None
else: a = ap.parse_args()
H = os.path.dirname(os.path.abspath(__file__))

def kv(l): return dict(re.findall(r'(\w+)=(\S+)', l))
def num(d, k):
    try: return int(d.get(k, 0))
    except Exception: return 0

# ---------- data races: classified by their stacks (coordinator ruling, 2026-11-26) ----------
SIDE_RE = re.compile(r'^(?:Write|Read|Previous write|Previous read|Atomic write|Previous atomic write) at 0x[0-9a-f]+ by [^\n]*\n((?:  [^\n]*\n      [^\n]*\n)+)', re.M)
R1_FRAMES = {("github.com/goceleris/celeris/driver/redis.(*redisConn).execManyCore()", "driver/redis/conn.go", 804),
             ("github.com/goceleris/celeris/driver/redis.(*redisState).drainWithError.func1()", "driver/redis/state.go", 768),   # state.go:766 on main 1e046143
             ("github.com/goceleris/celeris/driver/redis.(*redisState).drainWithError.func1()", "driver/redis/state.go", 766)}
def classify_races(text):
    """(harness, driver, r1). HARNESS-RACE = the ACCESS frame (the first frame that is not runtime / sync / testing) of BOTH stacks is in hmx/ AND no frame of either stack is in goceleris/celeris/driver/.
    R1 (known race R1, #1433, v1.6.1; the ONLY exception, HARSH-MATRIX-DEFINITION.md): the access frames of the two stacks are EXACTLY the two resultErr stores, execManyCore at driver/redis/conn.go:804 and
    drainWithError.func1 at driver/redis/state.go:768 (766 on 1e046143), one frame each; RECORDED, not a FAIL. Anything else (an access in a celeris driver or internal package, a driver frame anywhere, a stack we
    cannot parse, any other shape of the R1 race such as a read of resultErr) is a DRIVER race = FAIL.
    NOTE: the callers below a harness handler (celeris.(*Context).Next, internal/conn, internal/engine/...) are the HTTP server that hosts the harness handler; they do not make a harness race a driver race."""
    harness = driver = r1 = 0
    for b in re.split(r'(?=^WARNING: DATA RACE)', text, flags=re.M):
        if not b.startswith("WARNING: DATA RACE"): continue
        sides = SIDE_RE.findall(b)
        ok = bool(sides); acc_pairs = []
        for sd in sides:
            frames = re.findall(r'^  (\S[^\n]*)\n      ([^\n]*?):(\d+) ', sd, flags=re.M)
            acc = [f for f in frames if not f[0].startswith(("runtime.", "sync.", "sync/", "testing."))]
            if not acc or "/hmx." not in acc[0][0] or any("goceleris/celeris/driver/" in f[0] for f in frames): ok = False
            if acc: acc_pairs.append((acc[0][0], re.sub(r'^/w/', '', acc[0][1]), int(acc[0][2])))
        if ok: harness += 1
        elif len(acc_pairs) == 2 and all(p in R1_FRAMES for p in acc_pairs) and {p[0] for p in acc_pairs} == {x[0] for x in R1_FRAMES}: r1 += 1
        else: driver += 1
    return harness, driver, r1
def run_kinds(text):
    m = re.search(r'^HM driver=\S+ mode=\S+ engine=\S+ kinds=(\S+)', text, re.M)
    return [k.split(":")[0] for k in m.group(1).split(",")] if m else None
def selftest():
    """python3 prefinal_results.py --selftest : feeds classify_races a log with a harness-only report, a celeris-frame (driver) report, and both."""
    H1 = ("WARNING: DATA RACE\nRead at 0x00c0008059f8 by goroutine 42:\n  runtime.slicecopy()\n      /usr/local/go/src/runtime/slice.go:392 +0x0\n  github.com/goceleris/celeris/hmx.(*harness).run()\n      /w/hmx/common_test.go:471 +0xd74\n"
          "  testing.tRunner()\n      /usr/local/go/src/testing/testing.go:2195 +0x164\n\nPrevious write at 0x00c0008059f8 by goroutine 46:\n  github.com/goceleris/celeris/hmx.(*harness).one.func1()\n      /w/hmx/common_test.go:270 +0x450\n"
          "  runtime.deferreturn()\n      /usr/local/go/src/runtime/panic.go:668 +0x58\n  github.com/goceleris/celeris.(*Context).Next()\n      /w/context.go:390 +0x11c\n  github.com/goceleris/celeris/internal/engine/epoll.(*Loop).run()\n      /w/internal/engine/epoll/loop.go:794 +0x1450\n\nGoroutine 42 (running) created at:\n  testing.(*T).Run()\n      /usr/local/go/src/testing/testing.go:2260 +0x7bc\n==================\n")
    D1 = ("WARNING: DATA RACE\nWrite at 0x00c00032a468 by goroutine 66:\n  github.com/goceleris/celeris/driver/redis.(*ClusterClient).applyTopology()\n      /w/driver/redis/cluster.go:695 +0x7f8\n  github.com/goceleris/celeris/hmx.TestHarshRedisCluster.func4()\n      /w/hmx/redis_test.go:477 +0x370\n\n"
          "Previous read at 0x00c00032a468 by goroutine 73:\n  github.com/goceleris/celeris/driver/redis.(*ClusterClient).doWithRetryCmd()\n      /w/driver/redis/cluster.go:839 +0x464\n  github.com/goceleris/celeris/hmx.TestHarshRedisCluster.func4()\n      /w/hmx/redis_test.go:488 +0xdc\n\nGoroutine 66 (running) created at:\n  testing.(*T).Run()\n      /usr/local/go/src/testing/testing.go:2260 +0x7bc\n==================\n")
    R1A = ("WARNING: DATA RACE\nWrite at 0x00c001219530 by goroutine 144:\n  github.com/goceleris/celeris/driver/redis.(*redisConn).execManyCore()\n      /w/driver/redis/conn.go:804 +0x204\n  github.com/goceleris/celeris/hmx.TestHarshRedis.func11()\n      /w/hmx/redis_test.go:271 +0xe0\n\n"
           "Previous write at 0x00c001219530 by goroutine 52:\n  github.com/goceleris/celeris/driver/redis.(*redisState).drainWithError.func1()\n      /w/driver/redis/state.go:768 +0x50\n  github.com/goceleris/celeris/driver/internal/async.(*Bridge).DrainWithError()\n      /w/driver/internal/async/bridge.go:153 +0xf0\n\nGoroutine 52 (running) created at:\n==================\n")
    R1B = R1A.replace("conn.go:804", "conn.go:737")          # same functions, other line: NOT the exception
    R1C = R1A.replace("Write at 0x00c001219530 by goroutine 144:\n  github.com/goceleris/celeris/driver/redis.(*redisConn).execManyCore()\n      /w/driver/redis/conn.go:804", "Read at 0x00c001219530 by goroutine 144:\n  github.com/goceleris/celeris/driver/redis.(*Pipeline).transferResult()\n      /w/driver/redis/pipeline.go:380")   # the read variant: NOT the exception
    assert classify_races(H1) == (1, 0, 0), classify_races(H1)
    assert classify_races(D1) == (0, 1, 0), classify_races(D1)
    assert classify_races("x\n" + H1 + D1 + H1) == (2, 1, 0)
    assert classify_races("no race here\n") == (0, 0, 0)
    assert classify_races("WARNING: DATA RACE\nunparsable\n==================\n") == (0, 1, 0)   # a stack we cannot read is a driver race (FAIL)
    assert classify_races(R1A) == (0, 0, 1), classify_races(R1A)
    assert classify_races(R1B) == (0, 1, 0) and classify_races(R1C) == (0, 1, 0)
    assert classify_races(R1A + D1 + H1) == (1, 1, 1)
    print("selftest ok: harness-only (1,0,0), celeris-frame (0,1,0), mixed, none, unparsable = driver race, R1 exact pair conn.go:804 x state.go:768 = recorded (0,0,1), R1 at another line or the read variant = FAIL")
if "--selftest" in sys.argv:
    selftest(); sys.exit(0)

harness_rerun = {}   # cell -> lane-list line (RERUN-AFTER-HARNESS-FIX.txt)

# ---------- lanes ----------
lanes = collections.OrderedDict()
for f in sorted(glob.glob(os.path.join(a.lists, "lane*.txt"))):
    lanes[os.path.basename(f)[4:-4]] = [l.split()[0] for l in open(f) if l.strip()]
LANE_TITLE = {"C": "C: Postgres harsh (native, database/sql DEFAULT arm = direct after #1441)", "STM": "STM: database/sql WithStreaming arm (harsh) and the nested-query program",
              "D": "D: memcached harsh (H shape)", "DS": "DS: D shape (delay instrument 1 in 10 dispatches, 300 us and 5 ms), memcached",
              "MC5M": "MC5M: memcached loop cells at 5,000,000 calls", "K1": "K1: K lane Postgres (cut before and inside the completion)",
              "K2": "K2: K lane memcached, mid-stream and terminate-backend", "KSTM": "KSTM: K lane, WithStreaming arm and stream cells",
              "KA": "KA: K close-after-the-completion, IMMEDIATE realisation (the gate table)", "KAH": "KAH: close-after, HOLD realisation (recorded, not a gate)",
              "A": "A: Redis harsh (single, Tx, watch, pubsub; cluster)", "B": "B: Redis/Valkey harsh (pipeline, MGET/HGETALL; Valkey)",
              "K1R": "K1R: K lane Redis (cut before and inside the completion)",
              "DR": "DR: D shape (delay instrument 1 in 10 dispatches, 300 us and 5 ms), Redis pipeline retry/release (D4, 28 Nov)",
              "CTLKA": "CTLKA: POSITIVE CONTROL of the close-after cells (tree c0 = old #1459 head e8b5a6f + #1464; a FAIL here is the EXPECTED result: it shows that this harness build detects the fault)",
              "CTLD": "CTLD: POSITIVE CONTROL of the D shape (a1154a6 with the #1438 fix reverted; wrong values are the EXPECTED result at both delays)", "KAR": "KAR: K close-after-the-completion, IMMEDIATE realisation, Redis (first call recorded, next call gate)"}
def log_path(cell):
    """the log of a cell: the alone re-run (--rerun-dir) when it has finished, else the pre-final run"""
    if a.rerun_dir:
        f = os.path.join(a.rerun_dir, cell + ".log")
        if os.path.exists(f) and re.search(r'^rc=\d+', open(f, errors="replace").read(), re.M): return f, True
    return os.path.join(a.res, cell + ".log"), False
def finished(cell):
    f, _ = log_path(cell)
    if not os.path.exists(f): return None
    t = open(f, errors="replace").read()
    m = re.search(r'^rc=(\d+)', t, re.M)
    return (t, int(m.group(1))) if m else ("", None)

# ---------- load ----------
loads = collections.defaultdict(list)
lp = os.path.join(a.res, "load.log")
cell_lane = {c: ln for ln, cs in lanes.items() for c in cs}
if os.path.exists(lp):
    for l in open(lp):
        m = re.match(r'CELL (\S+) (START|END) .*\| ([\d.]+) ', l)
        if m and m.group(1) in cell_lane: loads[cell_lane[m.group(1)]].append(float(m.group(3)))
cell_load = {}
def read_cell_loads(path, into):
    if not os.path.exists(path): return
    tmp = {}
    for l in open(path):
        m = re.match(r'CELL (\S+) (START|END) .*\| ([\d.]+) ', l)
        if m: tmp[m.group(1)] = max(tmp.get(m.group(1), 0.0), float(m.group(3)))
    into.update(tmp)
read_cell_loads(lp, cell_load)
if a.rerun_dir: read_cell_loads(os.path.join(a.rerun_dir, "load.log"), cell_load)   # the alone re-run's own reading replaces the loaded one
def load_cell(c): return cell_load.get(c)
def load_col(v): return "-" if v is None else (f"{v:.1f}*" if v > a.load_limit else f"{v:.1f}")
rerun_lines = {}   # cell -> full lane-list line (RERUN-ALONE.txt)
list_line = {}
for f in sorted(glob.glob(os.path.join(a.lists, "lane*.txt"))):
    for l in open(f):
        if l.strip(): list_line[l.split()[0]] = l.strip()
def load_txt(ln):
    v = loads.get(ln)
    return f"{min(v):.1f} / {statistics.mean(v):.1f} / {max(v):.1f}" if v else "-"

# ---------- main baseline for the size rule ----------
main = {}
if os.path.exists(a.main_table):
    for l in open(a.main_table):
        if not l.startswith("| ") or " / " not in l.split("|")[1] or l.startswith("| cell"): continue
        c = [x.strip().replace("**", "") for x in l.strip().strip("|").split("|")]
        try:
            path, mode, kind = [x.strip() for x in c[0].split(" / ")]
            calls, failed, wrong, panics, hangs, slow = map(int, c[1:7]); races = int(c[8].split()[0]); rc_m, rf_m = map(int, c[7].split("/"))
        except Exception: continue
        main[(path, mode, kind)] = dict(failed=failed, rf=rf_m, fail=wrong + hangs + races)
def need_per_build(path, mode, kind):
    base = path.replace("sqlstm", "sql").replace("sqlregstm", "sqlreg")
    m = main.get((base, mode, kind))
    if m and m["fail"] > 0 and m["failed"] > 0:
        p = m["fail"] / (m["failed"] + m["rf"])   # FINAL (28 Nov 2026, ruling D1): the rate basis of FINAL-PLAN.md (final_plan.py): failures of main over the failed calls of BOTH builds of main (the pre-final divided by the no-race run only)
        return max(300, int(30 / p + 0.999)) // 2 + (1 if max(300, int(30 / p + 0.999)) % 2 else 0), f"FAILED on main at p={p:.3g}"
    return 1000, "clean on main" if m else "no main baseline (own cell)"

# ---------- harsh lanes through table.py ----------
def harsh_table(lane, rename):
    """Symlink the lane's logs (renamed so table.py groups them) into a fresh dir, run table.py with the minimums off, apply the size rule."""
    d = tempfile.mkdtemp(prefix="pfres-", dir=a.scratch)
    n = 0; orig = {}; reran = set()
    for c in lanes.get(lane, []):
        src, was_rerun = log_path(c)
        if not os.path.exists(src): continue
        dst = rename(c)
        if dst:
            os.symlink(src, os.path.join(d, dst + ".log")); n += 1; orig[dst] = c
            if was_rerun: reran.add(dst)
    if not n: return [], collections.Counter(), "no cell has produced a log yet"
    p = subprocess.run([sys.executable, os.path.join(H, "table.py"), d, "--min-calls", "0", "--min-failed", "0", "--min-calls-race", "0", "--min-failed-race", "0",
                        "--min-calls-slow", "0", "--min-failed-slow", "0", "--min-calls-race-slow", "0", "--min-failed-race-slow", "0"], capture_output=True, text=True)
    rows = []; verd = collections.Counter()
    for l in p.stdout.splitlines():
        if not l.startswith("| ") or " / " not in l.split("|")[1] or l.startswith("| cell"): continue
        c = [x.strip().replace("**", "") for x in l.strip().strip("|").split("|")]
        try:
            path, mode, kind = [x.strip() for x in c[0].split(" / ")]
            calls, failed, wrong, panics, hangs, slow = map(int, c[1:7]); rc_, rf_ = map(int, c[7].split("/")); races = int(c[8].split()[0]); v = c[9]
        except Exception: continue
        need, why = need_per_build(path, mode, kind)
        pbase = "mc-" + path[len("memcached-"):] if path.startswith("memcached-") else ("redis-" + path[len("redis/"):] if path.startswith("redis/") else path)
        pref = pbase + "-" + mode + "-"
        runs_here = [rn for rn in orig if rn.startswith(pref) and (run_kinds(open(os.path.join(d, rn + ".log"), errors="replace").read()) is None or kind in run_kinds(open(os.path.join(d, rn + ".log"), errors="replace").read()))]
        hr = dr = r1n = 0
        for rn in runs_here:
            h1, d1, r1c = classify_races(open(os.path.join(d, rn + ".log"), errors="replace").read())
            hr += h1; dr += d1; r1n += r1c
            if h1 and not d1 and orig[rn] in list_line: harness_rerun[orig[rn]] = list_line[orig[rn]]
        rl = [load_cell(orig[rn]) for rn in runs_here if load_cell(orig[rn]) is not None]
        rowload = max(rl) if rl else None
        loaded = rowload is not None and rowload > a.load_limit
        was_rr = any(rn in reran for rn in runs_here)
        hardfail = wrong > 0 or panics > 0 or races > 0 or dr > 0 or v.startswith("FAIL (run crashed")
        if hardfail: vv = "FAIL" if not dr else "FAIL (DATA RACE in a driver or internal frame)"
        elif hr > 0: vv = "INCONCLUSIVE (harness defect: DATA RACE with both stacks in hmx/, re-run after the harness fix)"
        elif hangs > 0 and not loaded: vv = "FAIL (hang at load <= %g%s)" % (a.load_limit, ", repeated alone" if was_rr else "")
        elif hangs > 0 and loaded:
            vv = f"INCONCLUSIVE (hang under load {rowload:.1f} > {a.load_limit:g}: re-run alone)"
            for rn in runs_here:
                t0 = open(os.path.join(d, rn + ".log"), errors="replace").read()
                if re.search(r'^HM HANG', t0, re.M) and orig[rn] in list_line: rerun_lines[orig[rn]] = list_line[orig[rn]]
        elif v.startswith("FAIL"): vv = "FAIL"
        elif v.startswith("NOT RUN") or v.startswith("REFERENCE"): vv = v.split(" (")[0]
        elif v.startswith("INCONCLUSIVE"): vv = "INCONCLUSIVE (a build is missing)"
        elif failed < need or rf_ < need: vv = f"INCONCLUSIVE (failure-condition calls {failed} / {rf_} (no-race / race), need {need} per build, {why})"
        else: vv = "CLEAN"
        verd[vv.split()[0]] += 1
        rows.append(f"| {path} / {mode} / {kind} | {calls} | {failed} | {wrong} | {panics} | {hangs} | {slow} | {rc_}/{rf_} | {max(races, dr)}{f' (+{hr} harness)' if hr else ''}{f' (+{r1n} R1 recorded: known race R1, #1433, v1.6.1)' if r1n else ''} | {load_col(rowload)}{' (alone re-run)' if was_rr else ''} | **{vv}** |")
    return rows, verd, ""

def ren_pg(c):
    return c if c.startswith("pg-") and not c.startswith("pg-stm-") else None
def ren_stm(c):
    m = re.match(r'pg-stm-(sqlreg|sql)-(.*)', c)
    return f"pg-{m.group(1)}stm-{m.group(2)}" if m else None
def ren_mc(c): return c if c.startswith("mc-") else None
def ren_ds(c):
    m = re.match(r'd(300|5000)-mc-(text|binary)-(.*)', c)
    return f"mc-{m.group(2)}d{m.group(1)}-{m.group(3)}" if m else None
def ren_dr(c):
    m = re.match(r'd(300|5000)-redis-redis-(.*)', c)
    return f"redis-redisd{m.group(1)}-{m.group(2)}" if m else None
def ren_ctld(c):
    m = re.match(r'ctl-d(300|5000)-mc-(text|binary)-(.*)', c)
    return f"mc-{m.group(2)}ctld{m.group(1)}-{m.group(3)}" if m else None
def ren_5m(c):
    m = re.match(r'mc5m-(text|binary)-(.*)', c)
    return f"mc-{m.group(1)}5m-{m.group(2)}" if m else None
def ren_redis(c): return c if c.startswith(("redis-", "rediscluster-")) else None
HARSH = {"C": ren_pg, "D": ren_mc, "DS": ren_ds, "DR": ren_dr, "CTLD": ren_ctld, "MC5M": ren_5m, "A": ren_redis, "B": ren_redis}

# ---------- K lanes ----------
def k_rows(lane):
    rows = []; verd = collections.Counter(); hangs_total = 0; nextcall_total = 0; notes = 0
    for c in lanes.get(lane, []):
        r = finished(c)
        if r is None: rows.append(f"| {c} | (not run yet) | | | | | | | NOT RUN |"); verd["NOT"] += 1; continue
        t, rc = r
        labs = [kv(l) for l in t.splitlines() if l.startswith("HMK label")]
        nxt = len(re.findall(r'next-call\]', t)); hg = len(re.findall(r'HANG', t)); nn = len(re.findall(r'^HMK note', t, re.M))
        ld = load_cell(c); lcol = load_col(ld); loaded = ld is not None and ld > a.load_limit
        if not labs:
            rows.append(f"| {c} | no result (rc={rc}) | | | | | | {lcol} | VOID (re-run) |"); verd["VOID"] += 1; continue
        after = "-after-" in c
        tot = dict(calls=0, fin=0, rst=0, wrong=0, hangs=0, und=0, noreply=0, nilerr=0, wrongkind=0, slow=0)
        per = []
        for L in labs:
            calls = num(L, "calls"); fin = num(L, "falseErrFIN"); rst = num(L, "falseErrRST"); wr = num(L, "WRONG"); hgl = num(L, "hangs")
            tot["calls"] += calls; tot["fin"] += fin; tot["rst"] += rst; tot["wrong"] += wr; tot["hangs"] += hgl; tot["und"] += num(L, "undelivered"); tot["noreply"] += num(L, "noReplyObserved")
            tot["nilerr"] += num(L, "nilErrReturned"); tot["wrongkind"] += num(L, "wrongErrKind"); tot["slow"] += num(L, "slow")
            if after and fin + rst: per.append(f"{L['kind']} {fin}/{rst}")
        nhang = tot["hangs"] + hg
        hangs_total += nhang; nextcall_total += nxt; notes += nn
        rerun_this = False
        if after:
            pgcell = "-pg-" in c
            other = max(tot["wrong"] - tot["fin"] - tot["rst"], 0)
            fe = tot["fin"] + tot["rst"]
            ck = {L["kind"]: num(L, "falseErrFIN") + num(L, "falseErrRST") for L in labs}
            kcalls = {L["kind"]: num(L, "calls") for L in labs}   # REFREEZE 29 Nov 2026: the per-kind bound is 1 percent of the kind's own calls (320 at 40 iterations, 960 in the lengthened control)
            bad = []
            if nxt: bad.append("next-call failure")
            if pgcell:
                if fe > 0.01 * tot["calls"]: bad.append(f"false errors {fe} > 1% of {tot['calls']}")
                for kk in ("commit", "exec"):
                    if ck.get(kk, 0) > 0.01 * kcalls.get(kk, 320): bad.append(f"{kk} false errors {ck[kk]} > 1%")
            if other - nxt > 0: bad.append("wrong result")
            if nhang and not loaded: bad.append("hang at load <= %g" % a.load_limit)   # REFREEZE 29 Nov 2026: a hang is named in the FAIL reasons even when another reason is present (the verdict is FAIL either way; laneKAH needs the reason to keep the row mailed)
            if bad: v = "FAIL (" + ", ".join(bad) + ")"
            elif nhang and not loaded: v = "FAIL (hang at load <= %g)" % a.load_limit
            elif nhang and loaded: v = f"INCONCLUSIVE (hang under load {ld:.1f} > {a.load_limit:g}: re-run alone)"; rerun_this = True
            elif tot["noreply"]: v = "INCONCLUSIVE (trigger not observed)"
            else: v = "CLEAN" if fe == 0 else (f"CLEAN WITH COUNT {fe}" if pgcell else "RECORDED")
            ir = ""
            for L in labs:
                if L["kind"] == "insert-returning" and num(L, "falseErrFIN") + num(L, "falseErrRST"): ir = f" insert-returning {num(L,'falseErrFIN')}/{num(L,'falseErrRST')} (EFFECT APPLIED, REPORTED AS FAILED)"
            rows.append(f"| {c} | {tot['calls']} | FIN {tot['fin']} / RST {tot['rst']} | {'; '.join(per) or '-'}{ir} | {nxt} | {nhang} (SLOW {tot['slow']}) | {nn} | {lcol} | **{v}** |")
        else:
            und = tot["und"]
            if tot["wrong"] or nxt: v = "FAIL"
            elif nhang and not loaded: v = "FAIL (hang at load <= %g)" % a.load_limit
            elif nhang and loaded: v = f"INCONCLUSIVE (hang under load {ld:.1f} > {a.load_limit:g}: re-run alone)"; rerun_this = True
            elif tot["noreply"] or und or nn: v = "INCONCLUSIVE (trigger not observed / undelivered)"
            elif min(num(L, "calls") for L in labs) < 1000: v = "INCONCLUSIVE (fewer than 1,000 cut calls in a kind)"
            else: v = "CLEAN"
            rows.append(f"| {c} | {tot['calls']} | nil error {tot['nilerr']} / wrong error kind {tot['wrongkind']} | WRONG {tot['wrong']} | {nxt} | {nhang} (SLOW {tot['slow']}) | {nn} | {lcol} | **{v}** |")
        if rerun_this and c in list_line: rerun_lines[c] = list_line[c]
        verd[v.split()[0]] += 1
    return rows, verd, hangs_total, nextcall_total, notes

def nested_rows():
    rows = []; verd = collections.Counter()
    for c in lanes.get("STM", []):
        if not c.startswith("nested-"): continue
        r = finished(c)
        if r is None: rows.append(f"| {c} | (not run yet) | NOT RUN |"); verd["NOT"] += 1; continue
        t, rc = r
        m = re.search(r'HMN par=(\d+) streaming=(\w+) runs=(\d+) ok=(\d+) stalled=(\d+) \(until the 25 s ctx=(\d+), error=(\d+), late without error=(\d+)\) worstInner=(\S+)', t)
        if not m: rows.append(f"| {c} | no result (rc={rc}) | VOID |"); verd["VOID"] += 1; continue
        par, stm, runs, ok, stalled, ctx, err, late, worst = m.groups()
        if stm == "false": v = "CLEAN" if int(ok) == int(runs) and int(stalled) == 0 else "FAIL"
        else: v = "RECORDED (documented limit of the loop path)"
        verd[v.split()[0]] += 1
        rows.append(f"| {c} | par {par}, streaming {stm}: runs {runs}, ok {ok}, stalled {stalled} (ctx {ctx}, error {err}, late without error {late}), worst inner {worst} | **{v}** |")
    return rows, verd

# ---------- assemble ----------
out = []; P = out.append
P("# PRE-FINAL RESULTS (rebuilt by prefinal_results.py from the cell logs; read-only)\n")
sp = os.path.join(a.lists, "SUMMARY-PARAGRAPH.md")
if os.path.exists(sp): P("## Summary in plain words\n\n" + open(sp).read().strip() + "\n")
P(f"Tree: {a.tree or '(see the run header)'}\n")
P(f"Results dir: `{a.res}`; lane lists: `{a.lists}`; FINAL (frozen 28 Nov 2026): every lane of the frozen list runs, the Redis/Valkey lanes included; lanes CTLKA and CTLD are the positive controls (a FAIL there is the expected result) and lane KAH is recorded, never a gate.\n")
tp = os.path.join(a.lists, "TREES.md")
if os.path.exists(tp): P(open(tp).read() + "\n")
ev = os.path.join(a.res, "WORKER-EVENTS.log")
P("## Workers and load\n")
P("Two workers (as ruled). " + ("Events (prefinal_watch.py: ONE-WORKER when load1 > 10 for ten consecutive minutes while C-lane cells run, removed below 8):\n" if os.path.exists(ev) else "No ONE-WORKER event so far (the watcher creates ONE-WORKER when load1 > 10 for ten consecutive minutes while C-lane cells run, and removes it below 8).\n"))
if os.path.exists(ev):
    for l in open(ev): P("- " + l.strip())
    P("")
al = os.path.join(a.res, "ALERTS.log")
if os.path.exists(al):
    P("Alerts so far (ALERTS.log):\n")
    for l in open(al): P("- " + l.strip())
    P("")
P("Trigger audit (HARSH-MATRIX-DEFINITION.md, TRIGGER AUDIT): every cut, kill and close of the K lanes is triggered by an observed event (requests seen by the proxy, a complete reply recognised from the proxy bytes, a byte count, a row count read by the caller); the D-shape delay is the stimulus, not a trigger; harsh cells have no cut. A K cell that prints `trigger not observed` is INCONCLUSIVE by definition.\n")
lane_verdicts = collections.OrderedDict(); sections = []
CTL = ("CTLKA", "CTLD")
for ln in ("C", "STM", "D", "DS", "DR", "MC5M", "K1", "K2", "KSTM", "KA", "KAH", "A", "B", "K1R", "KAR", "CTLKA", "CTLD"):
    if ln not in lanes: continue
    n_total = len(lanes[ln]); n_done = sum(1 for c in lanes[ln] if finished(c) and finished(c)[1] is not None)
    sec = [f"## Lane {LANE_TITLE.get(ln, ln)}\n", f"Cells finished: {n_done} of {n_total}. Load average (1 min) min / mean / max over the lane's cells: {load_txt(ln)}.\n"]
    verd = collections.Counter(); extra = ""
    if ln in HARSH or ln == "STM":
        rows, verd, why = harsh_table(ln, HARSH.get(ln, ren_stm))
        sec += ["| cell (path / mode / kind) | calls | failed | WRONG | panics | hangs | SLOW (recorded only) | race run calls/failed | races | load (max, * = above 7) | verdict |", "|---|---|---|---|---|---|---|---|---|---|---|"] + rows
        if why: sec.append(why)
        if ln == "STM":
            nr, nv = nested_rows(); verd.update(nv)
            sec += ["", "Nested-query program (default arm must be CLEAN: 4 and 8 goroutines; the WithStreaming arm is recorded):", "", "| cell | result | verdict |", "|---|---|---|"] + nr
        hangs_txt = sum(int(re.search(r'\| (\d+) \| \d+ \| \d+ \| \d+/', r).group(1)) if re.search(r'\| (\d+) \| \d+ \| \d+ \| \d+/', r) else 0 for r in rows) if False else None
    else:
        rows, verd, hg, nxt, nn = k_rows(ln)
        if ln in ("KA", "KAR"):
            sec += ["| cell | calls | first-call false errors (FIN / RST) | per kind FIN/RST | next-call failures | hangs | trigger notes | load (max, * = above 7) | verdict |", "|---|---|---|---|---|---|---|---|---|"] + rows
        else:
            sec += ["| cell | cut calls | nil error / wrong error kind | WRONG | next-call failures | hangs | trigger notes | load (max, * = above 7) | verdict |", "|---|---|---|---|---|---|---|---|---|"] + rows
        sec.append(f"\nHangs in this lane: {hg}; next-call failures: {nxt}; trigger-not-observed notes: {nn}.")
    if ln == "KAH":   # D6, REFREEZE 29 Nov 2026: laneKAH stays recorded, never a gate for its 1-percent BOUND only; a row with any other FAIL reason (wrong value or panic, next-call failure, hang) keeps its FAIL and the watcher mails it
        sec = [re.sub(r'\*\*FAIL (\((?:false errors \d+ > 1% of \d+|(?:commit|exec) false errors \d+ > 1%)(?:, (?:false errors \d+ > 1% of \d+|(?:commit|exec) false errors \d+ > 1%))*\))\*\*', r'**RECORDED, NOT A GATE (HOLD realisation): FAIL \1**', s) if s.startswith("| ") else s for s in sec]
    if ln in CTL:   # a positive control: FAIL rows are the EXPECTED result (and must not be mailed as FAIL by the watcher): they are renamed
        sec = [re.sub(r'\*\*FAIL', '**CONTROL SHOWS THE FAULT: FAIL', s) if s.startswith("| ") else s for s in sec]
    if n_done < n_total: lv = "INCONCLUSIVE (lane not finished: %d of %d cells)" % (n_done, n_total)
    elif verd.get("FAIL"): lv = "FAIL"
    elif verd.get("INCONCLUSIVE") or verd.get("VOID") or verd.get("NOT"): lv = "INCONCLUSIVE"
    else: lv = "CLEAN"
    if n_done < n_total and verd.get("FAIL"): lv = "FAIL (lane not finished: %d of %d cells)" % (n_done, n_total)
    if ln == "KAH":
        nm = sum(1 for x in sec if x.startswith("| ") and "**FAIL" in x)   # REFREEZE 29 Nov 2026: rows that stayed FAIL (wrong value, next-call failure, hang) are mailed
        lv = ("FAIL (HOLD realisation: %d cell(s) with a wrong value, next-call failure or hang, mailed; %d cell(s) over the 1 percent bound are recorded, not a gate)" % (nm, verd.get("FAIL", 0) - nm)) if nm else ("RECORDED, NOT A GATE (HOLD realisation; %d of %d cells finished; %d cell(s) FAIL by the bound: read at the end, not mailed)" % (n_done, n_total, verd.get("FAIL", 0)))
    if ln in CTL:
        nf = verd.get("FAIL", 0)
        lv = ("CONTROL SHOWS THE FAULT (%d of %d cells FAIL, as they must)" % (nf, n_total)) if n_done == n_total and nf else ("CONTROL DOES NOT FAIL: it has not shown the fault, the dependent cells are INCONCLUSIVE by name" if n_done == n_total else "CONTROL NOT FINISHED (%d of %d cells)" % (n_done, n_total))
    lane_verdicts[ln] = (lv, dict(verd), n_done, n_total)
    sec.append(f"\n**Lane {ln} verdict: {lv}** ({', '.join(f'{k} {v}' for k, v in verd.items()) or 'no cells'})\n")
    sections.append("\n".join(sec))
P("## Summary\n")
P("| lane | cells finished | verdict | counts | load avg min / mean / max |")
P("|---|---|---|---|---|")
for ln, (lv, vd, nd, nt) in lane_verdicts.items():
    P(f"| {ln} | {nd} / {nt} | **{lv}** | {', '.join(f'{k} {v}' for k, v in vd.items())} | {load_txt(ln)} |")
P("")
P("\n".join(sections))
open(a.out, "w").write("\n".join(out) + "\n")
open(os.path.join(a.res, "RERUN-AFTER-HARNESS-FIX.txt"), "w").write("".join(l + "\n" for l in harness_rerun.values()))
open(os.path.join(a.res, "RERUN-ALONE.txt"), "w").write("".join(l + "\n" for l in rerun_lines.values()))
print("wrote", a.out, "; lanes:", {k: v[0].split()[0] for k, v in lane_verdicts.items()})
