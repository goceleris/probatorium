#!/usr/bin/env python3
"""stallcap_teardown.py: end the H2CAP stall capture on the bench host, keep its raw data on the host, and SHOW both (celeris#1688;
throwaway lane).

The capture runs two kinds of root process: the helper (<run>/stallcap-bin) and its perf children (their command lines name a file
under <run>/). ONLY THOSE ARE EVER SIGNALLED: the program must be stallcap-bin or perf AND the command line must name this run's own
folder. Anything else (another run's capture, another perf) is reported and makes the verdict FAIL; it is not touched.

NO KERNEL ADDRESS LEAVES THE HOST (the artifacts are public). The perf dumps are folded into text with names only, then removed;
the kernel map is never copied; and every file that will be uploaded is searched for a 16-digit address that starts fff (the whole
kernel half: 0xfff0000000000000 and up).

  procs                       list capture processes (any run) and any other perf (the pre-column record in rule-inputs.pre)
  start --run R [--cell C]    record the host's settings and mounts before anything of the capture runs; with --cell, also refuse
                              (exit 3) when the run folder's filesystem has less than --min-free-gib free
  stop  --run R --cell C      SIGTERM the helper and wait for it (it ends perf, which writes its last dump)
  check --run R --cell C      after the column: kill any leftover, fold the dumps and remove the raw files, then check: nothing
                              running, no setting changed, nothing mounted or installed, nothing written outside the run folder, no
                              kernel address in the column's files. Ends with one STALLCAP-TEARDOWN verdict line.
  post  --run R [--deliver F] on EVERY way out of the bench's cell loop: stop what still runs, fold what was not folded, remove all
                              raw files, search the whole run folder, check, write <run>/stallcap-final-check.txt (and a copy at F)
  cleanup --run R             from cleanup.yml, for a run that was cancelled or lost its runner: kill, remove raw files, print one line
  scan  --dir D [--output F]  search the results folder before its upload: overwrite addresses, remove raw and unreadable files,
                              then look at every file again. Only if that second look finds nothing is "clean=true" appended to F,
                              as the last thing done; the upload waits for it. Exit 1 if something was found, 2 if not clean.
  redact --dir D [--output F] the same for the cluster forensics, which our readers need whole: addresses are overwritten, no file
                              and no line is removed; "clean=true" only if every file could be done and the second look is empty

Output goes to stdout (the tasks append it to <cell>/stallcap-teardown.txt). check and post exit 0 even when the verdict is FAIL: a
teardown must not fail the bench run. The verdict line is what is read.
"""
import argparse
import fnmatch
import gzip
import json
import os
import re
import shutil
import signal
import subprocess
import sys
import time
import zlib

MARKERS = ["stallcap-bin", "stallcap-perf"]
PROGRAMS = ["stallcap-bin", "perf"]
SYSCTLS = ["perf_event_paranoid", "kptr_restrict", "perf_event_max_sample_rate", "perf_event_mlock_kb", "perf_cpu_time_max_percent"]
# Free space the run folder's filesystem must have before a column is captured. The worst case of the whole run without any clean-up
# between columns is about 10 GiB (20 capture columns of 16 dumps of 24 MiB and two traces of 64 MiB); with the clean-up after each
# column it is about 0.5 GiB at a time.
MIN_FREE_GIB = 12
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
# Files that hold raw kernel addresses by their nature: they are removed, whatever is in them.
RAW_NAMES = ["perf.data*", "kallsyms*", "System.map*", "vmlinux*", "vmcore*"]
# Folders under <cell>/stallcap-perf that only perf writes into.
RAW_DIRS = ["keep", "buildid", "home", "tmp"]
# Exactly 16 hex digits that start with fff: how a kernel address prints. ffff... is the usual form; on arm64 with 52-bit addresses
# the kernel's linear map starts at fff0..., and register dumps in the kernel log carry such values. A longer run (a sha256) is not one.
ADDRESS = re.compile(rb"(?<![0-9A-Fa-f])[Ff]{3}[0-9A-Fa-f]{13}(?![0-9A-Fa-f])")
# A panic also prints how far the kernel moved itself ("Kernel Offset: 0x... from 0x..."): not an address, but it gives them away.
OFFSET = re.compile(rb"(Kernel Offset: )0x[0-9A-Fa-f]+")
REMOVED = b"[kaddr-removed.]"  # 16 bytes, so that an overwritten address moves nothing inside a file
# Compressed forms that are not searched inside: a file of one of these cannot be shown to be clean.
OPAQUE = (".xz", ".zst", ".bz2", ".zip", ".7z", ".lz4", ".z")
CLEAR_MARKER = "stallcap-addrcheck.clear"  # the tar task takes the capture's data only when this exists


def say(*a):
    print(*a, flush=True)


def utc():
    return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())


# ---------- processes ----------


def ps_list():
    out = subprocess.run(["ps", "-A", "-ww", "-o", "pid=,ppid=,uid=,stat=,command="], capture_output=True, text=True, check=True, errors="replace").stdout
    procs = []
    for line in out.splitlines():
        f = line.split(None, 4)
        if len(f) == 5:
            procs.append({"pid": int(f[0]), "ppid": int(f[1]), "uid": int(f[2]), "stat": f[3], "cmd": f[4]})
    return procs


def mine(procs):
    """This process and its ancestors: the ansible shell that runs us has the run folder in its own text."""
    parent = {p["pid"]: p["ppid"] for p in procs}
    seen, pid = set(), os.getpid()
    while pid > 0 and pid not in seen:
        seen.add(pid)
        pid = parent.get(pid, 0)
    return seen


def find(args):
    """(this run's capture processes, other runs' capture processes, other perf processes). Zombies are not running."""
    procs = ps_list()
    skip = mine(procs)
    own = args.run.rstrip("/") + "/" if getattr(args, "run", None) else None
    this, others, perfs = [], [], []
    for p in procs:
        if p["pid"] in skip or p["stat"].startswith("Z"):
            continue
        program = os.path.basename(p["cmd"].split()[0])
        if program not in PROGRAMS:
            continue
        if any(m in p["cmd"] for m in args.markers):
            (this if own and own in p["cmd"] else others).append(p)
        elif program == "perf":
            perfs.append(p)
    return this, others, perfs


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
    this, others, perfs = find(args)
    ours = this + others
    say("STALLCAP-PROCS utc=%s count=%d ours=%d other_perf=%d" % (utc(), len(ours) + len(perfs), len(ours), len(perfs)))
    for p in ours + perfs:
        say("STALLCAP-PROC pid=%d uid=%d cmd=%s" % (p["pid"], p["uid"], p["cmd"][:300]))


# ---------- settings, mounts, disk ----------


def tracing_mounts(path):
    """The tracefs and debugfs mounts, as "mountpoint:type"."""
    try:
        with open(path) as f:
            lines = f.read().splitlines()
    except OSError:
        return "unreadable"
    found = sorted("%s:%s" % (x[1], x[2]) for x in (ln.split() for ln in lines) if len(x) >= 3 and x[2] in ("tracefs", "debugfs"))
    return ",".join(found) or "none"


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
    s["tracefs_debugfs_mounts"] = tracing_mounts(args.mounts)
    return s


def start(args):
    now = {"time": time.time(), "utc": utc(), "settings": settings(args)}
    words = " ".join("%s=%s" % kv for kv in sorted(now["settings"].items()))
    path = os.path.join(args.run, "stallcap-run-start.json")
    if not os.path.exists(path):
        with open(path, "w") as f:
            json.dump(now, f)
        say("STALLCAP-START scope=run utc=%s %s" % (now["utc"], words))
    st = os.statvfs(args.run)
    free = st.f_bavail * st.f_frsize / 2**30
    enough = free >= args.min_free_gib
    say("STALLCAP-DISK utc=%s free_gib=%.1f need_gib=%g verdict=%s" % (utc(), free, args.min_free_gib, "OK" if enough else "SKIP"))
    if args.cell:
        with open(os.path.join(args.cell, "stallcap-cell-start.json"), "w") as f:
            json.dump(now, f)
        say("STALLCAP-START scope=cell utc=%s %s" % (now["utc"], words))
        if not enough:
            say("STALLCAP-DISK this column is NOT captured: too little free space for the dumps")
            return 3
    return 0


def stop(args):
    this = {p["pid"] for p in find(args)[0]}
    helper = read_pids(os.path.join(args.cell, "stallcap-helper.pid"))
    for pid in helper:
        if pid in this:
            say("STALLCAP-STOP utc=%s helper pid=%d %s" % (utc(), pid, end_process(pid, signal.SIGTERM, args.grace)))
        else:
            say("STALLCAP-STOP utc=%s helper pid=%d had already exited" % (utc(), pid))
    if not helper:
        say("STALLCAP-STOP utc=%s no helper pid file" % utc())
    this = {p["pid"] for p in find(args)[0]}
    for pid in read_pids(os.path.join(args.cell, "stallcap-perf", "perf.pid")):
        if pid in this:
            say("STALLCAP-STOP utc=%s perf pid=%d left behind by the helper: %s" % (utc(), pid, end_process(pid, signal.SIGINT, args.perf_grace)))
        else:
            say("STALLCAP-STOP utc=%s perf pid=%d had exited" % (utc(), pid))


def kill_leftovers(args, out):
    this = find(args)[0]
    out("check 1: this run's capture processes still running before this step: %d" % len(this))
    for p in this:
        out("  leftover pid=%d %s -> %s" % (p["pid"], p["cmd"][:200], end_process(p["pid"], signal.SIGINT, args.perf_grace)))
    return len(this)


# ---------- raw data and the address search ----------


def inside_run(args, path):
    run = os.path.realpath(args.run)
    p = os.path.realpath(path)
    return p == run or p.startswith(run + os.sep)


def remove_raw(args, top):
    """Removes the capture's raw files under top, which must be inside the run folder. Returns how many."""
    if not inside_run(args, top):
        raise ValueError("%s is not inside the run folder" % top)
    n = 0
    for d, dirs, files in os.walk(top, topdown=True):
        for x in list(dirs):
            p = os.path.join(d, x)
            if (os.path.basename(d) == "stallcap-perf" and x in RAW_DIRS) or x == "stallcap-kernel":
                if not os.path.islink(p):
                    n += sum(len(f) for _, _, f in os.walk(p))
                    shutil.rmtree(p)
                dirs.remove(x)
        for name in files:
            if any(fnmatch.fnmatch(name, pat) for pat in RAW_NAMES):
                os.unlink(os.path.join(d, name))
                n += 1
    return n


def scrub(data):
    """(data with every kernel address and offset overwritten, how many there were)."""
    data, n = ADDRESS.subn(REMOVED, data)
    data, m = OFFSET.subn(rb"\1" + REMOVED, data)
    return data, n + m


def unpack(name, data):
    """(the bytes to search, the function that packs them as the file was). Raises ValueError for what cannot be searched whole."""
    if name.endswith((".gz", ".tgz")):
        return gzip.decompress(data), lambda b: gzip.compress(b, 1)
    if name.endswith(".log.z"):
        z = zlib.decompressobj()
        plain = z.decompress(data)
        if not z.eof or z.unused_data:
            raise ValueError("the zlib stream is not complete")
        return plain, lambda b: zlib.compress(b, 1)
    if name.endswith(OPAQUE):
        raise ValueError("a compressed form that is not searched inside")
    return data, lambda b: b


CANNOT = (OSError, EOFError, ValueError, zlib.error)


def walk(top):
    """os.walk that raises when a folder cannot be listed, instead of passing over it."""
    def stop(e):
        raise e
    return os.walk(top, onerror=stop)


def links_out(top, path):
    """A symbolic link whose target is not under top: an upload would follow it to a file that was not searched."""
    return os.path.islink(path) and not os.path.realpath(path).startswith(os.path.realpath(top) + os.sep)


def overwrite_in(path, name):
    """Overwrites what is found in one file; returns how many. Raises when the file cannot be searched or written."""
    with open(path, "rb") as f:
        data = f.read()
    plain, pack = unpack(name, data)
    clean, found = scrub(plain)
    if found:
        with open(path, "wb") as f:
            f.write(pack(clean))
    return found


def search(top, out, upload=False):
    """Every file under top that would be uploaded. A raw file is removed; an address in any other file is overwritten; a file that
    cannot be read is removed, because it cannot be shown to be clean. upload: top is exactly what gets uploaded, so a link that
    leads out of it is removed and nothing is passed over. Returns (files searched, files with an address, raw files, unreadable)."""
    searched = hits = raw = unreadable = 0
    for d, dirs, files in walk(top):
        if upload:
            for name in sorted(dirs + files):
                p = os.path.join(d, name)
                if links_out(top, p):
                    unreadable += 1
                    os.unlink(p)  # the link, not its target
                    out("  ADDRESS-CHECK a link that leads out of the folder is removed: %s" % os.path.relpath(p, top))
        for name in sorted(files):
            p = os.path.join(d, name)
            if os.path.islink(p) or not os.path.lexists(p):
                continue
            if name == "stallcap-bin" and not upload:  # on the host: the binary is built off the host and the tar leaves it out
                continue
            rel = os.path.relpath(p, top)
            if name == "stallcap-bin" or any(fnmatch.fnmatch(name, pat) for pat in RAW_NAMES):
                raw += 1
                os.unlink(p)
                out("  ADDRESS-CHECK a raw file was still there and is removed: %s" % rel)
                continue
            try:
                found = overwrite_in(p, name)
                searched += 1
                if found:
                    hits += 1
                    out("  ADDRESS-CHECK %d kernel address(es) in %s: overwritten" % (found, rel))
            except CANNOT as e:
                unreadable += 1
                out("  ADDRESS-CHECK cannot read %s (%s): removed, because it cannot be shown to be clean" % (rel, type(e).__name__))
                try:
                    os.unlink(p)
                except OSError as e2:
                    out("  ADDRESS-CHECK AND IT COULD NOT BE REMOVED: %s (%s)" % (rel, type(e2).__name__))
                    raise
    return searched, hits, raw, unreadable


def verify(top):
    """The second look, read only, over everything an upload of top would take. Returns (files looked at, what is wrong)."""
    looked, wrong = 0, []
    for d, dirs, files in walk(top):
        for name in sorted(dirs + files):
            p = os.path.join(d, name)
            if links_out(top, p):
                wrong.append("%s: a link that leads out of the folder" % os.path.relpath(p, top))
        for name in sorted(files):
            p = os.path.join(d, name)
            if os.path.islink(p):
                continue
            rel = os.path.relpath(p, top)
            if name == "stallcap-bin" or any(fnmatch.fnmatch(name, pat) for pat in RAW_NAMES):
                wrong.append("%s: a raw file" % rel)
                continue
            try:
                with open(p, "rb") as f:
                    plain = unpack(name, f.read())[0]
            except CANNOT as e:
                wrong.append("%s: cannot be read (%s)" % (rel, type(e).__name__))
                continue
            looked += 1
            if ADDRESS.search(plain) or OFFSET.search(plain):
                wrong.append("%s: still holds a kernel address" % rel)
    return looked, wrong


def finish_upload_check(what, looked, wrong, output):
    """Prints the verdict and, only when nothing is wrong, appends clean=true to the output file AS THE LAST THING DONE: a run of
    this script that stops anywhere before here leaves no such line, and the upload that waits for it does not happen."""
    for w in wrong[:100]:
        say("  NOT-CLEAN %s" % w)
    say("STALLCAP-%s verdict=%s files_looked_at_again=%d not_clean=%d utc=%s" % (what, "BLOCKED" if wrong else "CLEAN", looked, len(wrong), utc()))
    if not wrong and output:
        with open(output, "a") as f:
            f.write("clean=true\n")


def scan(args):
    """The results folder, before its upload."""
    if not os.path.lexists(args.dir):
        finish_upload_check("UPLOAD", 0, [], args.output)  # there is nothing to upload
        return 0
    found = address_check(args, args.dir, "upload", say, upload=True)
    looked, wrong = verify(args.dir)
    finish_upload_check("UPLOAD", looked, wrong, args.output)
    return 2 if wrong else (1 if found else 0)


def redact(args):
    """The cluster forensics, before their upload: our readers need every file and line, so addresses are overwritten and nothing
    is removed. One file that cannot be done means the folder is not uploaded."""
    if not os.path.lexists(args.dir):
        finish_upload_check("FORENSICS", 0, [], args.output)
        return 0
    changed, total, failed = 0, 0, []
    for d, _, files in walk(args.dir):
        for name in sorted(files):
            p = os.path.join(d, name)
            if os.path.islink(p):
                continue  # a link that leads out is refused by the second look
            rel = os.path.relpath(p, args.dir)
            try:
                found = overwrite_in(p, name)
            except CANNOT as e:
                failed.append("%s: the addresses could not be overwritten (%s)" % (rel, type(e).__name__))
                continue
            if found:
                changed, total = changed + 1, total + found
                say("  REDACTED %d in %s" % (found, rel))
    say("STALLCAP-FORENSICS overwritten: %d address(es) in %d file(s); no file or line removed" % (total, changed))
    looked, wrong = verify(args.dir)
    finish_upload_check("FORENSICS", looked, failed + wrong, args.output)
    return 0


def address_check(args, top, scope, out, upload=False):
    searched, hits, raw, unreadable = search(top, out, upload)
    bad = hits + raw + unreadable
    out("STALLCAP-ADDRCHECK scope=%s verdict=%s files_searched=%d files_with_address=%d raw_files=%d unreadable=%d utc=%s"
        % (scope, "FAIL" if bad else "PASS", searched, hits, raw, unreadable, utc()))
    return bad


def gzip_replace(path):
    with open(path, "rb") as src, gzip.open(path + ".gz", "wb", compresslevel=1) as dst:
        shutil.copyfileobj(src, dst, 1 << 20)
    os.unlink(path)  # the compressed copy in the same folder of the run replaces it, as gzip(1) does


def fold_cell(args, cell, out):
    """Folds the cell's perf dumps into text (names only), removes the raw files whether or not that worked, compresses the traces."""
    if not os.path.exists(os.path.join(cell, "stallcap-helper.log")):
        return
    name = os.path.basename(cell)
    marker = os.path.join(cell, "stallcap-folded")
    try:
        if not os.path.exists(marker):
            result = "did not run"
            try:
                with open(os.path.join(cell, "stallcap-fold.log"), "a") as log:
                    r = subprocess.run([args.fold_binary or os.path.join(args.run, "stallcap-bin"), "-stallcap-fold", "-cell", cell],
                                       stdout=log, stderr=subprocess.STDOUT, timeout=args.fold_timeout)
                result = "rc=%d" % r.returncode
            except (OSError, subprocess.TimeoutExpired) as e:
                result = "failed: %s" % type(e).__name__
            with open(marker, "w") as f:
                f.write(result + "\n")
            if result != "rc=0":
                out("STALLCAP-FOLD cell=%s FAILED (%s): there are no call stacks for this column; the raw dumps are removed all the same" % (name, result))
            else:
                out("STALLCAP-FOLD cell=%s %s" % (name, result))
            try:
                with open(os.path.join(cell, "stallcap-fold.log"), errors="replace") as f:
                    for line in f:
                        if "kernel_names=" in line or "KERNEL NAMES FAILED" in line:
                            out("STALLCAP-KERNEL-NAMES cell=%s %s" % (name, line.strip()[:400]))
            except OSError:
                pass
    finally:
        out("STALLCAP-RAW cell=%s raw files removed: %d" % (name, remove_raw(args, cell)))
        for f in sorted(os.listdir(cell)):
            if f.startswith("trace-") and f.endswith(".trace"):
                try:
                    gzip_replace(os.path.join(cell, f))
                except OSError as e:
                    out("STALLCAP-FOLD gzip failed %s: %s" % (f, type(e).__name__))


# ---------- the checks ----------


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


def start_record(args):
    try:
        with open(os.path.join(args.run, "stallcap-run-start.json")) as f:
            return json.load(f)
    except (OSError, ValueError):
        return None


def changed_settings(args, out):
    begun = start_record(args)
    if begun is None:
        out("check 3: NO start record: settings, mounts and outside writes cannot be compared")
        return ["no-start-record"], None
    changed = []
    now = settings(args)
    for k in sorted(now):
        was = begun["settings"].get(k)
        out("check 3: %s at run start=%s now=%s%s" % (k, was, now[k], "" if was == now[k] else "  CHANGED"))
        if was != now[k]:
            changed.append(k)
    return changed, begun


def check(args, scope="cell", out=say):
    cell = args.cell if scope == "cell" else None
    out("STALLCAP-CHECK scope=%s utc=%s uid=%d run=%s%s" % (scope, utc(), os.geteuid(), args.run, " cell=" + cell if cell else ""))
    kill_leftovers(args, out)
    if cell:
        try:
            fold_cell(args, cell, out)
        except (OSError, ValueError) as e:  # the checks below still run and still give a verdict
            out("STALLCAP-FOLD cell=%s FAILED: %s" % (os.path.basename(cell), type(e).__name__))
    this, others, perfs = find(args)
    cells = [cell] if cell else [os.path.join(args.run, d) for d in sorted(os.listdir(args.run))]
    pidfiles = []
    for c in cells:
        pidfiles += read_pids(os.path.join(c, "stallcap-helper.pid")) + read_pids(os.path.join(c, "stallcap-perf", "perf.pid"))
    # A pid number can be reused by an unrelated process: a recorded pid counts as ours only if the process is one of this run's.
    alive = [p["pid"] for p in this if p["pid"] in pidfiles]
    out("check 2: running now: this run's capture %d (of the %d pids in the pid files still alive as the capture: %d); another run's capture: %d; other perf: %d"
        % (len(this), len(pidfiles), len(alive), len(others), len(perfs)))
    for p in this + others + perfs:
        out("  running pid=%d uid=%d %s" % (p["pid"], p["uid"], p["cmd"][:300]))
    changed, begun = changed_settings(args, out)
    since = begun["time"] - 1 if begun else time.time()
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
    out("check 5: no kernel address in the files to be uploaded")
    addresses = address_check(args, cell or args.run, scope, out)
    bad = this or others or perfs or wrote or changed or begun is None or addresses
    verdict = "FAIL" if bad else "PASS"
    out("STALLCAP-TEARDOWN scope=%s verdict=%s running=%d other_perf=%d outside=%d changed=%s addresses=%d utc=%s"
        % (scope, verdict, len(this) + len(others), len(perfs), len(wrote), ",".join(changed) or "none", addresses, utc()))
    return verdict


def capture_cells(args):
    out = []
    for d in sorted(os.listdir(args.run)):
        c = os.path.join(args.run, d)
        if os.path.exists(os.path.join(c, "stallcap-helper.log")) or os.path.exists(os.path.join(c, "stallcap-teardown.txt")):
            out.append(c)
    return out


def post(args):
    lines = []

    def both(s):
        lines.append(s)
        say(s)

    both("STALLCAP-POST utc=%s capture columns=%d" % (utc(), len(capture_cells(args))))
    try:
        for c in capture_cells(args):
            if read_pids(os.path.join(c, "stallcap-helper.pid")):
                args.cell = c
                stop(args)
        kill_leftovers(args, both)
        for c in capture_cells(args):
            try:
                fold_cell(args, c, both)
            except (OSError, ValueError) as e:
                both("STALLCAP-FOLD cell=%s FAILED: %s" % (os.path.basename(c), type(e).__name__))
    finally:
        try:
            both("STALLCAP-RAW whole run: raw files removed: %d" % remove_raw(args, args.run))
            # what each column's own check said, so that this one file tells it all when the column folders are not fetched
            for c in capture_cells(args):
                said = []
                try:
                    with open(os.path.join(c, "stallcap-teardown.txt"), errors="replace") as f:
                        said = [x.strip() for x in f if x.startswith(("STALLCAP-TEARDOWN", "STALLCAP-ADDRCHECK", "STALLCAP-DISK"))]
                except OSError:
                    pass
                name = os.path.basename(c)
                if not any(x.startswith("STALLCAP-TEARDOWN") for x in said):
                    both("column %s: no check of its own (it did not reach its teardown); the run check below covers it" % name)
                for x in said:
                    both("column %s: %s" % (name, x))
            args.cell = None
            check(args, scope="run", out=both)
            # The search above finished, so what is in the folder now is clean: the tar may take the capture's data.
            with open(os.path.join(args.run, CLEAR_MARKER), "w") as f:
                f.write(utc() + "\n")
        finally:
            final = os.path.join(args.run, "stallcap-final-check.txt")
            with open(final, "w") as f:
                f.write(scrub(("\n".join(lines) + "\n").encode())[0].decode(errors="replace"))
            say("STALLCAP-POST made readable: %d entries" % make_readable(args, args.run))
            if args.deliver:
                deliver(final, args.deliver)


def deliver(src, dst):
    """A copy of the run check into the results folder on this host, owned like that folder."""
    try:
        owner = os.stat(os.path.dirname(dst))
        shutil.copyfile(src, dst)
        os.chmod(dst, 0o644)
        if os.geteuid() == 0:
            os.chown(dst, owner.st_uid, owner.st_gid)
        say("STALLCAP-POST the check is in the results: %s" % dst)
    except OSError as e:
        say("STALLCAP-POST the check was NOT put into the results (%s): %s" % (type(e).__name__, dst))


def cleanup(args):
    """One line, after cleanup.yml's kills."""
    quiet = []
    killed = len(find(args)[0])
    kill_leftovers(args, quiet.append)
    removed = remove_raw(args, args.run)
    this, others, perfs = find(args)
    begun = start_record(args)
    was = begun["settings"].get("tracefs_debugfs_mounts") if begun else None
    mounts = "no-start-record" if was is None else ("unchanged" if was == tracing_mounts(args.mounts) else "CHANGED")
    ok = not this and not others and not perfs and mounts == "unchanged"
    line = ("STALLCAP-CLEANUP utc=%s run=%s verdict=%s running=%d other_perf=%d still_running_after_the_pkills=%d raw_files_removed=%d tracing_mounts=%s"
            % (utc(), args.run, "PASS" if ok else "FAIL", len(this) + len(others), len(perfs), killed, removed, mounts))
    say(line)
    try:
        with open(os.path.join(args.run, "stallcap-final-check.txt"), "a") as f:
            f.write(line + "\n")
    except OSError:
        pass


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("action", choices=["procs", "start", "stop", "check", "post", "cleanup", "scan", "redact"])
    ap.add_argument("--run", help="the run folder")
    ap.add_argument("--cell", help="the cell folder")
    ap.add_argument("--dir", help="scan, redact: the folder about to be uploaded")
    ap.add_argument("--output", help="scan, redact: append clean=true here, last, when the folder may be uploaded (GITHUB_OUTPUT)")
    ap.add_argument("--deliver", help="post: also copy the run check to this file")
    ap.add_argument("--roots", type=lambda s: [x for x in s.split(",") if x], default=ROOTS)
    ap.add_argument("--depth", type=int, default=CELL_DEPTH, help="how deep the per-column check looks (the run check has no limit)")
    ap.add_argument("--min-free-gib", type=float, default=MIN_FREE_GIB)
    ap.add_argument("--grace", type=float, default=25, help="seconds the helper gets to end after SIGTERM")
    ap.add_argument("--perf-grace", type=float, default=10)
    ap.add_argument("--fold-timeout", type=float, default=600)
    # for the tests
    ap.add_argument("--markers", type=lambda s: s.split(","), default=MARKERS)
    ap.add_argument("--sysctl-dir", default="/proc/sys/kernel")
    ap.add_argument("--dpkg-status", default="/var/lib/dpkg/status")
    ap.add_argument("--mounts", default="/proc/mounts")
    ap.add_argument("--owner-uid", type=int, default=0, help="whose files count as written by the capture (it runs as root)")
    ap.add_argument("--fold-binary")
    args = ap.parse_args(argv)
    need = {"procs": [], "start": ["run"], "stop": ["run", "cell"], "check": ["run", "cell"], "post": ["run"], "cleanup": ["run"], "scan": ["dir"], "redact": ["dir"]}[args.action]
    for n in need:
        if not getattr(args, n):
            ap.error("%s needs --%s" % (args.action, n))
    if args.action == "procs":
        print_procs(args)
    elif args.action == "start":
        return start(args)
    elif args.action == "stop":
        stop(args)
    elif args.action == "check":
        try:
            check(args)
        finally:
            make_readable(args, args.cell)
    elif args.action == "post":
        post(args)
    elif args.action == "cleanup":
        cleanup(args)
    elif args.action == "scan":
        return scan(args)
    else:
        return redact(args)
    return 0


if __name__ == "__main__":
    sys.exit(main())
