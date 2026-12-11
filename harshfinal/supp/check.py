#!/usr/bin/env python3
"""Checks of the supplementary run's files (harshfinal/supp). Nothing is written.

  check.py diff     the amended copy hmx/k_test.go differs from the frozen F/harsh-matrix/hmx/k_test.go ONLY in the declared hunks:
                    the unified diff (difflib, 3 lines of context, fixed labels, so it is the same on every platform) is printed and must equal
                    EXPECTED-DIFF.txt byte for byte. Any other hunk, or a declared hunk that is changed, fails.
  check.py lists    the three lane files in lists/ hold exactly the twelve close-after cells that carry the incr kind: every line is a line of the
                    frozen lane file of the same name, byte for byte, in the frozen order, and no frozen line that qualifies is missing.
  check.py all      both.
  check.py --regen  prints the diff the way EXPECTED-DIFF.txt must hold it (the one deliberate way to change the declared hunks).
Exit 0 = every check passed."""
import difflib, os, re, sys

HERE = os.path.dirname(os.path.abspath(__file__))
HF = os.path.dirname(HERE)
FROZEN_K = os.path.join(HF, "F", "harsh-matrix", "hmx", "k_test.go")
AMENDED_K = os.path.join(HERE, "hmx", "k_test.go")
EXPECTED = os.path.join(HERE, "EXPECTED-DIFF.txt")
LANES = ["KAR", "KA", "KAH"]


def read(p):
    with open(p, "rb") as f:
        return f.read().decode("utf-8").splitlines(keepends=True)


def unified():
    return "".join(difflib.unified_diff(read(FROZEN_K), read(AMENDED_K), "F/harsh-matrix/hmx/k_test.go", "supp/hmx/k_test.go", n=3))


def check_diff():
    got = unified()
    hunks = [l for l in got.splitlines() if l.startswith("@@")]
    print(got, end="")
    print("--- %d hunk(s) between the frozen k_test.go and the amended copy" % len(hunks))
    want = open(EXPECTED, encoding="utf-8").read()
    if got != want:
        print("FAIL: the amended k_test.go differs from the frozen one in something other than the declared hunks (EXPECTED-DIFF.txt)")
        for l in difflib.unified_diff(want.splitlines(), got.splitlines(), "EXPECTED-DIFF.txt", "actual diff", lineterm="", n=1):
            print("  " + l)
        return False
    if not hunks:
        print("FAIL: no hunk at all: the amended copy is the frozen file")
        return False
    print("ok: exactly the declared hunks")
    return True


def qualifies(line):
    """The close-after cells that carry the incr kind with the next-call block, not a control."""
    f = line.split()
    return bool(f) and not f[0].startswith("ctl-") and "HM_KAFTER=1" in f and "incr" in re.search(r"HM_KIND=(\S+)", line).group(1).split(",")


def check_lists():
    ok = True
    total = 0
    for lane in LANES:
        frozen = [l for l in read(os.path.join(HF, "F", "lanes", "lane%s.txt" % lane)) if l.strip()]
        mine = [l for l in read(os.path.join(HERE, "lists", "lane%s.txt" % lane)) if l.strip()]
        total += len(mine)
        for l in mine:
            if l not in frozen:
                print("FAIL: lists/lane%s.txt has a line that is not a frozen line byte for byte: %s" % (lane, l[:80]))
                ok = False
        if [l for l in frozen if l in mine] != mine:
            print("FAIL: lists/lane%s.txt is not in the frozen order" % lane)
            ok = False
        missing = [l.split()[0] for l in frozen if qualifies(l) and l not in mine]
        extra = [l.split()[0] for l in mine if not qualifies(l)]
        if missing:
            print("FAIL: frozen cells that carry the incr kind and are not in lists/lane%s.txt: %s" % (lane, missing))
            ok = False
        if extra:
            print("FAIL: lists/lane%s.txt has cells that do not carry the incr kind with the next-call block: %s" % (lane, extra))
            ok = False
    for f in sorted(os.listdir(os.path.join(HERE, "lists"))):
        if not re.fullmatch(r"lane(%s)\.txt" % "|".join(LANES), f):
            print("FAIL: unexpected file in lists/: " + f)
            ok = False
    if total != 12:
        print("FAIL: %d cells, want 12" % total)
        ok = False
    if ok:
        print("ok: the twelve cells, every line a frozen line byte for byte, none that qualifies is missing")
    return ok


def main():
    a = sys.argv[1:]
    if a == ["--regen"]:
        print(unified(), end="")
        return 0
    if a == ["diff"]:
        return 0 if check_diff() else 1
    if a == ["lists"]:
        return 0 if check_lists() else 1
    if a == ["all"]:
        r1 = check_diff()
        r2 = check_lists()
        return 0 if r1 and r2 else 1
    print(__doc__)
    return 2


if __name__ == "__main__":
    sys.exit(main())
