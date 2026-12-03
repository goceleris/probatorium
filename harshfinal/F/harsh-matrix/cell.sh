#!/bin/bash
# usage: cell.sh <bindir> <outdir> <name> <norace|race> <TestName> VAR=val ...
# Runs ONE run (one or several cells of the matrix: the kinds of HM_KIND) in a throw-away container on
# docker network ${HM_NET:-hm-net}; log: <outdir>/<name>.log (ends with rc=<exit code>).
#
# 1. ONE-WORKER GATE (release bot ruling 2026-11-26, pre-final): while the file <outdir>/ONE-WORKER exists, a Postgres harsh cell (name pg-*,
#    the C lane: deadline cells) may only start when it holds the single token <outdir>/.cgate-free (taken with an atomic mv to
#    .cgate-held-<pid>, given back with an mv); a second worker therefore idles at the start of its next C-lane cell until the first one
#    is done. A cell that is already running is never touched. When ONE-WORKER disappears, waiting cells proceed at once. The token is
#    created by the watcher (prefinal_watch.py) when it creates ONE-WORKER; a held token whose pid is dead is given back by the next waiter.
# 2. SLOT GATE (two workers in all, whatever number of runners are started): when the directory $HM_GATE_DIR (default: scratchpad/hm/gate) holds the
#    token mutex-free, a cell starts only when fewer than ${HM_MAX_CELLS:-2} cell containers (hmrun-*) are running: the starter takes the mutex (mv token),
#    waits for a free slot, starts the container, WAITS UNTIL IT SHOWS IN docker ps (so the next starter counts it), gives the mutex back. Several runners
#    (pre-final queue, Redis queue) can therefore share the machine without ever running more than HM_MAX_CELLS cells at the same time. No file is removed (mv only).
# HM_DRY=1: no docker, the cell "runs" for ${HM_DRY_SECS:-1} s (the running count is then the files <outdir>/.dryrun-*) and writes rc=0 (used to test the gates).
B=$(cd "$1" && pwd); O=$(mkdir -p "$2" && cd "$2" && pwd); name=$3; build=$4; run=$5; shift 5
# 0. HOLD-REDIS GATE (release bot ruling 2026-11-26, X moves once: #1471 + #1353): while the file <outdir>/HOLD-REDIS exists a Redis/Valkey cell (redis-*, rediscluster-*, k-redis-*, kimm-after-redis-*)
#    does not start: it idles here, BEFORE it takes the slot mutex, so it blocks nothing. A running cell is never touched; Postgres and memcached cells are not affected.
case "$name" in
  redis-*|rediscluster-*|k-redis-*|kimm-after-redis-*)
    while [ -e "$O/HOLD-REDIS" ]; do sleep ${HM_GATE_POLL:-5}; done
    ;;
esac
held=""
case "$name" in
  pg-*)
    while [ -e "$O/ONE-WORKER" ]; do
      if mv "$O/.cgate-free" "$O/.cgate-held-$$" 2>/dev/null; then held="$O/.cgate-held-$$"; break; fi
      for f in "$O"/.cgate-held-*; do
        [ -e "$f" ] || continue
        p=${f##*-}
        kill -0 "$p" 2>/dev/null || mv "$f" "$O/.cgate-free" 2>/dev/null
      done
      sleep ${HM_GATE_POLL:-5}
    done
    ;;
esac
bin=hm.test; [ "$build" = race ] && bin=hm-race.test
envs=(); for e in "$@"; do envs+=(-e "$e"); done
# FINAL (28 Nov 2026, ruling D2 of msg_14760c7e1bfb): the Go test timeout of a run is the run's box + 600 s: HM_SECS + 600, never below the 1500 s of the pre-final
# (the K lanes carry HM_SECS=1 but run up to 1152 s measured, so the floor keeps them at 1500 s; the longest lengthened box, 2520 s, gets 3120 s).
secs=0; for e in "$@"; do case "$e" in HM_SECS=*) secs=${e#HM_SECS=};; esac; done
case "$secs" in ''|*[!0-9]*) secs=0;; esac
tmo=$((secs + 600)); [ "$tmo" -lt 1500 ] && tmo=1500
# FINAL: the slot gate is OFF unless HM_GATE_DIR names a directory with the mutex token (the pre-final default pointed at scratchpad/hm/gate, which holds a stale ALONE-WANTED): the runner (prefinal_run.py --workers N) bounds the workers.
G=${HM_GATE_DIR:-$O/.no-slot-gate}
MAXC=${HM_MAX_CELLS:-2}
running() {
  if [ -n "$HM_DRY" ]; then ls "$O"/.dryrun-* 2>/dev/null | grep -vc done; else docker ps --format '{{.Names}}' | grep -c '^hmrun-'; fi
}
slot=""
# ALONE-WANTED: while $G/ALONE-WANTED exists and the file it names (the DONE file of the alone runs) does not, no new cell takes the mutex: the alone runs (alone_runs.sh) get it as soon as it is free.
alone_wanted() { [ -e "$G/ALONE-WANTED" ] && [ ! -e "$(cat "$G/ALONE-WANTED" 2>/dev/null)" ]; }
if [ -e "$G/mutex-free" ] || ls "$G"/mutex-held-* >/dev/null 2>&1; then
  until { ! alone_wanted; } && mv "$G/mutex-free" "$G/mutex-held-$$" 2>/dev/null; do
    for f in "$G"/mutex-held-*; do
      [ -e "$f" ] || continue
      p=${f##*-}
      kill -0 "$p" 2>/dev/null || mv "$f" "$G/mutex-free" 2>/dev/null
    done
    sleep 1
  done
  slot=1
  while [ "$(running)" -ge "$MAXC" ]; do sleep ${HM_GATE_POLL:-2}; done
fi
release() { [ -n "$slot" ] && mv "$G/mutex-held-$$" "$G/mutex-free" 2>/dev/null; slot=""; }
if [ -n "$HM_DRY" ]; then
  : > "$O/.dryrun-$$"
  release
  echo "$(date -u +%H:%M:%S) DRY START $name pid $$ held=${held:+yes} timeout=${tmo}s" >> "$O/dry.log"
  sleep ${HM_DRY_SECS:-1}
  echo "$(date -u +%H:%M:%S) DRY END $name pid $$" >> "$O/dry.log"
  echo rc=0 > "$O/$name.log"
  mv "$O/.dryrun-$$" "$O/.dryrun-done-$$"
else
  docker run --rm --network ${HM_NET:-hm-net} --name hmrun-${HM_RUNPFX}$name "${envs[@]}" -e HM_CELL=$name -e HM_OUT=/out \
    -v "$B":/bin2:ro -v "$O":/out golang:1.27.4 bash -c \
    "cd /out && /bin2/$bin -test.run '^$run\$' -test.count=1 -test.timeout=${tmo}s -test.v > /out/$name.log 2>&1; echo rc=\$? >> /out/$name.log" &
  dpid=$!
  if [ -n "$slot" ]; then
    for i in $(seq 1 60); do docker ps --format '{{.Names}}' | grep -q "^hmrun-${HM_RUNPFX}$name\$" && break; sleep 1; done
    release
  fi
  wait $dpid
fi
release
[ -n "$held" ] && mv "$held" "$O/.cgate-free"
echo "== $name: $(grep -E '^HM driver|^rc=' "$O/$name.log" | tr '\n' ' ') races=$(grep -c 'WARNING: DATA RACE' "$O/$name.log")"
