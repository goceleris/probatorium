#!/usr/bin/env python3
"""merge-rerun.py <combined rerun dir> <round dir>      (outside the frozen directory F; written 2 Dec 2026; NOT RUN on a FINAL yet)
Folds the cells of one alone re-run round into the combined re-run dir that prefinal_results.py reads with --rerun-dir:
 - every <cell>.log of the round that ends with rc= is copied over the combined dir's log of the same cell (the NEWEST round wins; the older log is kept as <cell>.log.round<N>);
 - load.log of the combined dir keeps the CELL lines of every cell that this round did NOT re-run and takes the CELL lines of the newest round for every cell it did
   (prefinal_results.py takes the MAX of a cell's lines in one file, so old and new lines of the same cell must never sit side by side: a hang that repeats at load <= 7
   must not be excused by an older reading above 7). LANE START/END lines are kept from every round.
Selftest: merge-rerun.py --selftest"""
import os, re, sys, shutil, tempfile

CELL = re.compile(r'^CELL (\S+) (START|END) ')

def merge(comb, rnd):
    os.makedirs(comb, exist_ok=True)
    n = 0
    for f in sorted(os.listdir(rnd)):
        if not f.endswith(".log") or f == "load.log": continue
        src = os.path.join(rnd, f)
        if not re.search(r'^rc=\d+', open(src, errors="replace").read(), re.M): continue   # a round cell that did not finish does not replace anything
        dst = os.path.join(comb, f)
        if os.path.exists(dst):
            k = 1
            while os.path.exists(f"{dst}.round{k}"): k += 1
            shutil.copyfile(dst, f"{dst}.round{k}")
        shutil.copyfile(src, dst); n += 1
    new_cells, new_lines = set(), []
    lp = os.path.join(rnd, "load.log")
    if os.path.exists(lp):
        for l in open(lp):
            m = CELL.match(l)
            if m: new_cells.add(m.group(1))
            new_lines.append(l if l.endswith("\n") else l + "\n")
    old = []
    cp = os.path.join(comb, "load.log")
    if os.path.exists(cp):
        for l in open(cp):
            m = CELL.match(l)
            if m and m.group(1) in new_cells: continue
            old.append(l if l.endswith("\n") else l + "\n")
    tmp = cp + ".new"
    open(tmp, "w").write("".join(old + new_lines))
    os.replace(tmp, cp)
    return n

def selftest():
    d = tempfile.mkdtemp(prefix="mrs.")
    comb, r1, r2 = (os.path.join(d, x) for x in ("comb", "r1", "r2"))
    for p in (r1, r2): os.makedirs(p)
    open(os.path.join(r1, "a.log"), "w").write("HM HANG\nrc=1\n")
    open(os.path.join(r1, "b.log"), "w").write("ok\nrc=0\n")
    open(os.path.join(r1, "load.log"), "w").write("LANE START 1\nCELL a START 1 | 9.5 9 9\nCELL a END 2 | 9.1 9 9\nCELL b START 3 | 4.0 4 4\nCELL b END 4 | 4.0 4 4\nLANE END 5\n")
    open(os.path.join(r2, "a.log"), "w").write("HM HANG\nrc=1\n")
    open(os.path.join(r2, "load.log"), "w").write("LANE START 6\nCELL a START 7 | 3.0 3 3\nCELL a END 8 | 3.5 3 3\nLANE END 9\n")
    assert merge(comb, r1) == 2
    assert merge(comb, r2) == 1
    t = open(os.path.join(comb, "load.log")).read()
    assert "9.5" not in t and "9.1" not in t, t           # the old reading of a is gone
    assert "CELL b START 3 | 4.0" in t, t                  # b keeps its reading
    assert "CELL a START 7 | 3.0" in t, t
    assert os.path.exists(os.path.join(comb, "a.log.round1")) and not os.path.exists(os.path.join(comb, "b.log.round1"))
    open(os.path.join(r2, "c.log"), "w").write("no rc here\n")   # unfinished: ignored
    assert merge(comb, r2) == 1 and not os.path.exists(os.path.join(comb, "c.log"))
    print("selftest OK")

if __name__ == "__main__":
    if sys.argv[1:] == ["--selftest"]: selftest()
    elif len(sys.argv) == 3: print("merged", merge(sys.argv[1], sys.argv[2]), "cell logs")
    else: sys.exit(__doc__)
