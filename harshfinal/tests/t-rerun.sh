#!/bin/bash
# shellcheck disable=SC2015,SC1091,SC2016,SC2329,SC2034,SC2086,SC2031,SC2030,SC1090,SC2153,SC2012  # tests: `a && ok || fail` chains, sourced helpers, stub text, subshell-local functions
# The re-run loop (final-rerun-loop.sh) and merge-rerun.py: the merge selftest, the loop on a results directory with one hang that is INCONCLUSIVE by load (the dry
# runner "re-runs" it alone), and the stop at the deadline. The loop passes --load-limit to the frozen assembler; the frozen default (7) would judge differently.
# shellcheck source=common.sh
. "$(dirname "${BASH_SOURCE[0]}")/common.sh"
echo "t-rerun: the re-run loop and merge-rerun.py"
python3 "$HF/merge-rerun.py" --selftest >/dev/null 2>&1 && ok "merge-rerun.py --selftest" || fail "merge-rerun.py --selftest"
check "merge-rerun.py is a python3 file that compiles" python3 -c "import ast,sys; ast.parse(open(sys.argv[1]).read())" "$HF/merge-rerun.py"
export HM_S=$T/hm HM_DRY=1 HM_DRY_SECS=0 HM_GATE_POLL=1 PATH="$HF/bin:$PATH"
mkdir -p "$HM_S" "$T/lists"
# one frozen cell pair of lane C (the -pb- hang-class run, without and with -race)
grep -E '^pg-native-bare-pb-(norace|race) ' "$F/lanes/laneC.txt" >"$T/lists/laneC.txt"
[ "$(grep -c . "$T/lists/laneC.txt")" = 2 ] && ok "two frozen lines of lane C" || fail "lane C lines"
mkres() {  # dir load-reading
  local R=$1 ld=$2
  mkdir -p "$R"
  for b in norace race; do
    {
      echo "HMKIND driver=pg mode=bare kind=hang calls=1000 failed=500 other=0 okChecks=0 WRONG=0 panics=0 hangs=1 slow=0 overshoot_ms_p50=1.00 p90=1.00 p99=1.00 max=1.00"
      echo "HM HANG [hang] a call did not return"
      echo "HM driver=pg mode=bare engine=none kinds=hang calls=1000 failed=500 other=0 okChecks=0 WRONG=0 panics=0 hangs=1 slow=0 httpfail=0 load=8 secs=86 race=false"
      echo "rc=1"
    } >"$R/pg-native-bare-pb-$b.log"
    printf 'CELL pg-native-bare-pb-%s START 10:00:00 | %s 9 9\nCELL pg-native-bare-pb-%s END 10:10:00 | %s 9 9\n' "$b" "$ld" "$b" "$ld" >>"$R/load.log"
  done
  echo "FINAL phase 1 (test)" >"$R.FINAL-RUN.txt"
}
# 1. a hang at load 20 with the limit 8 is INCONCLUSIVE and goes to RERUN-ALONE.txt; at load 3 it is a FAIL at once
R=$T/R-hot; mkres "$R" 20.0
python3 "$FH/prefinal_results.py" "$R" "$T/lists" "$T/m-hot.md" --tree t --load-limit 8 >/dev/null 2>&1
n=$(grep -c . "$R/RERUN-ALONE.txt"); [ "$n" -ge 1 ] && ok "a hang at load 20 (limit 8) is listed for the alone re-run ($n line(s))" || fail "RERUN-ALONE.txt has $n lines"
grep -q 'INCONCLUSIVE' "$T/m-hot.md" && ok "the master table calls it INCONCLUSIVE" || fail "no INCONCLUSIVE in the master"
R2=$T/R-cold; mkres "$R2" 3.0
python3 "$FH/prefinal_results.py" "$R2" "$T/lists" "$T/m-cold.md" --tree t --load-limit 8 >/dev/null 2>&1
n=$(grep -c . "$R2/RERUN-ALONE.txt"); [ "$n" = 0 ] && grep -q '\*\*FAIL' "$T/m-cold.md" && ok "the same hang at load 3 (an idle host) is a FAIL at once, nothing to re-run" || fail "cold hang: $n re-run lines"
# the frozen default limit of 7 would have judged load 7.5 differently from the host's 32: the loop must pass the limit
R3=$T/R-mid; mkres "$R3" 12.0
python3 "$FH/prefinal_results.py" "$R3" "$T/lists" "$T/m-d.md" --tree t >/dev/null 2>&1; d=$(grep -c . "$R3/RERUN-ALONE.txt")
python3 "$FH/prefinal_results.py" "$R3" "$T/lists" "$T/m-32.md" --tree t --load-limit 32 >/dev/null 2>&1; h=$(grep -c . "$R3/RERUN-ALONE.txt")
[ "$d" -ge 1 ] && [ "$h" = 0 ] && ok "load 12: INCONCLUSIVE at the frozen default 7, a FAIL at the host's limit 32 (why every call passes --load-limit)" || fail "limit comparison: default $d, 32 -> $h"
# 2. the loop: one round, the dry alone run replaces the cell's log and reading, the next assembly has nothing left
export HM_TAG=tagA LOAD_LIMIT=8 LISTS=$T/lists MASTER=$T/m-loop.md FINAL_TREE=t
bash "$HF/final-rerun-loop.sh" "$R" 3 0 >"$T/loop.out" 2>&1; rc=$?
[ "$rc" = 0 ] && ok "the loop ends with exit 0" || { fail "loop exit $rc"; tail -8 "$T/loop.out"; }
grep -q 'round 1: [1-9]' "$R/RERUN-LOOP.log" && grep -q 'DONE' "$R/RERUN-LOOP.log" && ok "round 1 re-ran the cell, a later round found nothing left" || fail "RERUN-LOOP.log: $(cat "$R/RERUN-LOOP.log")"
[ -d "$R-alone" ] && [ -d "$R-alone-tagA-r1" ] && ok "R-alone (merged) and R-alone-tagA-r1 (the round directory carries the dispatch tag) exist beside R" || fail "alone directories"
! grep -q 'hang under load' "$T/m-loop.md" && ok "after the re-run the cell is no longer INCONCLUSIVE by load" || fail "still INCONCLUSIVE"
[ ! -e "$R/RERUN-STILL-OPEN.txt" ] && ok "no RERUN-STILL-OPEN.txt" || fail "STILL-OPEN written"
# 3. the deadline: too near for another round -> the cells stay open, exit 3, nothing turned into a verdict
R4=$T/R-late; mkres "$R4" 20.0
HM_LOOP_DEADLINE=$(date +%s) bash "$HF/final-rerun-loop.sh" "$R4" 3 0 >"$T/loop2.out" 2>&1; rc=$?
[ "$rc" = 3 ] && [ -s "$R4/RERUN-STILL-OPEN.txt" ] && ok "at the deadline the loop stops with exit 3 and names the open cells" || { fail "deadline: exit $rc"; tail -5 "$T/loop2.out"; }
[ ! -e "$R4-alone-tagA-r1" ] && ok "no round was started past the deadline" || fail "a round started"
# 3b. the deadline against the length of the round: the -pb- run has an 86 s box (about 2.5 min with the minute for its container), so 10 minutes are not enough
# (15 minutes are kept for the last assembly) and an hour is
R5=$T/R-fit; mkres "$R5" 20.0
HM_LOOP_DEADLINE=$(($(date +%s) + 600)) bash "$HF/final-rerun-loop.sh" "$R5" 3 0 >"$T/loop3.out" 2>&1; rc=$?
[ "$rc" = 3 ] && grep -q 'needs about' "$R5/RERUN-LOOP.log" && [ ! -e "$R5-alone-tagA-r1" ] && ok "a deadline 10 minutes away stops the loop before a round that cannot finish (the log names the estimate)" || fail "short deadline: exit $rc: $(cat "$R5/RERUN-LOOP.log")"
R6=$T/R-fit2; mkres "$R6" 20.0
HM_LOOP_DEADLINE=$(($(date +%s) + 3600)) bash "$HF/final-rerun-loop.sh" "$R6" 3 0 >"$T/loop4.out" 2>&1; rc=$?
[ "$rc" = 0 ] && [ -d "$R6-alone-tagA-r1" ] && ok "a deadline an hour away lets the round run" || fail "long deadline: exit $rc"
# 4. refusals
bash "$HF/final-rerun-loop.sh" "$T/nope" >/dev/null 2>&1 && fail "loop ran on a missing directory" || ok "the loop refuses a directory without the FINAL marker"
env -u LOAD_LIMIT bash "$HF/final-rerun-loop.sh" "$R" >/dev/null 2>&1 && fail "loop ran without LOAD_LIMIT" || ok "the loop refuses to run without LOAD_LIMIT (the frozen default 7 must never apply)"
# 5. FAIL rows go to a file in the results directory, with the time, once each
R7=$T/R-fails; mkres "$R7" 3.0
python3 "$FH/prefinal_results.py" "$R7" "$T/lists" "$T/m-fail.md" --tree t --load-limit 8 >/dev/null 2>&1
out1=$(bash "$HF/failrows.sh" "$T/m-fail.md" "$R7/FAIL-ROWS.txt"); n1=$(grep -c . "$R7/FAIL-ROWS.txt")
echo "$out1" | grep -q '^NEW FAIL ROW: ' && [ "$n1" -ge 1 ] && ok "a FAIL row is printed and written to FAIL-ROWS.txt ($n1 row(s))" || fail "failrows: [$out1] $n1"
head -1 "$R7/FAIL-ROWS.txt" | grep -qE '^20[0-9]{2}-[0-9]{2}-[0-9]{2}T[0-9:]{8}Z	\|' && ok "each line is the UTC time, a tab, and the master row" || fail "line format: $(head -1 "$R7/FAIL-ROWS.txt")"
out2=$(bash "$HF/failrows.sh" "$T/m-fail.md" "$R7/FAIL-ROWS.txt"); n2=$(grep -c . "$R7/FAIL-ROWS.txt")
[ -z "$out2" ] && [ "$n2" = "$n1" ] && ok "a second call prints and writes nothing new" || fail "second call: [$out2] $n2 vs $n1"
bash "$HF/failrows.sh" "$T/m-hot.md" "$T/none/FAIL-ROWS.txt" >/dev/null; [ ! -s "$T/none/FAIL-ROWS.txt" ] && ok "a master without FAIL rows writes an empty file (INCONCLUSIVE rows are not FAIL rows)" || fail "rows from an INCONCLUSIVE master"
grep -q 'failrows.sh' "$HF/run.sh" && grep -q 'FAIL-ROWS.txt' "$HF/run.sh" && ok "run.sh writes its FAIL rows through failrows.sh to \$R/FAIL-ROWS.txt" || fail "run.sh does not use failrows.sh"
grep -q 'results/FAIL-ROWS.txt' "$REPO/.github/workflows/harsh-matrix-final.yml" && ok "the summary job echoes the tail of the file from the artifact" || fail "summary lacks the FAIL rows"
summary
