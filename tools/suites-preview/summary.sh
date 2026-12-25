#!/usr/bin/env bash
# The job summary is public: it holds the runners' progress lines and nothing else. It is also printed, so that the log
# shows what the summary says.   summary.sh <work-dir>
set -uo pipefail
W=${1:?work dir}
touch "$W/console.txt"
{ echo '### suites preview'; echo '```'
  grep -E '^[0-9TZ:-]+ (START|STOP) |result files|\.csv: |done rc=|^gwfb: |FAILED$' "$W/console.txt"
  echo '```'; } > "$W/summary.txt"
cat "$W/summary.txt" >> "${GITHUB_STEP_SUMMARY:-/dev/null}"
echo "--- job summary as written ---"; cat "$W/summary.txt"
