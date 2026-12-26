#!/usr/bin/env python3
"""Run the pre-final / FINAL cells two at a time (a pool of 2 workers over every cell of every list, longest first).
FINAL (frozen 28 Nov 2026) changes against the pre-final script: H = the directory of THIS script (the frozen copy of the harness: its cell.sh and runlane.sh), S = $HM_S (default: the session scratchpad of the freeze);
 --fresh: refuse to start when <results dir> exists and is not empty (runlane.sh skips every cell whose log ends with rc=, so reusing an old directory would silently skip cells);
 --only RE / --skip RE: run only (or not) the cells whose name matches the regular expression (phase 1 = --skip -pb-, phase 2 = --only -pb- --workers 1);
 binaries: names ctl-ca-* run on bin-<name>-ctl-ca, ctl-d* on bin-<name>-ctl-d (the positive controls, built from the control trees in the same harness build), d300-/d5000- on bin-<name>-d.
usage: prefinal_run.py <name> <lists dir> <results dir> [lane glob ...] [--workers N] [--fresh] [--only RE] [--skip RE]   (N default 2; the alone re-run is: prefinal_run.py pf2 <results dir> <rerun dir> RERUN-ALONE.txt --workers 1)      (default: all lane*.txt)
 - the binary of a cell: bin-<name>-d for the D-shape cells (names d300-* / d5000-*), bin-<name> for all others
 - one line per cell start/end with the 1-minute load average in <results>/load.log (start, and the end of each cell)
 - a cell whose log already ends with rc= is skipped (resumable); a cell is `<name> <race|norace> <Test> VAR=val ...` (runlane.sh format)
 - run it with the timing lock held by the coordinator; it starts and ends with LANE START/END lines in load.log
"""
import sys, os, re, glob, subprocess, time, threading, queue
argv = sys.argv[1:]
workers = 2
if "--workers" in argv:
    i = argv.index("--workers"); workers = int(argv[i + 1]); del argv[i:i + 2]
fresh = "--fresh" in argv
if fresh: argv.remove("--fresh")
only = skip = None
if "--only" in argv:
    i = argv.index("--only"); only = re.compile(argv[i + 1]); del argv[i:i + 2]
if "--skip" in argv:
    i = argv.index("--skip"); skip = re.compile(argv[i + 1]); del argv[i:i + 2]
name, lists, res = argv[0], argv[1], argv[2]
globs = argv[3:] or ["lane*.txt"]
S = os.environ.get("HM_S", "/laptop-path-removed/scratchpad/hm")
H = os.path.dirname(os.path.abspath(__file__))
if fresh and os.path.isdir(res) and os.listdir(res):
    sys.exit(f"prefinal_run.py --fresh: results directory {res} exists and is not empty: FINAL needs a new, empty directory (runlane.sh skips every cell whose log already ends with rc=)")
os.makedirs(res, exist_ok=True)
cells = []
for g in globs:
    for f in sorted(glob.glob(os.path.join(lists, g))):
        for l in open(f):
            l = l.strip()
            if not l: continue
            cn = l.split()[0]
            if only is not None and not only.search(cn): continue
            if skip is not None and skip.search(cn): continue
            cells.append(l)
def est(l):
    m = re.search(r'HM_SECS=(\d+)', l)
    s = int(m.group(1)) if m else 0
    if s <= 1:  # K lanes: iterations decide; rough minutes per cell from the W1 measurements
        it = int(re.search(r'HM_ITERS=(\d+)', l).group(1)) if 'HM_ITERS=' in l else 40
        kinds = len(re.search(r'HM_KIND=(\S+)', l).group(1).split(',')) if 'HM_KIND=' in l else 4
        s = it * kinds * 0.35
    return s
cells.sort(key=est, reverse=True)
q = queue.Queue()
for c in cells: q.put(c)
lock = threading.Lock()
def log(msg):
    with lock:
        open(os.path.join(res, "load.log"), "a").write(msg + " | " + os.popen("uptime").read().strip().split("load averages:")[-1].strip() + "\n")
def worker():
    while True:
        try: line = q.get_nowait()
        except queue.Empty: return
        cname = line.split()[0]
        logf = os.path.join(res, cname + ".log")
        if os.path.exists(logf) and re.search(r'^rc=\d+', open(logf, errors="replace").read(), re.M): continue
        one = os.path.join(res, "one-" + cname + ".txt")
        open(one, "w").write(line + "\n")
        suffix = "-ctl-ca" if cname.startswith("ctl-ca-") else "-ctl-d" if cname.startswith("ctl-d") else "-d" if re.match(r'd(300|5000)-', cname) else ""
        binary = os.path.join(S, "bin-" + name + suffix)
        log(f"CELL {cname} START {time.strftime('%H:%M:%S')}")
        env = dict(os.environ, HM_RUNPFX="pf-")
        subprocess.run([os.path.join(H, "runlane.sh"), binary, res, one], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        log(f"CELL {cname} END {time.strftime('%H:%M:%S')}")
log(f"LANE START {time.strftime('%H:%M:%S')} {len(cells)} cells, estimated {sum(est(c) for c in cells)/(3600*workers):.1f} h at {workers} worker(s)")
ts = [threading.Thread(target=worker) for _ in range(workers)]
[t.start() for t in ts]; [t.join() for t in ts]
log(f"LANE END {time.strftime('%H:%M:%S')}")
