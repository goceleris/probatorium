#!/usr/bin/env bash
# The results path, shared by the cluster run and the hosted proof: run each suite's pass and keep what it printed in
# <work>/console.txt as well as in the job log.   run-suites.sh <work-dir> <phases, comma separated>
#   env: WEBFW_LIST / GWFB_LIST (empty = the runner's own list)
set -uo pipefail
W=${1:?work dir}; PHASES=${2:?phases}
T=$(cd "$(dirname "$0")" && pwd)
mkdir -p "$W/out"
rc=0
IFS=, read -ra ph <<< "$PHASES"
for x in "${ph[@]}"; do
  case "$x" in
    webfw) LIST="${WEBFW_LIST:-}" bash "$T/run-webfw.sh" bench "$W" 2>&1 | tee -a "$W/console.txt" || rc=1 ;;
    gwfb)  LIST="${GWFB_LIST:-}"  bash "$T/run-gwfb.sh"  bench "$W" 2>&1 | tee -a "$W/console.txt" || rc=1 ;;
    *) echo "unknown phase"; rc=1 ;;
  esac
done
exit $rc
