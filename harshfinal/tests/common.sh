#!/bin/bash
# shellcheck disable=SC2034  # the variables are used by the scripts that source this file
# Helpers of the harshfinal tests. Sourced. The repository may be mounted read-only: every test writes under $T (a fresh mktemp -d) only.
HF=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
REPO=$(cd "$HF/.." && pwd)
F=$HF/F
FH=$F/harsh-matrix
T=${T:-$(mktemp -d)}
export PYTHONDONTWRITEBYTECODE=1
PASS=0; FAILS=0
ok()   { PASS=$((PASS + 1)); echo "  ok   $*"; }
fail() { FAILS=$((FAILS + 1)); echo "  FAIL $*"; }
check() {  # description, then a command
  local d=$1; shift
  if "$@" >/dev/null 2>&1; then ok "$d"; else fail "$d"; fi
}
summary() { echo "$(basename "$0"): $PASS ok, $FAILS failed"; [ "$FAILS" -eq 0 ]; }
