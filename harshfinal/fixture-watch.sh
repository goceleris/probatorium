#!/bin/bash
# usage: fixture-watch.sh check <out dir> | status | void <results dir> <lists dir> <fixture> <since epoch> <reason> <fail rows file> | restart <fixture>
# Watches the databases of a run from the host (run.sh calls it once a minute, never in a dry run):
#   check   exit 0 all is well; exit 3 and print `VOID <fixture> <epoch> <reason>` when a fixture container is not running or was OOM-killed or restarted, or when the
#           Postgres log shows a crash inside a running container (PANIC, "terminated by signal", "not properly shut down", "No space left"); exit 4 and print
#           `STOP <reason>` when the 16 GiB Postgres tmpfs is at or above HM_TMPFS_STOP_PCT (default 85) percent, or the free space of Docker's root disk is below
#           HM_VOID_FREE_GIB (default 40). State is kept in <out dir>/.fixture-watch.
#   status  one line of figures for the status line: tmpfs percent, Docker root free GiB.
#   void    the frozen void rule for a fixture that died or restarted, for ONE directory (the results directory, the merged re-run directory, a round directory):
#           every cell that uses the fixture and was in flight (its log has no rc= line) or was written at or after <since> is VOID, and so is every cell of
#           ANOTHER fixture that was killed in flight by the void (its first log is kept too). The CELL lines of the voided cells leave load.log (the old file is kept
#           as load.log.pre-void-N). Its log is moved to <cell>.log.void-N (both logs are kept; nothing is removed) so the runner runs the
#           cell again; a line per cell goes to the FAIL rows file and to <out dir>/VOID-EVENTS.txt (next to the results directory).
#   restart start a dead fixture again and wait until it answers (Postgres starts empty: its data directory is a tmpfs).
set -uo pipefail
cmd=${1:-}
FIXTURES="hm-pg hm-mc hm-mc2 hm-redis hm-valkey hm-rcl"
now() { date -u +%FT%TZ; }
tmpfs_pct() { docker exec hm-pg df -P /var/lib/postgresql/data 2>/dev/null | awk 'NR==2 { gsub("%", "", $5); print $5 }'; }
docker_root_free() { local r; r=$(docker info --format '{{.DockerRootDir}}' 2>/dev/null); [ -n "$r" ] && df -Pk "$r" 2>/dev/null | awk 'NR==2 { printf "%d", $4 / 1048576 }'; }
case "$cmd" in
status)
  echo "pg_tmpfs_pct=$(tmpfs_pct) docker_root_free_gib=$(docker_root_free)"
  ;;
check)
  out=${2:?out dir}; st=$out/.fixture-watch; mkdir -p "$st"
  last=$(cat "$st/since" 2>/dev/null || date +%s); date +%s >"$st/since"
  for f in $FIXTURES; do
    read -r running oom restarts finished < <(docker inspect -f '{{.State.Running}} {{.State.OOMKilled}} {{.RestartCount}} {{.State.FinishedAt}}' "$f" 2>/dev/null)
    if [ -z "${running:-}" ]; then echo "VOID $f $(date +%s) the container $f cannot be inspected (gone)"; exit 3; fi
    if [ "$running" != true ]; then t=$(date -d "$finished" +%s 2>/dev/null || date +%s); echo "VOID $f $t the container $f is not running (finished $finished)"; exit 3; fi
    if [ "$oom" = true ]; then echo "VOID $f $(date +%s) the container $f was OOM-killed"; exit 3; fi
    base=$(cat "$st/restarts-$f" 2>/dev/null || { echo "$restarts" >"$st/restarts-$f"; echo "$restarts"; })
    if [ "$restarts" != "$base" ]; then echo "$restarts" >"$st/restarts-$f"; echo "VOID $f $(date +%s) the container $f restarted ($base to $restarts)"; exit 3; fi
  done
  hit=$(docker logs --since "$last" hm-pg 2>&1 | grep -E 'PANIC|terminated by signal|was terminated by|not properly shut down|No space left|could not write to file' | head -1)
  if [ -n "$hit" ]; then echo "VOID hm-pg $last Postgres failed inside its container: $hit"; exit 3; fi
  pct=$(tmpfs_pct)
  if [ -n "$pct" ] && [ "$pct" -ge "${HM_TMPFS_STOP_PCT:-85}" ]; then echo "STOP the Postgres tmpfs is ${pct}% full (limit ${HM_TMPFS_STOP_PCT:-85}%)"; exit 4; fi
  free=$(docker_root_free)
  if [ -n "$free" ] && [ "$free" -lt "${HM_VOID_FREE_GIB:-40}" ]; then echo "STOP Docker's root disk has $free GiB free (limit ${HM_VOID_FREE_GIB:-40})"; exit 4; fi
  exit 0
  ;;
void)
  R=${2:?results}; L=${3:?lists}; fixture=${4:?fixture}; since=${5:?since}; reason=${6:?reason}; failrows=${7:?fail rows file}
  out=$(dirname "$R")
  voided=()
  python3 - "$R" "$L" "$fixture" "$since" <<'PY' >"${TMPDIR:-/tmp}/fw-void.$$"
import glob, os, re, sys
R, L, fixture, since = sys.argv[1], sys.argv[2], sys.argv[3], float(sys.argv[4])
pat = re.compile(r'(^|[/@=])' + re.escape(fixture) + r'[:/]')
seen = set()
for f in sorted(glob.glob(os.path.join(L, "lane*.txt"))):
    for l in open(f):
        if not l.strip():
            continue
        cell = l.split()[0]
        lg = os.path.join(R, cell + ".log")
        if cell in seen or not os.path.exists(lg):
            continue
        seen.add(cell)
        text = open(lg, errors="replace").read()
        inflight = not re.search(r'^rc=\d+', text, re.M)
        # a cell of the dead fixture is void when it was in flight or finished since; a cell of ANOTHER fixture only when it was killed in flight
        if inflight or (pat.search(l) and os.path.getmtime(lg) >= since):
            print(cell)
PY
  while read -r cell; do
    [ -n "$cell" ] || continue
    n=1; while [ -e "$R/$cell.log.void-$n" ]; do n=$((n + 1)); done
    mv "$R/$cell.log" "$R/$cell.log.void-$n"
    line="VOID cell $cell: $reason; its log is kept as $cell.log.void-$n and the cell runs again ($(basename "$R"))"
    mkdir -p "$(dirname "$failrows")"; printf '%s\t%s\n' "$(now)" "$line" >>"$failrows"
    printf '%s\t%s\n' "$(now)" "$line" >>"$out/VOID-EVENTS.txt"
    voided+=("$cell"); echo "$cell"
  done <"${TMPDIR:-/tmp}/fw-void.$$"
  mv "${TMPDIR:-/tmp}/fw-void.$$" "${TMPDIR:-/tmp}/fw-void.$$.done" 2>/dev/null
  # the readings of the voided runs must not judge the run that replaces them: the CELL lines of a voided cell leave load.log (the old file is kept)
  if [ ${#voided[@]} -gt 0 ] && [ -f "$R/load.log" ]; then
    k=1; while [ -e "$R/load.log.pre-void-$k" ]; do k=$((k + 1)); done
    cp "$R/load.log" "$R/load.log.pre-void-$k"
    python3 - "$R/load.log" "${voided[@]}" <<'PY'
import re, sys
p, cells = sys.argv[1], set(sys.argv[2:])
keep = [l for l in open(p) if not ((m := re.match(r'CELL (\S+) (START|END) ', l)) and m.group(1) in cells)]
open(p, "w").write("".join(keep))
PY
  fi
  ;;
restart)
  f=${2:?fixture}
  docker start "$f" >/dev/null || exit 1
  for i in $(seq 1 60); do
    case "$f" in
      hm-pg) docker exec hm-pg pg_isready -U postgres -h 127.0.0.1 >/dev/null 2>&1 && break ;;
      hm-redis | hm-rcl) [ "$(docker exec "$f" redis-cli ping 2>/dev/null)" = PONG ] && break ;;
      hm-valkey) [ "$(docker exec "$f" valkey-cli ping 2>/dev/null)" = PONG ] && break ;;
      *) [ "$(docker inspect -f '{{.State.Running}}' "$f" 2>/dev/null)" = true ] && [ "$i" -ge 2 ] && break ;;
    esac
    sleep 2
  done
  if [ "$f" = hm-rcl ] && ! docker exec hm-rcl redis-cli cluster info | grep -q '^cluster_slots_assigned:16384'; then docker exec hm-rcl redis-cli cluster addslotsrange 0 16383 >/dev/null; fi
  [ "$(docker inspect -f '{{.State.Running}}' "$f" 2>/dev/null)" = true ]
  ;;
*)
  sed -n '2,/^set -uo/p' "$0" | sed '$d' | cut -c3- >&2
  exit 2
  ;;
esac
