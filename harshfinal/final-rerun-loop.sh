#!/bin/bash
# final-rerun-loop.sh <results dir R> [max rounds, default 8] [pause seconds between rounds, default 900]
# The re-runs of the HANG rows that were INCONCLUSIVE by load (the frozen load rule: a hang above the load limit is INCONCLUSIVE and is re-run ALONE; a hang that repeats at or
# below the limit is a FAIL). Runs after the four phases, on one worker, with the frozen runner and the frozen assembler:
#   round N: prefinal_results.py (with the combined re-run directory) writes R/RERUN-ALONE.txt; empty = done; else
#            prefinal_run.py final R R-alone-rN RERUN-ALONE.txt --workers 1 (the frozen alone re-run command), then merge-rerun.py folds round N into R-alone
#            (the newest log and load reading of a cell win), pause, next round.
# Stops when RERUN-ALONE.txt is empty, after the maximum of rounds, or when the deadline HM_LOOP_DEADLINE (epoch seconds) is too near for another round; then
# R/RERUN-STILL-OPEN.txt names the cells (they stay INCONCLUSIVE; the script never turns one into a FAIL or a CLEAN).
# Copy of the loop written for the laptop; what changed: the paths (F, the tools, the lists, the master file come from this checkout and the run), the load limit
# (LOAD_LIMIT, the host's CPU count, passed to every assembler call with --load-limit: the frozen assembler's default is 7), and the deadline.
# Environment: HM_S (required), LOAD_LIMIT (required), LISTS (default F/lanes), MASTER (default <R>.MASTER.md), FINAL_TREE, HM_LOOP_DEADLINE.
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
[ -d "$R" ] && [ -e "$R.FINAL-RUN.txt" ] || { echo "refused: $R or $R.FINAL-RUN.txt missing"; exit 1; }
assemble() {  # out-file [extra args]
  local out=$1; shift
  python3 "$FH/prefinal_results.py" "$R" "$LISTS" "$MASTER" --tree "$TREE" --load-limit "$LOAD_LIMIT" "$@" >"$out" 2>&1
}
n=1
while [ "$n" -le "$MAXR" ]; do
  RR=(); [ -d "$ALONE" ] && RR=(--rerun-dir "$ALONE")
  assemble "$R/rerun-loop-assemble-$n.out" "${RR[@]}"
  cnt=$(grep -c . "$R/RERUN-ALONE.txt" 2>/dev/null); cnt=${cnt:-0}
  echo "$(date -u +%FT%TZ) round $n: $cnt cell(s) in RERUN-ALONE.txt" | tee -a "$R/RERUN-LOOP.log"
  if [ "$cnt" -eq 0 ]; then echo "$(date -u +%FT%TZ) DONE: nothing left to re-run alone" | tee -a "$R/RERUN-LOOP.log"; exit 0; fi
  if [ -n "${HM_LOOP_DEADLINE:-}" ] && [ "$(date +%s)" -gt $((HM_LOOP_DEADLINE - 1200)) ]; then
    echo "$(date -u +%FT%TZ) STOP: the deadline is too near for round $n" | tee -a "$R/RERUN-LOOP.log"; break
  fi
  cp "$R/RERUN-ALONE.txt" "$R/RERUN-ALONE.round$n.txt"
  python3 "$FH/prefinal_run.py" final "$R" "$R-alone-r$n" RERUN-ALONE.txt --workers 1
  python3 "$HERE/merge-rerun.py" "$ALONE" "$R-alone-r$n" | tee -a "$R/RERUN-LOOP.log"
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
