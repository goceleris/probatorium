#!/bin/bash
# usage: assemble.sh <dest>      (dest does not exist or is empty)
# Builds the source directory of the supplementary run's test binaries: every file of the frozen harsh-matrix/hmx, then the amended k_test.go over the frozen
# one, plus the rule file (supp/rule/incrnext.go, the file the unit test runs) as k_incrnext_test.go. Copies only; nothing is edited, so the result is
# the frozen package with exactly the declared difference (supp/check.py diff proves the declared difference). harshfinal/build.sh hands the directory to the
# frozen build.sh as HMX_DIR. Prints the absolute path of dest.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
dest=${1:?usage: assemble.sh <dest>}
if [ -e "$dest" ] && [ -n "$(ls -A "$dest")" ]; then echo "ERROR: $dest exists and is not empty" >&2; exit 1; fi
mkdir -p "$dest"
frozen=$here/../F/harsh-matrix/hmx
cp "$frozen"/*.go "$dest"/
cp "$here/hmx/k_test.go" "$dest/k_test.go"
cp "$here/rule/incrnext.go" "$dest/k_incrnext_test.go"
cd "$dest" && pwd
