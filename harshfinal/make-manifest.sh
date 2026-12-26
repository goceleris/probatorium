#!/bin/bash
# Writes harshfinal/MANIFEST-CLUSTER.sha256 (the shipped files, sorted). Run from anywhere; the hash of the result is the dispatch input manifest_sha256.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
python3 "$root/harshfinal/manifest.py" generate --root "$root"
if command -v sha256sum >/dev/null 2>&1; then sha256sum "$root/harshfinal/MANIFEST-CLUSTER.sha256"; else shasum -a 256 "$root/harshfinal/MANIFEST-CLUSTER.sha256"; fi
