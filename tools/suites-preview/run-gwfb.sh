#!/usr/bin/env bash
# one pass of smallnest/go-web-framework-benchmark with its own scripts, on a Linux host with Docker.
#   run-gwfb.sh check|bench <work-dir>      check = build + every entry answers at sleep 0, 10 ms and CPU-bound
#   env: LIST (default: celeris, the references, the leaders)  MEMLOCK (bytes, default 8388608)
set -uo pipefail
mode=${1:?check|bench}; W=${2:?work dir}
T=$(cd "$(dirname "$0")" && pwd)
SHA=ddf27049070241f8bbee379cc27b65d03ffd0a8d   # smallnest/go-web-framework-benchmark, 2026-12-16
# "default" is net/http. Leaders: testresults/processtime.csv (committed 2025-01-16) holds only default, chi, echo, gin,
# goframe, httpz; echo and httpz are the best two there besides gin.
LIST=${LIST:-"default fasthttp fiber gin echo httpz celeris"}
PIN=$(cat "$T/CELERIS_PIN")
mkdir -p "$W" && W=$(cd "$W" && pwd) || exit 1
OUT="$W/out/gwfb"; mkdir -p "$OUT"
[ ! -e "$W/gwfb" ] || { echo "$W/gwfb exists: use a new work dir"; exit 1; }
git clone -q https://github.com/smallnest/go-web-framework-benchmark "$W/gwfb" && git -C "$W/gwfb" checkout -q "$SHA" || { echo "clone FAILED"; exit 1; }
case " $LIST " in
  *" celeris "*)
    git -C "$W/gwfb" apply "$T/gwfb-celeris.patch" || { echo "celeris patch does not apply"; exit 1; }
    sed -i.orig "s|@CELERIS_VERSION@|$PIN|" "$W/gwfb/go.mod" && mv "$W/gwfb/go.mod.orig" "$OUT/go.mod.template" ;;
  *) PIN= ;;   # the hosted proof runs the suite as it is, with its net/http server as the dummy entry
esac
cp "$T/gwfb-inner.sh" "$W/gwfb-inner.sh"
DOCKER_BUILDKIT=0 docker build --force-rm -t suites-gwfb - < "$T/gwfb.Dockerfile" > "$OUT/image-build.log" 2>&1 || { echo "gwfb image build FAILED"; exit 1; }
env=(-e LIST="$LIST" -e PIN="$PIN" -e OUT="$OUT" -e HOST_UID="$(id -u)" -e HOST_GID="$(id -g)")
docker run --rm --name suites-gwfb-build -v "$W:$W" -w "$W/gwfb" "${env[@]}" -e MODE=build suites-gwfb bash "$W/gwfb-inner.sh"
rc=$?
if [ $rc = 0 ]; then
  # as the suite runs it: a native process. Host network, no seccomp filter (io_uring as on the host), a login shell's memlock.
  docker run --rm --name suites-gwfb-run --network host --security-opt seccomp=unconfined --ulimit nofile=1048576:1048576 \
    --ulimit "memlock=${MEMLOCK:-8388608}:${MEMLOCK:-8388608}" -v "$W:$W" -w "$W/gwfb" "${env[@]}" -e MODE="$mode" suites-gwfb bash "$W/gwfb-inner.sh"
  rc=$?
fi
docker rmi suites-gwfb > "$OUT/cleanup.log" 2>&1
git -C "$W/gwfb" rev-parse HEAD > "$OUT/suite-sha.txt"; echo "$PIN" > "$OUT/celeris-pin.txt"
echo "gwfb $mode done rc=$rc (results in files only)"
exit $rc
