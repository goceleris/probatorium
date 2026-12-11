#!/usr/bin/env python3
"""stallcap_teardown.py: end the H2CAP stall capture on the bench host and SHOW that it ended (celeris#1688; throwaway lane).

The capture runs two kinds of root process: the helper (<run dir>/stallcap-bin) and its two perf children (their command lines name
<cell>/stallcap-perf...). Both are found by those markers. Nothing else is ever signalled: another perf on the host is reported and
makes the verdict FAIL, it is not killed.

  procs                       list the capture's processes and any perf (the pre-column record in rule-inputs.pre)
  start --run R [--cell C]    record the host's settings and the start time before anything of the capture runs
  stop  --cell C              SIGTERM the helper and wait for it (it ends perf, which writes its last file)
  check --cell C --run R      kill any leftover, then check: nothing running, nothing written outside the run folder, no setting
                              changed, nothing installed. Ends with one STALLCAP-TEARDOWN verdict line.
  post  --run R               after the last column: fold each cell, compress, copy the kernel map, final check, make files readable

Output goes to stdout (the tasks append it to <cell>/stallcap-teardown.txt); post also writes <run>/stallcap-final-check.txt.
The exit status is 0 even when the verdict is FAIL: a teardown must not fail the bench run. The verdict line is what is read.
"""
import argparse
import fnmatch
import gzip
import json
import os
import shutil
import signal
import subprocess
import sys
import time

MARKERS = ["stallcap-bin", "stallcap-perf"]
SYSCTLS = ["perf_event_paranoid", "kptr_restrict", "perf_event_max_sample_rate", "perf_event_mlock_kb", "perf_cpu_time_max_percent"]
ROOTS = ["/root", "/tmp", "/var/tmp", "/dev/shm", "/run", "/home"]
# The per-column check runs between two columns, so it looks this many folders deep (all of /root, where a root-run perf writes by
# default: ~/.debug); the one check after the last column walks everything under the roots.
CELL_DEPTH = 3
DEEP_ALWAYS = ["/root"]
# What a root-run perf or this capture would leave behind if something went wrong.
OUR_NAMES = ["perf.data*", "perf-*.map", "perf-vdso*", ".perfconfig", "stallcap*", "perfstat*", "trace-*.trace*", "kallsyms*"]
# Ansible's own temporary folders (every task of the harness makes them) and the host sampler's folder.
SKIP_DIRS = [".ansible", "ansible-tmp-*", "ansible_*"]
SKIP_EXACT = ["/run/celeris", "/proc", "/sys"]


def say(*a):
    print(*a, flush=True)


def utc():
    return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())


def ps_list():
    out = subprocess.run(["ps", "-A", "-ww", "-o", "pid=,ppid=,uid=,stat=,command="], capture_output=True, text=True, check=True, errors="replace").stdout
    procs = []
    for line in out.splitlines():
        f = line.split(None, 4)
        if len(f) == 5:
            procs.append({"pid": int(f[0]), "ppid": int(f[1]), "uid": int(f[2]), "stat": f[3], "cmd": f[4]})
    return procs


def mine(procs):
    """This process and its ancestors: the ansible shell that runs us has the markers in its own text."""
    parent = {p["pid"]: p["ppid"] for p in procs}
    seen, pid = set(), os.getpid()
    while pid > 0 and pid not in seen:
        seen.add(pid)
        pid = parent.get(pid, 0)
    return seen


def find(markers):
    """(the capture's processes, other perf processes). Zombies are not running."""
    procs = ps_list()
    skip = mine(procs)
    ours, other_perf = [], []
    for p in procs:
        if p["pid"] in skip or p["stat"].startswith("Z") or "stallcap_teardown" in p["cmd"]:
            continue
        if any(m in p["cmd"] for m in markers):
            ours.append(p)
        elif os.path.basename(p["cmd"].split()[0]) == "perf":
            other_perf.append(p)
    return ours, other_perf


def running(pid):
    return any(p["pid"] == pid and not p["stat"].startswith("Z") for p in ps_list())


def wait_gone(pid, seconds):
    end = time.time() + seconds
    while running(pid):
        if time.time() > end:
            return False
        time.sleep(0.2)
    return True


def end_process(pid, first, grace):
    """Send first, wait grace seconds, then SIGKILL. Returns what happened."""
    try:
        os.kill(pid, first)
    except ProcessLookupError:
        return "not-running"
    except PermissionError:
        return "permission-denied"
    if wait_gone(pid, grace):
        return "exited-after-" + signal.Signals(first).name
    try:
        os.kill(pid, signal.SIGKILL)
    except ProcessLookupError:
        return "exited-after-" + signal.Signals(first).name
    return "killed-SIGKILL" if wait_gone(pid, 5) else "STILL-RUNNING"


def read_pids(path):
    try:
        with open(path) as f:
            return [int(x) for x in f.read().split() if x.isdigit()]
    except OSError:
        return []


def print_procs(args):
    ours, other = find(args.markers)
    say("STALLCAP-PROCS utc=%s count=%d ours=%d other_perf=%d" % (utc(), len(ours) + len(other), len(ours), len(other)))
    for p in ours + other:
        say("STALLCAP-PROC pid=%d uid=%d cmd=%s" % (p["pid"], p["uid"], p["cmd"][:300]))


def settings(args):
    s = {}
    for k in SYSCTLS:
        try:
            with open(os.path.join(args.sysctl_dir, k)) as f:
                s[k] = f.read().strip()
        except OSError:
            s[k] = "unreadable"
    try:
        s["dpkg_status_mtime"] = str(os.stat(args.dpkg_status).st_mtime_ns)
    except OSError:
        s["dpkg_status_mtime"] = "absent"
    return s


def start(args):
    now = {"time": time.time(), "utc": utc(), "settings": settings(args)}
    path = os.path.join(args.run, "stallcap-run-start.json")
    if not os.path.exists(path):
        with open(path, "w") as f:
            json.dump(now, f)
        say("STALLCAP-START scope=run utc=%s %s" % (now["utc"], " ".join("%s=%s" % kv for kv in sorted(now["settings"].items()))))
    if args.cell:
        with open(os.path.join(args.cell, "stallcap-cell-start.json"), "w") as f:
            json.dump(now, f)
        say("STALLCAP-START scope=cell utc=%s %s" % (now["utc"], " ".join("%s=%s" % kv for kv in sorted(now["settings"].items()))))


def stop(args):
    ours, _ = find(args.markers)
    by_pid = {p["pid"]: p for p in ours}
    helper = read_pids(os.path.join(args.cell, "stallcap-helper.pid"))
    for pid in helper:
        if pid in by_pid:
            say("STALLCAP-STOP utc=%s helper pid=%d %s" % (utc(), pid, end_process(pid, signal.SIGTERM, args.grace)))
        else:
            say("STALLCAP-STOP utc=%s helper pid=%d had already exited" % (utc(), pid))
    if not helper:
        say("STALLCAP-STOP utc=%s no helper pid file" % utc())
    ours, _ = find(args.markers)
    by_pid = {p["pid"]: p for p in ours}
    for pid in read_pids(os.path.join(args.cell, "stallcap-perf", "perf.pid")):
        if pid in by_pid:
            say("STALLCAP-STOP utc=%s perf pid=%d left behind by the helper: %s" % (utc(), pid, end_process(pid, signal.SIGINT, args.perf_grace)))
        else:
            say("STALLCAP-STOP utc=%s perf pid=%d had exited" % (utc(), pid))


def outside_writes(args, since, depth=None):
    """Files changed since the run started, outside the run folder, under the roots, at most depth folders down (None: no limit).
    Returns (ours, other_root_owned, files_looked_at)."""
    run = os.path.realpath(args.run)
    ours, other, looked = [], [], 0
    seen_dirs = set()
    for root in args.roots:
        if not os.path.isdir(root):
            continue
        top = os.path.realpath(root)
        limit = None if root in DEEP_ALWAYS else depth
        for d, dirs, files in os.walk(top, onerror=lambda e: None):
            keep = []
            for x in dirs:
                p = os.path.join(d, x)
                if p == run or p in SKIP_EXACT or any(fnmatch.fnmatch(x, pat) for pat in SKIP_DIRS):
                    continue
                keep.append(x)
            dirs[:] = keep
            if d in seen_dirs:
                dirs[:] = []
                continue
            seen_dirs.add(d)
            entries = files + dirs
            if limit is not None and (0 if d == top else os.path.relpath(d, top).count(os.sep) + 1) >= limit - 1:
                dirs[:] = []
            for name in entries:
                p = os.path.join(d, name)
                try:
                    st = os.lstat(p)
                except OSError:
                    continue
                looked += 1
                if st.st_mtime < since:
                    continue
                named = any(fnmatch.fnmatch(name, pat) for pat in OUR_NAMES) or name == ".debug" or "/.debug/" in p
                if st.st_uid != args.owner_uid:
                    continue
                if named:
                    ours.append(p)
                elif name in files:
                    other.append(p)
    return ours, other, looked


def make_readable(args, top):
    """Give the capture's files to the owner of the run folder: the harness tars as that user, and one 0600 root file loses the fetch."""
    try:
        owner = os.stat(args.run)
    except OSError:
        return 0
    n = 0
    for d, dirs, files in os.walk(top):
        inside = "stallcap" in os.path.relpath(d, args.run)
        for name in dirs + files:
            if not (inside or name.startswith("stallcap") or name.startswith("trace-")):
                continue
            p = os.path.join(d, name)
            if os.path.islink(p):
                continue
            try:
                if os.geteuid() == 0:
                    os.chown(p, owner.st_uid, owner.st_gid)
                mode = os.stat(p).st_mode
                os.chmod(p, (mode | 0o644 | (0o111 if os.path.isdir(p) else 0)) & 0o755)
                n += 1
            except OSError as e:
                say("STALLCAP-CHOWN failed %s: %s" % (p, e))
    return n


def check(args, scope="cell", out=say):
    out("STALLCAP-CHECK scope=%s utc=%s uid=%d run=%s%s" % (scope, utc(), os.geteuid(), args.run, " cell=" + args.cell if getattr(args, "cell", None) else ""))
    ours, other = find(args.markers)
    out("check 1: processes of the capture before this check: %d" % len(ours))
    for p in ours:
        out("  leftover pid=%d %s -> %s" % (p["pid"], p["cmd"][:200], end_process(p["pid"], signal.SIGINT, args.perf_grace)))
    ours, other = find(args.markers)
    pidfiles = []
    cells = [args.cell] if getattr(args, "cell", None) else [os.path.join(args.run, d) for d in sorted(os.listdir(args.run))]
    for c in cells:
        for pid in read_pids(os.path.join(c, "stallcap-helper.pid")) + read_pids(os.path.join(c, "stallcap-perf", "perf.pid")):
            pidfiles.append(pid)
    # A pid number can be reused by an unrelated process: a recorded pid counts as ours only with the marker in its command line.
    alive = [p["pid"] for p in ours if p["pid"] in pidfiles]
    out("check 2: running now (ps, markers %s): %d; of the %d pids in the pid files still the capture's: %d; other perf processes: %d"
        % (",".join(args.markers), len(ours), len(pidfiles), len(alive), len(other)))
    for p in ours + other:
        out("  running pid=%d uid=%d %s" % (p["pid"], p["uid"], p["cmd"][:300]))
    changed = []
    try:
        with open(os.path.join(args.run, "stallcap-run-start.json")) as f:
            begun = json.load(f)
    except (OSError, ValueError):
        begun = None
    if begun is None:
        out("check 3: NO start record: settings and outside writes cannot be compared")
        changed.append("no-start-record")
        since = time.time()
    else:
        since = begun["time"] - 1
        now = settings(args)
        for k in sorted(now):
            was = begun["settings"].get(k)
            out("check 3: %s at run start=%s now=%s%s" % (k, was, now[k], "" if was == now[k] else "  CHANGED"))
            if was != now[k]:
                changed.append(k)
    depth = args.depth if scope == "cell" else None
    began = time.time()
    wrote, rootfiles, looked = outside_writes(args, since, depth)
    out("check 4: files changed since the run start, owned by uid %d, outside the run folder, under %s, %s (looked at %d entries in %.1f s): "
        "with a capture or perf name: %d; others: %d" % (args.owner_uid, ",".join(args.roots),
                                                          "all depths" if depth is None else "%d folders deep (all of /root)" % depth,
                                                          looked, time.time() - began, len(wrote), len(rootfiles)))
    for p in wrote[:100]:
        out("  OUTSIDE %s" % p)
    for p in rootfiles[:40]:
        out("  other root file (listed, not judged) %s" % p)
    verdict = "PASS" if not ours and not other and not wrote and not changed and begun is not None else "FAIL"
    out("STALLCAP-TEARDOWN scope=%s verdict=%s running=%d other_perf=%d outside=%d changed=%s utc=%s"
        % (scope, verdict, len(ours), len(other), len(wrote), ",".join(changed) or "none", utc()))
    return verdict


def gzip_replace(path):
    with open(path, "rb") as src, gzip.open(path + ".gz", "wb", compresslevel=1) as dst:
        shutil.copyfileobj(src, dst, 1 << 20)
    os.unlink(path)  # the compressed copy in the same folder of the run replaces it, as gzip(1) does


def kernel_map(args):
    d = os.path.join(args.run, "stallcap-kernel")
    os.makedirs(d, exist_ok=True)
    release = os.uname().release
    facts = ["release=" + release, "utc=" + utc()]
    for k in ("kptr_restrict", "perf_event_paranoid"):
        facts.append("%s=%s" % (k, settings(args)[k]))
    for src, name in [(args.kallsyms, "kallsyms.gz"), (os.path.join(args.boot_dir, "System.map-" + release), "System.map.gz")]:
        try:
            with open(src, "rb") as f, gzip.open(os.path.join(d, name), "wb", compresslevel=6) as g:
                shutil.copyfileobj(f, g, 1 << 20)
            facts.append("%s=copied-from:%s" % (name, src))
        except OSError as e:
            facts.append("%s=missing:%s" % (name, e))
    with open(os.path.join(d, "facts.txt"), "w") as f:
        f.write("\n".join(facts) + "\n")
    say("STALLCAP-KERNEL " + " ".join(facts))


def post(args):
    cells = [os.path.join(args.run, d) for d in sorted(os.listdir(args.run)) if os.path.exists(os.path.join(args.run, d, "stallcap-helper.log"))]
    say("STALLCAP-POST utc=%s capture cells=%d" % (utc(), len(cells)))
    try:
        for c in cells:
            say("STALLCAP-POST utc=%s fold %s" % (utc(), os.path.basename(c)))
            try:
                with open(os.path.join(c, "stallcap-fold.log"), "a") as log:
                    r = subprocess.run([args.fold_binary or os.path.join(args.run, "stallcap-bin"), "-stallcap-fold", "-cell", c],
                                       stdout=log, stderr=subprocess.STDOUT, timeout=args.fold_timeout)
                say("STALLCAP-POST fold rc=%d" % r.returncode)
            except (OSError, subprocess.TimeoutExpired) as e:
                say("STALLCAP-POST fold failed: %s" % e)
            for d, _, files in os.walk(c):
                for name in files:
                    raw_perf = name.startswith("perf.data.") and not name.endswith((".gz", ".notar"))
                    if raw_perf or (name.startswith("trace-") and name.endswith(".trace")):
                        try:
                            gzip_replace(os.path.join(d, name))
                        except OSError as e:
                            say("STALLCAP-POST gzip failed %s: %s" % (name, e))
        try:
            kernel_map(args)
        except OSError as e:
            say("STALLCAP-KERNEL failed: %s" % e)
    finally:
        try:
            lines = []

            def both(s):
                lines.append(s)
                say(s)

            args.cell = None
            check(args, scope="run", out=both)
            with open(os.path.join(args.run, "stallcap-final-check.txt"), "w") as f:
                f.write("\n".join(lines) + "\n")
        finally:
            say("STALLCAP-POST made readable: %d entries" % make_readable(args, args.run))


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("action", choices=["procs", "start", "stop", "check", "post"])
    ap.add_argument("--run", help="the run folder")
    ap.add_argument("--cell", help="the cell folder")
    ap.add_argument("--roots", type=lambda s: [x for x in s.split(",") if x], default=ROOTS)
    ap.add_argument("--depth", type=int, default=CELL_DEPTH, help="how deep the per-column check looks (the run check has no limit)")
    ap.add_argument("--grace", type=float, default=25, help="seconds the helper gets to end after SIGTERM")
    ap.add_argument("--perf-grace", type=float, default=10)
    ap.add_argument("--fold-timeout", type=float, default=600)
    # for the tests
    ap.add_argument("--markers", type=lambda s: s.split(","), default=MARKERS)
    ap.add_argument("--sysctl-dir", default="/proc/sys/kernel")
    ap.add_argument("--dpkg-status", default="/var/lib/dpkg/status")
    ap.add_argument("--kallsyms", default="/proc/kallsyms")
    ap.add_argument("--boot-dir", default="/boot")
    ap.add_argument("--owner-uid", type=int, default=0, help="whose files count as written by the capture (it runs as root)")
    ap.add_argument("--fold-binary")
    args = ap.parse_args(argv)
    need = {"procs": [], "start": ["run"], "stop": ["cell"], "check": ["run", "cell"], "post": ["run"]}[args.action]
    for n in need:
        if not getattr(args, n):
            ap.error("%s needs --%s" % (args.action, n))
    if args.action == "procs":
        print_procs(args)
    elif args.action == "start":
        start(args)
    elif args.action == "stop":
        stop(args)
    elif args.action == "check":
        try:
            check(args)
        finally:
            make_readable(args, args.cell)
    else:
        post(args)
    return 0


if __name__ == "__main__":
    sys.exit(main())
