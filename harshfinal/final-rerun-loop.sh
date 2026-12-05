#!/bin/bash
# final-rerun-loop.sh <results dir R> [max rounds, default 8] [pause seconds between rounds, default 900]
# The re-runs of the HANG rows that were INCONCLUSIVE by load (the frozen load rule: a hang above the load limit is INCONCLUSIVE and is re-run ALONE; a hang that repeats at or
# below the limit is a FAIL). Runs after the four phases, on one worker, with the frozen runner and the frozen assembler:
#   round N: prefinal_results.py (with the combined re-run directory) writes R/RERUN-ALONE.txt; empty = done; else
#            prefinal_run.py final R R-alone-<tag>-rN RERUN-ALONE.<tag>.roundN.txt --workers 1 (the frozen alone re-run command on a copy of the list), then merge-rerun.py folds round N into R-alone
#            (the newest log and load reading of a cell win), pause, next round.
# Stops when RERUN-ALONE.txt is empty, after the maximum of rounds, or when the deadline HM_LOOP_DEADLINE (epoch seconds) is too near for the NEXT round: the
# round's length is estimated from its lines (the box of each run plus a minute, as prefinal_run.py estimates a run) and 15 minutes are kept for the last assembly; then
# R/RERUN-STILL-OPEN.txt names the cells (they stay INCONCLUSIVE; the script never turns one into a FAIL or a CLEAN).
# Copy of the loop written for the laptop; what changed: the paths (F, the tools, the lists, the master file come from this checkout and the run), the load limit
# (LOAD_LIMIT, the host's CPU count, passed to every assembler call with --load-limit: the frozen assembler's default is 7), and the deadline.
# Environment: HM_S (required), LOAD_LIMIT (required), LISTS (default F/lanes), MASTER (default <R>.MASTER.md), FINAL_TREE, HM_LOOP_DEADLINE,
# HM_ASSEMBLER (default: the frozen assembler; modes topup and ctlrerun give topup/assemble.py, which has the same command line and reads repetition cells round by round).
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
R=${1:?results dir}; MAXR=${2:-8}; PAUSE=${3:-900}
FH=$HERE/F/harsh-matrix
: "${HM_S:?export HM_S (the hm directory of the run)}"; export HM_S
: "${LOAD_LIMIT:?LOAD_LIMIT, the host CPU count}"
LISTS=${LISTS:-$HERE/F/lanes}
MASTER=${MASTER:-$R.MASTER.md}
TREE=${FINAL_TREE:-"X unknown"}
ALONE=$R-alone
# The round directories carry the tag of THIS dispatch (HM_TAG): prefinal_run.py and runlane.sh skip every cell whose log already ends with rc=, so a later dispatch
# (mode rerun) that wrote into R-alone-r1 again would re-run nothing. The merged directory R-alone is the same for every dispatch (the newest log of a cell wins).
TAG=${HM_LOOP_TAG:-${HM_TAG:-t$(date +%s)}}   # HM_LOOP_TAG: run.sh starts the loop again under a new prefix after a void
[ -d "$R" ] && [ -e "$R.FINAL-RUN.txt" ] || { echo "refused: $R or $R.FINAL-RUN.txt missing"; exit 1; }
round_seconds() {  # the estimated length of a round: the boxes of the lines of RERUN-ALONE.txt (one worker), a minute each for the container
  python3 - "$1" <<'PY'
import re, sys
t = 0
for l in open(sys.argv[1]):
    l = l.strip()
    if not l:
        continue
    m = re.search(r'HM_SECS=(\d+)', l)
    s = int(m.group(1)) if m else 0
    if s <= 1:
        it = int(re.search(r'HM_ITERS=(\d+)', l).group(1)) if 'HM_ITERS=' in l else 40
        k = len(re.search(r'HM_KIND=(\S+)', l).group(1).split(',')) if 'HM_KIND=' in l else 4
        s = it * k * 0.35
    t += s + 60
print(int(t))
PY
}
assemble() {  # out-file [extra args]
  local out=$1; shift
  local asm=(python3 "$FH/prefinal_results.py")
  [ -z "${HM_ASSEMBLER:-}" ] || read -r -a asm <<<"$HM_ASSEMBLER"
  "${asm[@]}" "$R" "$LISTS" "$MASTER" --tree "$TREE" --load-limit "$LOAD_LIMIT" "$@" >"$out" 2>&1
}
n=1
while [ "$n" -le "$MAXR" ]; do
  RR=(); [ -d "$ALONE" ] && RR=(--rerun-dir "$ALONE")
  assemble "$R/rerun-loop-assemble-$n.out" "${RR[@]}"
  cnt=$(grep -c . "$R/RERUN-ALONE.txt" 2>/dev/null); cnt=${cnt:-0}
  echo "$(date -u +%FT%TZ) round $n: $cnt cell(s) in RERUN-ALONE.txt" | tee -a "$R/RERUN-LOOP.log"
  if [ "$cnt" -eq 0 ]; then echo "$(date -u +%FT%TZ) DONE: nothing left to re-run alone" | tee -a "$R/RERUN-LOOP.log"; exit 0; fi
  if [ -n "${HM_LOOP_DEADLINE:-}" ]; then
    need=$(round_seconds "$R/RERUN-ALONE.txt")
    if [ $(($(date +%s) + need + 900)) -gt "$HM_LOOP_DEADLINE" ]; then
      echo "$(date -u +%FT%TZ) STOP: round $n needs about $need s and the deadline is too near" | tee -a "$R/RERUN-LOOP.log"; break
    fi
  fi
  cp "$R/RERUN-ALONE.txt" "$R/RERUN-ALONE.$TAG.round$n.txt"
  # the runner reads the round's own copy, never RERUN-ALONE.txt (which the assembler rewrites)
  python3 "$FH/prefinal_run.py" final "$R" "$R-alone-$TAG-r$n" "RERUN-ALONE.$TAG.round$n.txt" --workers 1
  python3 "$HERE/merge-rerun.py" "$ALONE" "$R-alone-$TAG-r$n" | tee -a "$R/RERUN-LOOP.log"
  n=$((n+1)); [ "$n" -le "$MAXR" ] && [ "$PAUSE" -gt 0 ] && sleep "$PAUSE"
done
# last assemble after the final round, to see what is still open
RR=(); [ -d "$ALONE" ] && RR=(--rerun-dir "$ALONE")
assemble "$R/rerun-loop-assemble-last.out" "${RR[@]}"
if [ -s "$R/RERUN-ALONE.txt" ]; then
  cp "$R/RERUN-ALONE.txt" "$R/RERUN-STILL-OPEN.txt"
  echo "$(date -u +%FT%TZ) STOP after $((n-1)) round(s): $(grep -c . "$R/RERUN-STILL-OPEN.txt") cell(s) still INCONCLUSIVE by load (RERUN-STILL-OPEN.txt)" | tee -a "$R/RERUN-LOOP.log"
  exit 3
fi
echo "$(date -u +%FT%TZ) DONE after $((n-1)) round(s): nothing left" | tee -a "$R/RERUN-LOOP.log"
