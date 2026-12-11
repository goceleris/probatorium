#!/bin/bash
# usage: check-manifest.sh [expected sha256 of MANIFEST-CLUSTER.sha256]
# Verifies the shipped files against MANIFEST-CLUSTER.sha256 and the copy of F against the laptop's manifest (see manifest.py).
# Exit 1 on any difference; the dispatch is refused when the given hash is not the manifest's own.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
if [ -n "${1:-}" ]; then
  exec python3 "$root/harshfinal/manifest.py" verify --root "$root" --expect-sha "$1"
fi
exec python3 "$root/harshfinal/manifest.py" verify --root "$root"
