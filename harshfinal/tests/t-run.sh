#!/bin/bash
# shellcheck disable=SC2015,SC1091,SC2016,SC2329,SC2034,SC2086,SC2031,SC2030,SC1090,SC2153,SC2012,SC2013  # tests: `a && ok || fail` chains
# run.sh end to end in dry mode (no docker; a stand-in for the fixture watch where a test needs one):
#   F1  mode=rerun re-runs the INCONCLUSIVE hang rows of the newest final of the commit, into NEW round directories (a second dispatch re-runs them again)
#   F3  a fixture that dies voids the cells in flight (logs kept, cells run again) and is visible; a full tmpfs stops the run between cells
#   F5  nproc below the online CPUs stops the run before the first cell; the CPU facts and the load arguments are written to a file
#   S5  a failed final assembly is marked
# shellcheck source=common.sh
. "$(dirname "${BASH_SOURCE[0]}")/common.sh"
echo "t-run: run.sh in dry mode"
export HM_DRY=1 HM_DRY_SECS=1 HM_GATE_POLL=1 HM_TICK_SECONDS=100000 HM_LOOP_PAUSE=0 GITHUB_RUN_ID=91 GITHUB_RUN_ATTEMPT=1
SHA=0123456789abcdef0123456789abcdef01234567
ORIG_PATH=$PATH
newrun() {  # name: a fresh run directory with paths.sh's variables
  W=$T/$1; mkdir -p "$W/home"
  export HOME=$W/home HM_BASE=$W/home/harsh-matrix-final HM_MODE=smoke HM_SHA=$SHA
  : >"$W/env"; GITHUB_ENV=$W/env bash "$HF/paths.sh" >/dev/null 2>&1
  set -a; . "$W/env"; set +a
  export HM_SHA=$SHA GITHUB_STEP_SUMMARY=$W/summary HM_TAG=$1; PATH=$ORIG_PATH
}
mkres() {  # dir load-reading: the two -pb- logs of lane C with a hang, as t-rerun.sh makes them
  local R=$1 ld=$2 b
  mkdir -p "$R"
  for b in norace race; do
    { echo "HMKIND driver=pg mode=bare kind=hang calls=1000 failed=500 other=0 okChecks=0 WRONG=0 panics=0 hangs=1 slow=0 overshoot_ms_p50=1.00 p90=1.00 p99=1.00 max=1.00"
      echo "HM HANG [hang] a call did not return"
      echo "HM driver=pg mode=bare engine=none kinds=hang calls=1000 failed=500 other=0 okChecks=0 WRONG=0 panics=0 hangs=1 slow=0 httpfail=0 load=8 secs=86 race=false"
      echo "rc=1"; } >"$R/pg-native-bare-pb-$b.log"
    printf 'CELL pg-native-bare-pb-%s START 10:00:00 | %s 9 9\nCELL pg-native-bare-pb-%s END 10:10:00 | %s 9 9\n' "$b" "$ld" "$b" "$ld" >>"$R/load.log"
  done
}

# ---------- F5: CPU facts
newrun F5
mkdir -p "$W/fake"; printf '#!/bin/bash\necho 2\n' >"$W/fake/nproc"; chmod +x "$W/fake/nproc"
online=$(getconf _NPROCESSORS_ONLN)
if [ "$online" -gt 2 ]; then
  PATH="$W/fake:$PATH" bash "$HF/run.sh" smoke >"$W/run.out" 2>&1; r=$?
  [ "$r" = 1 ] && [ -s "$HM_OUT/STOPPED-CPU-MISMATCH.txt" ] && [ ! -e "$HM_R" ] && ok "F5: nproc (2) below the online CPUs ($online): the run stops before the first cell (no results directory), with a file saying why" || fail "F5: exit $r: $(tail -3 "$W/run.out")"
  grep -q 'nproc=2' "$HM_OUT/LOAD-RULE.txt" && ok "F5: LOAD-RULE.txt is written even then, with nproc and the online count" || fail "F5: LOAD-RULE.txt"
  PATH="$W/fake:$PATH" HM_MODE=smoke bash "$HF/verify.sh" >/dev/null 2>&1 && fail "F5: verify.sh accepted nproc below online" || ok "F5: verify.sh refuses it too (before docker, images and fixtures)"
  PATH="$W/fake:$PATH" HM_MODE=probe HM_MIN_FREE_GIB=0 bash "$HF/verify.sh" >/dev/null 2>&1; [ -e "$HM_FACTS/manifest-check.txt" ] && grep -q 'WARNING: nproc' "$HM_FACTS/manifest-check.txt" && ok "F5: a probe only records the mismatch" || fail "F5: probe mismatch"
else echo "  SKIP the container has $online CPU: the nproc mismatch cannot be shown"; fi
newrun F5b
HM_TICK_SECONDS=100000 bash "$HF/run.sh" smoke >"$W/run.out" 2>&1; r=$?
n=$(nproc); low=$(awk -v c="$n" 'BEGIN { printf "%g", 0.8 * c }')
grep -q "prefinal_results.py --load-limit $n" "$HM_OUT/LOAD-RULE.txt" && grep -q -- "--high $n --low $low --alert $n" "$HM_OUT/LOAD-RULE.txt" && grep -q "nproc=$n online=" "$HM_OUT/LOAD-RULE.txt" && ok "F5: LOAD-RULE.txt has the host, nproc, the online CPUs and the load arguments ($n, $low)" || fail "F5: LOAD-RULE.txt: $(cat "$HM_OUT/LOAD-RULE.txt")"
[ -s "$HM_R/LOAD-RULE.txt" ] && ok "F5: the file is also in the results directory (copied once phase 1 has started)" || fail "F5: not in the results directory"
[ "$r" = 0 ] && ok "F5/S5: a normal dry smoke exits 0 and leaves no ASSEMBLE-FAILED.txt" && [ ! -e "$HM_OUT/ASSEMBLE-FAILED.txt" ] || fail "F5b: exit $r"

# ---------- S5: the last assembly fails
newrun S5
mkdir -p "$W/bin"; printf '#!/bin/bash\nfor a in "$@"; do case "$a" in *prefinal_results.py) echo "assembler broke" >&2; exit 1;; esac; done\nexec /usr/bin/python3 "$@"\n' >"$W/bin/python3"; chmod +x "$W/bin/python3"
PATH="$W/bin:$PATH" bash "$HF/run.sh" smoke >"$W/run.out" 2>&1; r=$?
[ "$r" = 1 ] && [ -s "$HM_OUT/ASSEMBLE-FAILED.txt" ] && grep -q 'FAILED' "$HM_OUT/ASSEMBLE-FAILED.txt" && ok "S5: a failed last assembly writes ASSEMBLE-FAILED.txt and the run exits 1" || fail "S5: exit $r"
grep -q 'master table failed' "$HM_R/FAIL-ROWS.txt" && ok "S5: and a line in FAIL-ROWS.txt says MASTER.md is stale" || fail "S5: FAIL-ROWS"

# ---------- F3: a fixture dies in the middle of the run
cat >"$T/fw.sh" <<'FW'
#!/bin/bash
case "$1" in
  check) n=$(cat "$FW_N" 2>/dev/null || echo 0); n=$((n + 1)); echo $n >"$FW_N"
         [ "$n" = "${FW_VOID_AT:-0}" ] && { echo "VOID hm-pg $([ -n "${FW_SINCE_AGO:-}" ] && echo $(( $(date +%s) - FW_SINCE_AGO )) || echo 1) test: the container hm-pg is not running"; exit 3; }
         [ "$n" = "${FW_STOP_AT:-0}" ] && { echo "STOP the Postgres tmpfs is 90% full (limit 85%)"; exit 4; }
         exit 0 ;;
  status) echo "pg_tmpfs_pct=12 docker_root_free_gib=99" ;;
  restart) echo "restarted $2" >>"$FW_N.restarts"; exit 0 ;;
  void) exec bash "$HF_REAL/fixture-watch.sh" "$@" ;;
esac
FW
chmod +x "$T/fw.sh"
newrun F3
export HM_FIXTURE_WATCH=$T/fw.sh FW_N=$W/fw.n HF_REAL=$HF HM_FIXTURE_WATCH_SECONDS=1 FW_VOID_AT=9 FW_STOP_AT=0
bash "$HF/run.sh" smoke >"$W/run.out" 2>&1; r=$?
voids=$(ls "$HM_R"/*.log.void-* 2>/dev/null | wc -l)
[ "$voids" -ge 1 ] && ok "F3: the cells that used the dead fixture and had run since are void: $voids log(s) kept as .log.void-N" || fail "F3: no void logs: $(tail -5 "$W/run.out")"
[ -e "$HM_OUT/VOID-PENDING.handled-1" ] && [ -s "$HM_OUT/VOID-EVENTS.txt" ] && ok "F3: the event is a file in the results area (VOID-EVENTS.txt) and was handled" || fail "F3: no VOID-EVENTS.txt"
grep -q 'VOID hm-pg' "$HM_R/FAIL-ROWS.txt" && grep -q 'VOID cell .*log is kept as' "$HM_R/FAIL-ROWS.txt" && ok "F3: FAIL-ROWS.txt names the event and every voided cell" || fail "F3: FAIL-ROWS: $(cat "$HM_R/FAIL-ROWS.txt" 2>&1 | head -3)"
[ -s "$W/fw.n.restarts" ] && ok "F3: the dead fixture was started again" || fail "F3: no restart"
done_n=$(grep -l -x 'rc=0' "$HM_R"/*.log 2>/dev/null | wc -l)
[ "$done_n" = "$(cat "$HF"/smoke/lists/lane*.txt | grep -c .)" ] && ok "F3: after the void every smoke cell has a finished log again (the voided cells ran again)" || fail "F3: $done_n cells finished"
for f in "$HM_R"/*.log.void-1; do [ -e "$f" ] && grep -q 'rc=0' "${f%.void-1}" && ok "F3: both logs exist for a voided cell: $(basename "$f") and $(basename "${f%.void-1}")" && break; done
[ "$r" = 0 ] && ok "F3: the run ends normally after a handled void (the void is visible, not fatal)" || fail "F3: exit $r"
# a full tmpfs: the runner stops between cells, the run is marked, nothing is lost
newrun F3b
export FW_N=$W/fw.n FW_VOID_AT=0 FW_STOP_AT=6
bash "$HF/run.sh" smoke >"$W/run.out" 2>&1; r=$?
[ "$r" = 1 ] && [ -s "$HM_OUT/STOPPED-BY-DISK.txt" ] && grep -q 'tmpfs is 90% full' "$HM_R/FAIL-ROWS.txt" && ok "F3: tmpfs at 90%: the run stops (exit 1), STOPPED-BY-DISK.txt and a FAIL row say why" || fail "F3b: exit $r: $(tail -4 "$W/run.out")"
n=$(grep -l -x 'rc=0' "$HM_R"/*.log 2>/dev/null | wc -l); [ "$n" -ge 1 ] && [ "$n" -lt "$(cat "$HF"/smoke/lists/lane*.txt | grep -c .)" ] && ok "F3: it stopped between cells: $n of the cells finished, the rest never started" || fail "F3b: $n cells"
[ ! -e "$HM_OUT/LOOP-RUNNING" ] && ok "F3: no re-run loop after a stop by disk" || fail "F3b: loop ran"
unset HM_FIXTURE_WATCH FW_N FW_VOID_AT FW_STOP_AT HM_FIXTURE_WATCH_SECONDS

# ---------- F1: mode=rerun re-runs the INCONCLUSIVE hang rows, into new round directories
export HM_DRY_SECS=0
newrun F1; export HM_MODE=rerun
mkdir -p "$HM_OUT" "$HM_S"
for b in bin-final bin-final-d bin-final-ctl-ca bin-final-ctl-d; do mkdir -p "$HM_S/$b"; echo "$b hm" >"$HM_S/$b/hm.test"; echo "$b race" >"$HM_S/$b/hm-race.test"; done
(cd "$HM_S" && sha256sum bin-final/hm.test bin-final/hm-race.test bin-final-d/hm.test bin-final-d/hm-race.test bin-final-ctl-ca/hm.test bin-final-ctl-ca/hm-race.test bin-final-ctl-d/hm.test bin-final-ctl-d/hm-race.test | sort -k2) >"$HM_OUT/BINARIES.sha256"
mkres "$HM_R" 20.0; echo "FINAL phase 1 (fake)" >"$HM_R.FINAL-RUN.txt"
python3 "$FH/prefinal_results.py" "$HM_R" "$F/lanes" "$T/m-before.md" --tree t --load-limit 8 >/dev/null 2>&1
n0=$(grep -c . "$HM_R/RERUN-ALONE.txt"); [ "$n0" -ge 2 ] && ok "F1: the fake final has $n0 INCONCLUSIVE hang rows to re-run (load 20, limit 8)" || fail "F1: setup: $n0"
HM_TAG=A HM_NO_FIXTURE_WATCH=1 bash "$HF/run.sh" rerun >"$W/runA.out" 2>&1; r=$?
[ -d "$HM_R-alone-A-r1" ] && grep -q 'DRY START pg-native-bare-pb-norace' "$HM_R-alone-A-r1/dry.log" && ok "F1: dispatch A re-ran the hang rows alone, in a NEW round directory (results-alone-A-r1)" || fail "F1: dispatch A: $(tail -5 "$W/runA.out")"
# the hang comes back (put it back into the merged re-run directory), a second dispatch must run again
{ echo "HM HANG [hang] again"; echo "HM driver=pg mode=bare engine=none kinds=hang calls=1 failed=1 other=0 okChecks=0 WRONG=0 panics=0 hangs=1 slow=0 httpfail=0 load=8 secs=86 race=false"; echo "HMKIND driver=pg mode=bare kind=hang calls=1000 failed=500 other=0 okChecks=0 WRONG=0 panics=0 hangs=1 slow=0 overshoot_ms_p50=1.00 p90=1.00 p99=1.00 max=1.00"; echo "rc=1"; } >"$HM_R-alone/pg-native-bare-pb-norace.log"
{ { echo "HMKIND driver=pg mode=bare kind=hang calls=1000 failed=500 other=0 okChecks=0 WRONG=0 panics=0 hangs=1 slow=0 overshoot_ms_p50=1.00 p90=1.00 p99=1.00 max=1.00"; echo "HM HANG [hang] again"; echo "rc=1"; } >"$HM_R-alone/pg-native-bare-pb-race.log"; }
printf 'CELL pg-native-bare-pb-norace START 11:00:00 | 22.0 9 9\nCELL pg-native-bare-pb-norace END 11:10:00 | 22.0 9 9\nCELL pg-native-bare-pb-race START 11:00:00 | 22.0 9 9\nCELL pg-native-bare-pb-race END 11:10:00 | 22.0 9 9\n' >"$HM_R-alone/load.log"
HM_TAG=B HM_NO_FIXTURE_WATCH=1 bash "$HF/run.sh" rerun >"$W/runB.out" 2>&1; r=$?
[ -d "$HM_R-alone-B-r1" ] && grep -q 'DRY START pg-native-bare-pb-norace' "$HM_R-alone-B-r1/dry.log" && ok "F1: dispatch B (mode=rerun again) re-ran them AGAIN into results-alone-B-r1: before, the old round directory made it a no-op" || fail "F1: dispatch B re-ran nothing: $(tail -6 "$W/runB.out")"
[ -d "$HM_R-alone-A-r1" ] && ok "F1: the round directory of dispatch A is untouched" || fail "F1: A gone"
# the old behaviour, shown: the same loop with the same tag a second time skips the finished cells
{ echo "HMKIND driver=pg mode=bare kind=hang calls=1000 failed=500 other=0 okChecks=0 WRONG=0 panics=0 hangs=1 slow=0 overshoot_ms_p50=1.00 p90=1.00 p99=1.00 max=1.00"; echo "HM HANG [hang] again"; echo "rc=1"; } >"$HM_R-alone/pg-native-bare-pb-norace.log"
printf 'CELL pg-native-bare-pb-norace START 12:00:00 | 22.0 9 9\nCELL pg-native-bare-pb-norace END 12:10:00 | 22.0 9 9\n' >"$HM_R-alone/load.log"
c0=$(grep -c 'DRY START' "$HM_R-alone-B-r1/dry.log")
HM_TAG=B HM_NO_FIXTURE_WATCH=1 bash "$HF/run.sh" rerun >"$W/runB2.out" 2>&1
c1=$(grep -c 'DRY START' "$HM_R-alone-B-r1/dry.log"); [ "$c1" = "$c0" ] && ok "F1: (why the tag matters) the same tag twice re-runs nothing: the frozen runner skips cells whose log ends with rc=" || fail "F1: same tag ran again"
# ---------- F3 (a): a database dies WHILE THE RE-RUN LOOP RUNS
export HM_DRY_SECS=4 HM_FIXTURE_WATCH=$T/fw.sh HF_REAL=$HF HM_FIXTURE_WATCH_SECONDS=1
newrun F3L; export HM_MODE=rerun HM_TAG=L
mkdir -p "$HM_OUT" "$HM_S"
for b in bin-final bin-final-d bin-final-ctl-ca bin-final-ctl-d; do mkdir -p "$HM_S/$b"; echo "$b hm" >"$HM_S/$b/hm.test"; echo "$b race" >"$HM_S/$b/hm-race.test"; done
(cd "$HM_S" && sha256sum bin-final/hm.test bin-final/hm-race.test bin-final-d/hm.test bin-final-d/hm-race.test bin-final-ctl-ca/hm.test bin-final-ctl-ca/hm-race.test bin-final-ctl-d/hm.test bin-final-ctl-d/hm-race.test | sort -k2) >"$HM_OUT/BINARIES.sha256"
mkres "$HM_R" 20.0; echo "FINAL phase 1 (fake)" >"$HM_R.FINAL-RUN.txt"
export FW_N=$W/fw.n FW_VOID_AT=7 FW_STOP_AT=0 FW_SINCE_AGO=3   # the dead fixture died 3 s ago: the old fake results in R are not void, the loop's cells are
bash "$HF/run.sh" rerun >"$W/run.out" 2>&1; r=$?
voidlogs=$(ls "$HM_R"-alone-L-r*/*.log.void-* "$HM_R"-alone/*.log.void-* 2>/dev/null | wc -l)
[ "$voidlogs" -ge 1 ] && ok "F3: a death during the loop voids the loop's cells too: $voidlogs log(s) in the re-run directories kept as .log.void-N" || fail "F3(a): no void logs in the loop's directories: $(tail -6 "$W/run.out")"
[ -d "$HM_R-alone-L-v1-r1" ] && grep -q 'DRY START pg-native-bare-pb-norace' "$HM_R-alone-L-v1-r1/dry.log" && ok "F3: the loop started again under a NEW round prefix (results-alone-L-v1-r1) and re-ran the cells, instead of skipping them as finished" || fail "F3(a): no new round directory"
grep -q 'VOID cell .*results-alone' "$HM_R/FAIL-ROWS.txt" && ok "F3: FAIL-ROWS.txt names the voided cells of the loop's directories" || fail "F3(a): FAIL-ROWS: $(head -4 "$HM_R/FAIL-ROWS.txt" 2>&1)"
[ "$r" = 0 ] && ! grep -q 'hang under load' "$HM_OUT/MASTER.md" && ok "F3: after the restart the hang rows are cleared by the new round, and the run ends 0" || fail "F3(a): exit $r"
unset HM_FIXTURE_WATCH FW_N FW_VOID_AT FW_STOP_AT FW_SINCE_AGO HM_FIXTURE_WATCH_SECONDS; export HM_DRY_SECS=0
# F2, static: the loop runs the round's own copy of the list; the ticker does not assemble while the loop does
grep -q 'RERUN-ALONE.\$TAG.round\$n.txt" --workers 1' "$HF/final-rerun-loop.sh" && ok "F2: the loop's runner reads the round's own copy of the list, not RERUN-ALONE.txt" || fail "F2: loop list"
grep -q 'LOOP-RUNNING' "$HF/run.sh" && grep -q 'assemble.lock' "$HF/run.sh" && ok "F2: the ticker and the loop never assemble at the same time (LOOP-RUNNING flag, assemble.lock)" || fail "F2: lock"
summary
