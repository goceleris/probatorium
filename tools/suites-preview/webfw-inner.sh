#!/usr/bin/env bash
# Runs INSIDE the harness container, in the web-frameworks checkout. Everything a tool prints goes to files under $OUT;
# stdout carries progress and pass/fail only (the job log of a public repository).
#   env: MODE=check|bench  LIST="go/celeris ..."  OUT=<dir>  HOST_UID HOST_GID
set -uo pipefail
trap 'chown -R "$HOST_UID:$HOST_GID" "$OUT" "$PWD" 2>/dev/null' EXIT
git config --global --add safe.directory "$PWD"
bundle exec rake config > "$OUT/rake-config.log" 2>&1 || { echo "rake config FAILED"; exit 1; }
rc=0
for fw in $LIST; do
  n=${fw//\//-}; [ -f "$fw/.Makefile" ] || { echo "$n: no Makefile: FAIL"; rc=1; continue; }
  # the Go template's build-cache mounts need BuildKit and would leave its cache on the host: drop them
  sed -i -E -e 's/--mount=type=cache,[^ ]+//g' -e '/^[[:space:]]+\\$/d' "$fw"/.Dockerfile.*
  echo "$(date -u +%FT%TZ) START $n"
  if [ "$MODE" = check ]; then
    if make -f "$fw/.Makefile" build > "$OUT/$n.log" 2>&1; then
      sleep 5
      if make -f "$fw/.Makefile" test >> "$OUT/$n.log" 2>&1; then echo "$n: builds, passes its contract suite"
      else echo "$n: contract suite FAILED"; rc=1; fi
      [ "$n" = go-celeris ] && docker exec "$(cat "$fw/cid-celeris.txt")" ls -l /proc/1/fd > "$OUT/engine-fds.txt" 2>&1
      if [ "$n" = go-celeris ] && [ "${DIAG_NO_DATE:-}" = 1 ]; then
        # DIAGNOSTIC, never a contract pass and never a measurement: the suite's Date assertion off, for this entry only,
        # to see whether anything else in the entry fails behind it
        sed -i 's/expect_date_header(@response) if /expect_date_header(@response) if !ENV["DIAG_NO_DATE_NOW"] \&\& /' .spec/support/env.rb
        if grep -q DIAG_NO_DATE_NOW .spec/support/env.rb; then
          if DIAG_NO_DATE_NOW=1 make -f "$fw/.Makefile" test > "$OUT/diag-go-celeris.log" 2>&1; then r="every other check passes"; else r="other checks FAIL too"; fi
          echo "DIAGNOSTIC (Date check off, not a contract pass) go-celeris: $r; $(grep -E '^[0-9]+ scenarios' "$OUT/diag-go-celeris.log" | tail -1)"
        else echo "DIAGNOSTIC could not be applied to .spec/support/env.rb"; fi
      fi
      make -f "$fw/.Makefile" unbuild >> "$OUT/$n.log" 2>&1
    else echo "$n: build FAILED"; rc=1; fi
  else
    bash ./run.sh "$fw" > "$OUT/$n.log" 2>&1
    mkdir -p "$OUT/results/$n"; cp -R "$fw/.results/." "$OUT/results/$n/" 2>/dev/null
    got=$(find "$OUT/results/$n" -name '_*.json' ! -name '*_latency.json' | wc -l | tr -d ' ')
    if [ "$got" = 6 ]; then echo "$n: 6/6 result files"; else echo "$n: $got/6 result files: FAIL"; rc=1; fi
    if [ "$n" = go-celeris ]; then
      # which engine served (the suite starts the server without logs): one more start, list its file descriptors
      if make -f "$fw/.Makefile" build >> "$OUT/engine-probe.log" 2>&1; then
        sleep 3; docker exec "$(cat "$fw/cid-celeris.txt")" ls -l /proc/1/fd > "$OUT/engine-fds.txt" 2>&1
        make -f "$fw/.Makefile" unbuild >> "$OUT/engine-probe.log" 2>&1
      fi
    fi
  fi
  make -f "$fw/.Makefile" clean >> "$OUT/$n.log" 2>&1
  for d in "$fw"/.Dockerfile.*; do v=${d##*.Dockerfile.}; echo "${fw%%/*}.${fw#*/}.$v" >> "$OUT/images-built.txt"; done
  echo "$(date -u +%FT%TZ) STOP  $n"
done
exit $rc
