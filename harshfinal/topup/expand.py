#!/usr/bin/env python3
"""expand.py: the lane files of the top-up and of the control re-run (modes topup and ctlrerun of harsh-matrix-final).

  expand.py topup    <list.tsv> <out dir>   one repetition line per extra repetition of every run of the list
  expand.py ctlrerun <out dir>              one repetition line for each of the five ctl-ca lines of the FINAL's lane file laneCTLKA.txt
  expand.py controls <list.tsv>             exit 1 when the list holds a close-after or D-shape run (lanes KA, KAR, KAH, DS, DR) without every run of the
                                            control lane it is read against (CTLKA, CTLD; the pairs are read from F/HARSH-MATRIX-DEFINITION.md), each with at
                                            least as many repetitions as the most repeated dependent run (the check of a named list, dispatch input topup_list)
  expand.py --selftest

A list line is: run, build, extra_reps, box_s, the frozen command line (taken from the FINAL's one-<run>.txt), covered_rows (tab separated; the header is fixed).
The command line must be, byte for byte, ONE line of ONE lane file of F/lanes (the frozen lists), and its first two fields must be the run and the build.
Repetition k (1 .. extra_reps) of a run is that line with the first field (the name) replaced by <run>-t<k>; nothing else of the line changes.
Output in <out dir> (must not exist yet or be empty): the lane file of each run keeps the FINAL's lane file name (laneD.txt, laneC.txt, ...), so the frozen
assembler, the frozen watcher and the frozen re-run loop find the lanes they know; EXPANDED.tsv (repetition, run, k, lane file, build).
Nothing is generated from results: the number of repetitions is the list's extra_reps."""
import os, re, sys, glob, tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
FROZEN_LANES = os.path.join(HERE, "..", "F", "lanes")
FROZEN_DEFINITION = os.path.join(HERE, "..", "F", "HARSH-MATRIX-DEFINITION.md")
CONTROL_RULE = re.compile(r"every close-after cell \(lanes ([A-Z]+(?:, [A-Z]+)*)\) and every D cell \(lanes ([A-Z]+(?:, [A-Z]+)*)\) is INCONCLUSIVE by name if its control \(lane ([A-Z]+), lane ([A-Z]+)\)")
HEADER = ["run", "build", "extra_reps", "box_s", "command_from_one_file", "covered_rows"]
NAME = re.compile(r"^[a-z0-9][a-z0-9-]*$")


def frozen_index(lanes_dir):
    """line -> [lane file name, ...] over every lane*.txt of the frozen lists"""
    idx = {}
    for f in sorted(glob.glob(os.path.join(lanes_dir, "lane*.txt"))):
        for l in open(f, encoding="utf-8"):
            l = l.rstrip("\n")
            if l.strip():
                idx.setdefault(l, []).append(os.path.basename(f))
    return idx


def read_list(path):
    rows = []
    with open(path, encoding="utf-8") as fh:
        lines = fh.read().split("\n")
    if lines and lines[-1] == "":
        lines.pop()
    if not lines or lines[0].split("\t") != HEADER:
        raise SystemExit("expand.py: %s: the header line is not the fixed one (%s)" % (path, "\t".join(HEADER)))
    seen = set()
    for n, l in enumerate(lines[1:], 2):
        c = l.split("\t")
        if len(c) != 6:
            raise SystemExit("expand.py: %s line %d: %d fields, need 6" % (path, n, len(c)))
        run, build, reps, box, cmd, covered = c
        if not NAME.match(run) or run in seen:
            raise SystemExit("expand.py: %s line %d: run name %r is malformed or listed twice" % (path, n, run))
        seen.add(run)
        if build not in ("race", "norace") or not re.fullmatch(r"[1-9]", reps) or not re.fullmatch(r"[0-9]+", box):
            raise SystemExit("expand.py: %s line %d: build, extra_reps (1..9) or box_s is malformed" % (path, n))
        f = cmd.split(" ")
        if f[0] != run or f[1] != build:
            raise SystemExit("expand.py: %s line %d: the command line does not start with the run and the build" % (path, n))
        rows.append((run, build, int(reps), cmd))
    if not rows:
        raise SystemExit("expand.py: %s lists no run" % path)
    return rows


def control_lanes(definition=FROZEN_DEFINITION):
    """{control lane file: (dependent lane files)}, read from the frozen definition (D5, 'INCONCLUSIVE BY NAME' item 3), not written here by hand."""
    text = open(definition, encoding="utf-8").read()
    m = CONTROL_RULE.search(text)
    if not m:
        raise SystemExit("expand.py: the frozen definition %s no longer states which control each close-after and D lane is read against" % definition)
    lanes = lambda s: tuple("lane%s.txt" % x.strip() for x in s.split(","))
    return {"lane%s.txt" % m.group(3): lanes(m.group(1)), "lane%s.txt" % m.group(4): lanes(m.group(2))}


def controls_missing(list_path, lanes_dir=FROZEN_LANES, definition=FROZEN_DEFINITION):
    """The control runs a list lacks: a list that holds a run of a dependent lane (KA, KAR, KAH: control CTLKA; DS, DR: control CTLD) must hold EVERY run of
    that control lane, each with at least as many repetitions as the most repeated dependent run, so that every round is read as the harsh run reads."""
    idx = frozen_index(lanes_dir)
    lane_reps, cmd_reps = {}, {}
    for run, build, reps, cmd in read_list(list_path):
        where = idx.get(cmd)
        if not where or len(where) != 1:
            raise SystemExit("expand.py: the command line of %s is not exactly one line of the frozen lane files (found in %s)" % (run, where))
        lane_reps[where[0]] = max(lane_reps.get(where[0], 0), reps)
        cmd_reps[cmd] = reps
    missing = []
    for ctl, deps in sorted(control_lanes(definition).items()):
        need = max([lane_reps.get(d, 0) for d in deps])
        if not need:
            continue
        for l in open(os.path.join(lanes_dir, ctl), encoding="utf-8"):
            l = l.rstrip("\n")
            if l.strip() and cmd_reps.get(l, 0) < need:
                missing.append("%s (%s, read with %s; needs %d repetition(s), has %d)" % (l.split(" ")[0], ctl, ", ".join(d for d in deps if lane_reps.get(d)), need, cmd_reps.get(l, 0)))
    return missing


def write_out(out, items):
    """items: (repetition name, run, k, lane file, build, line)"""
    os.makedirs(out, exist_ok=True)
    if os.listdir(out):
        raise SystemExit("expand.py: %s is not empty" % out)
    by_lane = {}
    for it in items:
        by_lane.setdefault(it[3], []).append(it[5])
    for lane, lines in sorted(by_lane.items()):
        with open(os.path.join(out, lane), "w", encoding="utf-8") as fh:
            fh.write("".join(l + "\n" for l in lines))
    with open(os.path.join(out, "EXPANDED.tsv"), "w", encoding="utf-8") as fh:
        for it in items:
            fh.write("\t".join([it[0], it[1], str(it[2]), it[3], it[4]]) + "\n")


def expand_topup(list_path, out, lanes_dir=FROZEN_LANES):
    idx = frozen_index(lanes_dir)
    items = []
    for run, build, reps, cmd in read_list(list_path):
        where = idx.get(cmd)
        if not where or len(where) != 1:
            raise SystemExit("expand.py: the command line of %s is not exactly one line of the frozen lane files (found in %s)" % (run, where))
        rest = cmd[len(run):]
        for k in range(1, reps + 1):
            name = "%s-t%d" % (run, k)
            items.append((name, run, k, where[0], build, name + rest))
    write_out(out, items)
    return len(items)


def expand_ctlrerun(out, lanes_dir=FROZEN_LANES):
    src = os.path.join(lanes_dir, "laneCTLKA.txt")
    lines = [l.rstrip("\n") for l in open(src, encoding="utf-8") if l.strip()]
    if len(lines) != 5 or not all(l.startswith("ctl-ca-") for l in lines):
        raise SystemExit("expand.py: laneCTLKA.txt is not the five ctl-ca lines of the FINAL")
    items = []
    for l in lines:
        f = l.split(" ")
        items.append((f[0] + "-t1", f[0], 1, "laneCTLKA.txt", f[1], f[0] + "-t1" + l[len(f[0]):]))
    write_out(out, items)
    return len(items)


def selftest():
    d = tempfile.mkdtemp(prefix="expand-selftest.")
    lanes = os.path.join(d, "lanes")
    os.makedirs(lanes)
    a = "d300-x-norace norace TestA HM_SECS=10 HM_DELAY=1"
    b = "pg-y-race race TestB HM_SECS=20"
    open(os.path.join(lanes, "laneDS.txt"), "w").write(a + "\n")
    open(os.path.join(lanes, "laneC.txt"), "w").write(b + "\n")
    for i in range(5):
        open(os.path.join(lanes, "laneCTLKA.txt"), "a").write("ctl-ca-k%d norace TestK HM_X=%d\n" % (i, i))
    lst = os.path.join(d, "l.tsv")
    open(lst, "w").write("\t".join(HEADER) + "\n" + "\t".join(["d300-x-norace", "norace", "2", "10", a, "r"]) + "\n" + "\t".join(["pg-y-race", "race", "3", "20", b, "r"]) + "\n")
    n = expand_topup(lst, os.path.join(d, "o"), lanes)
    assert n == 5, n
    assert open(os.path.join(d, "o", "laneDS.txt")).read() == "d300-x-norace-t1 norace TestA HM_SECS=10 HM_DELAY=1\nd300-x-norace-t2 norace TestA HM_SECS=10 HM_DELAY=1\n"
    assert open(os.path.join(d, "o", "laneC.txt")).read().count("\n") == 3
    try:
        expand_topup(lst, os.path.join(d, "o"), lanes)
        raise AssertionError("a non-empty out dir was accepted")
    except SystemExit:
        pass
    open(lst, "w").write("\t".join(HEADER) + "\n" + "\t".join(["pg-y-race", "race", "1", "20", b + " ", "r"]) + "\n")
    try:
        expand_topup(lst, os.path.join(d, "o2"), lanes)
        raise AssertionError("an edited command line was accepted")
    except SystemExit:
        pass
    # the control guard: the pairs come from the definition; a dependent run without its control lane is named, with it the list passes
    defn = os.path.join(d, "DEF.md")
    open(defn, "w").write("3. D5: every close-after cell (lanes KA, KAR) and every D cell (lanes DS, DR) is INCONCLUSIVE by name if its control (lane CTLKA, lane CTLD) did not show the fault\n")
    assert control_lanes(defn) == {"laneCTLKA.txt": ("laneKA.txt", "laneKAR.txt"), "laneCTLD.txt": ("laneDS.txt", "laneDR.txt")}
    ka = "kimm-after-x norace TestKA HM_ITERS=1"
    open(os.path.join(lanes, "laneKA.txt"), "w").write(ka + "\n")
    ctl = [l.rstrip("\n") for l in open(os.path.join(lanes, "laneCTLKA.txt"))]
    row = lambda l, reps: "\t".join([l.split(" ")[0], l.split(" ")[1], str(reps), "1", l, "r"])
    open(lst, "w").write("\t".join(HEADER) + "\n" + row(ka, 2) + "\n" + "".join(row(l, 2) + "\n" for l in ctl[:4]))
    m = controls_missing(lst, lanes, defn)
    assert len(m) == 1 and m[0].startswith("ctl-ca-k4 (laneCTLKA.txt, read with laneKA.txt; needs 2"), m
    open(lst, "a").write(row(ctl[4], 1) + "\n")
    assert len(controls_missing(lst, lanes, defn)) == 1, "a control with fewer repetitions than its dependent run was accepted"
    open(lst, "w").write("\t".join(HEADER) + "\n" + row(ka, 2) + "\n" + "".join(row(l, 2) + "\n" for l in ctl))
    assert controls_missing(lst, lanes, defn) == []
    open(lst, "w").write("\t".join(HEADER) + "\n" + "\t".join(["d300-x-norace", "norace", "1", "10", a, "r"]) + "\n")
    open(os.path.join(lanes, "laneCTLD.txt"), "w").write("ctl-d1 norace TestD HM_X=1\nctl-d2 norace TestD HM_X=2\n")
    m = controls_missing(lst, lanes, defn)
    assert [x.split(" ")[0] for x in m] == ["ctl-d1", "ctl-d2"] and "read with laneDS.txt" in m[0], m
    open(lst, "a").write("".join(row(l, 1) + "\n" for l in ("ctl-d1 norace TestD HM_X=1", "ctl-d2 norace TestD HM_X=2")))
    assert controls_missing(lst, lanes, defn) == []
    try:
        controls_missing(lst, lanes, os.path.join(d, "missing.md"))
        raise AssertionError("a missing definition was accepted")
    except (SystemExit, OSError):
        pass
    assert expand_ctlrerun(os.path.join(d, "o3"), lanes) == 5
    assert open(os.path.join(d, "o3", "laneCTLKA.txt")).read().splitlines()[0] == "ctl-ca-k0-t1 norace TestK HM_X=0"
    print("expand.py selftest ok")


if __name__ == "__main__":
    a = sys.argv[1:]
    if a == ["--selftest"]:
        selftest()
    elif len(a) == 3 and a[0] == "topup":
        print("expand.py: %d repetition lines in %s" % (expand_topup(a[1], a[2]), a[2]))
    elif len(a) == 2 and a[0] == "controls":
        miss = controls_missing(a[1])
        if miss:
            raise SystemExit("expand.py: %s holds close-after or D-shape runs without the control runs they are read against: %s" % (a[1], "; ".join(miss)))
        print("expand.py: %s carries the control runs of its close-after and D-shape runs" % a[1])
    elif len(a) == 2 and a[0] == "ctlrerun":
        print("expand.py: %d repetition lines in %s" % (expand_ctlrerun(a[1]), a[1]))
    else:
        raise SystemExit(__doc__)
