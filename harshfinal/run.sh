#!/bin/bash
# usage: run.sh smoke|final|rerun      (host job; env from paths.sh: HM_S HM_OUT HM_R HM_RUN_DIR HM_FACTS, and HM_SHA)
# Runs the matrix through the frozen runner, with the host's own load arguments (the frozen thresholds are command-line arguments, so no frozen file is edited):
#   CPUS = nproc at run time;  prefinal_results.py --load-limit CPUS;  prefinal_watch.py --high CPUS --low 0.8*CPUS --alert CPUS.
#   A hang is excused only by a load reading above CPUS. ONE-WORKER engages at load above CPUS for ten consecutive minutes while the Postgres lane runs.
# final  run_final.sh 1, 2, 3, 4 on the frozen lane lists (phase 2 is ONE worker), then the re-run loop (up to 8 rounds).
# smoke  the same four phases (the same lane files, flags and workers as run_final.sh) on the smoke lists, then one re-run round.
# rerun  only the re-run loop on the results directory of the newest final run of this commit (fixtures are fresh, the binaries are checked against BINARIES.sha256).
# The shim directory is first on PATH HERE ONLY (the frozen scripts read `uptime`). Nothing is ever removed: files are left or moved.
# The watcher runs with --no-master: its own master rebuild would call the assembler without --load-limit (the frozen default is 7). This script rebuilds the master
# itself every 20 minutes with the right limit, prints the status line and the head of the table to the job log, and names every new FAIL row.
set -uo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
mode=${1:-}
case "$mode" in smoke | final | rerun) ;; *) hm_die "usage: run.sh smoke|final|rerun" ;; esac
hm_need_hms
: "${HM_OUT:?HM_OUT}" "${HM_FACTS:?HM_FACTS}" "${HM_R:?HM_R}" "${HM_RUN_DIR:?HM_RUN_DIR}" "${HM_SHA:?HM_SHA}"
export PATH="$HF/bin:$PATH"
CPUS=$(hm_cpus)
HIGH=$CPUS; ALERT=$CPUS; LIMIT=$CPUS
LOW=$(awk -v c="$CPUS" 'BEGIN { printf "%g", 0.8 * c }')
R=$HM_R
MARK=$R.FINAL-RUN.txt
MASTER=$HM_OUT/MASTER.md
TICK=${HM_TICK_SECONDS:-1200}
MIN_VOID_GIB=${HM_VOID_FREE_GIB:-40}
BUDGET_MIN=${HM_RUN_BUDGET_MIN:-0}
L=$F/lanes
[ "$mode" = smoke ] && L=$HF/smoke/lists
[ "$BUDGET_MIN" -gt 0 ] && export HM_LOOP_DEADLINE=$(($(date +%s) + BUDGET_MIN * 60))
TREE_TEXT="X $HM_SHA tree $(git -C "$HM_S/final" rev-parse 'HEAD^{tree}' 2>/dev/null || echo unknown)"
export FINAL_TREE=$TREE_TEXT LOAD_LIMIT=$LIMIT LISTS=$L MASTER
mkdir -p "$HM_FACTS"
hm_log "run.sh $mode: cpus $CPUS (nproc; online $(getconf _NPROCESSORS_ONLN 2>/dev/null || echo ?)), load arguments high=$HIGH low=$LOW alert=$ALERT assembler --load-limit $LIMIT; lists $L; results $R"

pids=()
stop_all() {
  local p
  for p in "${pids[@]}"; do kill_tree "$p"; done
  docker ps -q --filter name=hmrun- 2>/dev/null | xargs -r docker kill >/dev/null 2>&1 || true
}
kill_tree() {
  local k
  for k in $(pgrep -P "$1" 2>/dev/null); do kill_tree "$k"; done
  kill -TERM "$1" 2>/dev/null || true
}
# shellcheck disable=SC2329  # called through the trap below
on_signal() { hm_log "signal received: stopping the runner, the watcher and the running cells"; echo "stopped by a signal $(date -u +%FT%TZ)" >"$HM_OUT/STOPPED.txt"; stop_all; finish 1; }
trap on_signal TERM INT HUP

assemble() {
  local rr=()
  [ -d "$R-alone" ] && rr=(--rerun-dir "$R-alone")
  python3 "$FH/prefinal_results.py" "$R" "$L" "$MASTER" --tree "$TREE_TEXT" --load-limit "$LIMIT" "${rr[@]}" >"$HM_OUT/assemble.out" 2>&1
}
status_line() {
  local total done_n one="no" load1
  total=$(cat "$L"/lane*.txt 2>/dev/null | grep -c .)
  done_n=$(grep -l -E '^rc=[0-9]+' "$R"/*.log 2>/dev/null | wc -l | tr -d ' ')
  [ -e "$R/ONE-WORKER" ] && one="yes"
  load1=$(uptime | sed 's/.*load averages: *//' | cut -d' ' -f1)
  echo "STATUS $(date -u +%FT%TZ) load1=$load1 cpus=$CPUS cells_done=$done_n/$total one_worker=$one free_gib=$(hm_free_gib "$HM_RUN_DIR") hmrun_containers=$(docker ps --format '{{.Names}}' 2>/dev/null | grep -c '^hmrun-')"
  [ -f "$R/WORKER-EVENTS.log" ] && echo "  last worker event: $(tail -1 "$R/WORKER-EVENTS.log")"
  [ -f "$R/ALERTS.log" ] && echo "  last alert: $(tail -1 "$R/ALERTS.log")"
}
new_fail_rows() { bash "$HF/failrows.sh" "$MASTER" "$R/FAIL-ROWS.txt"; }   # prints them and appends them, with the time, to $R/FAIL-ROWS.txt (uploaded with the results)
report_once() {
  status_line
  if [ -d "$R" ] && assemble; then
    head -n 30 "$MASTER"
    new_fail_rows
  else
    echo "  (the master table could not be built yet: $(tail -1 "$HM_OUT/assemble.out" 2>/dev/null))"
  fi
}
ticker() {
  local free
  while true; do
    sleep "$TICK"
    report_once
    free=$(hm_free_gib "$HM_RUN_DIR")
    if [ "$free" -lt "$MIN_VOID_GIB" ]; then
      echo "free disk $free GiB is below $MIN_VOID_GIB GiB: the run is void (disk), stopping" | tee "$HM_OUT/VOID-DISK-LOW.txt"
      kill -TERM $$
    fi
  done
}
watcher() {
  while [ ! -e "$R/load.log" ]; do sleep 5; done
  exec python3 "$FH/prefinal_watch.py" --results "$R" --lists "$L" --master "$HM_OUT/watcher-master-unused.md" --no-master \
    --tree "$TREE_TEXT" --high "$HIGH" --low "$LOW" --alert "$ALERT"
}

phases_final() {
  bash "$FH/run_final.sh" 1 "$R" && bash "$FH/run_final.sh" 2 "$R" && bash "$FH/run_final.sh" 3 "$R" && bash "$FH/run_final.sh" 4 "$R"
}
# The smoke runs the frozen runner on its own lists. The lane files, flags and worker counts are those of run_final.sh (tests/ compares them).
phases_smoke() {
  [ -e "$MARK" ] && { echo "smoke refused: $MARK exists"; return 1; }
  [ -d "$R" ] && [ -n "$(ls -A "$R")" ] && { echo "smoke refused: $R is not empty"; return 1; }
  echo "SMOKE phase 1 started $(date -u +%FT%TZ) results $R lists $L binaries bin-final* manifest sha256 $(hm_sha256 "$HF/MANIFEST-CLUSTER.sha256" | cut -d' ' -f1)" >"$MARK"
  run() { python3 "$FH/prefinal_run.py" final "$L" "$R" "$@"; }
  run laneA.txt laneB.txt laneC.txt laneD.txt laneDR.txt laneDS.txt laneK1.txt laneK1R.txt laneK2.txt laneKA.txt laneKAR.txt laneKSTM.txt laneMC5M.txt laneSTM.txt --workers 2 --fresh --skip -pb- &&
    run laneC.txt laneSTM.txt --workers 1 --only -pb- &&
    run laneCTLKA.txt laneCTLD.txt --workers 2 &&
    run laneKAH.txt --workers 2
}

finish() {  # exit code
  local rc=$1 c
  stop_all
  [ -d "$R" ] && assemble || true
  if [ -f "$MASTER" ]; then
    head -n 80 "$MASTER"
    new_fail_rows
    if [ -s "$R/FAIL-ROWS.txt" ]; then { echo "### FAIL rows (the file $R/FAIL-ROWS.txt, in the artifact)"; echo '```'; tail -n 40 "$R/FAIL-ROWS.txt"; echo '```'; } >>"${GITHUB_STEP_SUMMARY:-/dev/null}"; fi
    { echo "### harsh matrix $mode on $(hostname -s): the head of the master table"; echo '```'; head -n 60 "$MASTER"; echo '```'; } >>"${GITHUB_STEP_SUMMARY:-/dev/null}"
  fi
  cp /proc/sys/kernel/random/boot_id "$HM_FACTS/boot-id-end.txt" 2>/dev/null || true
  if [ -f "$HM_FACTS/boot-id-start.txt" ] && ! cmp -s "$HM_FACTS/boot-id-start.txt" "$HM_FACTS/boot-id-end.txt"; then
    echo "boot id changed during the run: the run is void (host reboot)" | tee "$HM_OUT/VOID-REBOOT.txt"; rc=1
  fi
  {
    echo "time $(date -u +%FT%TZ)"; docker ps -a --format '{{.Names}} {{.Image}} {{.Status}}' | sort
    for c in hm-pg hm-mc hm-mc2 hm-redis hm-valkey hm-rcl; do
      echo "$c oom=$(docker inspect -f '{{.State.OOMKilled}}' "$c" 2>&1) restarts=$(docker inspect -f '{{.RestartCount}}' "$c" 2>&1) running=$(docker inspect -f '{{.State.Running}}' "$c" 2>&1)"
    done
    echo "pg_database_size at end: $(docker exec hm-pg psql -U postgres -Atc "select pg_database_size('postgres')" 2>&1) bytes"
    df -h "$HM_RUN_DIR" | tail -1
  } >"$HM_FACTS/fixtures-end-$HM_TAG.txt" 2>&1
  if grep -q -E 'oom=true|running=false' "$HM_FACTS/fixtures-end-$HM_TAG.txt"; then
    echo "a fixture was OOM-killed or is not running at the end: the cells since are void" | tee "$HM_OUT/VOID-FIXTURE.txt"; rc=1
  fi
  # the cell containers write as root: make the results readable for the upload (chmod only, nothing is removed)
  docker run --rm -v "$HM_OUT":/out golang:1.27.4 chmod -R a+rX /out >/dev/null 2>&1 || true
  hm_log "run.sh $mode finished, exit $rc"
  exit "$rc"
}

{
  echo "baseline $(date -u +%FT%TZ)"; uptime
  ps -Ao pcpu,comm --sort=-pcpu 2>/dev/null | head -15
} >"$HM_FACTS/baseline-$HM_TAG.txt" 2>&1

ticker & pids+=($!)
if [ "$mode" != rerun ]; then
  watcher >>"$HM_OUT/watcher.log" 2>&1 & pids+=($!)
  if [ "$mode" = final ]; then phases_final & else phases_smoke & fi
  runner=$!; pids+=("$runner")
  wait "$runner"; prc=$?
  hm_log "the phases ended with exit $prc"
  [ "$prc" -eq 0 ] || echo "the runner exited $prc" >"$HM_OUT/RUNNER-FAILED.txt"
else
  bash "$HF/build.sh" check || finish 1
fi
rounds=8; pause=900
[ "$mode" = smoke ] && { rounds=1; pause=0; }
if [ -z "${HM_NO_LOOP:-}" ] && [ -e "$MARK" ]; then
  bash "$HF/final-rerun-loop.sh" "$R" "$rounds" "$pause" & lp=$!
  pids+=("$lp")
  wait "$lp"; hm_log "the re-run loop ended with exit $?"
fi
rc=0
[ -e "$HM_OUT/RUNNER-FAILED.txt" ] && rc=1
finish "$rc"
