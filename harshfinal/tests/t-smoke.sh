#!/bin/bash
# shellcheck disable=SC2015,SC1091,SC2016,SC2329,SC2034,SC2086,SC2031,SC2030,SC1090,SC2153,SC2012  # tests: `a && ok || fail` chains, sourced helpers, stub text, subshell-local functions
# The smoke lists: what select.py produces, the frozen lines byte for byte, every lane and the required kinds of cell, and the smoke's phases equal to run_final.sh's.
# shellcheck source=common.sh
. "$(dirname "${BASH_SOURCE[0]}")/common.sh"
echo "t-smoke: the smoke selection and its phases"
S=$HF/smoke
python3 "$S/select.py" --check >"$T/check.out" 2>&1 && ok "the committed lists are what select.py produces, and every line is a frozen line byte for byte" || { fail "select.py --check"; cat "$T/check.out"; }
python3 "$S/select.py" "$F/lanes" "$T/regen" >/dev/null 2>&1 && diff -r "$S/lists" "$T/regen" >/dev/null && ok "select.py is deterministic (a second run gives the same files)" || fail "select.py output differs"
lanes="A B C D DR DS K1 K1R K2 KA KAR KSTM MC5M STM CTLKA CTLD KAH"
miss=""; for k in $lanes; do [ -s "$S/lists/lane$k.txt" ] || miss="$miss $k"; done
[ -z "$miss" ] && ok "every lane has cells in the smoke (A B C D DR DS K1 K1R K2 KA KAR KSTM MC5M STM CTLKA CTLD KAH)" || fail "lanes without a smoke cell:$miss"
all=$(cat "$S"/lists/lane*.txt)
echo "$all" | grep -q '^[^ ]*-pb-' && ok "a hang-class -pb- run is in" || fail "no -pb- run"
echo "$all" | grep -q 'rediscluster' && echo "$all" | grep -q 'HM_DRIVER=rediscluster' && ok "a Redis Cluster run (hm-rcl) is in" || fail "no rediscluster run"
echo "$all" | grep -q 'HM_ADDR=hm-valkey:6379' && ok "a Valkey run (hm-valkey) is in" || fail "no Valkey run"
python3 - "$F/lanes" "$S/lists" <<'PY' && ok "every binary a frozen line uses (bin-final, -d, -ctl-ca, -ctl-d; norace and race where a frozen line has it) is used by a smoke line" || fail "a binary the final uses is not used by any smoke cell"
import glob, re, sys
def key(l):
    n = l.split()[0]
    return ("ctl-ca" if n.startswith("ctl-ca-") else "ctl-d" if n.startswith("ctl-d") else "d" if re.match(r'd(300|5000)-', n) else "final", l.split()[1])
def keys(d): return {key(l) for f in glob.glob(d + "/lane*.txt") for l in open(f) if l.strip()}
missing = keys(sys.argv[1]) - keys(sys.argv[2])
print("missing:", missing); sys.exit(1 if missing else 0)
PY
echo "$all" | grep -q 'HM_ADDR=hm-mc2:11211' && ok "a memcached run on hm-mc2 is in" || fail "no hm-mc2 run"
echo "$all" | grep -q '^ctl-ca-' && ok "a ctl-ca control is in" || fail "no ctl-ca"
echo "$all" | grep -q '^ctl-d' && ok "a ctl-d control is in" || fail "no ctl-d"
n=$(echo "$all" | grep -c .); [ "$n" -ge 17 ] && [ "$n" -le 40 ] && ok "$n cells" || fail "$n cells"
head -1 "$S/lists/SMOKE-CELLS.txt" | grep -q 'about 6[0-9] minutes on two workers' && ok "estimated about an hour on two workers: $(head -1 "$S/lists/SMOKE-CELLS.txt" | cut -c1-120)" || fail "estimate: $(head -1 "$S/lists/SMOKE-CELLS.txt")"
# the phases of the smoke are the phases of run_final.sh (same lane files, same flags, same workers)
ph() { sed -n "$2" "$1" | tr -s ' \n' ' ' | grep -oE 'lane[A-Za-z0-9]+\.txt|--workers [0-9]|--fresh|--skip -pb-|--only -pb-' | tr '\n' ' '; }
f1=$(sed -n '/^    run laneA.txt/p' "$FH/run_final.sh" | grep -oE 'lane[A-Za-z0-9]+\.txt|--workers [0-9]|--skip -pb-|--only -pb-' | tr '\n' ' ')
s1=$(sed -n '/^  run laneA.txt/p' "$HF/run.sh" | grep -oE 'lane[A-Za-z0-9]+\.txt|--workers [0-9]|--skip -pb-|--only -pb-' | tr '\n' ' ')
grep -q 'FRESH="--fresh"' "$FH/run_final.sh" && grep -q 'local fresh="--fresh"' "$HF/run.sh" && grep -q -- '\$fresh --skip -pb-' "$HF/run.sh" && ok "phase 1 starts fresh in both (run_final.sh sets FRESH=--fresh)" || fail "--fresh handling differs"
[ -n "$f1" ] && [ "$f1" = "$s1" ] && ok "phase 1: the same 14 lane files and flags as run_final.sh" || fail "phase 1 differs: [$f1] vs [$s1]"
f2=$(grep -E '^     run laneC.txt laneSTM.txt' "$FH/run_final.sh" | grep -oE 'lane[A-Za-z0-9]+\.txt|--workers [0-9]|--only -pb-' | tr '\n' ' ')
s2=$(grep -E '^    run laneC.txt laneSTM.txt' "$HF/run.sh" | grep -oE 'lane[A-Za-z0-9]+\.txt|--workers [0-9]|--only -pb-' | tr '\n' ' ')
[ -n "$f2" ] && [ "$f2" = "$s2" ] && ok "phase 2: the same lanes, ONE worker, --only -pb-" || fail "phase 2 differs: [$f2] vs [$s2]"
f3=$(grep -E '^     run laneCTLKA.txt' "$FH/run_final.sh" | grep -oE 'lane[A-Za-z0-9]+\.txt|--workers [0-9]' | tr '\n' ' ')
s3=$(grep -E '^    run laneCTLKA.txt' "$HF/run.sh" | grep -oE 'lane[A-Za-z0-9]+\.txt|--workers [0-9]' | tr '\n' ' ')
[ -n "$f3" ] && [ "$f3" = "$s3" ] && ok "phase 3: the same controls and workers" || fail "phase 3 differs: [$f3] vs [$s3]"
f4=$(grep -E '^     run laneKAH.txt' "$FH/run_final.sh" | grep -oE 'lane[A-Za-z0-9]+\.txt|--workers [0-9]' | tr '\n' ' ')
s4=$(grep -E '^    run laneKAH.txt' "$HF/run.sh" | grep -oE 'lane[A-Za-z0-9]+\.txt|--workers [0-9]' | tr '\n' ' ')
[ -n "$f4" ] && [ "$f4" = "$s4" ] && ok "phase 4: the same lane and workers" || fail "phase 4 differs: [$f4] vs [$s4]"
# every smoke lane file name is one of the frozen lane file names the runner and the assembler know
for f in "$S"/lists/lane*.txt; do [ -f "$F/lanes/$(basename "$f")" ] || fail "$(basename "$f") is not a frozen lane file name"; done
ok "the smoke keeps the frozen lane file names"
summary
