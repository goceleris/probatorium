#!/usr/bin/env python3
"""Watcher of a pre-final / FINAL run (self-running; start it once with nohup, it needs nobody):
 - every --interval seconds (default 60) samples the 1-minute load average (uptime);
 - ONE-WORKER: when load1 > --high (10, the core count) for --minutes (10) CONSECUTIVE samples while a C-lane cell (container hmrun-pf-pg-*) runs, it creates
   <results>/ONE-WORKER (after making sure the single token <results>/.cgate-free exists); cell.sh then lets only ONE Postgres harsh cell start at a time (the second
   worker idles at the start of its next C-lane cell; a running cell is never touched). It removes the flag (an mv to ONE-WORKER.removed-<time>, never an rm) when
   load1 < --low (8). Events: <results>/WORKER-EVENTS.log, e.g. "dropped to one worker at 20:31Z (load1 10.4 for 10 minutes)"; prefinal_results.py prints them at the top
   of PREFINAL-RESULTS.md.
 - MAIL-BOT-NOW.txt: every new FAIL cell (cell, verdict row, first bad log lines) is appended, the bot is mailed at once; the log scan runs every sample.
 - ALERTS.log: load1 above 7 for --minutes consecutive samples; a FAIL lane or cell in the master file.
 - every --master-every seconds (1200) rebuilds the master file (prefinal_results.py).
Test without load: --load-seq FILE (one load value per line, one per iteration, the last repeats), --assume-c-running, --interval 0.01, --no-master, --max-iter N.
usage: prefinal_watch.py --results DIR --lists DIR --master FILE [--tree TEXT] [options]"""
import argparse, os, re, subprocess, sys, time

ap = argparse.ArgumentParser()
ap.add_argument("--results", required=True); ap.add_argument("--lists", required=True); ap.add_argument("--master", required=True)
ap.add_argument("--tree", default=""); ap.add_argument("--interval", type=float, default=60.0)
ap.add_argument("--high", type=float, default=10.0); ap.add_argument("--low", type=float, default=8.0); ap.add_argument("--alert", type=float, default=7.0)
ap.add_argument("--minutes", type=int, default=10); ap.add_argument("--master-every", type=float, default=1200.0)
ap.add_argument("--load-seq", default=""); ap.add_argument("--assume-c-running", action="store_true")
ap.add_argument("--no-master", action="store_true"); ap.add_argument("--max-iter", type=int, default=0)
ap.add_argument("--rerun-dir", default="")
ap.add_argument("--scan", type=int, default=1, help="1 = every sample scan the growing cell logs for FAIL markers and rebuild the master at once")
a = ap.parse_args()
H = os.path.dirname(os.path.abspath(__file__))
R = a.results
os.makedirs(R, exist_ok=True)
seq = [float(x) for x in open(a.load_seq).read().split()] if a.load_seq else None

def now_z(): return time.strftime("%H:%MZ", time.gmtime())
def log(fn, msg): open(os.path.join(R, fn), "a").write(f"{time.strftime('%H:%M:%SZ', time.gmtime())} {msg}\n")
def load1(i):
    if seq is not None: return seq[min(i, len(seq) - 1)]
    return float(os.popen("uptime").read().split("load averages:")[-1].split()[0].replace(",", "."))
def c_running():
    if a.assume_c_running: return True
    return "hmrun-pf-pg-" in os.popen("docker ps --format '{{.Names}}' 2>/dev/null").read()
def token_ok():
    """the single token exists (free) or is held by a live pid; create it when neither"""
    free = os.path.join(R, ".cgate-free")
    if os.path.exists(free): return
    for f in os.listdir(R):
        if f.startswith(".cgate-held-"):
            try:
                os.kill(int(f.rsplit("-", 1)[1]), 0); return
            except (ProcessLookupError, ValueError):
                os.rename(os.path.join(R, f), free); return
            except PermissionError: return
    fd = os.open(free, os.O_CREAT | os.O_EXCL | os.O_WRONLY); os.close(fd)
def master():
    if a.no_master: return
    cmd = [sys.executable, os.path.join(H, "prefinal_results.py"), R, a.lists, a.master, "--tree", a.tree]
    if a.rerun_dir: cmd += ["--rerun-dir", a.rerun_dir]
    subprocess.run(cmd, capture_output=True, text=True)
    try: t = open(a.master).read()
    except Exception: return
    for m in re.finditer(r'\*\*Lane (\w+) verdict: (FAIL[^*]*)\*\*', t):
        k = "lane " + m.group(1)
        if k not in seen: seen.add(k); log("ALERTS.log", f"{k}: {m.group(2)}")
    for m in re.finditer(r'^\| ([^|]+?) \|.*\*\*(FAIL[^*]*)\*\*', t, re.M):
        if re.fullmatch(r'[A-Z0-9]{1,5}', m.group(1).strip()): continue   # a row of the Summary table (lane), not a cell
        k = "cell " + m.group(1)
        if k not in seen:
            seen.add(k); log("ALERTS.log", f"{k}: {m.group(2)}")
            # a FAIL (wrong value, panic, race, false success, next-call failure at any load; a hang at load <= 7 or repeated alone): the bot is mailed at once
            with open(os.path.join(R, "MAIL-BOT-NOW.txt"), "a") as mf:
                mf.write(f"{time.strftime('%FT%TZ', time.gmtime())} MAIL THE BOT NOW: cell {m.group(1)}: {m.group(2)}\n  master row: {m.group(0)[:600]}\n")
                for l in first_bad_lines(m.group(1)): mf.write("  log: " + l + "\n")
                mf.write("\n")

import glob
MARK = re.compile(r'^(HM wrong: (?!SLOW)|HMK wrong:|panic: |HM HANG|HMK .*HANG|WARNING: DATA RACE)|next-call\]|PANIC', re.M)
offsets = {}
def scan_logs():
    """read only the bytes appended to each cell log since the last sample; True when a FAIL marker (not SLOW) appeared"""
    hit = False
    for f in glob.glob(os.path.join(R, "*.log")):
        b = os.path.basename(f)
        if b in ("load.log", "pf3-build.log", "ALERTS.log", "WORKER-EVENTS.log"): continue
        try: sz = os.path.getsize(f)
        except OSError: continue
        off = offsets.get(f, 0)
        if sz <= off: continue
        with open(f, "rb") as fh:
            fh.seek(off); chunk = fh.read(sz - off).decode("utf-8", "replace")
        offsets[f] = sz
        if MARK.search(chunk): hit = True
    return hit
def first_bad_lines(rowkey):
    """the first wrong / panic / hang lines of the logs that belong to a table row or K cell (for the mail file)"""
    out = []
    m = re.match(r'(\S+) / (\S+) / (\S+)', rowkey)
    if m:
        path, mode = m.group(1), m.group(2)
        base = "mc-" + path[len("memcached-"):] if path.startswith("memcached-") else ("redis-" + path[len("redis/"):] if path.startswith("redis/") else path)
        pats = [os.path.join(R, base + "-" + mode + "-*.log")]
    else:
        pats = [os.path.join(R, rowkey.strip() + ".log")]
    for p in pats:
        for f in sorted(glob.glob(p)):
            for l in open(f, errors="replace"):
                if re.match(r'(HM wrong: (?!SLOW)|HMK wrong:|panic: |HM HANG|WARNING: DATA RACE)', l) or "next-call]" in l:
                    out.append(os.path.basename(f) + ": " + l.strip()[:300]); break
    return out
seen = set(); above_alert = 0; above_high = 0; one = False; last_master = 0.0; last_force = 0.0; i = 0
one = os.path.exists(os.path.join(R, "ONE-WORKER"))
for _f in glob.glob(os.path.join(R, "*.log")):   # what is already in the logs is covered by the first master rebuild; the scan reads only what is appended from now on
    try: offsets[_f] = os.path.getsize(_f)
    except OSError: pass
while True:
    ld = load1(i); i += 1
    above_alert = above_alert + 1 if ld > a.alert else 0
    if above_alert == a.minutes: log("ALERTS.log", f"load average {ld} above {a.alert:g} for {a.minutes} consecutive samples")
    if ld > a.high and c_running(): above_high += 1
    elif ld <= a.high: above_high = 0
    if not one and above_high >= a.minutes:
        token_ok()
        fd = os.open(os.path.join(R, "ONE-WORKER"), os.O_CREAT | os.O_WRONLY); os.write(fd, f"{time.strftime('%FT%TZ', time.gmtime())} load1 {ld}\n".encode()); os.close(fd)
        one = True
        log("WORKER-EVENTS.log", f"dropped to one worker at {now_z()} (load1 {ld:g} above {a.high:g} for {a.minutes} consecutive minutes while C-lane cells run)")
    elif one and ld < a.low:
        os.rename(os.path.join(R, "ONE-WORKER"), os.path.join(R, "ONE-WORKER.removed-" + time.strftime("%H%M%S", time.gmtime())))
        one = False; above_high = 0
        log("WORKER-EVENTS.log", f"back to two workers at {now_z()} (load1 {ld:g} below {a.low:g})")
    if a.scan and time.time() - last_force >= 180 and scan_logs():   # a FAIL marker appeared in a growing log: rebuild now (throttled to once per 3 minutes)
        master(); last_master = time.time(); last_force = time.time()
    if time.time() - last_master >= a.master_every:
        master(); last_master = time.time()
    if a.max_iter and i >= a.max_iter: break
    time.sleep(a.interval)
