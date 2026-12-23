#!/usr/bin/env python3
"""Reader of lane ITM98KA (celeris item 98, keep-alive connections across engine switches).

usage: python3 -I itm98ka-read-v3.py [--chg SHA40] [--overlay-sha HEX64] RUNDIR [RUNDIR ...]

v3 (ADDENDUM1, two verdict rules, written before any cluster data was opened): (1) the control counts of
main with no switch come from KEPT blocks only, so a failure of main in a dropped window cannot excuse the
change; the change failures still count from every log. (2) SMOKE: STANDS also requires no change failure,
before the first switch included.

v2 (ADDENDUM0, printing only; no verdict rule differs from v1): the A/A band by block, the
connections that moved during the hold, the up direction split into build and resume, the control
named on each decision line, and an unreadable line exits 2, never 1.

Each RUNDIR holds the logs of one downloaded run (files <ARM>__<arch>__<block>.log, found
recursively). The rules are DECLARATION-ITM98KA-20261223.md; this file implements them.
Exit status: 0 RATE VERDICT PASS, 1 FAIL, 2 NOT JUDGEABLE, no verdict or usage error.
Failures are read from every log that carries them, whether or not the window is read:
a void never hides a failure.
"""
import os
import re
import sys
from math import comb

MAIN_SHA = "e3bf955e8b57fc9d03d0bae4d6497cab9106e33e"
CHG_SHA = "8c37ef3a0880911fc8c01782538472c21d2f090b"
OVERLAY_PATH = "internal/adaptive/l_keepalive_switch_linux_test.go"
OVERLAY_SHA = "23e29a59314afcf5733cf7a214facf70d06561d40eb84d42cfcf9c8ff88740e7"
TESTNAME = "TestKeepAliveAcrossSwitch98"
CONNS = {"busy": 16, "think": 12, "idle": 16, "split": 8, "slow": 4, "pipe": 4, "inh": 4}
# plan -> (servers per mode, rounds, up servers per mode, up rounds)
PLANS = {"itm98valka": (10, 10, 15, 2), "itm98valkasmoke": (1, 4, 1, 2)}
ARCHES = ("x86", "arm64")
HOST = {"x86": "msa2-server", "arm64": "msr1"}
MIN_SWITCHES = 300  # landed forced switches per host and direction, in read windows
LANDED_MIN = 0.95
CROSS_MIN = 0.80
SHORT_MAX = 0.05
DIRS = ("up", "down")


class Bad(Exception):
    pass


def kv(line):
    return dict(re.findall(r"([A-Za-z0-9_]+)=(\S*)", line))


def classes(s):
    """'split/reset:2,busy/eof:1' -> {'split/reset': 2, 'busy/eof': 1}"""
    out = {}
    if s in (None, "", "none"):
        return out
    for part in s.split(","):
        k, _, n = part.rpartition(":")
        if not k or not n.isdigit():
            raise Bad("unreadable class list %r" % s)
        out[k] = out.get(k, 0) + int(n)
    return out


class Window:
    def __init__(self, path, text):
        self.path = path
        self.name = os.path.basename(path)
        self.hdr, self.env, self.summ = {}, None, []
        self.sw, self.srv, self.fails = [], [], []
        self.why = []  # reasons the window is not read
        self.crash = []
        self.trailer = None
        self.obs = False
        self.refused = None
        self.skip = False
        self.fail_tests = []
        for ln in text.splitlines():
            if ln.startswith("stress-header: "):
                k, _, v = ln[len("stress-header: "):].partition("=")
                self.hdr[k] = v
            elif ln.startswith("stress-trailer: "):
                self.trailer = kv(ln)
            elif ln.startswith("stress-obs:"):
                self.obs = True
            elif ln.startswith("stress-refused:"):
                self.refused = ln
            elif ln.startswith("ka98 ENV "):
                if self.env is not None:
                    self.why.append("two ENV lines")
                self.env = kv(ln)
            elif ln.startswith("ka98 SW "):
                self.sw.append(kv(ln))
            elif ln.startswith("ka98 SRV "):
                self.srv.append(kv(ln))
            elif ln.startswith("ka98 FAIL "):
                self.fails.append(ln)
            elif ln.startswith("ka98 SUMMARY "):
                self.summ.append(kv(ln))
            elif ln.startswith("panic: ") or "test timed out after" in ln or ln.startswith("fatal error: "):
                self.crash.append(ln.strip())
            elif ln.lstrip().startswith("--- FAIL: "):
                self.fail_tests.append(ln.split()[2])
            elif ln.lstrip().startswith("--- SKIP: ") or "ka98: CELERIS_SWLOSS_PLAN" in ln:
                self.skip = True
        self.arch = self.hdr.get("arch")
        self.case = self.hdr.get("case", "")
        self.sha = self.hdr.get("celeris_sha", "")
        self.block = self.hdr.get("shard", "")
        self.plan = None
        m = re.search(r"CELERIS_SWLOSS_PLAN=(\S+)", self.hdr.get("env", ""))
        if m:
            self.plan = m.group(1)
        if self.case.startswith("CHG"):
            self.role = "change"
        elif self.case.startswith("MAIN"):
            self.role = "main"
        else:
            self.role = None

    def check(self, chg_sha, overlay_sha):
        w = self.why
        if self.role is None:
            w.append("case %r is not MAIN* or CHG*" % self.case)
        if self.arch not in ARCHES:
            w.append("arch %r" % self.arch)
        if self.refused:
            w.append(self.refused)
        if self.skip:
            w.append("skipped: a skip is not a pass")
        if self.crash:
            w.append("panic or timeout: " + self.crash[0][:120])
        if self.plan not in PLANS:
            w.append("plan %r is not a lane plan" % self.plan)
            return
        if self.hdr.get("mode") != "timing":
            w.append("mode %r" % self.hdr.get("mode"))
        for k, want in (("race", "false"), ("count", "1"), ("run", "^%s$" % TESTNAME), ("overlay_files", "1")):
            if self.hdr.get(k) != want:
                w.append("header %s=%r want %r" % (k, self.hdr.get(k), want))
        ov = self.hdr.get("overlay_file_1", "")
        if ov != "%s sha256=%s" % (OVERLAY_PATH, overlay_sha):
            w.append("overlay %r is not the declared file" % ov)
        if self.sha != self.hdr.get("expected_sha"):
            w.append("celeris_sha differs from expected_sha")
        if self.role == "main" and self.sha != MAIN_SHA:
            w.append("MAIN arm at %s, not the main pin" % self.sha[:12])
        if self.role == "change" and self.sha != chg_sha:
            w.append("CHG arm at %s, not the change pin" % self.sha[:12])
        if self.trailer is None:
            w.append("no trailer: cut short")
        elif self.trailer.get("exit") not in ("0", "1"):
            w.append("trailer exit %r" % self.trailer.get("exit"))
        if not self.obs:
            w.append("no stress-obs line")
        e = self.env
        if e is None:
            w.append("no ENV line")
            return
        sper, rounds, usper, urounds = PLANS[self.plan]
        want = {"plan": self.plan, "variant": "real", "role": self.role, "arm_sha": self.sha,
                "has_resume_api": "1" if self.role == "change" else "0",
                "load_down_revert": "1" if self.role == "change" else "0",
                "servers_per_mode": str(sper), "rounds": str(rounds),
                "up_servers_per_mode": str(usper), "up_rounds": str(urounds)}
        for k, n in CONNS.items():
            want["conns_" + k] = str(n)
        for k, v in want.items():
            if e.get(k) != v:
                w.append("ENV %s=%r want %r" % (k, e.get(k), v))
        if len(self.summ) != 1:
            w.append("%d SUMMARY lines" % len(self.summ))
            return
        s = self.summ[0]
        nsrv = 2 * sper if self.role == "change" else 2 * (sper + usper)
        nforced = 2 * sper * rounds if self.role == "change" else 2 * usper
        nsw = 2 * sper * rounds + (0 if self.role == "change" else 2 * usper * urounds)
        if s.get("servers_planned") != str(nsrv) or s.get("servers_done") != str(nsrv):
            w.append("servers planned %s done %s want %d" % (s.get("servers_planned"), s.get("servers_done"), nsrv))
        if s.get("boxed") != "0":
            w.append("boxed")
        if s.get("forced_planned") != str(nforced):
            w.append("forced_planned %s want %d" % (s.get("forced_planned"), nforced))
        landed = int(s.get("forced_landed", "0"))
        if landed < LANDED_MIN * nforced:
            w.append("only %d of %d forced switches landed" % (landed, nforced))
        if len(self.srv) != nsrv:
            w.append("%d SRV lines want %d" % (len(self.srv), nsrv))
        if len(self.sw) != nsw:
            w.append("%d SW lines want %d" % (len(self.sw), nsw))
        # exit 1 is this lane's own verdict on its failures, and nothing else
        if self.trailer and self.trailer.get("exit") == "1":
            if self.fail_tests != [TESTNAME]:
                w.append("exit 1 with failing tests %s" % self.fail_tests)
            elif int(s.get("reqs_failed", "0")) == 0 and landed == nforced:
                w.append("exit 1 with no counted failure and every switch landed")
        # crossing: connections open across each landed switch
        short, total = 0, 0
        for r in self.sw:
            if r.get("forced") == "1" and r.get("landed") == "1":
                total += 1
                conns = sum(CONNS.values()) - (0 if r.get("mode") == "async" else CONNS["inh"])
                if int(r.get("crossing_conns", "0")) < CROSS_MIN * conns:
                    short += 1
        if total and short > SHORT_MAX * total:
            w.append("%d of %d landed switches had under %d%% of the connections crossing" % (short, total, CROSS_MIN * 100))

    @property
    def read(self):
        return not self.why


def fisher_higher(k1, n1, k2, n2):
    """one-sided p that group 1's proportion is higher than group 2's."""
    if n1 == 0 or n2 == 0:
        return 1.0
    t, n = k1 + k2, n1 + n2
    den = comb(n, n1)
    return sum(comb(t, x) * comb(n - t, n1 - x) for x in range(k1, min(t, n1) + 1) if 0 <= n1 - x <= n - t) / den


def pct(x):
    return "%.3g%%" % (100 * x)


def extra_prints(windows, used, cyc_n):
    """Descriptive only: nothing here enters a verdict."""
    print("== A/A band: failing switch rounds by run and block (main no-switch control; change cycle set), all classes, then per class")
    for a in ARCHES:
        for role, set_, label in (("main", "none", "main none"), ("change", "cycle", "change cycle")):
            per, percl = {}, {}
            for w in windows:
                if w.arch != a or w.role != role:
                    continue
                key = (w.run, w.block)
                c = per.setdefault(key, [0, 0])
                for r in w.sw:
                    if r.get("set") != set_:
                        continue
                    fc = classes(r.get("fail_classes"))
                    c[0] += 1 if fc else 0
                    c[1] += 1
                    for cl in fc:
                        percl.setdefault(cl, {}).setdefault(key, 0)
                        percl[cl][key] += 1
            row = " ".join("run%d/block%s %d/%d" % (k[0] + 1, k[1], v[0], v[1]) for k, v in sorted(per.items()))
            print("%s %s: %s" % (a, label, row or "no window"))
            for cl in sorted(percl):
                print("%s %s %s: %s" % (a, label, cl, " ".join("run%d/block%s %d/%d" % (k[0] + 1, k[1], percl[cl].get(k, 0), v[1]) for k, v in sorted(per.items()))))
    print("== movement during the hold (kept blocks, landed forced switches): connections that joined the incoming engine / left the outgoing one")
    for a in ARCHES:
        for role, set_, d in (("change", "cycle", "up"), ("change", "cycle", "down"), ("main", "up", "up")):
            n = joined = left = 0
            for w in used:
                if w.arch != a or w.role != role:
                    continue
                for r in w.sw:
                    if r.get("set") == set_ and r.get("dir") == d and r.get("forced") == "1" and r.get("landed") == "1":
                        n += 1
                        joined += int(r.get("conns_new_hold", "0")) - int(r.get("conns_new", "0"))
                        left += int(r.get("conns_old", "0")) - int(r.get("conns_old_hold", "0"))
            print("%s %s set=%s %s: switches %d, joined %d, left %d" % (a, role, set_, d, n, joined, left))
    print("== change up direction: standby build (k=0) against resume (k>0), failing rounds / landed switches, every log")
    for a in ARCHES:
        got = {"build": [0, 0], "resume": [0, 0]}
        for w in windows:
            if w.arch != a or w.role != "change":
                continue
            for r in w.sw:
                if r.get("set") == "cycle" and r.get("dir") == "up" and r.get("forced") == "1" and r.get("landed") == "1":
                    g = got["build" if r.get("k") == "0" else "resume"]
                    g[0] += 1 if classes(r.get("fail_classes")) else 0
                    g[1] += 1
        print("%s up: build %d/%d, resume %d/%d" % (a, got["build"][0], got["build"][1], got["resume"][0], got["resume"][1]))


def main(argv):
    chg_sha, overlay_sha = CHG_SHA, OVERLAY_SHA
    dirs = []
    it = iter(argv)
    for a in it:
        if a == "--chg":
            chg_sha = next(it, "")
        elif a == "--overlay-sha":
            overlay_sha = next(it, "")
        else:
            dirs.append(a)
    if not dirs:
        print(__doc__)
        return 2
    if not re.fullmatch(r"[0-9a-f]{40}", chg_sha) or not re.fullmatch(r"[0-9a-f]{64}", overlay_sha):
        print("REFUSED: change sha and overlay sha256 must be full lowercase hex")
        return 2
    windows, ignored = [], []
    for run, d in enumerate(dirs):
        if not os.path.isdir(d):
            print("REFUSED: %s is not a directory" % d)
            return 2
        for root, _, files in os.walk(d):
            for f in sorted(files):
                if not f.endswith(".log"):
                    continue
                p = os.path.join(root, f)
                with open(p, errors="replace") as fh:
                    text = fh.read()
                if "stress-header: case=" not in text:
                    ignored.append(p)
                    continue
                w = Window(p, text)
                w.run = run
                try:
                    w.check(chg_sha, overlay_sha)
                except (Bad, ValueError) as ex:
                    w.why.append("unreadable: %s" % ex)
                windows.append(w)
    for p in ignored:
        print("ignored (no stress header): %s" % p)
    if not windows:
        print("RATE VERDICT: NOT JUDGEABLE (no window log found)")
        return 2
    plans = sorted({w.plan for w in windows if w.plan in PLANS})
    smoke = plans == ["itm98valkasmoke"]
    if len(plans) > 1:
        print("RATE VERDICT: NOT JUDGEABLE (two plans in one read: %s)" % plans)
        return 2
    roles = {w.role for w in windows}
    # --- blocks: a block is dropped, both arms, when either window is not read
    bad_blocks = {(w.run, w.arch, w.block) for w in windows if not w.read}
    pairs = {}
    for w in windows:
        pairs.setdefault((w.run, w.arch, w.block), set()).add(w.role)
    for key, have in pairs.items():
        if have != {"main", "change"} and roles >= {"main", "change"}:
            bad_blocks.add(key)
    used = [w for w in windows if (w.run, w.arch, w.block) not in bad_blocks]

    # --- failures, from EVERY window
    alarms = []
    for w in windows:
        if w.crash:
            alarms.append("CRASH %s %s %s: %s" % (w.role, w.arch, w.name, w.crash[0][:160]))
        for r in w.sw:
            if r.get("forced") == "1" and r.get("landed") != "1":
                alarms.append("NOT LANDED %s %s %s: set=%s mode=%s srv=%s k=%s dir=%s rejected=%s" %
                              (w.role, w.arch, w.name, r.get("set"), r.get("mode"), r.get("srv"), r.get("k"), r.get("dir"), r.get("rejected")))
    # per (arch, role): switch windows and the windows that carry each class
    cyc_n, cyc_k = {}, {}    # change, cycle set: (arch, dir) -> n rounds, (arch, dir, class) -> rounds with it
    ctl_n, ctl_k = {}, {}    # main, none set (both pseudo directions): arch -> n, (arch, class) -> k
    up_n, up_k = {}, {}      # main, up set, the forced round
    reqcount = {}            # (arch, role, set) -> [ok, failed]
    pre_fail = {}            # (arch, role, class) -> requests failed before the first switch
    kept = {id(w) for w in used}
    for w in windows:
        a = w.arch
        for r in w.srv:
            c = reqcount.setdefault((a, w.role, r.get("set")), [0, 0])
            c[0] += int(r.get("reqs_ok", "0"))
            c[1] += int(r.get("reqs_failed", "0"))
            for cl, n in classes(r.get("pre_fail_classes")).items():
                pre_fail[(a, w.role, cl)] = pre_fail.get((a, w.role, cl), 0) + n
        for r in w.sw:
            fc = classes(r.get("fail_classes"))
            forced, landed, d = r.get("forced") == "1", r.get("landed") == "1", r.get("dir")
            if w.role == "change" and r.get("set") == "cycle":
                if not (forced and landed):
                    d = d if d in DIRS else "up"
                    # a refused switch leaves the engine where it was: its round's failures still count
                if forced and landed:
                    cyc_n[(a, d)] = cyc_n.get((a, d), 0) + 1
                for cl in fc:
                    cyc_k[(a, d, cl)] = cyc_k.get((a, d, cl), 0) + 1
            elif w.role == "main" and r.get("set") == "none":
                if id(w) not in kept:
                    continue
                ctl_n[a] = ctl_n.get(a, 0) + 1
                for cl in fc:
                    ctl_k[(a, cl)] = ctl_k.get((a, cl), 0) + 1
            elif w.role == "main" and r.get("set") == "up" and forced and landed:
                up_n[a] = up_n.get(a, 0) + 1
                for cl in fc:
                    up_k[(a, cl)] = up_k.get((a, cl), 0) + 1

    # --- sample, from READ windows of kept blocks
    sample = {}
    for w in used:
        if w.role != "change":
            continue
        for r in w.sw:
            if r.get("set") == "cycle" and r.get("forced") == "1" and r.get("landed") == "1":
                s = sample.setdefault((w.arch, r["dir"]), dict(sw=0, cross=0, inflight=0, split=0, slow=0, pipe=0, inh=0, reqs=0))
                s["sw"] += 1
                s["cross"] += int(r.get("crossing_conns", "0"))
                s["inflight"] += int(r.get("inflight", "0"))
                s["reqs"] += int(r.get("reqs_ok", "0")) + int(r.get("reqs_failed", "0"))
                for k in ("split", "slow", "pipe", "inh"):
                    s[k] += int(r.get("armed_" + k, "0"))
    control_rounds = {}
    for w in used:
        if w.role == "main":
            for r in w.sw:
                if r.get("set") == "none":
                    control_rounds[w.arch] = control_rounds.get(w.arch, 0) + 1

    print("== ALARMS (from every log, read or not)")
    print("\n".join(alarms) if alarms else "none")
    print("== windows")
    for w in sorted(windows, key=lambda w: (w.run, str(w.arch), w.block, w.case)):
        state = "READ" if w.read else "NOT READ: " + "; ".join(w.why[:4])
        dropped = "" if (w.run, w.arch, w.block) not in bad_blocks else " [block dropped]"
        print("run%d %s block %s %s: %s%s" % (w.run + 1, w.arch, w.block, w.case, state, dropped))
    print("== requests per host, arm and set (every log): ok / failed")
    for key in sorted(reqcount, key=str):
        print("%s %s set=%s: %d / %d" % (key[0], key[1], key[2], reqcount[key][0], reqcount[key][1]))
    if pre_fail:
        print("== failures BEFORE the first switch of a server (not across a switch; not in a direction verdict)")
        for key in sorted(pre_fail, key=str):
            print("%s %s %s: %d" % (key[0], key[1], key[2], pre_fail[key]))
    print("== failing switch rounds by class: change (up, down) | main no-switch control | main up-only (descriptive)")
    allcl = sorted({k[2] for k in cyc_k} | {k[1] for k in ctl_k} | {k[1] for k in up_k})
    if not allcl:
        print("none")
    for a in ARCHES:
        for cl in allcl:
            row = "%s %s: change up %d/%d down %d/%d | main none %d/%d | main up %d/%d" % (
                a, cl, cyc_k.get((a, "up", cl), 0), cyc_n.get((a, "up"), 0), cyc_k.get((a, "down", cl), 0), cyc_n.get((a, "down"), 0),
                ctl_k.get((a, cl), 0), ctl_n.get(a, 0), up_k.get((a, cl), 0), up_n.get(a, 0))
            print(row)
    print("== first failure lines (at most 20)")
    n = 0
    for w in windows:
        for ln in w.fails:
            if n < 20:
                print("%s %s %s: %s" % (w.role, w.arch, w.name, ln[:220]))
            n += 1
    print("(%d failure lines in all)" % n)

    print("== sample (change arm, kept blocks) and what zero failures in it would exclude (rule of three, 95%)")
    for a in ARCHES:
        for d in DIRS:
            s = sample.get((a, d))
            if not s:
                print("%s (%s) %s: no landed switch read" % (a, HOST[a], d))
                continue
            print("%s (%s) %s: switches %d (<= %s per switch), connection crossings %d (<= %s), requests in flight at the switch %d, "
                  "armed split %d slow %d pipe %d inh %d, requests in the windows %d" %
                  (a, HOST[a], d, s["sw"], pct(3 / s["sw"]), s["cross"], pct(3 / s["cross"]) if s["cross"] else "na",
                   s["inflight"], s["split"], s["slow"], s["pipe"], s["inh"], s["reqs"]))
        print("%s main no-switch control rounds read: %d" % (a, control_rounds.get(a, 0)))

    extra_prints(windows, used, cyc_n)

    # --- verdicts
    if "change" not in roles:
        print("RATE VERDICT: NO VERDICT (no change arm: an A/A or main-only read)")
        return 2
    results = []
    for a in ARCHES:
        for d in DIRS:
            fails, shared = [], []
            for cl in allcl:
                kc = cyc_k.get((a, d, cl), 0)
                if not kc:
                    continue
                km, nm = ctl_k.get((a, cl), 0), ctl_n.get(a, 0)
                nc = max(cyc_n.get((a, d), 0), kc)
                p = fisher_higher(kc, nc, km, nm)
                line = "%s: change %d/%d, main none %d/%d, p=%.3g" % (cl, kc, nc, km, nm, p)
                if d == "up":
                    # descriptive only: main's own up switch, so a defect main already has in it is seen
                    line += " [main up-only %d/%d, not part of the rule]" % (up_k.get((a, cl), 0), up_n.get(a, 0))
                if km == 0 or p < 0.05:
                    fails.append(line)
                else:
                    shared.append(line)
            crashes = [w for w in windows if w.arch == a and w.role == "change" and w.crash]
            main_crashes = [w for w in windows if w.arch == a and w.role == "main" and w.crash]
            if crashes and not main_crashes:
                fails.append("crash or hang of the change arm (%d window(s)), none on main" % len(crashes))
            have = sample.get((a, d), {}).get("sw", 0)
            if fails:
                verdict = "FAIL: " + "; ".join(fails)
            elif not control_rounds.get(a):
                verdict = "NOT JUDGEABLE: no main control round read"
            elif have < MIN_SWITCHES and not smoke:
                verdict = "NOT JUDGEABLE: %d landed switches read, need %d" % (have, MIN_SWITCHES)
            else:
                verdict = "PASS (%d switches)" % have
            if shared:
                verdict += " | SHARED WITH MAIN, not attributed to the switch back, for the coordinator: " + "; ".join(shared)
            results.append(verdict.split(":")[0].split()[0])
            print("HOST %s (%s) direction %s [control: main with no switch]: %s" % (a, HOST[a], d, verdict))
    if smoke:
        stands = all(w.read for w in windows) and not alarms and {w.arch for w in windows} == set(ARCHES) and \
            "FAIL" not in results and all(v == 0 for (_, v) in reqcount.values()) and not pre_fail
        print("SMOKE: %s (a smoke never gives a verdict)" % ("STANDS" if stands else "DOES NOT STAND"))
        return 2 if "FAIL" not in results else 1
    if "FAIL" in results:
        print("RATE VERDICT: FAIL")
        return 1
    if results == ["PASS"] * 4:
        print("RATE VERDICT: PASS (no request failed on a connection open across a switch, both directions, both hosts, beyond what main has without a switch)")
        return 0
    print("RATE VERDICT: NOT JUDGEABLE")
    return 2


def run(argv):
    """main, but a line the reader cannot parse is NOT JUDGEABLE (2), never FAIL (1)."""
    try:
        return main(argv)
    except Exception as ex:  # noqa: BLE001 - any parse error must not look like a verdict
        print("ALARM: the reader could not parse the input: %s: %s" % (type(ex).__name__, ex))
        print("RATE VERDICT: NOT JUDGEABLE (unreadable input)")
        return 2


if __name__ == "__main__":
    sys.exit(run(sys.argv[1:]))
