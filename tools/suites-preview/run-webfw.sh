#!/usr/bin/env bash
# one pass of the-benchmarker/web-frameworks with its own run.sh, on a Linux host with Docker (nothing else needed).
#   run-webfw.sh check|bench <work-dir>      check = build + the suite's contract test, no load
#   env: LIST (default: celeris, the Go references, the leaders)  SERVER_CPUS LOAD_CPUS (default: the suite's .env, 0-3 / 4-15)
# The clone is inbound and pinned; nothing is sent to the suite's repository.
set -uo pipefail
mode=${1:?check|bench}; W=${2:?work dir}
if [ "$mode" != check ] && [ -n "${DIAG_NO_DATE:-}" ]; then echo "DIAG_NO_DATE is for check mode only"; exit 1; fi
T=$(cd "$(dirname "$0")" && pwd)
SHA=c1703b0b9e7ae414199cf102101dd7e2f9939fd9   # the-benchmarker/web-frameworks, 2026-12-25
# leaders: data.json at $SHA (published 2026-12-20, 16 CPUs): top 3 by mean rank over 64/256/512, and the top 2 Go entries
LIST=${LIST:-"go/celeris go/nethttp go/fasthttp go/fiber go/gin go/breeze go/web c/apex nim/caprese nim/invoker"}
PIN=$(cat "$T/CELERIS_PIN")
mkdir -p "$W" && W=$(cd "$W" && pwd) || exit 1
OUT="$W/out/webfw"; mkdir -p "$OUT"
[ ! -e "$W/web-frameworks" ] || { echo "$W/web-frameworks exists: use a new work dir"; exit 1; }
git clone -q https://github.com/the-benchmarker/web-frameworks "$W/web-frameworks" && git -C "$W/web-frameworks" checkout -q "$SHA" || { echo "clone FAILED"; exit 1; }
case " $LIST " in *" go/celeris "*)
  git -C "$W/web-frameworks" apply "$T/webfw-celeris.patch" || { echo "celeris patch does not apply"; exit 1; }
  sed -i.orig "s|@CELERIS_VERSION@|$PIN|" "$W/web-frameworks/go/celeris/go.mod" && mv "$W/web-frameworks/go/celeris/go.mod.orig" "$OUT/go.mod.template" ;;
esac
# the dummy entry of the hosted proof: the suite's net/http entry under another name
case " $LIST " in *" go/dummy "*) cp -R "$W/web-frameworks/go/nethttp" "$W/web-frameworks/go/dummy" ;; esac
cp "$T/webfw-inner.sh" "$W/webfw-inner.sh"
DOCKER_BUILDKIT=0 docker build --force-rm -t suites-webfw-harness -f "$T/webfw-harness.Dockerfile" "$W/web-frameworks" > "$OUT/harness-build.log" 2>&1 || { echo "harness image build FAILED"; exit 1; }
cpus=()
[ -z "${SERVER_CPUS:-}" ] || cpus+=(-e "SERVER_CPUS=$SERVER_CPUS")
[ -z "${LOAD_CPUS:-}" ] || cpus+=(-e "LOAD_CPUS=$LOAD_CPUS")
# same path inside and outside: the host's daemon resolves the bind mounts the suite asks for
docker run --rm --name suites-webfw-harness --network host -v /var/run/docker.sock:/var/run/docker.sock -v "$W:$W" -w "$W/web-frameworks" \
  -e MODE="$mode" -e DIAG_NO_DATE="${DIAG_NO_DATE:-}" -e LIST="$LIST" -e OUT="$OUT" -e HOST_UID="$(id -u)" -e HOST_GID="$(id -g)" -e DOCKER_BUILDKIT=0 ${cpus[@]+"${cpus[@]}"} \
  suites-webfw-harness bash "$W/webfw-inner.sh"
rc=$?
# only what this script made, by name
[ -f "$OUT/images-built.txt" ] && sort -u "$OUT/images-built.txt" | while read -r img; do docker image inspect "$img" >/dev/null 2>&1 && docker rmi "$img" >> "$OUT/cleanup.log" 2>&1; done
docker rmi suites-webfw-harness >> "$OUT/cleanup.log" 2>&1
git -C "$W/web-frameworks" rev-parse HEAD > "$OUT/suite-sha.txt"; echo "$PIN" > "$OUT/celeris-pin.txt"
echo "webfw $mode done rc=$rc (results in files only)"
exit $rc
