#!/usr/bin/env python3
"""FINAL lane files (PART 1 of the freeze, 28 Nov 2026). Reads the pre-final lane lists (scratchpad hm/outPF2/lane*.txt, laneSUP excluded) and writes
the frozen lane files into <out>/ (default FINAL-FROZEN/lanes): the Appendix A/B boxes (FINAL-MATRIX-PLAN-20261128.md), the ruled additions D4 (Redis D shape),
D7 (the two adaptive sanity pairs), D5 (positive controls; REFREEZE 29 Nov 2026: the close-after control at HM_ITERS=120), D6 (laneKAH stays, run last), the D9 K sizes of the 27 Nov re-run (k-term x4 at 400 iterations).
It ASSERTS that every value it replaces is the one the plan says it replaces (Appendix B pre-final column, k-term 125) and that no cell name occurs twice.
usage: final_lanes.py <out dir>        (re-running it into an empty directory must reproduce the frozen files byte for byte)"""
import sys, os, re, glob, hashlib, collections
S = os.environ.get("HM_S", "/laptop-path-removed/scratchpad/hm")
SRC = S + "/outPF2"
out = sys.argv[1]
os.makedirs(out, exist_ok=True)

# Appendix B of FINAL-MATRIX-PLAN-20261128.md: run -> (no-race pre-final, no-race FINAL, race pre-final, race FINAL), seconds
APPB = {
    "mc-text-std": (100, 840, 170, 720), "mc-text-unstarted": (100, 180, 154, 154), "pg-native-unstarted-pb": (1200, 1200, 272, 2220),
    "redis-redis-bare-g1": (161, 1320, 257, 1800), "redis-redis-bare-g3": (159, 780, 350, 840), "redis-redis-std-g1": (203, 840, 215, 1380),
    "redis-redis-std-g3": (202, 480, 263, 600), "redis-redis-unstarted-g1": (127, 1200, 233, 1560), "redis-redis-unstarted-g3": (279, 1740, 750, 1500),
    "redis-valkey-bare-g1": (114, 540, 250, 1140), "redis-valkey-bare-g3": (490, 2520, 1200, 2220), "redis-valkey-std-g1": (185, 540, 312, 1320),
    "redis-valkey-std-g3": (644, 1440, 1200, 1200), "redis-valkey-unstarted-g1": (125, 960, 244, 1200), "redis-valkey-unstarted-g3": (284, 1440, 704, 1260)}
LANES = ["A", "B", "C", "D", "DS", "K1", "K1R", "K2", "KA", "KAH", "KAR", "KSTM", "MC5M", "STM"]   # laneSUP is NOT frozen: its three cells are already in laneA/laneB
lanes = collections.OrderedDict()
srchash = {}
for ln in LANES:
    p = f"{SRC}/lane{ln}.txt"
    srchash[ln] = hashlib.sha256(open(p, "rb").read()).hexdigest()
    lanes[ln] = [l.rstrip("\n") for l in open(p) if l.strip()]
def secs(l): return int(re.search(r'HM_SECS=(\d+)', l).group(1))
def setsecs(l, v): return re.sub(r'HM_SECS=\d+', f"HM_SECS={v}", l, count=1)
def find(name):
    for ln, ls in lanes.items():
        for i, l in enumerate(ls):
            if l.split()[0] == name: return ln, i
    raise SystemExit("cell not found: " + name)
changed = []
# 1. Appendix B boxes (15 runs, both builds)
for run, (n0, n1, r0, r1) in APPB.items():
    for build, old, new in (("norace", n0, n1), ("race", r0, r1)):
        name = f"{run}-{build}"; ln, i = find(name)
        assert secs(lanes[ln][i]) == old, f"{name}: lane file has HM_SECS={secs(lanes[ln][i])}, Appendix B says {old}"
        if new != old:
            lanes[ln][i] = setsecs(lanes[ln][i], new); changed.append((name, old, new))
# 2. D9: the K sizes of the 27 Nov re-run (laneRERUN.txt): k-term x4 at HM_ITERS=400; the three stream cells stay at 125 (their trigger fix is the patch in hmx/k_test.go)
for name in ("k-term-native-bare", "k-term-native-epoll", "k-term-sql-bare", "k-term-sqlreg-bare"):
    ln, i = find(name)
    assert "HM_ITERS=125" in lanes[ln][i], name
    lanes[ln][i] = lanes[ln][i].replace("HM_ITERS=125", "HM_ITERS=400"); changed.append((name, "ITERS 125", "ITERS 400"))
# 3. D7 sanity pairs: started adaptive server, same assertions
def tmpl(name, new, mode_from, mode_to, secs_by_build):
    ln, i = find(name)
    l = lanes[ln][i]
    assert f"HM_MODE={mode_from}" in l
    l = l.replace(f"HM_MODE={mode_from}", f"HM_MODE={mode_to}", 1)
    l = re.sub(r'^\S+', new, l, count=1)
    return ln, setsecs(l, secs_by_build)
std_g1 = {b: secs(lanes["A"][find(f"redis-redis-std-g1-{b}")[1]]) for b in ("norace", "race")}      # the FINAL std-g1 boxes (840 / 1380): D7 'at the std-g1 boxes'
adaptive = []
for b in ("norace", "race"):
    ln, l = tmpl(f"redis-redis-std-g1-{b}", f"redis-redis-adaptive-g1-{b}", "std", "adaptive", std_g1[b])   # kinds single:4,tx:2,watch:2: the watch kind has its cell
    lanes[ln].append(l); adaptive.append(l)
for b in ("norace", "race"):
    ln, l = tmpl(f"pg-native-std-pa-{b}", f"pg-native-adaptive-pa-{b}", "std", "adaptive", 600)
    lanes[ln].append(l); adaptive.append(l)
# 4. D4 Redis D shape: pipe-retry, pipe-release (group g3) x bare, unstarted, std x 300 us and 5 ms x no-race and race = 12 runs, at the PRE-FINAL g3 boxes (sum 67 min)
dr = []
for us in (300, 5000):
    for mode in ("bare", "unstarted", "std"):
        for b in ("norace", "race"):
            src = f"redis-redis-{mode}-g3-{b}"; ln, i = find(src)
            l = lanes[ln][i]
            pre = APPB[f"redis-redis-{mode}-g3"]; old = pre[0] if b == "norace" else pre[2]
            l = setsecs(l, old)        # the pre-final box, not the lengthened one
            parts = l.split(" ", 1)
            dr.append(f"d{us}-{parts[0]} {parts[1]} HM_DELAY_US={us} HM_DELAY_EVERY=10")
lanes["DR"] = dr
# 5. D5 positive controls (run in the LAST phase, on the FINAL harness source built against the control trees)
ctlka = []
for mode_api in ("native-bare", "native-unstarted", "native-epoll", "sql-bare", "sqlreg-bare"):
    ln, i = find(f"kimm-after-pg-{mode_api}")
    l = lanes[ln][i]
    assert "HM_ITERS=40 " in l, "kimm-after-pg-" + mode_api      # REFREEZE 29 Nov 2026: the control runs are three times as long (40 -> 120 iterations = 2,560 -> 7,680 calls per run); the BOUND (1 percent) is unchanged
    ctlka.append("ctl-ca-" + l.replace("HM_ITERS=40 ", "HM_ITERS=120 ", 1))
lanes["CTLKA"] = ctlka
ctld = []
for mode in ("unstarted", "std"):
    for us in (300, 5000):
        ln, i = find(f"d{us}-mc-text-{mode}-norace")
        ctld.append("ctl-" + lanes[ln][i])
lanes["CTLD"] = ctld
# 6. checks
names = [l.split()[0] for ls in lanes.values() for l in ls]
dups = [n for n, c in collections.Counter(names).items() if c > 1]
assert not dups, f"duplicate cell names: {dups}"
for ln, ls in lanes.items():
    open(f"{out}/lane{ln}.txt", "w").write("\n".join(ls) + "\n")
open(f"{out}/FINAL-FROZEN-LIST.txt", "w").write("".join(sorted(l + "\n" for ls in lanes.values() for l in ls)))
print("lane files written to", out)
for ln, ls in lanes.items(): print(f"  lane{ln}: {len(ls)} runs")
print("total runs", len(names), "(controls and laneKAH included)")
print("changed", len(changed), "values:")
for c in changed: print("  ", c)
print("source hashes (pre-final lane lists):")
for ln, h in srchash.items(): print("  ", ln, h)
