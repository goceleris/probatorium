#!/usr/bin/env python3
"""Counts, boxes and cell-hours of the frozen lane files (reads FINAL-FROZEN/lanes). Harsh lanes: the sum of HM_SECS (one run = one container; two run at a time).
K lanes carry HM_SECS=1 (iterations decide): their minutes are the MEASURED pre-final elapsed times (outPF2-results/load.log, outPF2-rerun/load.log), k-term at 400 iterations
as measured in the 27 Nov re-run (about 75 s); unmeasured cells (laneKAH: the HOLD realisation, same cells as laneKA with the hold) are counted at the KA time.
usage: final_sizes.py <lanes dir>"""
import sys, re, glob, os, collections
d = sys.argv[1]
K_MEAS = {  # seconds, pre-final elapsed (load.log END - START); k-term at 400 iterations (27 Nov re-run)
 "k-redis-unstarted": 1152, "k-redis-epoll": 1007, "k-redis-bare": 776, "k-pg-native-bare": 453, "k-pg-native-unstarted": 430, "k-pg-native-epoll": 427,
 "k-stm-pg-sqlreg-bare": 380, "k-stm-pg-sql-bare": 380, "k-pg-sqlreg-bare": 380, "k-pg-sql-bare": 379, "k-mc-text-bare": 376, "k-mc-text-unstarted": 375,
 "k-mc-binary-unstarted": 373, "k-mc-binary-std": 371, "k-mc-text-std": 364, "k-mc-binary-bare": 363, "k-mc-text-epoll": 359, "k-mc-text-adaptive": 359,
 "k-mc-binary-adaptive": 353, "k-mc-binary-epoll": 349, "k-stm-pgstream-sql-bare": 170, "k-stm-pgstream-sqlreg-bare": 169, "k-pgstream-sqlreg-bare": 164,
 "k-pgstream-sql-bare": 162, "k-pgstream-native-unstarted": 113, "k-pgstream-native-bare": 111, "k-pgstream-native-epoll": 104,
 "nested-par4-stream0": 10, "nested-par8-stream0": 15, "nested-par4-stream1": 31, "nested-par8-stream1": 129,
 "k-stm-term-sql-bare": 24, "k-stm-term-sqlreg-bare": 24, "k-term-native-bare": 74, "k-term-native-epoll": 71, "k-term-sql-bare": 76, "k-term-sqlreg-bare": 75, "k-term-native-unstarted": 77}
def kmeas(n):
    if n in K_MEAS: return K_MEAS[n]
    if n.startswith(("kimm-after-", "stm-kimm-after-", "ctl-ca-kimm-after-")): return 75 if "-pg-" in n or "-redis-" in n else 50
    if n.startswith("k-after-") or n.startswith("stm-k-after-"): return 75 if "-pg-" in n or "-redis-" in n else 50
    raise SystemExit("no measured time for " + n)
tot = collections.OrderedDict(); allruns = 0; allsec = 0
for f in sorted(glob.glob(d + "/lane*.txt")):
    if f.endswith("FINAL-FROZEN-LIST.txt"): continue
    ln = os.path.basename(f)[4:-4]
    ls = [l for l in open(f) if l.strip()]
    s = 0; kind = "harsh"
    for l in ls:
        n = l.split()[0]; m = re.search(r'HM_SECS=(\d+)', l); sec = int(m.group(1))
        if sec <= 1: s += kmeas(n) * (int(re.search(r'HM_ITERS=(\d+)', l).group(1)) / 40 if n.startswith("ctl-ca-") else 1); kind = "K (measured)"   # REFREEZE 29 Nov 2026: ctl-ca cells are priced at 75 s per 40 iterations
        else: s += sec
    tot[ln] = (len(ls), s, kind)
print("| lane | runs | cell-minutes | basis |\n|---|---|---|---|")
for ln, (n, s, k) in tot.items(): print(f"| {ln} | {n} | {s/60:.0f} | {k} |")
core = [k for k in tot if k not in ("KAH", "DR", "CTLKA", "CTLD")]
print("core lanes (A B C STM D DS MC5M K1 K2 KSTM KA K1R KAR; the 199 of the plan plus 4 adaptive runs): runs", sum(tot[k][0] for k in core), "cell-hours %.2f" % (sum(tot[k][1] for k in core) / 3600))
print("DR (Redis D shape):", tot["DR"][0], "runs, %.2f h" % (tot["DR"][1] / 3600), "; KAH:", tot["KAH"][0], "runs, %.2f h" % (tot["KAH"][1] / 3600), "; controls:", tot["CTLKA"][0] + tot["CTLD"][0], "runs, %.2f h" % ((tot["CTLKA"][1] + tot["CTLD"][1]) / 3600))
print("ALL: runs", sum(v[0] for v in tot.values()), "cell-hours %.2f" % (sum(v[1] for v in tot.values()) / 3600))
