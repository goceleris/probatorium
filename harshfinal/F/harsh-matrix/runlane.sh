#!/bin/bash
# usage: runlane.sh <bindir> <outdir> <cells file> [name-glob]
# Runs the cells of a lane one after the other; a cell whose log already ends with rc= is skipped (resumable).
set -f
H=$(cd "$(dirname "$0")" && pwd)
B=$1; O=$2; mkdir -p "$O"
while read -r name build test envs; do
  [ -z "$name" ] && continue
  case "$name" in ${4:-*}) ;; *) continue;; esac
  grep -q '^rc=' "$O/$name.log" 2>/dev/null && continue
  "$H/cell.sh" "$B" "$O" "$name" "$build" "$test" $envs
done < "$3"
