#!/bin/bash
# usage: failrows.sh <master table> <fail rows file>
# Every FAIL row of the master table that is not in the file yet is printed ("NEW FAIL ROW: ...") and appended to the file as "<UTC time><TAB><row>", so a failure
# is on disk in the results area (uploaded with it), not only in a job log that expires. A row already in the file is not written again.
set -u
master=${1:?master table}; file=${2:?fail rows file}
[ -f "$master" ] || exit 0
mkdir -p "$(dirname "$file")"
touch "$file"
grep -E '\*\*FAIL' "$master" | while IFS= read -r row; do
  cut -f2- "$file" | grep -qxF -- "$row" && continue
  printf '%s\t%s\n' "$(date -u +%FT%TZ)" "$row" >>"$file"
  echo "NEW FAIL ROW: $row"
done
exit 0
