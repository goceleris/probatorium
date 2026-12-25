#!/usr/bin/env python3
"""The job log and the job summary of a public repository are public. Check that nothing from the result files is in them.

  leakscan.py <work-dir>     reads <work>/console.txt and <work>/summary.txt against <work>/out

Prints counts only, never a figure or the line that held one. Exit 1 when a figure or the canary is found, a line is not
one of the runners' progress forms, there was nothing to look for, or the scanner does not find a planted figure.
"""
import glob
import json
import os
import re
import sys

ALLOWED = [
    r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ (START|STOP) +[A-Za-z0-9._-]+",
    r"[a-z0-9-]+: [0-9]+/6 result files(: FAIL)?",
    r"[a-z_-]+\.csv: (complete|missing: FAIL|[0-9]+ empty or zero cells: FAIL)",
    r"(webfw|gwfb) bench done rc=[0-9]+ \(results in files only\)",
    r"gwfb: (builds|build FAILED)",
    r"(harness image build|gwfb image build|rake config|clone) FAILED",
    r"celeris patch does not apply",
]


def forms(text):
    """The ways a tool could print one number. Short integers are left out: they collide with counts and clocks."""
    try:
        v = float(text)
    except ValueError:
        return set()
    if v <= 0:
        return set()
    out = {text, "%.2f" % v, "%d" % v}
    return {s for s in out if (("." in s and len(s.replace(".", "").lstrip("0")) >= 3) or len(s) >= 5)}


def numbers(node):
    if isinstance(node, dict):
        for v in node.values():
            yield from numbers(v)
    elif isinstance(node, list):
        for v in node:
            yield from numbers(v)
    elif isinstance(node, str):
        yield node


# lines of a tool's own summary, in the suites' log files: the CSVs keep only the last script's throughput
TOOL = re.compile(r"Requests/sec|Transfer/sec|Latency|req/s|throughput:")
NUMBER = re.compile(r"(?<![A-Za-z0-9_.])[0-9]+(?:\.[0-9]+)?")


def figures(out):
    found = set()
    for path in glob.glob(os.path.join(out, "**", "*.log"), recursive=True):
        with open(path, errors="replace") as fh:
            for line in fh:
                if TOOL.search(line):
                    for n in NUMBER.findall(line):
                        found |= forms(n)
    for path in glob.glob(os.path.join(out, "webfw", "results", "**", "*.json"), recursive=True):
        with open(path) as fh:
            try:
                doc = json.load(fh, parse_float=str, parse_int=str)
            except ValueError:
                continue
        for n in numbers(doc):
            found |= forms(n)
    for path in glob.glob(os.path.join(out, "gwfb", "results", "*.csv")):
        with open(path) as fh:
            for line in fh.read().splitlines()[1:]:
                for cell in line.split(",")[1:]:
                    found |= forms(cell)
    return found


def hits(wanted, text):
    return sum(1 for f in wanted if re.search(r"(?<![0-9.])" + re.escape(f) + r"(?![0-9]|\.[0-9])", text))


def main():
    work = sys.argv[1]
    public = ""
    for name in ("console.txt", "summary.txt"):
        with open(os.path.join(work, name)) as fh:
            public += fh.read()
    wanted = figures(os.path.join(work, "out"))
    with open(os.path.join(work, "out", "canary.txt")) as fh:
        canary = fh.read().strip()
    odd = 0
    for line in public.splitlines():
        if line in ("", "```", "### suites preview"):
            continue
        if not any(re.fullmatch(p, line) for p in ALLOWED):
            odd += 1
    control = bool(wanted) and hits(wanted, public + "\nplanted " + sorted(wanted)[0] + " end\n") > hits(wanted, public)
    found = hits(wanted, public)
    in_log = canary in public
    print("leakscan: figure forms taken from the result files: %d" % len(wanted))
    print("leakscan: found in the console or the summary: %d" % found)
    print("leakscan: canary in the console or the summary: %s" % ("YES" if in_log else "no"))
    print("leakscan: lines that are not a progress form: %d" % odd)
    print("leakscan: planted figure is detected: %s" % ("yes" if control else "NO"))
    ok = bool(wanted) and bool(canary) and control and not found and not in_log and not odd
    print("leakscan: %s" % ("PASS" if ok else "FAIL"))
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
