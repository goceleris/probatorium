#!/bin/bash
# The one entry point of the harshfinal tests. Linux, a few minutes, no docker needed (the frozen runner runs in its dry mode), nothing written outside a mktemp -d.
#   docker run --rm -v "$PWD":/repo:ro golang:1.27.4 bash /repo/harshfinal/tests/run-all.sh      (from the repository root; read-only on purpose: any write into harshfinal/F fails)
# Optional tools are named when they are skipped (shellcheck, actionlint, go).
set -u
here=$(cd "$(dirname "$0")" && pwd)
export T
T=$(mktemp -d)
rc=0
for t in t-scripts t-shim t-manifest t-smoke t-host t-docker-state t-fixture-watch t-rerun t-run t-dry-run t-workflow t-supp t-topup; do
  T=$(mktemp -d "$T/../$t.XXXXXX" 2>/dev/null || mktemp -d)
  echo
  if ! bash "$here/$t.sh"; then rc=1; echo "*** $t FAILED"; fi
done
echo
[ "$rc" -eq 0 ] && echo "run-all: every test file passed" || echo "run-all: FAILED"
exit "$rc"
