#!/bin/bash
# usage: run.sh <a scratch checkout of celeris>
# The offline end-to-end proof of the amended next-call check (see e2e_incrnext_test.go). Needs go and the module cache for celeris (the build downloads what it needs);
# no Docker, no network service. Copies into a new directory <tree>/hmx-e2e.XXXXXX (amended/ and frozen/); never writes under harshfinal.
#   amended: good passes, stale and ghost FAIL.    frozen k_test.go (-tags frozenk): good is WRONG, stale and ghost pass.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tree=$(cd "${1:?usage: run.sh <celeris checkout>}" && pwd)
w=$(mktemp -d "$tree/hmx-e2e.XXXXXX")   # a new directory per run; nothing is ever removed
bash "$here/../assemble.sh" "$w/amended" >/dev/null
cp "$here"/e2e_*.go "$w/amended/"
mkdir -p "$w/frozen"
cp "$here/../../F/harsh-matrix/hmx/"*.go "$w/frozen/"
cp "$here"/e2e_*.go "$w/frozen/"
cd "$tree"
export GOFLAGS=-mod=mod HM_E2E=1
echo "== amended"; go test -count=1 -v -run '^TestKIncrNextE2E$' ./"${w##*/}"/amended/
echo "== frozen"; go test -count=1 -v -tags frozenk -run '^TestKIncrNextE2E$' ./"${w##*/}"/frozen/
