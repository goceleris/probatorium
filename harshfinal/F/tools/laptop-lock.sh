#!/usr/bin/env bash
# Laptop coordination between parallel lanes (see memory feedback-pace-parallel-perf.md).
#   slot   = one Docker CORRECTNESS container. Up to $(cat max_slots) at once. Refused while a
#            timing lock is held, so a timing measurement never shares the host.
#   timing = exclusive: blocks new slots, then waits until every slot is released.
# Usage:
#   laptop-lock.sh acquire-slot <owner>     prints a slot id; blocks until one is free
#   laptop-lock.sh release-slot <slot-id>
#   laptop-lock.sh acquire-timing <owner>   blocks until the host is quiet
#   laptop-lock.sh release-timing
#   laptop-lock.sh status
# Wrap EVERY `docker run` of a lane in acquire-slot / release-slot (release in a trap).
# A slot older than 3 h, or a timing lock older than 36 h (raised from 14 h on 28 Nov 2026, FINAL ruling D3: FINAL runs 17-21 h; original kept as laptop-lock.sh.v1-20261128), is treated as stale and removed.
# Decisions are FORK-FREE and FAIL CLOSED (2026-09-26): under process-table exhaustion a
# $(...) comes back empty; v1 then let acquire-timing report "host quiet" with slots still
# held. Slot counting now uses a glob into an array and `read` (bash builtins, bash 3.2 safe);
# an unreadable max_slots means 0 slots; an unreadable age never reaps.
set -u
shopt -s nullglob
L=/laptop-path-removed/evidence/_locks
mkdir -p "$L/slots"; [ -f "$L/max_slots" ] || echo 1 > "$L/max_slots"
now() { date +%s; }
mutex()   { until mkdir "$L/.mutex" 2>/dev/null; do sleep 1; done; }
unmutex() { rmdir "$L/.mutex" 2>/dev/null; }
age() { local n m; n=$(now) || return 1; m=$(stat -f %m "$1") || return 1; case "$n$m" in ''|*[!0-9]*) return 1;; esac; echo $(( n - m )); }
isnum() { case "${1:-}" in ''|*[!0-9]*) return 1;; esac; return 0; }
reap() {
  local s a
  for s in "$L"/slots/*; do a=$(age "$s") || continue; isnum "$a" || continue; [ "$a" -gt 10800 ] && { echo "reaping stale slot ${s##*/}" >&2; rm -f "$s"; }; done
  if [ -e "$L/timing" ]; then a=$(age "$L/timing") || return 0; isnum "$a" || return 0; [ "$a" -gt 129600 ] && { echo "reaping stale timing lock" >&2; rm -f "$L/timing"; }; fi
  return 0
}
count_slots() { local a=("$L"/slots/*); NS=${#a[@]}; }          # builtin only: no fork
read_max() { MAX=; read -r MAX < "$L/max_slots" 2>/dev/null; isnum "$MAX" || MAX=0; }   # fail closed
nslots() { count_slots; echo "$NS"; }
case "${1:-status}" in
  acquire-slot)
    owner=${2:?owner}; waited=0
    while :; do
      mutex; reap
      count_slots; read_max
      if [ ! -e "$L/timing" ] && [ "$NS" -lt "$MAX" ]; then
        id="$owner.$$.$(now)"; echo "$owner $(date -u +%FT%TZ)" > "$L/slots/$id"; unmutex; echo "$id"; exit 0
      fi
      unmutex; [ $((waited % 300)) -eq 0 ] && echo "waiting for a slot ($(nslots)/$(cat "$L/max_slots") used, timing=$( [ -e "$L/timing" ] && cat "$L/timing" || echo none))" >&2
      sleep 15; waited=$((waited+15))
    done ;;
  release-slot) rm -f "$L/slots/${2:?slot-id}"; exit 0 ;;
  acquire-timing)
    owner=${2:?owner}; mutex; reap
    if [ -e "$L/timing" ]; then echo "timing lock already held: $(cat "$L/timing")" >&2; unmutex; exit 1; fi
    echo "$owner $(date -u +%FT%TZ)" > "$L/timing"; unmutex
    while count_slots; [ "$NS" -gt 0 ]; do echo "timing: waiting for $NS slot(s) to drain" >&2; sleep 15; done
    echo "timing lock held by $owner; host quiet" ;;
  release-timing) rm -f "$L/timing"; exit 0 ;;
  status)
    echo "max_slots=$(cat "$L/max_slots")  used=$(nslots)  timing=$( [ -e "$L/timing" ] && cat "$L/timing" || echo none)"
    for s in "$L"/slots/*; do [ -e "$s" ] && echo "  slot $(basename "$s") age=$(age "$s")s $(cat "$s")"; done; exit 0 ;;
  *) echo "unknown command $1" >&2; exit 2 ;;
esac
