#!/usr/bin/env python3
"""Synthetic test v3, of itm98ka-read-v3.py: fake run directories held IN MEMORY (nothing is written
to disk), each with one deliberate defect, and the verdict and exit status the reader must give.
The last cases feed the reader lines copied verbatim from the Docker validity run (v2.raw).

usage: python3 -I itm98ka-synth-test-v3.py <dir of the reader> <docker v2.raw>
"""
import importlib.util
import io
import os
import sys
import types
from contextlib import redirect_stdout

sys.dont_write_bytecode = True
HERE, RAW = sys.argv[1], sys.argv[2]
spec = importlib.util.spec_from_file_location("rd", os.path.join(HERE, "itm98ka-read-v3.py"))
rd = importlib.util.module_from_spec(spec)
spec.loader.exec_module(rd)

# the reader's file system, in memory: {directory: {file name: text}}
FS = {}
rd.os = types.SimpleNamespace(
    path=types.SimpleNamespace(isdir=lambda d: d in FS, join=os.path.join, basename=os.path.basename),
    walk=lambda d: [(d, [], sorted(FS[d]))],
)
rd.open = lambda p, errors=None: io.StringIO(FS[os.path.dirname(p)][os.path.basename(p)])
OSHA = "ab" * 32
PLAN = "itm98valka"


def cl(d):
    return ",".join("%s:%d" % kv for kv in sorted(d.items())) if d else "none"


def make_log(arch, case, block, plan=PLAN, variant="real", sha=None, overlay=OSHA, exit_code=None,
             boxed=0, crossing=None, landed=True, skip=False, panic=False, faults=None, pre=None, obs=True, no_summary=False, move=0):
    """faults: {(set, mode, srv, k): {class: n}} failures in a switch window."""
    faults, pre = faults or {}, pre or {}
    role = "change" if case.startswith("CHG") else "main"
    sha = sha or (rd.CHG_SHA if role == "change" else rd.MAIN_SHA)
    sper, rounds, usper, urounds = rd.PLANS[plan]
    out = []
    h = lambda k, v: out.append("stress-header: %s=%s" % (k, v))
    for k, v in (("case", case), ("arch", arch), ("shard", block), ("celeris_sha", sha), ("expected_sha", sha), ("race", "false"), ("count", "1"),
                 ("run", "^%s$" % rd.TESTNAME), ("overlay_files", "1"), ("overlay_file_1", "%s sha256=%s" % (rd.OVERLAY_PATH, overlay)),
                 ("env", "CELERIS_SWLOSS_PLAN=" + plan), ("mode", "timing")):
        h(k, v)
    out.append("stress-header-end")
    if skip:
        out.append("--- SKIP: %s (0.00s)" % rd.TESTNAME)
        out.append("stress-obs: seq=1")
        out.append("stress-trailer: exit=0 elapsed_s=1")
        return "\n".join(out) + "\n"
    out.append("=== RUN   " + rd.TESTNAME)
    conns = " ".join("conns_%s=%d" % kv for kv in rd.CONNS.items())
    out.append("ka98 ENV plan=%s variant=%s role=%s case=%s arm_sha=%s blk=%s has_resume_api=%d load_down_revert=%d servers_per_mode=%d rounds=%d "
               "up_servers_per_mode=%d up_rounds=%d %s" % (plan, variant, role, case, sha, block, role == "change", role == "change", sper, rounds, usper, urounds, conns))
    sets = []
    for mode in ("sync", "async"):
        for i in range(sper):
            sets.append(("cycle" if role == "change" else "none", mode, i, rounds))
        if role == "main":
            for i in range(usper):
                sets.append(("up", mode, i, urounds))
    forced_planned = forced_landed = nfail = 0
    for set_, mode, i, nr in sets:
        okn = failn = 0
        for k in range(nr):
            forced = set_ == "cycle" or (set_ == "up" and k == 0)
            d = "up" if k % 2 == 0 else "down"
            if set_ == "up" and k > 0:
                d = "post"
            lnd = 1 if (forced and (landed is True)) else 0
            if forced:
                forced_planned += 1
                forced_landed += lnd
            fc = faults.get((set_, mode, i, k), {})
            n = sum(fc.values())
            failn += n
            okn += 1000
            total = sum(rd.CONNS.values()) - (0 if mode == "async" else rd.CONNS["inh"])
            cross = total if crossing is None else crossing
            out.append("ka98 SW set=%s mode=%s srv=%d k=%d dir=%s forced=%d landed=%d rejected=%d switch_us=100 conns_old=60 conns_new=0 conns_old_hold=60 "
                       "conns_new_hold=%d reqs_ok=1000 reqs_failed=%d inflight=30 crossing_conns=%d armed_split=8 armed_slow=4 armed_pipe=4 armed_inh=%d fail_classes=%s"
                       % (set_, mode, i, k, d, forced, lnd, (forced and not lnd), move, n, cross if forced else 0, 4 if mode == "async" else 0, cl(fc)))
        pf = pre.get((set_, mode, i), {})
        nfail += failn + sum(pf.values())
        for c, n in list(pf.items()) + [(c, n) for (s2, m2, i2, _), fc in faults.items() if (s2, m2, i2) == (set_, mode, i) for c, n in fc.items()]:
            out.append("ka98 FAIL set=%s mode=%s srv=%d k=0 dir=up conn=%s what=%s detail=\"x\"" % (set_, mode, i, c.split("/")[0], c.split("/")[1]))
        out.append("ka98 SRV set=%s mode=%s srv=%d rounds=%d conns=64 reqs_pre=10 reqs_ok=%d reqs_failed=%d pre_fail_classes=%s fail_classes=none" %
                   (set_, mode, i, nr, okn, failn + sum(pf.values()), cl(pf)))
    if panic:
        out.append("panic: boom")
    if not no_summary and not panic:
        out.append("ka98 SUMMARY role=%s servers_planned=%d servers_done=%d forced_planned=%d forced_landed=%d reqs_ok=1 reqs_failed=%d boxed=%d elapsed_s=1 fail_classes=none" %
                   (role, len(sets), len(sets), forced_planned, forced_landed, nfail, boxed))
    ex = exit_code
    if ex is None:
        ex = 2 if panic else (1 if nfail or forced_landed != forced_planned or boxed else 0)
    if ex:
        out.append("--- FAIL: %s (1.0s)" % rd.TESTNAME)
    if obs:
        out.append("stress-obs: seq=1 wall_ns=1")
    out.append("stress-trailer: exit=%d elapsed_s=1" % ex)
    return "\n".join(out) + "\n"


def make_run(name, blocks=4, arches=("x86", "arm64"), cases=("MAIN", "CHG"), per=None, plan=PLAN):
    """per(arch, case, block) -> kwargs for make_log"""
    d = "/mem/" + name
    FS[d] = {}
    for a in arches:
        for c in cases:
            for b in range(1, blocks + 1):
                kw = dict(per(a, c, b)) if per else {}
                kw.setdefault("plan", plan)
                FS[d]["%s__%s__%d.log" % (c, a, b)] = make_log(a, c, b, **kw)
    return d


def read(d, extra=()):
    buf = io.StringIO()
    with redirect_stdout(buf):
        rc = rd.run(["--overlay-sha", OSHA, *extra, d])
    return rc, buf.getvalue()


failures = []


def expect(name, d, rc, must=(), mustnot=()):
    got, out = read(d)
    ok = got == rc and all(m in out for m in must) and not any(m in out for m in mustnot)
    print("%-58s rc=%d want=%d %s" % (name, got, rc, "ok" if ok else "FAILED"))
    if not ok:
        failures.append(name)
        print(out)


def one_fault(set_, mode="sync", srv=0, k=0, c="split/reset", n=1):
    return {(set_, mode, srv, k): {c: n}}


expect("clean run, both hosts", make_run("clean"), 0, ["RATE VERDICT: PASS", "switches 400 (<= 0.75% per switch)"])
expect("change: one reset in one down switch", make_run("f1", per=lambda a, c, b: {"faults": one_fault("cycle", k=1)} if (a, c, b) == ("x86", "CHG", 2) else {}),
       1, ["direction down [control: main with no switch]: FAIL", "RATE VERDICT: FAIL"], ["direction up [control: main with no switch]: FAIL"])
expect("same class on main without a switch, same rate", make_run("shared", per=lambda a, c, b: {"faults": one_fault("cycle", k=1)} if (a, c, b) == ("x86", "CHG", 2)
                                                           else {"faults": one_fault("none", k=1)} if (a, c, b) == ("x86", "MAIN", 2) else {}),
       0, ["SHARED WITH MAIN", "RATE VERDICT: PASS"])
many = {("cycle", "sync", s, k): {"split/reset": 1} for s in range(10) for k in (1, 3, 5)}
expect("main has it once, change in 30 rounds of one block", make_run("excess", per=lambda a, c, b: {"faults": many} if (a, c, b) == ("x86", "CHG", 2)
                                                              else {"faults": one_fault("none", k=1)} if (a, c, b) == ("x86", "MAIN", 2) else {}),
       1, ["direction down [control: main with no switch]: FAIL"])
expect("a different class than main's", make_run("cls", per=lambda a, c, b: {"faults": one_fault("cycle", k=0, c="idle/eof")} if (a, c, b) == ("arm64", "CHG", 1)
                                               else {"faults": one_fault("none", k=0, c="busy/eof")} if (a, c, b) == ("arm64", "MAIN", 1) else {}),
       1, ["HOST arm64 (msr1) direction up [control: main with no switch]: FAIL"])
expect("skip-only window in every log", make_run("skip", per=lambda a, c, b: {"skip": True}), 2, ["a skip is not a pass"], ["RATE VERDICT: PASS"])
expect("pair-variant logs are not evidence", make_run("pair", per=lambda a, c, b: {"variant": "pair"}), 2, ["ENV variant='pair'"], ["RATE VERDICT: PASS"])
expect("no forced switch landed on the change arm", make_run("noland", per=lambda a, c, b: {"landed": False} if c == "CHG" else {}), 2,
       ["NOT LANDED change", "forced switches landed"], ["RATE VERDICT: PASS"])
expect("too few connections crossing", make_run("cross", per=lambda a, c, b: {"crossing": 10} if c == "CHG" else {}), 2, ["connections crossing"], ["RATE VERDICT: PASS"])
expect("one boxed window drops its block, rest suffices", make_run("box1", per=lambda a, c, b: {"boxed": 1} if (a, c, b) == ("x86", "CHG", 3) else {}), 0,
       ["block dropped", "RATE VERDICT: PASS", "switches 300"])
expect("two boxed blocks on one host: too few switches", make_run("box2", per=lambda a, c, b: {"boxed": 1} if (a, c) == ("x86", "CHG") and b > 2 else {}), 2,
       ["NOT JUDGEABLE: 200 landed"], ["RATE VERDICT: PASS"])
expect("a failure in a window that is not read still fails", make_run("voidfail", per=lambda a, c, b: {"boxed": 1, "faults": one_fault("cycle", k=0, c="idle/short")}
                                                              if (a, c, b) == ("x86", "CHG", 4) else {}), 1, ["direction up [control: main with no switch]: FAIL", "block dropped"])
expect("A/A read gives no verdict", make_run("aa", cases=("MAIN", "MAIN2")), 2, ["NO VERDICT"], ["RATE VERDICT: PASS"])
expect("change arm panics", make_run("panic", per=lambda a, c, b: {"panic": True} if (a, c, b) == ("x86", "CHG", 1) else {}), 1, ["CRASH change x86", "crash or hang"])
expect("wrong overlay file", make_run("ovl", per=lambda a, c, b: {"overlay": "cd" * 32}), 2, ["is not the declared file"], ["RATE VERDICT: PASS"])
expect("one host only", make_run("onehost", arches=("x86",)), 2, ["HOST arm64 (msr1) direction up [control: main with no switch]: NOT JUDGEABLE"], ["RATE VERDICT: PASS"])
expect("change arm at another commit", make_run("sha", per=lambda a, c, b: {"sha": "1" * 40} if c == "CHG" else {}), 2, ["not the change pin"], ["RATE VERDICT: PASS"])
expect("cut short, no summary", make_run("cut", per=lambda a, c, b: {"no_summary": True} if (a, c) == ("x86", "CHG") else {}), 2, ["SUMMARY lines"], ["RATE VERDICT: PASS"])
expect("failures before the first switch are shown, not in a direction", make_run("pre", per=lambda a, c, b: {"pre": {("cycle", "sync", 0): {"busy/dial": 2}}}
                                                                             if (a, c, b) == ("x86", "CHG", 1) else {}), 0, ["BEFORE the first switch", "busy/dial"])
expect("smoke stands", make_run("smoke", blocks=2, plan="itm98valkasmoke"), 2, ["SMOKE: STANDS"], ["RATE VERDICT: PASS"])
expect("smoke with a change failure fails", make_run("smokef", blocks=2, plan="itm98valkasmoke",
                                                     per=lambda a, c, b: {"faults": one_fault("cycle", k=0, c="pipe/eof")} if (a, c, b) == ("x86", "CHG", 1) else {}),
       1, ["SMOKE: DOES NOT STAND"])
expect("an up failure prints main's up-only count beside it", make_run("uponly", per=lambda a, c, b: {"faults": one_fault("cycle", k=0, c="busy/reset")}
                                                                   if (a, c, b) == ("x86", "CHG", 1) else {"faults": one_fault("up", k=0, c="busy/reset")}
                                                                   if (a, c, b) == ("x86", "MAIN", 1) else {}),
       1, ["[main up-only 1/120, not part of the rule]"])

expect("a main failure in a dropped window does not excuse the change", make_run("dropctl",
       per=lambda a, c, b: {"faults": one_fault("cycle", k=1)} if (a, c, b) == ("x86", "CHG", 2)
       else {"boxed": 1, "faults": one_fault("none", k=1, n=30)} if (a, c, b) == ("x86", "MAIN", 4) else {}),
       1, ["direction down [control: main with no switch]: FAIL", "block dropped"], ["SHARED WITH MAIN"])
expect("smoke with a change failure before the first switch does not stand", make_run("smokepre", blocks=2, plan="itm98valkasmoke",
       per=lambda a, c, b: {"pre": {("cycle", "sync", 0): {"busy/dial": 1}}} if (a, c, b) == ("x86", "CHG", 1) else {}),
       2, ["SMOKE: DOES NOT STAND"], ["SMOKE: STANDS"])


# --- real lines: copied verbatim from the Docker validity run, wrapped in a shard header
def real_section(letter):
    lines, on = [], False
    with open(RAW) as fh:
        for ln in fh.read().splitlines():
            if ln.startswith("### SECTION "):
                on = ln.startswith("### SECTION %s:" % letter)
            elif on and ln.startswith("ka98 "):
                lines.append(ln)
    return lines


def real_log(letter, case, sha, ex):
    head = ["stress-header: case=" + case, "stress-header: arch=arm64", "stress-header: shard=1", "stress-header: celeris_sha=" + sha,
            "stress-header: expected_sha=" + sha, "stress-header: race=false", "stress-header: count=1", "stress-header: run=^%s$" % rd.TESTNAME,
            "stress-header: overlay_files=1", "stress-header: overlay_file_1=%s sha256=%s" % (rd.OVERLAY_PATH, OSHA),
            "stress-header: env=CELERIS_SWLOSS_PLAN=itm98valkasmoke", "stress-header: mode=timing", "stress-header-end"]
    tail = (["--- FAIL: %s (7.50s)" % rd.TESTNAME] if ex else []) + ["stress-obs: seq=1", "stress-trailer: exit=%d elapsed_s=7" % ex]
    return "\n".join(head + real_section(letter) + tail) + "\n"


for letter, n in (("A", 10), ("B", 14), ("D", 10)):
    got = [ln for ln in real_section(letter) if ln.split()[1] in ("ENV", "SW", "SRV", "FAIL", "SUMMARY")]
    print("real lines of section %s: %d (%d SW, %d SRV, %d FAIL)" % (letter, len(got), sum(l.startswith("ka98 SW ") for l in got),
                                                                   sum(l.startswith("ka98 SRV ") for l in got), sum(l.startswith("ka98 FAIL ") for l in got)))
    if len(got) < n:
        failures.append("real section %s too short" % letter)
FS["/mem/real"] = {"CHG__arm64__1.log": real_log("D", "CHG", rd.CHG_SHA, 1), "MAIN__arm64__1.log": real_log("B", "MAIN", rd.MAIN_SHA, 0)}
expect("real lines, pair variant, mutant failures in the table", "/mem/real", 1,
       # the class counts below were counted from v2.raw's section D SW lines with a separate awk, not from the reader
       ["ENV variant='pair'", "ENV plan='itm98valkapair'", "arm64 busy/eof: change up 4/4 down 4/4", "arm64 idle/eof: change up 4/4 down 2/4",
        "arm64 pipe/eof: change up 0/4 down 4/4", "arm64 split/eof: change up 3/4 down 3/4", "arm64 split/write: change up 0/4 down 1/4",
        "HOST arm64 (msr1) direction up [control: main with no switch]: FAIL", "HOST arm64 (msr1) direction down [control: main with no switch]: FAIL", "NOT READ"], ["unreadable"])
FS["/mem/realclean"] = {"CHG__arm64__1.log": real_log("A", "CHG", rd.CHG_SHA, 0), "MAIN__arm64__1.log": real_log("B", "MAIN", rd.MAIN_SHA, 0)}
expect("real clean lines, pair variant, no evidence", "/mem/realclean", 2, ["NOT READ", "ENV variant='pair'", "SMOKE: DOES NOT STAND"], ["unreadable", "FAIL:"])
# v2's added prints
expect("A/A band of zeros is printed for both arms", make_run("band"), 0, ["x86 main none: run1/block1 0/200 run1/block2 0/200", "x86 change cycle: run1/block1 0/200"])
expect("A/A band shows the block that failed", make_run("band2", per=lambda a, c, b: {"faults": one_fault("cycle", k=1)} if (a, c, b) == ("x86", "CHG", 2) else {}), 1,
       ["x86 change cycle split/reset: run1/block1 0/200 run1/block2 1/200"])
expect("movement during the hold", make_run("move", per=lambda a, c, b: {"move": 7}), 0,
       ["x86 change set=cycle up: switches 400, joined 2800, left 0", "x86 main set=up up: switches 120, joined 840, left 0"])
expect("build against resume in the up direction", make_run("bvr", per=lambda a, c, b: {"faults": {("cycle", "sync", 0, 0): {"busy/eof": 1}, ("cycle", "sync", 0, 2): {"busy/eof": 1},
                                                                                              ("cycle", "sync", 1, 2): {"busy/eof": 1}}} if (a, c, b) == ("x86", "CHG", 1) else {}),
       1, ["x86 up: build 1/80, resume 2/320"])
FS["/mem/bad"] = {"CHG__x86__1.log": make_log("x86", "CHG", 1).replace("fail_classes=none", "fail_classes=split/reset", 1)}
expect("an unreadable class list exits 2, never 1", "/mem/bad", 2, ["could not parse"], ["RATE VERDICT: FAIL"])
# the production constants the fakes rely on
for name, ok in (("plans", rd.PLANS == {"itm98valka": (10, 10, 15, 2), "itm98valkasmoke": (1, 4, 1, 2)}), ("min switches", rd.MIN_SWITCHES == 300),
                 ("overlay sha baked in", len(rd.OVERLAY_SHA) == 64 and set(rd.OVERLAY_SHA) <= set("0123456789abcdef"))):
    print("%-58s %s" % ("constant: " + name, "ok" if ok else "FAILED"))
    if not ok:
        failures.append(name)
# unit check of the exact one-sided Fisher p
p = rd.fisher_higher(5, 10, 0, 10)
print("fisher_higher(5/10, 0/10) = %.6f" % p)
if abs(p - 0.016253) > 1e-6:
    failures.append("fisher")
print("SYNTH: %s" % ("ALL PASS" if not failures else "FAILED: %s" % failures))
sys.exit(1 if failures else 0)
