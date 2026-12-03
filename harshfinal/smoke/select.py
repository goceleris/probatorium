#!/usr/bin/env python3
"""Deterministic choice of the smoke cells from the frozen lane lists.

usage: select.py [LANES_DIR] [OUT_DIR]      (defaults: ../F/lanes and ./lists, relative to this file)
       select.py --check                    the committed lists are what this script produces, and every line is byte-identical to a line of the frozen lane file

Rule: per lane the SHORTEST boxes (the estimate of prefinal_run.py: HM_SECS, or for the iteration-bound K lanes HM_ITERS x kinds x 0.35 s), ties broken by cell
name; the counts per lane are in COUNTS. On top of the shortest, a lane is topped up so that the whole selection holds at least: one hang-class -pb- run (lane C and
lane STM), one Redis Cluster run (hm-rcl), one memcached run on hm-mc2, one ctl-ca and one ctl-d control. The lines are the frozen lines, never edited; the files keep
the lane file names (laneA.txt ...) in the frozen line order, so prefinal_run.py and the assembler read them as they read the real lists.
Writes OUT_DIR/lane*.txt and OUT_DIR/SMOKE-CELLS.txt (cell, lane, estimated minutes)."""
import os, re, sys

HERE = os.path.dirname(os.path.abspath(__file__))
COUNTS = {"A": 2, "B": 2, "C": 2, "D": 2, "DR": 2, "DS": 2, "K1": 1, "K1R": 1, "K2": 2, "KA": 2, "KAR": 2, "KSTM": 2, "MC5M": 1, "STM": 2,
          "CTLKA": 1, "CTLD": 2, "KAH": 2}
REQUIRED = [  # (what, predicate on the line, lanes it may be taken from)
    ("a hang-class -pb- run", lambda l: "-pb-" in l.split()[0], ["C", "STM"]),
    ("a Redis Cluster run", lambda l: "HM_DRIVER=rediscluster" in l or "hm-rcl:" in l, ["A"]),
    ("a Valkey run (hm-valkey)", lambda l: "HM_ADDR=hm-valkey:" in l, ["B"]),
    ("a memcached run on hm-mc2", lambda l: "HM_ADDR=hm-mc2:11211" in l, ["K1", "K1R", "KA", "KAH", "MC5M", "K2"]),
    ("a ctl-ca control", lambda l: l.split()[0].startswith("ctl-ca-"), ["CTLKA"]),
    ("a ctl-d control", lambda l: l.split()[0].startswith("ctl-d"), ["CTLD"]),
]


def est(l):  # the estimate of prefinal_run.py, in seconds
    m = re.search(r'HM_SECS=(\d+)', l)
    s = int(m.group(1)) if m else 0
    if s <= 1:
        it = int(re.search(r'HM_ITERS=(\d+)', l).group(1)) if 'HM_ITERS=' in l else 40
        kinds = len(re.search(r'HM_KIND=(\S+)', l).group(1).split(',')) if 'HM_KIND=' in l else 4
        s = it * kinds * 0.35
    return s


def binary_set(line):  # the binary directory prefinal_run.py picks for a cell: bin-final, -d, -ctl-ca or -ctl-d, in its norace or race build
    n = line.split()[0]
    return ("ctl-ca" if n.startswith("ctl-ca-") else "ctl-d" if n.startswith("ctl-d") else "d" if re.match(r'd(300|5000)-', n) else "final", line.split()[1])


def lanes_of(d):
    out = {}
    for f in sorted(os.listdir(d)):
        m = re.fullmatch(r'lane(\w+)\.txt', f)
        if m and m.group(1) in COUNTS:
            out[m.group(1)] = [l.rstrip("\n") for l in open(os.path.join(d, f)) if l.strip()]
    return out


def select(lanes):
    chosen = {k: [] for k in lanes}
    for k, lines in lanes.items():
        for l in sorted(lines, key=lambda x: (est(x), x.split()[0]))[:COUNTS[k]]:
            chosen[k].append(l)
    for what, pred, allowed in REQUIRED:
        if any(pred(l) for k in chosen for l in chosen[k]):
            continue
        cands = sorted(((est(l), l.split()[0], k, l) for k in allowed for l in lanes[k] if pred(l)))
        assert cands, "no cell for " + what
        _, _, k, l = cands[0]
        chosen[k].append(l)
    # every binary the final uses (hm.test and hm-race.test of each of the four sets that a frozen line names) is used by at least one smoke line
    wanted = {binary_set(l) for k in lanes for l in lanes[k]}
    have = {binary_set(l) for k in chosen for l in chosen[k]}
    for pair in sorted(wanted - have):
        cands = sorted((est(l), l.split()[0], k, l) for k in lanes for l in lanes[k] if binary_set(l) == pair)
        _, _, k, l = cands[0]
        chosen[k].append(l)
    return {k: [l for l in lanes[k] if l in set(v)] for k, v in chosen.items()}  # frozen order within the lane


def render(lanes, chosen):
    files = {}
    rows = []
    for k in lanes:
        files["lane%s.txt" % k] = "".join(l + "\n" for l in chosen[k])
        rows += [(l.split()[0], k, est(l) / 60.0) for l in chosen[k]]
    tot = sum(r[2] for r in rows)
    head = "# smoke cells: %d cells, %.0f cell-minutes (about %.0f minutes on two workers at the frozen 0.64 wall-hours per cell-hour of two workers; the hang-class runs then run alone)\n" % (len(rows), tot, tot * 0.64)
    files["SMOKE-CELLS.txt"] = head + "".join("%s\t%s\t%.1f\n" % r for r in rows)
    return files


if __name__ == "__main__":
    a = sys.argv[1:]
    if a == ["--check"]:
        lanes = lanes_of(os.path.join(HERE, "..", "F", "lanes"))
        files = render(lanes, select(lanes))
        bad = 0
        for name, text in files.items():
            p = os.path.join(HERE, "lists", name)
            if not os.path.exists(p) or open(p).read() != text:
                print("DIFFERS from the script's output:", p); bad += 1
        extra = set(os.listdir(os.path.join(HERE, "lists"))) - set(files)
        for e in sorted(extra):
            print("unexpected file in lists/:", e); bad += 1
        for k, ls in lanes.items():
            frozen = set(ls)
            for l in open(os.path.join(HERE, "lists", "lane%s.txt" % k)):
                if l.rstrip("\n") not in frozen:
                    print("line not byte-identical to a frozen line in lane%s.txt: %s" % (k, l[:80])); bad += 1
        print("smoke lists check:", "FAILED" if bad else "OK (%d lanes)" % len(lanes))
        sys.exit(1 if bad else 0)
    src = a[0] if a else os.path.join(HERE, "..", "F", "lanes")
    dst = a[1] if len(a) > 1 else os.path.join(HERE, "lists")
    lanes = lanes_of(src)
    files = render(lanes, select(lanes))
    os.makedirs(dst, exist_ok=True)
    for name, text in files.items():
        with open(os.path.join(dst, name), "w") as f:
            f.write(text)
    print(files["SMOKE-CELLS.txt"], end="")
