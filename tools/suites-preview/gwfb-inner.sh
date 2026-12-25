#!/usr/bin/env bash
# Runs INSIDE the gwfb container, in the suite checkout. Numbers go to files under $OUT only.
#   env: MODE=build|check|bench  LIST  PIN  OUT  HOST_UID HOST_GID
set -uo pipefail
trap 'chown -R "$HOST_UID:$HOST_GID" "$OUT" "$PWD" 2>/dev/null' EXIT
git config --global --add safe.directory "$PWD"
if [ "$MODE" = build ]; then
  # go.sum is refreshed here (the patch carries only the require line); go get may raise shared x/ dependencies.
  # At ddf27049 two indirect requires of the suite's go.mod point at repositories that are gone (the Go proxy answers 404
  # for chunkedbody v0.1.0 and utils v0.6.3) and indigo v0.17.3 imports neither: drop them, or no module graph loads.
  # -mod=mod: the go.mod needs further updates, so a read-only build of it fails.
  { go mod edit -droprequire=github.com/indigo-web/chunkedbody -droprequire=github.com/indigo-web/utils &&
    { [ -z "$PIN" ] || go get "github.com/goceleris/celeris@$PIN"; } &&
    go build -mod=mod -o gowebbenchmark .; } > "$OUT/build.log" 2>&1 || { echo "gwfb: build FAILED"; exit 1; }
  git diff -- go.mod go.sum > "$OUT/go-mod.diff"; go version > "$OUT/go-version.txt"; echo "gwfb: builds"; exit 0
fi
rc=0
fds() {  # which engine served: the server's own descriptors, while it runs
  ./gowebbenchmark celeris "$1" 8080 > /dev/null 2>&1 & p=$!; sleep 2
  curl -fsS http://127.0.0.1:8080/hello > /dev/null 2>&1; ls -l "/proc/$p/fd" > "$OUT/engine-fds.$1.txt" 2>&1
  pkill -9 gowebbenchmark; wait "$p" 2>/dev/null; sleep 1
}
if [ "$MODE" = check ]; then
  for fw in $LIST; do
    for ms in 0 10 -1; do
      ./gowebbenchmark "$fw" "$ms" 8080 > "$OUT/check.$fw.$ms.log" 2>&1 & p=$!; sleep 2
      got=$(curl -sS --max-time 10 http://127.0.0.1:8080/hello 2>> "$OUT/check.$fw.$ms.log")
      two=$(curl -sS --max-time 10 http://127.0.0.1:8080/hello http://127.0.0.1:8080/hello 2>> "$OUT/check.$fw.$ms.log")
      if [ "$got" = "hello world" ] && [ "$two" = "hello worldhello world" ]; then echo "$fw sleep=$ms: answers"; else echo "$fw sleep=$ms: FAIL"; rc=1; fi
      pkill -9 gowebbenchmark; wait "$p" 2>/dev/null; sleep 1
    done
  done
  fds 0; fds 10
  exit $rc
fi
# bench: the suite's three scripts, unchanged; only the list of frameworks is narrowed (libs.sh)
mkdir -p "$OUT/published" && cp testresults/*.csv "$OUT/published/" && rm -f testresults/*.csv   # a missing cell must not show the suite's published file
{ printf 'web_frameworks=('; for fw in $LIST; do printf '"%s" ' "$fw"; done; printf ')\n'; } > libs.sh
cp libs.sh "$OUT/libs.sh.run"
for s in test.sh test-latency.sh test-pipelining.sh; do
  echo "$(date -u +%FT%TZ) START $s"
  bash "./$s" > "$OUT/$s.log" 2>&1   # ends by calling plot.sh (gnuplot, not installed): its status is not the run's
  echo "$(date -u +%FT%TZ) STOP  $s"
done
mkdir -p "$OUT/results" && cp testresults/*.csv "$OUT/results/" 2>/dev/null
want=$(echo "$LIST" | wc -w)
# every throughput and latency cell must hold a number above 0 (the script writes an empty cell when a server did not answer)
for f in processtime concurrency cpubound cpubound-concurrency processtime_latency concurrency_latency processtime-pipeline concurrency-pipeline; do
  c="$OUT/results/$f.csv"
  if [ ! -s "$c" ]; then echo "$f.csv: missing: FAIL"; rc=1; continue; fi
  bad=$(awk -F, -v n="$want" 'NR>1 { got=0; for (i=2;i<=NF;i++) if ($i+0>0) got++; bad+=n-got } END { print bad+0 }' "$c")
  if [ "$bad" = 0 ]; then echo "$f.csv: complete"; else echo "$f.csv: $bad empty or zero cells: FAIL"; rc=1; fi
done
case " $LIST " in *" celeris "*) fds 0; fds 10 ;; esac
exit $rc
