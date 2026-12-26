#!/usr/bin/env python3
"""assemble.py: the frozen assembler (F/harsh-matrix/prefinal_results.py), one repetition round at a time (modes topup and ctlrerun).

usage: assemble.py <results dir> <lists dir> <out master .md> [--tree TEXT] [--load-limit N] [--rerun-dir DIR]     (the command line of prefinal_results.py)
       assemble.py --selftest

The repetitions of a run are the cells <run>-t1, <run>-t2, ... of ONE results directory (distinct names; nothing overwrites anything). The frozen assembler reads a cell by
its name (table.py needs the name to end in -norace or -race, and keeps one log per path, mode, kind and build), so it cannot read the repetitions side by side. This script
therefore gives it one VIEW per round k, in a NEW directory of $HM_S on every call (views.XXXXXX/t<k>/; never in the uploaded area, so the upload holds one name per repetition and a log that the void rule moved away is not seen again): the logs of the cells <run>-t<k> hard-linked under the name <run> (a copy when a link is not
possible), the cell lines of load.log renamed the same way, the lane files of the round with the frozen names (<run>, the FINAL's command line). The frozen assembler then
runs on each view, unmodified, with its own rules for that repetition alone (a wrong value, a panic, a race, a next-call failure is a FAIL at any load; a hang above the
load limit is INCONCLUSIVE and is listed for the alone re-run; a hang at or below it is a FAIL). Nothing is pooled here: pooling is the reader's work.
Outputs: <out> (the master of every round one after the other; the heading of a round names it and every table row is tagged [t<k>]), <out without .md>-t<k>.md (the
master of round k), <results dir>/RERUN-ALONE.txt (the cells that hung above the load limit, with their <run>-t<k> names: the frozen re-run loop runs them alone), and
RERUN-AFTER-HARNESS-FIX.txt (same names). Nothing is removed: the views of earlier calls stay in $HM_S (hard links, a few kilobytes each)."""
import os, re, sys, glob, subprocess, tempfile, argparse

HERE = os.path.dirname(os.path.abspath(__file__))
FH = os.path.join(HERE, "..", "F", "harsh-matrix")
REP = re.compile(r"^(.*)-t(\d+)$")
CELL = re.compile(r"^CELL (\S+) (START|END) ")


def put(src, dst):
    """dst becomes src (hard link, else a copy); an existing dst is replaced atomically"""
    tmp = "%s.new-%d" % (dst, os.getpid())
    try:
        os.link(src, tmp)
    except OSError:
        with open(src, "rb") as a, open(tmp, "wb") as b:
            b.write(a.read())
    os.replace(tmp, dst)


def write(dst, text):
    tmp = "%s.new-%d" % (dst, os.getpid())
    with open(tmp, "w", encoding="utf-8") as fh:
        fh.write(text)
    os.replace(tmp, dst)


def renamed_load(path, k):
    """the CELL lines of load.log that belong to round k, with the repetition suffix removed (other lines are not read by the assembler)"""
    out = []
    if os.path.exists(path):
        for l in open(path, errors="replace"):
            m = CELL.match(l)
            if not m:
                continue
            r = REP.match(m.group(1))
            if r and int(r.group(2)) == k:
                out.append("CELL " + r.group(1) + l[len("CELL " + m.group(1)):])
    return "".join(out)


def link_logs(src_dir, dst_dir, k):
    n = 0
    if not src_dir or not os.path.isdir(src_dir):
        return 0
    for f in sorted(os.listdir(src_dir)):
        if not f.endswith(".log") or f == "load.log":
            continue
        r = REP.match(f[:-4])
        if r and int(r.group(2)) == k:
            put(os.path.join(src_dir, f), os.path.join(dst_dir, r.group(1) + ".log"))
            n += 1
    return n


def rounds_of(lists):
    """k -> {lane file: [original lines]} and the repetition line of every name"""
    rounds, line_of = {}, {}
    for f in sorted(glob.glob(os.path.join(lists, "lane*.txt"))):
        for l in open(f, encoding="utf-8"):
            l = l.rstrip("\n")
            if not l.strip():
                continue
            name = l.split()[0]
            r = REP.match(name)
            if not r:
                raise SystemExit("assemble.py: %s: the cell %s is not a repetition (<run>-t<k>)" % (f, name))
            k = int(r.group(2))
            rounds.setdefault(k, {}).setdefault(os.path.basename(f), []).append(r.group(1) + l[len(name):])
            line_of[(r.group(1), k)] = l
    return rounds, line_of


def main(argv):
    ap = argparse.ArgumentParser()
    ap.add_argument("res"); ap.add_argument("lists"); ap.add_argument("out")
    ap.add_argument("--tree", default=""); ap.add_argument("--rerun-dir", default="")
    ap.add_argument("--load-limit", type=float, default=7.0)
    a = ap.parse_args(argv)
    res = a.res.rstrip("/")
    views = tempfile.mkdtemp(prefix="views.", dir=os.environ.get("HM_S") or os.path.dirname(os.path.abspath(res)))
    rounds, line_of = rounds_of(a.lists)
    if not rounds:
        raise SystemExit("assemble.py: %s holds no lane file with cells" % a.lists)
    combined, rerun, harness, rc = [], [], [], 0
    base = a.out[:-3] if a.out.endswith(".md") else a.out
    for k in sorted(rounds):
        v = os.path.join(views, "t%d" % k)
        vres, vlists, valone = (os.path.join(v, x) for x in ("results", "lists", "results-alone"))
        for d in (vres, vlists):
            os.makedirs(d, exist_ok=True)
        for lane, lines in rounds[k].items():
            write(os.path.join(vlists, lane), "".join(x + "\n" for x in lines))
        link_logs(res, vres, k)
        write(os.path.join(vres, "load.log"), renamed_load(os.path.join(res, "load.log"), k))
        for extra in ("WORKER-EVENTS.log", "ALERTS.log"):
            if os.path.exists(os.path.join(res, extra)):
                put(os.path.join(res, extra), os.path.join(vres, extra))
        cmd = [sys.executable, os.path.join(FH, "prefinal_results.py"), vres, vlists, os.path.join(v, "MASTER.md"), "--tree", a.tree, "--load-limit", "%g" % a.load_limit]
        if a.rerun_dir and os.path.isdir(a.rerun_dir):
            os.makedirs(valone, exist_ok=True)
            link_logs(a.rerun_dir, valone, k)
            write(os.path.join(valone, "load.log"), renamed_load(os.path.join(a.rerun_dir, "load.log"), k))
            cmd += ["--rerun-dir", valone]
        p = subprocess.run(cmd, capture_output=True, text=True)
        if p.returncode != 0:
            rc = 1
            sys.stderr.write("assemble.py: round t%d: the frozen assembler failed:\n%s%s" % (k, p.stdout[-2000:], p.stderr[-2000:]))
            continue
        text = open(os.path.join(v, "MASTER.md"), encoding="utf-8").read()
        tagged = []
        for l in text.split("\n"):
            if l.startswith("| ") and not l.startswith("| cell") and not l.startswith("| lane") and not l.startswith("| ---"):
                l = "| [t%d] %s" % (k, l[2:])
            tagged.append(l)
        text = "\n".join(tagged)
        write("%s-t%d.md" % (base, k), text)
        combined.append("# REPETITION ROUND t%d (the frozen assembler on the cells <run>-t%d, read as the cells <run>; the logs are %s/t%d/results)\n\n%s" % (k, k, views, k, text))
        for fn, into in (("RERUN-ALONE.txt", rerun), ("RERUN-AFTER-HARNESS-FIX.txt", harness)):
            f = os.path.join(vres, fn)
            if os.path.exists(f):
                for l in open(f, encoding="utf-8"):
                    l = l.rstrip("\n")
                    if l.strip():
                        name = l.split()[0]
                        into.append(name + "-t%d" % k + l[len(name):])
    write(a.out, "\n\n".join(combined) + "\n" if combined else "(no round could be assembled)\n")
    write(os.path.join(res, "RERUN-ALONE.txt"), "".join(x + "\n" for x in rerun))
    write(os.path.join(res, "RERUN-AFTER-HARNESS-FIX.txt"), "".join(x + "\n" for x in harness))
    print("wrote", a.out, "; rounds:", sorted(rounds), "; cells to re-run alone:", len(rerun))
    return rc


def selftest():
    d = tempfile.mkdtemp(prefix="assemble-selftest.")
    res, lists = os.path.join(d, "results"), os.path.join(d, "lists")
    os.makedirs(res); os.makedirs(lists)
    os.environ["HM_S"] = d
    cell = "kimm-after-pg-native-bare"
    line = cell + " norace TestKPG HM_DRIVER=k-pg HM_MODE=bare HM_API=native HM_ADDR=hm-pg:5432 HM_KIND=commit"
    open(os.path.join(lists, "laneKA.txt"), "w").write(line.replace(cell, cell + "-t1", 1) + "\n" + line.replace(cell, cell + "-t2", 1) + "\n")
    hang = "HMK label=%s kind=commit iters=40 calls=320 errors=0 retryOK=0 WRONG=0 hangs=1 slow=0 prepFail=0 undelivered=0 nilNoReqSeen=0 nilReplyForwarded=0 nilZeroBytesForwarded=0 completeBeforeCut=320 falseErrFIN=0 falseErrRST=0 noReplyObserved=0 nilErrReturned=320 wrongErrKind=0 race=false nextOK=0\nHM HANG [commit] a call did not return\nrc=1\n" % cell
    okl = hang.replace("hangs=1", "hangs=0").replace("HM HANG [commit] a call did not return\n", "").replace("rc=1", "rc=0")
    open(os.path.join(res, cell + "-t1.log"), "w").write(hang)
    open(os.path.join(res, cell + "-t2.log"), "w").write(okl)
    open(os.path.join(res, "load.log"), "w").write("CELL %s-t1 START 10:00:00 | 30.0 9 9\nCELL %s-t1 END 10:10:00 | 30.0 9 9\nCELL %s-t2 START 10:10:00 | 1.0 1 1\nCELL %s-t2 END 10:20:00 | 1.0 1 1\n" % ((cell,) * 4))
    out = os.path.join(d, "MASTER.md")
    assert main([res, lists, out, "--load-limit", "16"]) == 0
    ra = open(os.path.join(res, "RERUN-ALONE.txt")).read().splitlines()
    assert len(ra) == 1 and ra[0].split()[0] == cell + "-t1", ra
    assert ra[0] == line.replace(cell, cell + "-t1", 1), ra
    m = open(out).read()
    assert "REPETITION ROUND t1" in m and "REPETITION ROUND t2" in m and "[t1] " + cell in m and "[t2] " + cell in m
    assert "INCONCLUSIVE (hang under load 30.0 > 16: re-run alone)" in open(os.path.join(d, "MASTER-t1.md")).read()
    assert "CLEAN" in open(os.path.join(d, "MASTER-t2.md")).read()
    # the alone re-run of t1 at a low load: a hang that repeats is a FAIL
    alone = os.path.join(d, "alone"); os.makedirs(alone)
    open(os.path.join(alone, cell + "-t1.log"), "w").write(hang)
    open(os.path.join(alone, "load.log"), "w").write("CELL %s-t1 START 11:00:00 | 1.0 1 1\nCELL %s-t1 END 11:10:00 | 1.0 1 1\n" % (cell, cell))
    assert main([res, lists, out, "--load-limit", "16", "--rerun-dir", alone]) == 0
    assert open(os.path.join(res, "RERUN-ALONE.txt")).read() == ""
    assert "FAIL (hang at load <= 16, repeated alone)" in open(os.path.join(d, "MASTER-t1.md")).read() or "hang at load <= 16" in open(os.path.join(d, "MASTER-t1.md")).read()
    print("assemble.py selftest ok")
    return 0


if __name__ == "__main__":
    if sys.argv[1:] == ["--selftest"]:
        sys.exit(selftest())
    sys.exit(main(sys.argv[1:]))
