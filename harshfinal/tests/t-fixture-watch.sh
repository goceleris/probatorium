#!/bin/bash
# shellcheck disable=SC2015,SC1091,SC2016,SC2329,SC2034,SC2086,SC2031,SC2030,SC1090,SC2153,SC2012,SC2013  # tests: `a && ok || fail` chains, stub text
# fixture-watch.sh against a stub docker: a fixture that is not running, OOM-killed or restarted, Postgres failing inside its container, the tmpfs and Docker disk
# thresholds, and the void rule for the cells.
# shellcheck source=common.sh
. "$(dirname "${BASH_SOURCE[0]}")/common.sh"
echo "t-fixture-watch: the databases are watched"
FW=$HF/fixture-watch.sh
STUB=$T/stub; mkdir -p "$STUB"
cat >"$STUB/docker" <<'STUBEOF'
#!/bin/bash
case "$1" in
  inspect) f=${@: -1}; [ -e "$STUB_S/state-$f" ] && cat "$STUB_S/state-$f" || echo "true false 0 0001-01-01T00:00:00Z" ;;
  logs) cat "$STUB_S/pglog" 2>/dev/null ;;
  exec) printf 'Filesystem 1024-blocks Used Available Capacity Mounted\ntmpfs 16777216 1 2 %s%% /var/lib/postgresql/data\n' "${STUB_PCT:-10}" ;;
  info) echo "$STUB_S" ;;
esac
STUBEOF
chmod +x "$STUB/docker"
export STUB_S=$T/s PATH="$STUB:$PATH"; mkdir -p "$STUB_S"
OUT=$T/out; mkdir -p "$OUT"
bash "$FW" check "$OUT" >"$T/c1.out" 2>&1; r=$?; [ "$r" = 0 ] && ok "all six fixtures running, no log hit, tmpfs 10%: exit 0" || fail "healthy: exit $r: $(cat "$T/c1.out")"
echo "false false 0 2026-12-03T10:00:00Z" >"$STUB_S/state-hm-pg"
out=$(bash "$FW" check "$OUT" 2>&1); r=$?; [ "$r" = 3 ] && echo "$out" | grep -q '^VOID hm-pg [0-9]* the container hm-pg is not running' && ok "a Postgres container that exited: VOID hm-pg, with the time it stopped" || fail "not running: $r $out"
echo "true true 0 0001-01-01T00:00:00Z" >"$STUB_S/state-hm-pg"; out=$(bash "$FW" check "$OUT" 2>&1); r=$?; [ "$r" = 3 ] && echo "$out" | grep -q 'OOM-killed' && ok "an OOM-killed fixture: VOID" || fail "oom: $r $out"
rm "$STUB_S/state-hm-pg"; echo "true false 0 0001-01-01T00:00:00Z" >"$STUB_S/state-hm-redis"; bash "$FW" check "$OUT" >/dev/null 2>&1
echo "true false 1 0001-01-01T00:00:00Z" >"$STUB_S/state-hm-redis"; out=$(bash "$FW" check "$OUT" 2>&1); r=$?; [ "$r" = 3 ] && echo "$out" | grep -q 'restarted (0 to 1)' && ok "a fixture whose restart count rose: VOID" || fail "restart: $r $out"
rm "$STUB_S/state-hm-redis"; bash "$FW" check "$OUT" >/dev/null 2>&1
for pat in "PANIC:  could not write to file" "LOG:  server process (PID 41) was terminated by signal 9: Killed" "LOG:  database system was not properly shut down; automatic recovery in progress" "FATAL:  No space left on device"; do
  echo "2026-12-03 10:00:00 UTC $pat" >"$STUB_S/pglog"
  out=$(bash "$FW" check "$OUT" 2>&1); r=$?; [ "$r" = 3 ] && echo "$out" | grep -q '^VOID hm-pg .*failed inside its container' && ok "Postgres failing inside a RUNNING container is caught: ${pat%%:*}" || fail "log '$pat': $r $out"
done
: >"$STUB_S/pglog"; export STUB_PCT=80; bash "$FW" check "$OUT" >/dev/null 2>&1 && ok "tmpfs at 80%: no stop (threshold 85)" || fail "80%"
export STUB_PCT=90; out=$(bash "$FW" check "$OUT" 2>&1); r=$?; [ "$r" = 4 ] && echo "$out" | grep -q '^STOP the Postgres tmpfs is 90% full' && ok "tmpfs at 90%: STOP (exit 4)" || fail "90%: $r $out"
export STUB_PCT=85; bash "$FW" check "$OUT" >/dev/null 2>&1; [ $? = 4 ] && ok "the threshold is 85 and inclusive" || fail "85%"
export STUB_PCT=10; out=$(HM_VOID_FREE_GIB=999999 bash "$FW" check "$OUT" 2>&1); r=$?; [ "$r" = 4 ] && echo "$out" | grep -q "Docker's root disk" && ok "Docker's root disk below the limit: STOP" || fail "docker disk: $r $out"
bash "$FW" status | grep -q 'pg_tmpfs_pct=10 docker_root_free_gib=' && ok "status prints the tmpfs percent and the Docker root free GiB for the status line" || fail "status"
# the void rule for the cells
R=$T/R; L=$T/L; mkdir -p "$R" "$L"
grep -E '^(pg-native-bare-pb-norace|pg-native-unstarted-pc-race) ' "$F/lanes/laneC.txt" >"$L/laneC.txt"; grep -E '^redis-redis-bare-g2-race ' "$F/lanes/laneA.txt" >"$L/laneA.txt"
echo "rc=0" >"$R/pg-native-bare-pb-norace.log"; touch -d '2026-12-03 09:00:00' "$R/pg-native-bare-pb-norace.log"     # finished BEFORE the fixture died: stays
echo "partial, no rc line" >"$R/pg-native-unstarted-pc-race.log"                                                       # in flight: void
echo "rc=0" >"$R/redis-redis-bare-g2-race.log"                                                                          # another fixture: untouched
since=$(date -d '2026-12-03 10:00:00' +%s)
voided=$(bash "$FW" void "$R" "$L" hm-pg "$since" "the container hm-pg is not running" "$R/FAIL-ROWS.txt")
[ "$voided" = "pg-native-unstarted-pc-race" ] && ok "only the Postgres cell that was in flight is void; one that finished before and a Redis cell are not" || fail "voided: [$voided]"
[ -e "$R/pg-native-unstarted-pc-race.log.void-1" ] && [ ! -e "$R/pg-native-unstarted-pc-race.log" ] && ok "its log is kept as .log.void-1 and the original name is free, so the runner runs the cell again" || fail "log move"
echo "rc=0" >"$R/pg-native-bare-pb-norace.log"   # now written after the death
echo "partial" >"$R/pg-native-unstarted-pc-race.log"
voided=$(bash "$FW" void "$R" "$L" hm-pg "$since" "second" "$R/FAIL-ROWS.txt" | tr '\n' ' ')
[ -e "$R/pg-native-unstarted-pc-race.log.void-2" ] && ok "a second void of the same cell keeps both earlier logs (.void-1 and .void-2)" || fail "second void: $voided"
grep -q 'VOID cell pg-native-unstarted-pc-race' "$R/FAIL-ROWS.txt" && [ -s "$T/VOID-EVENTS.txt" ] && ok "each voided cell is a line in FAIL-ROWS.txt and in VOID-EVENTS.txt" || fail "void lines"
grep -qE 'docker (rm|prune)' "$FW" && fail "fixture-watch removes docker objects" || ok "fixture-watch removes nothing (logs are moved, never deleted)"
# collateral: a cell of ANOTHER fixture that the void killed in flight keeps its first log too; a finished one of another fixture is untouched
R2=$T/R2; mkdir -p "$R2"; cp "$L/laneA.txt" "$L/laneA.txt.keep"
printf 'CELL redis-redis-bare-g2-race START 1 | 1.0 1 1\nCELL redis-redis-bare-g2-race END 2 | 1.0 1 1\nCELL pg-native-unstarted-pc-race START 1 | 9.0 1 1\nCELL pg-native-unstarted-pc-race END 2 | 9.0 1 1\n' >"$R2/load.log"
echo "partial redis log, killed in flight" >"$R2/redis-redis-bare-g2-race.log"
echo "partial pg log" >"$R2/pg-native-unstarted-pc-race.log"
voided=$(bash "$FW" void "$R2" "$L" hm-pg "$since" "pg died" "$R2/FAIL-ROWS.txt" | sort | tr '\n' ' ')
[ "$voided" = "pg-native-unstarted-pc-race redis-redis-bare-g2-race " ] && [ -e "$R2/redis-redis-bare-g2-race.log.void-1" ] && ok "a Redis cell killed in flight by the void of Postgres keeps its first log (.log.void-1): both logs exist for the collateral cells too" || fail "collateral: [$voided]"
! grep -q 'redis-redis-bare-g2-race\|pg-native-unstarted-pc-race' "$R2/load.log" && [ -e "$R2/load.log.pre-void-1" ] && ok "the readings of the voided runs leave load.log (the old file is kept as load.log.pre-void-1), so they cannot judge the replacement run" || fail "load.log: $(cat "$R2/load.log")"
echo "rc=0 finished earlier" >"$R2/redis-redis-bare-g2-race.log"; touch -d '2026-12-03 09:00:00' "$R2/redis-redis-bare-g2-race.log"
bash "$FW" void "$R2" "$L" hm-pg "$since" "again" "$R2/FAIL-ROWS.txt" >/dev/null; [ -e "$R2/redis-redis-bare-g2-race.log" ] && [ ! -e "$R2/redis-redis-bare-g2-race.log.void-2" ] && ok "a FINISHED Redis cell is left alone" || fail "finished redis cell voided"
summary
