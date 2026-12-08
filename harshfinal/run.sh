#!/bin/bash
# usage: run.sh smoke|final|rerun|supplementary|topup|ctlrerun      (host job; env from paths.sh: HM_S HM_OUT HM_R HM_RUN_DIR HM_FACTS, and HM_SHA)
# Runs the test suite through the frozen runner, with the host's own load arguments (the frozen thresholds are command-line arguments, so no frozen file is edited):
#   CPUS = nproc at run time;  prefinal_results.py --load-limit CPUS;  prefinal_watch.py --high CPUS --low 0.8*CPUS --alert CPUS.
#   A hang is excused only by a load reading above CPUS. ONE-WORKER engages at load above CPUS for ten consecutive minutes while the Postgres lane runs.
# final  run_final.sh 1, 2, 3, 4 on the frozen lane lists (phase 2 is ONE worker), then the re-run loop (up to 8 rounds).
# smoke  the same four phases (the same lane files, flags and workers as run_final.sh) on the smoke lists, then one re-run round.
# supplementary  the twelve close-after cells that carry the incr kind (supp/lists), on the binary set bin-amended, on two workers, one assembly of the master table;
#        no re-run loop (the supplementary run only decides the pending incr rows; see harshfinal/README.md).
# topup  the repeated runs of the cells listed in topup/lists/<host>.runs.tsv, or in topup/lists/$HM_TOPUP_LIST when that is set (the dispatch input topup_list)
#        (the FINAL's frozen command lines; the list is hashed in the manifest), extra_reps more times each,
#        as the cells <run>-t<k> of ONE new results directory, on the binary set bin-final* built from the FINAL's commit, two workers (the -pb- runs alone on one), the
#        frozen load watcher and ONE-WORKER rule, then the frozen re-run loop for a repetition that hung above the load limit. The FINAL's results are neither read nor written.
# ctlrerun  the one re-run of the five ctl-ca cells of laneCTLKA (msa2-server only), as the cells ctl-ca-*-t1 of a new results directory; the same runner, watcher and loop.
#        Both modes read repetitions round by round through topup/assemble.py (the frozen assembler on one view per round; see its header).
# rerun  only the re-run loop on the results directory of the newest final run of this commit (fixtures are fresh, the binaries are checked against BINARIES.sha256).
# The shim directory is first on PATH HERE ONLY (the frozen scripts read `uptime`). Nothing is ever removed: files are left or moved.
# The watcher runs with --no-master: its own master rebuild would call the assembler without --load-limit (the frozen default is 7). This script rebuilds the master
# itself every 20 minutes with the right limit, prints the status line and the head of the table to the job log, and names every new FAIL row.
set -uo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
mode=${1:-}
case "$mode" in smoke | final | rerun | supplementary | topup | ctlrerun) ;; *) hm_die "usage: run.sh smoke|final|rerun|supplementary|topup|ctlrerun" ;; esac
hm_need_hms
: "${HM_OUT:?HM_OUT}" "${HM_FACTS:?HM_FACTS}" "${HM_R:?HM_R}" "${HM_RUN_DIR:?HM_RUN_DIR}" "${HM_SHA:?HM_SHA}"
export PATH="$HF/bin:$PATH"
export HM_TAG
CPUS=$(hm_cpus)
HIGH=$CPUS; ALERT=$CPUS; LIMIT=$CPUS
LOW=$(awk -v c="$CPUS" 'BEGIN { printf "%g", 0.8 * c }')
R=$HM_R
MARK=$R.FINAL-RUN.txt
MASTER=$HM_OUT/MASTER.md
TICK=${HM_TICK_SECONDS:-1200}
WATCH=${HM_FIXTURE_WATCH_SECONDS:-60}
MIN_VOID_GIB=${HM_VOID_FREE_GIB:-40}
BUDGET_MIN=${HM_RUN_BUDGET_MIN:-0}
L=$F/lanes
[ "$mode" = smoke ] && L=$HF/smoke/lists
[ "$mode" = supplementary ] && L=$HF/supp/lists
TOP=""
ASM=(python3 "$FH/prefinal_results.py")
case "$mode" in topup | ctlrerun) TOP=1; L=$HM_OUT/lists; ASM=(python3 "$HF/topup/assemble.py") ;; esac
export HM_ASSEMBLER="${ASM[*]}"
# The lane files of a top-up or a control re-run: refusals first, then the repetitions the list names (topup/expand.py), nothing computed from results.
topup_prepare() {
  : "${HM_HOST:?HM_HOST}"
  [ -z "$(ls -A "$L" 2>/dev/null)" ] || hm_die "$L is not empty: the lane files of $mode are written once"
  if [ "$mode" = ctlrerun ]; then
    [ "$HM_HOST" = msa2-server ] && [ "${HM_ARCH:-$(hm_arch)}" = amd64 ] || hm_die "mode ctlrerun runs on msa2-server (amd64) only (host $HM_HOST, arch ${HM_ARCH:-$(hm_arch)})"
    python3 "$HF/topup/expand.py" ctlrerun "$L" || hm_die "topup/expand.py ctlrerun failed"
    hm_sha256 "$F/lanes/laneCTLKA.txt" >"$HM_OUT/TOPUP-LIST.sha256"
  else
    # the list: HM_TOPUP_LIST (the dispatch input topup_list, a file name in topup/lists) when it is set, else the host's own <host>.runs.tsv
    local name=${HM_TOPUP_LIST:-$HM_HOST.runs.tsv} list want have
    if [ -n "${HM_TOPUP_LIST:-}" ]; then
      [[ "$HM_TOPUP_LIST" =~ ^[a-z0-9][a-z0-9-]*\.runs\.tsv$ ]] || hm_die "HM_TOPUP_LIST must be the file name of a list in topup/lists, got: $HM_TOPUP_LIST"
    fi
    list=$HF/topup/lists/$name
    if [ -n "${HM_TOPUP_LIST:-}" ]; then
      { [ -f "$list" ] && [ ! -L "$list" ]; } || hm_die "mode topup: there is no list $list (HM_TOPUP_LIST)"
    else
      [ -f "$list" ] || hm_die "mode topup has no list for host $HM_HOST ($list)"
    fi
    want=$(awk -v p="harshfinal/topup/lists/$name" '$2 == p { print $1 }' "$HF/MANIFEST-CLUSTER.sha256")
    have=$(hm_sha256 "$list" | cut -d' ' -f1)
    { [ -n "$want" ] && [ "$want" = "$have" ]; } || hm_die "the list $list (sha256 $have) is not the one MANIFEST-CLUSTER.sha256 lists (${want:-no line})"
    if [ -n "${HM_TOPUP_LIST:-}" ]; then
      python3 "$HF/topup/expand.py" controls "$list" || hm_die "mode topup: $list holds close-after or D-shape runs without their control runs"
    fi
    python3 "$HF/topup/expand.py" topup "$list" "$L" || hm_die "topup/expand.py topup failed"
    cp "$list" "$HM_OUT/TOPUP-LIST.tsv"
    echo "$have  harshfinal/topup/lists/$name" >"$HM_OUT/TOPUP-LIST.sha256"
  fi
  cp "$L/EXPANDED.tsv" "$HM_OUT/TOPUP-EXPANDED.tsv"
}
# a fingerprint of every results directory of a FINAL of this commit on this host (names and contents): a top-up or a re-run must leave them as they were
final_fp() {
  local d f
  [ -n "${HM_BASE:-}" ] || return 0
  for d in "$HM_BASE"/final-"${HM_SHA:0:12}"-*/out; do
    [ -d "$d" ] || continue
    echo "$d $(find "$d" -type f | sort | while IFS= read -r f; do hm_sha256 "$f"; done | hm_sha256 | cut -d' ' -f1)"
  done
}
[ -z "$TOP" ] || { topup_prepare; final_fp >"$HM_OUT/FINAL-RESULTS-FINGERPRINT-before.txt"; }
[ "$BUDGET_MIN" -gt 0 ] && export HM_LOOP_DEADLINE=$(($(date +%s) + BUDGET_MIN * 60))
TREE_TEXT="X $HM_SHA tree $(git -C "$HM_S/final" rev-parse 'HEAD^{tree}' 2>/dev/null || echo unknown)"
export FINAL_TREE=$TREE_TEXT LOAD_LIMIT=$LIMIT LISTS=$L MASTER
mkdir -p "$HM_FACTS"
# the fixture watch: never in a dry run (no docker), unless a stand-in is given for a test
FW=${HM_FIXTURE_WATCH:-}
[ -n "$FW" ] || [ -n "${HM_DRY:-}" ] || FW=$HF/fixture-watch.sh
hm_log "run.sh $mode: cpus $(hm_cpu_facts), load arguments high=$HIGH low=$LOW alert=$ALERT assembler --load-limit $LIMIT; lists $L; results $R"
# the CPU count the load rule uses, written where the declaration can quote it; a mismatch stops the run before the first cell
{
  echo "host $(hostname -s) time $(date -u +%FT%TZ) mode $mode"
  echo "cpus: $(hm_cpu_facts)"
  echo "load rule arguments (CPUS = nproc): prefinal_results.py --load-limit $LIMIT; prefinal_watch.py --high $HIGH --low $LOW --alert $ALERT --minutes 10 (frozen default)"
  echo "a hang is excused only by a load reading above $LIMIT; ONE-WORKER at load above $HIGH for ten minutes while the Postgres lane runs, off below $LOW"
} >"$HM_OUT/LOAD-RULE.txt"
if ! hm_cpu_ok; then
  echo "nproc is below the online CPUs ($(hm_cpu_facts)): the run is stopped before the first cell" | tee "$HM_OUT/STOPPED-CPU-MISMATCH.txt"
  exit 1
fi

pids=()
runner=""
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

fail_row() { mkdir -p "$R"; printf '%s\t%s\n' "$(date -u +%FT%TZ)" "$*" >>"$R/FAIL-ROWS.txt"; }
assemble() {
  local rr=()
  [ -d "$R-alone" ] && rr=(--rerun-dir "$R-alone")
  "${ASM[@]}" "$R" "$L" "$MASTER" --tree "$TREE_TEXT" --load-limit "$LIMIT" "${rr[@]}" >"$HM_OUT/assemble.out" 2>&1
}
status_line() {
  local total done_n one="no" load1 fx=""
  total=$(cat "$L"/lane*.txt 2>/dev/null | grep -c .)
  done_n=$(grep -l -E '^rc=[0-9]+' "$R"/*.log 2>/dev/null | wc -l | tr -d ' ')
  [ -e "$R/ONE-WORKER" ] && one="yes"
  load1=$(uptime | sed 's/.*load averages: *//' | cut -d' ' -f1)
  [ -z "$FW" ] || fx=$("$FW" status 2>/dev/null)
  echo "STATUS $(date -u +%FT%TZ) load1=$load1 cpus=$CPUS cells_done=$done_n/$total one_worker=$one free_gib=$(hm_free_gib "$HM_RUN_DIR") hmrun_containers=$(docker ps --format '{{.Names}}' 2>/dev/null | grep -c '^hmrun-') $fx"
  [ -f "$R/WORKER-EVENTS.log" ] && echo "  last worker event: $(tail -1 "$R/WORKER-EVENTS.log")"
  [ -f "$R/ALERTS.log" ] && echo "  last alert: $(tail -1 "$R/ALERTS.log")"
}
new_fail_rows() { bash "$HF/failrows.sh" "$MASTER" "$R/FAIL-ROWS.txt"; }   # prints them and appends them, with the time, to $R/FAIL-ROWS.txt (uploaded with the results)
# The master table is built by ONE party at a time: the ticker (here) or the re-run loop, never both, because both rewrite RERUN-ALONE.txt (not atomically).
# While the loop runs, LOOP-RUNNING exists and the ticker only reads the master the loop wrote.
report_once() {
  status_line
  if [ -e "$HM_OUT/LOOP-RUNNING" ]; then [ -f "$MASTER" ] && head -n 30 "$MASTER"; new_fail_rows; return 0; fi
  mkdir "$HM_OUT/assemble.lock" 2>/dev/null || return 0
  if [ -e "$HM_OUT/LOOP-RUNNING" ]; then rmdir "$HM_OUT/assemble.lock"; return 0; fi
  if [ -d "$R" ] && assemble; then
    head -n 30 "$MASTER"
    new_fail_rows
  else
    echo "  (the master table could not be built yet: $(tail -1 "$HM_OUT/assemble.out" 2>/dev/null))"
  fi
  rmdir "$HM_OUT/assemble.lock"
}
# a fixture that died, a Postgres that failed inside its container, a full tmpfs or Docker disk
watch_fixtures() {
  [ -n "$FW" ] || return 0
  [ -e "$HM_OUT/VOID-PENDING" ] || [ -e "$HM_OUT/STOP-REQUESTED" ] && return 0
  local out rc
  out=$("$FW" check "$HM_OUT" 2>&1); rc=$?
  case "$rc" in
    3)
      echo "$out"
      printf '%s\n' "$out" | grep '^VOID' | head -1 >"$HM_OUT/VOID-PENDING"
      fail_row "$(printf '%s' "$out" | head -1): the cells in flight and the cells since are void and run again (both logs kept)"
      # the re-run loop too (it would go on with its next rounds against the dead fixture), and the cells in flight
      pkill -f "$HF/final-rerun-loop.sh" 2>/dev/null
      pkill -f "$FH/(prefinal_run.py|runlane.sh|cell.sh)" 2>/dev/null
      docker ps -q --filter name=hmrun- 2>/dev/null | xargs -r docker kill >/dev/null 2>&1 || true
      ;;
    4)
      echo "$out"
      printf '%s\n' "$out" | head -1 >"$HM_OUT/STOP-REQUESTED"
      cp "$HM_OUT/STOP-REQUESTED" "$HM_OUT/STOPPED-BY-DISK.txt"
      fail_row "$(printf '%s' "$out" | head -1): the run is stopped between cells, the cells in flight finish, what exists is uploaded"
      pkill -9 -f "$FH/prefinal_run.py" 2>/dev/null
      ;;
  esac
  return 0
}
ticker() {
  local free n=0 step every
  step=$TICK; [ "$WATCH" -lt "$step" ] && step=$WATCH
  every=$((TICK / step)); [ "$every" -ge 1 ] || every=1
  while true; do
    sleep "$step"
    n=$((n + 1))
    watch_fixtures
    free=$(hm_free_gib "$HM_RUN_DIR")
    if [ "$free" -lt "$MIN_VOID_GIB" ]; then
      echo "free disk $free GiB is below $MIN_VOID_GIB GiB: the run is void (disk), stopping" | tee "$HM_OUT/VOID-DISK-LOW.txt"
      fail_row "free disk $free GiB is below $MIN_VOID_GIB GiB: the run is void (disk) and stopped"
      kill -TERM $$
    fi
    [ $((n % every)) -eq 0 ] && report_once
  done
}
watcher() {
  while [ ! -e "$R/load.log" ]; do sleep 5; done
  cp "$HM_OUT/LOAD-RULE.txt" "$R/LOAD-RULE.txt" 2>/dev/null
  exec python3 "$FH/prefinal_watch.py" --results "$R" --lists "$L" --master "$HM_OUT/watcher-master-unused.md" --no-master \
    --tree "$TREE_TEXT" --high "$HIGH" --low "$LOW" --alert "$ALERT"
}

# phases: `resume` continues in the same results directory after a void (phase 1 with FINAL_RESUME=1: cells whose log ends with rc= are skipped, the others run again)
phases_final() {
  if [ "${1:-}" = resume ]; then FINAL_RESUME=1 bash "$FH/run_final.sh" 1 "$R"; else bash "$FH/run_final.sh" 1 "$R"; fi &&
    bash "$FH/run_final.sh" 2 "$R" && bash "$FH/run_final.sh" 3 "$R" && bash "$FH/run_final.sh" 4 "$R"
}
# The smoke runs the frozen runner on its own lists. The lane files, flags and worker counts are those of run_final.sh (tests/ compares them).
phases_smoke() {
  local fresh="--fresh"
  if [ "${1:-}" = resume ]; then fresh=""; echo "SMOKE resumed $(date -u +%FT%TZ)" >>"$MARK"
  else
    [ -e "$MARK" ] && { echo "smoke refused: $MARK exists"; return 1; }
    [ -d "$R" ] && [ -n "$(ls -A "$R")" ] && { echo "smoke refused: $R is not empty"; return 1; }
    echo "SMOKE phase 1 started $(date -u +%FT%TZ) results $R lists $L binaries bin-final* manifest sha256 $(hm_sha256 "$HF/MANIFEST-CLUSTER.sha256" | cut -d' ' -f1)" >"$MARK"
  fi
  run() { python3 "$FH/prefinal_run.py" final "$L" "$R" "$@"; }
  # shellcheck disable=SC2086  # $fresh is --fresh or nothing
  run laneA.txt laneB.txt laneC.txt laneD.txt laneDR.txt laneDS.txt laneK1.txt laneK1R.txt laneK2.txt laneKA.txt laneKAR.txt laneKSTM.txt laneMC5M.txt laneSTM.txt --workers 2 $fresh --skip -pb- &&
    run laneC.txt laneSTM.txt --workers 1 --only -pb- &&
    run laneCTLKA.txt laneCTLD.txt --workers 2 &&
    run laneKAH.txt --workers 2
}
# The supplementary run: the lane files of supp/lists (the frozen names KAR, KA, KAH), the binary set bin-amended, two workers, one phase.
phases_supp() {
  local fresh="--fresh"
  if [ "${1:-}" = resume ]; then fresh=""; echo "SUPPLEMENTARY resumed $(date -u +%FT%TZ)" >>"$MARK"
  else
    [ -e "$MARK" ] && { echo "supplementary run refused: $MARK exists"; return 1; }
    [ -d "$R" ] && [ -n "$(ls -A "$R")" ] && { echo "supplementary run refused: $R is not empty"; return 1; }
    echo "SUPPLEMENTARY phase 1 started $(date -u +%FT%TZ) results $R lists $L binaries bin-amended* manifest sha256 $(hm_sha256 "$HF/MANIFEST-CLUSTER.sha256" | cut -d' ' -f1)" >"$MARK"
  fi
  # shellcheck disable=SC2086  # $fresh is --fresh or nothing
  python3 "$FH/prefinal_run.py" amended "$L" "$R" laneKAR.txt laneKA.txt laneKAH.txt --workers 2 $fresh
}
# The top-up and the control re-run: the lane files of $L (the repetition cells), the binary set bin-final* of this run, two workers; the -pb- runs (hang class) alone
# on one worker, last, as phase 2 of the FINAL; the load watcher and the ONE-WORKER rule are the FINAL's (they are started by this script for $R).
phases_top() {
  local fresh="--fresh" tag
  tag=$(echo "$mode" | tr '[:lower:]' '[:upper:]')
  if [ "${1:-}" = resume ]; then fresh=""; echo "$tag resumed $(date -u +%FT%TZ)" >>"$MARK"
  else
    [ -e "$MARK" ] && { echo "$mode refused: $MARK exists"; return 1; }
    [ -d "$R" ] && [ -n "$(ls -A "$R")" ] && { echo "$mode refused: $R is not empty"; return 1; }
    echo "$tag phase 1 started $(date -u +%FT%TZ) results $R lists $L binaries bin-final* manifest sha256 $(hm_sha256 "$HF/MANIFEST-CLUSTER.sha256" | cut -d' ' -f1)" >"$MARK"
  fi
  # shellcheck disable=SC2086  # $fresh is --fresh or nothing
  python3 "$FH/prefinal_run.py" final "$L" "$R" --workers 2 $fresh --skip -pb- &&
    python3 "$FH/prefinal_run.py" final "$L" "$R" --workers 1 --only -pb-
}
run_phases() {  # fresh | resume
  case "$mode" in
    final) phases_final "$1" & ;;
    topup | ctlrerun) phases_top "$1" & ;;
    supplementary) phases_supp "$1" & ;;
    *) phases_smoke "$1" & ;;
  esac
  runner=$!; pids+=("$runner")
  wait "$runner"; prc=$?
  hm_log "the phases ended with exit $prc"
}

# the frozen void rule for a fixture that died or restarted: the cells in flight (and the cells since) are void, their logs are kept, they run again
handle_void() {
  local line fixture epoch reason voided
  line=$(head -1 "$HM_OUT/VOID-PENDING")
  read -r _ fixture epoch reason <<<"$line"
  hm_log "VOID: $line"
  docker ps -q --filter name=hmrun- 2>/dev/null | xargs -r docker kill >/dev/null 2>&1 || true
  [ -z "$runner" ] || kill_tree "$runner"
  [ -z "${lp:-}" ] || kill_tree "$lp"
  # the results directory AND every re-run directory (the merged one and each round's): a cell of the loop that ran against the dead fixture is void as well
  voided=""
  for d in "$R" "$R-alone" "$R"-alone-*; do
    [ -d "$d" ] || continue
    voided="$voided $("$FW" void "$d" "$L" "$fixture" "$epoch" "$reason" "$R/FAIL-ROWS.txt" | tr '\n' ' ')"
  done
  echo "$(date -u +%FT%TZ) $line; voided: ${voided:-none}" >>"$HM_OUT/VOID-EVENTS.txt"
  hm_log "voided cells: ${voided:-none}"
  if [ "$(docker inspect -f '{{.State.Running}}' "$fixture" 2>/dev/null)" != true ] && ! "$FW" restart "$fixture"; then
    echo "fixture $fixture could not be started again" >"$HM_OUT/VOID-FIXTURE.txt"; fail_row "fixture $fixture could not be started again: the run is void"
    return 1
  fi
  mv "$HM_OUT/VOID-PENDING" "$HM_OUT/VOID-PENDING.handled-$attempt"
  return 0
}

finish() {  # exit code
  local rc=$1 c out
  stop_all
  if [ -d "$R" ]; then
    if ! assemble; then
      { echo "the last assembly of the master table FAILED at $(date -u +%FT%TZ): MASTER.md in this area (if any) is from an earlier tick, not from the end of the run"; tail -n 20 "$HM_OUT/assemble.out"; } >"$HM_OUT/ASSEMBLE-FAILED.txt"
      fail_row "the last assembly of the master table failed: MASTER.md is stale (see ASSEMBLE-FAILED.txt)"
      rc=1
    fi
  fi
  # a top-up of the host lists (no topup_list): the one line about its close-after and D-shape rows goes on top of the master tables, after the
  # assembler wrote them (topup/note.sh; the frozen assembler is not touched), so it also heads the job summary below
  if [ "$mode" = topup ] && [ -z "${HM_TOPUP_LIST:-}" ] && [ -f "$MASTER" ]; then
    bash "$HF/topup/note.sh" "$MASTER" || hm_log "topup/note.sh could not put its line on top of $MASTER"
  fi
  if [ -f "$MASTER" ]; then
    head -n 80 "$MASTER"
    new_fail_rows
    { echo "### final run, $mode on $(hostname -s): the head of the master table"; echo '```'; head -n 60 "$MASTER"; echo '```'; } >>"${GITHUB_STEP_SUMMARY:-/dev/null}"
  fi
  if [ -s "$R/FAIL-ROWS.txt" ]; then { echo "### FAIL rows (the file $R/FAIL-ROWS.txt, in the artifact)"; echo '```'; tail -n 40 "$R/FAIL-ROWS.txt"; echo '```'; } >>"${GITHUB_STEP_SUMMARY:-/dev/null}"; fi
  if [ -n "$TOP" ]; then
    # the listing of every results directory of this run (names, sizes, hashes) and the proof that the FINAL's results are as they were
    {
      echo "results directories of this run, $(date -u +%FT%TZ)"
      for c in "$R" "$R"-alone "$R"-alone-*; do [ -d "$c" ] && { echo "== $c"; ls -la "$c"; }; done
    } >"$HM_OUT/RESULTS-LISTING.txt" 2>&1
    (cd "$R" 2>/dev/null && hm_sha256 ./*.log) >"$HM_OUT/RESULTS-LOGS.sha256" 2>/dev/null
    final_fp >"$HM_OUT/FINAL-RESULTS-FINGERPRINT-after.txt"
    if cmp -s "$HM_OUT/FINAL-RESULTS-FINGERPRINT-before.txt" "$HM_OUT/FINAL-RESULTS-FINGERPRINT-after.txt"; then
      echo "the FINAL's results directories ($(wc -l <"$HM_OUT/FINAL-RESULTS-FINGERPRINT-after.txt" | tr -d ' ')) are byte-identical to what they were before this run" >"$HM_OUT/FINAL-RESULTS-UNTOUCHED.txt"
    else
      echo "the FINAL's results changed during this run (see the two FINGERPRINT files)" >"$HM_OUT/FINAL-RESULTS-CHANGED.txt"; fail_row "the FINAL's results changed during this run"; rc=1
    fi
  fi
  cp /proc/sys/kernel/random/boot_id "$HM_FACTS/boot-id-end.txt" 2>/dev/null || true
  if [ -f "$HM_FACTS/boot-id-start.txt" ] && ! cmp -s "$HM_FACTS/boot-id-start.txt" "$HM_FACTS/boot-id-end.txt"; then
    echo "boot id changed during the run: the run is void (host reboot)" | tee "$HM_OUT/VOID-REBOOT.txt"; fail_row "boot id changed: the run is void (host reboot)"; rc=1
  fi
  {
    echo "time $(date -u +%FT%TZ)"; docker ps -a --format '{{.Names}} {{.Image}} {{.Status}}' | sort
    for c in hm-pg hm-mc hm-mc2 hm-redis hm-valkey hm-rcl; do
      echo "$c oom=$(docker inspect -f '{{.State.OOMKilled}}' "$c" 2>&1) restarts=$(docker inspect -f '{{.RestartCount}}' "$c" 2>&1) running=$(docker inspect -f '{{.State.Running}}' "$c" 2>&1)"
    done
    echo "pg_database_size at end: $(docker exec hm-pg psql -U postgres -Atc "select pg_database_size('postgres')" 2>&1) bytes"
    echo "fixture figures: $([ -z "$FW" ] || "$FW" status 2>&1)"
    df -h "$HM_RUN_DIR" | tail -1
  } >"$HM_FACTS/fixtures-end-$HM_TAG.txt" 2>&1
  if grep -q -E 'oom=true|running=false' "$HM_FACTS/fixtures-end-$HM_TAG.txt"; then
    echo "a fixture was OOM-killed or is not running at the end: the cells since are void" | tee "$HM_OUT/VOID-FIXTURE.txt"; fail_row "a fixture was OOM-killed or is not running at the end: the cells since are void"; rc=1
  fi
  # a last look for a Postgres that failed inside its container since the last check
  if [ -n "$FW" ] && [ ! -e "$HM_OUT/VOID-PENDING" ]; then
    out=$("$FW" check "$HM_OUT" 2>&1); [ $? -eq 3 ] && { echo "$out" | tee "$HM_OUT/VOID-FIXTURE.txt"; fail_row "$(echo "$out" | head -1): the cells since are void"; rc=1; }
  fi
  [ ! -e "$HM_OUT/VOID-PENDING" ] || { cp "$HM_OUT/VOID-PENDING" "$HM_OUT/VOID-FIXTURE.txt"; rc=1; }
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
attempt=0; prc=0
if [ "$mode" != rerun ]; then
  watcher >>"$HM_OUT/watcher.log" 2>&1 & pids+=($!)
  run_phases fresh
  while [ -e "$HM_OUT/VOID-PENDING" ]; do
    attempt=$((attempt + 1))
    if [ "$attempt" -gt 3 ]; then echo "a fixture failed more than three times" >"$HM_OUT/RUNNER-FAILED.txt"; break; fi
    handle_void || break
    run_phases resume
  done
  if [ -e "$HM_OUT/STOP-REQUESTED" ]; then
    hm_log "stopped between cells (disk): waiting for the cells in flight, up to ten minutes"
    for _ in $(seq 1 120); do [ -z "$(docker ps -q --filter name=hmrun- 2>/dev/null)" ] && break; sleep 5; done
    echo "stopped by disk: $(cat "$HM_OUT/STOP-REQUESTED")" >"$HM_OUT/RUNNER-FAILED.txt"
  elif [ "$prc" -ne 0 ] && [ ! -e "$HM_OUT/RUNNER-FAILED.txt" ]; then echo "the runner exited $prc" >"$HM_OUT/RUNNER-FAILED.txt"; fi
else
  bash "$HF/build.sh" check || finish 1
fi
rounds=8; pause=${HM_LOOP_PAUSE:-900}
[ "$mode" = smoke ] && { rounds=1; pause=0; }
if [ -z "${HM_NO_LOOP:-}" ] && [ "$mode" != supplementary ] && [ -e "$MARK" ] && [ ! -e "$HM_OUT/STOP-REQUESTED" ] && [ ! -e "$HM_OUT/RUNNER-FAILED.txt" ]; then
  # from here the loop is the only one that builds the master table (and rewrites RERUN-ALONE.txt)
  touch "$HM_OUT/LOOP-RUNNING"
  while [ -d "$HM_OUT/assemble.lock" ]; do sleep 2; done
  while true; do
    bash "$HF/final-rerun-loop.sh" "$R" "$rounds" "$pause" & lp=$!
    pids+=("$lp")
    wait "$lp"; hm_log "the re-run loop ended with exit $?"
    [ -e "$HM_OUT/VOID-PENDING" ] || break
    attempt=$((attempt + 1))
    if [ "$attempt" -gt 3 ]; then echo "a fixture failed more than three times" >"$HM_OUT/RUNNER-FAILED.txt"; break; fi
    handle_void || break
    # the rounds the loop wrote against the dead fixture are voided; the loop starts again under a NEW round prefix, so none of its finished cells is skipped
    export HM_LOOP_TAG="$HM_TAG-v$attempt"
  done
fi
rc=0
[ -e "$HM_OUT/RUNNER-FAILED.txt" ] && rc=1
finish "$rc"
