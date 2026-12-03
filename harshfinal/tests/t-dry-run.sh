#!/bin/bash
# shellcheck disable=SC2015,SC1091,SC2016,SC2329,SC2034,SC2086,SC2031,SC2030,SC1090,SC2153,SC2012  # tests: `a && ok || fail` chains, sourced helpers, stub text, subshell-local functions
# The frozen runner on Linux in dry mode (HM_DRY=1: no docker, a cell "runs" for HM_DRY_SECS and writes rc=0; see the header of cell.sh): run_final.sh,
# prefinal_run.py, runlane.sh and cell.sh unmodified, first on a tiny list without the uptime shim (to show what breaks), then with it, then every phase on
# the real frozen lane lists, then the watcher, then run.sh end to end on the smoke lists. Finds any other construct that does not run on Linux.
# shellcheck source=common.sh
. "$(dirname "${BASH_SOURCE[0]}")/common.sh"
echo "t-dry-run: the frozen runner on Linux, no docker"
export HM_S=$T/hm HM_DRY=1 HM_DRY_SECS=0 HM_GATE_POLL=1
mkdir -p "$HM_S" "$T/lists"
# a tiny list of REAL frozen lines: a hang-class run and a pg cell of lane C, a redis cell of lane A, a control of lane CTLD
pick() { grep -m1 "^$2 " "$F/lanes/lane$1.txt"; }
{ pick A redis-redis-bare-g2-race; } >"$T/lists/laneA.txt"
{ pick C pg-native-bare-pb-norace; pick C pg-native-unstarted-pc-race; } >"$T/lists/laneC.txt"
{ pick CTLD ctl-d300-mc-text-std-norace; } >"$T/lists/laneCTLD.txt"
[ "$(cat "$T"/lists/*.txt | grep -c .)" = 4 ] && ok "four frozen lines picked" || fail "picking the lines"
parse_count() { python3 -c "
import re,sys
n=0; total=0
for l in open(sys.argv[1]):
    if l.startswith('CELL '):
        total+=1
        if re.match(r'CELL (\S+) (START|END) .*\| ([\d.]+) ', l): n+=1
print(n, total)" "$1"; }

# 1. without the shim: the runner works, the load readings do not parse
python3 "$FH/prefinal_run.py" final "$T/lists" "$T/R-noshim" --workers 2 --fresh >/dev/null 2>&1 && ok "prefinal_run.py runs the tiny list (no shim)" || fail "prefinal_run.py failed (no shim)"
read -r n total < <(parse_count "$T/R-noshim/load.log")
if uptime | grep -q 'load averages:'; then ok "(this host already prints the macOS spelling)"; else
  [ "$n" = 0 ] && [ "$total" -gt 0 ] && ok "without the shim NO load.log line parses ($n of $total): the breakage the shim fixes" || fail "without the shim $n of $total parse"
fi
# 2. with the shim
PATH="$HF/bin:$PATH" python3 "$FH/prefinal_run.py" final "$T/lists" "$T/R-shim" --workers 2 --fresh >/dev/null 2>&1 && ok "prefinal_run.py runs the tiny list (shim)" || fail "prefinal_run.py failed (shim)"
read -r n total < <(parse_count "$T/R-shim/load.log")
[ "$total" = 8 ] && [ "$n" = 8 ] && ok "with the shim all $total CELL lines of load.log parse" || fail "with the shim $n of $total parse"
for c in redis-redis-bare-g2-race pg-native-bare-pb-norace pg-native-unstarted-pc-race ctl-d300-mc-text-std-norace; do
  grep -qx 'rc=0' "$T/R-shim/$c-"*.log 2>/dev/null || grep -qx 'rc=0' "$T/R-shim/$c.log" 2>/dev/null || { fail "no rc=0 log for $c"; continue; }
done
ok "every cell wrote its log with rc=0"
grep -q 'timeout=1500s' "$T/R-shim/dry.log" && ok "cell.sh computed the frozen test timeout (1500 s floor)" || fail "cell.sh timeout line missing"
# the assembler on the dry logs (it reads load.log and the lists), with the host's load limit as an argument
PATH="$HF/bin:$PATH" python3 "$FH/prefinal_results.py" "$T/R-shim" "$T/lists" "$T/master.md" --tree "dry" --load-limit 8 >"$T/assemble.out" 2>&1 && ok "prefinal_results.py assembles the dry results (--load-limit 8)" || { fail "prefinal_results.py failed"; tail -5 "$T/assemble.out"; }
[ -s "$T/master.md" ] && ok "master table written" || fail "no master table"
python3 "$FH/prefinal_results.py" --selftest >/dev/null 2>&1 && ok "prefinal_results.py --selftest" || fail "prefinal_results.py --selftest"
# 3. the watcher: samples the load through the shim, with the host's arguments
mkdir -p "$T/R-watch"
PATH="$HF/bin:$PATH" python3 "$FH/prefinal_watch.py" --results "$T/R-watch" --lists "$T/lists" --master "$T/watch-master.md" --no-master --max-iter 3 --interval 0.01 \
  --high 32 --low 25.6 --alert 32 --assume-c-running >/dev/null 2>&1 && ok "prefinal_watch.py samples the load with the shim (3 iterations)" || fail "prefinal_watch.py failed with the shim"
if ! uptime | grep -q 'load averages:'; then
  python3 "$FH/prefinal_watch.py" --results "$T/R-watch2" --lists "$T/lists" --master "$T/m2.md" --no-master --max-iter 1 --interval 0.01 >/dev/null 2>&1 && fail "the watcher should fail without the shim" || ok "without the shim prefinal_watch.py fails on Linux's uptime"
fi
# 4. run_final.sh, all four phases, on the REAL frozen lists (239 cells), unmodified
export PATH="$HF/bin:$PATH"
R=$T/R-final
bash "$FH/run_final.sh" 1 "$R" >"$T/p1.out" 2>&1 && bash "$FH/run_final.sh" 2 "$R" >"$T/p2.out" 2>&1 && bash "$FH/run_final.sh" 3 "$R" >"$T/p3.out" 2>&1 && bash "$FH/run_final.sh" 4 "$R" >"$T/p4.out" 2>&1 \
  && ok "run_final.sh 1 2 3 4 ran on the frozen lists" || { fail "run_final.sh phases failed"; tail -3 "$T"/p?.out; }
done_n=$(grep -l -x 'rc=0' "$R"/*.log 2>/dev/null | wc -l | tr -d ' ')
[ "$done_n" = 239 ] && ok "239 cells wrote rc=0 logs" || fail "$done_n of 239 cells have an rc=0 log"
[ -s "$R.FINAL-RUN.txt" ] && ok "the FINAL-RUN marker exists" || fail "no marker"
n=$(grep -c '^CELL .* START ' "$R/load.log"); [ "$n" = 239 ] && ok "load.log has 239 cell START lines" || fail "load.log has $n cell START lines"
read -r n total < <(parse_count "$R/load.log"); [ "$n" = "$total" ] && [ "$total" = 478 ] && ok "all 478 CELL lines parse" || fail "$n of $total CELL lines parse"
[ "$(grep -c 'timeout=3120s' "$R/dry.log")" -ge 1 ] && ok "the longest lengthened box got its 3120 s test timeout" || fail "no 3120 s timeout seen"
bash "$FH/run_final.sh" 1 "$R" >"$T/p1b.out" 2>&1 && fail "phase 1 ran twice on the same directory" || ok "phase 1 refuses a second start (marker exists)"
python3 "$FH/prefinal_results.py" "$R" "$F/lanes" "$T/master-final.md" --tree dry --load-limit 8 >"$T/asm2.out" 2>&1 && ok "the assembler reads the 239 dry results" || { fail "assembler on 239 cells"; tail -5 "$T/asm2.out"; }
# 5. run.sh end to end on the smoke lists, as the workflow runs it (paths.sh first, then run.sh smoke)
export HOME=$T/home GITHUB_ENV=$T/gh-env GITHUB_STEP_SUMMARY=$T/gh-summary GITHUB_RUN_ID=77 GITHUB_RUN_ATTEMPT=1
mkdir -p "$HOME"; : >"$GITHUB_ENV"
unset HM_S
HM_MODE=smoke HM_SHA=0123456789abcdef0123456789abcdef01234567 bash "$HF/paths.sh" >/dev/null 2>&1 && ok "paths.sh writes the run's paths" || fail "paths.sh"
set -a; . "$GITHUB_ENV"; set +a
export HM_SHA=0123456789abcdef0123456789abcdef01234567
case "$HM_S" in "$HOME"/harsh-matrix-final/smoke-*/hm) ok "HM_S is under the home directory, on disk: $HM_S" ;; *) fail "HM_S = $HM_S" ;; esac
HM_TICK_SECONDS=3 bash "$HF/run.sh" smoke >"$T/run-smoke.out" 2>&1; rc=$?
[ "$rc" = 0 ] && ok "run.sh smoke (dry) exits 0" || { fail "run.sh smoke exited $rc"; tail -15 "$T/run-smoke.out"; }
[ "$(grep -c -x 'rc=0' "$HM_R"/*.log 2>/dev/null | grep -vc ':0')" = "$(cat "$HF"/smoke/lists/lane*.txt | grep -c .)" ] && ok "every smoke cell ran through the frozen runner" || fail "smoke cell logs: $(ls "$HM_R"/*.log 2>/dev/null | wc -l)"
[ -s "$HM_OUT/MASTER.md" ] && ok "run.sh wrote the master table with --load-limit $(nproc)" || fail "no MASTER.md"
grep -q "assembler --load-limit $(nproc)" "$T/run-smoke.out" && grep -q "high=$(nproc) low=" "$T/run-smoke.out" && ok "the load arguments are the host's CPU count" || fail "load arguments line missing"
if grep -q "Traceback" "$HM_OUT/watcher.log" 2>/dev/null; then fail "watcher traceback: $(tail -3 "$HM_OUT/watcher.log")"; else ok "the watcher (started by run.sh with the host's load arguments) left no traceback"; fi
grep -q 'run.sh smoke finished' "$T/run-smoke.out" && ok "run.sh reports its end" || fail "no end line"
if grep -rq 'laptop-path-removed' "$T/R-shim" "$R" "$HM_OUT" "$HM_R" 2>/dev/null; then fail "a laptop default path was used somewhere"; else ok "no frozen script fell back to the laptop default path (grep /laptop-path-removed over every output)"; fi
env | grep -q 'laptop-path-removed' && fail "the environment names the laptop path" || ok "the environment of the steps does not name /laptop-path-removed"
[ ! -e /laptop-path-removed ] && ok "/laptop-path-removed was never created" || fail "/laptop-path-removed exists"
# 6. no shipped script starts a frozen script without HM_S
unset HM_S
for s in "run.sh final" "run.sh smoke" "build.sh build" "verify.sh" "final-rerun-loop.sh $T/nonexistent"; do
  read -r script arg <<<"$s"
  out=$(env -u HM_S bash "$HF/$script" $arg 2>&1); r=$?
  { [ $r -ne 0 ] && echo "$out" | grep -q 'HM_S'; } && ok "$script refuses without HM_S" || fail "$script without HM_S: rc=$r: $out"
done
summary
