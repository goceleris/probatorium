#!/bin/bash
# usage: images.sh [image ...]        (default: golang:1.27.4 postgres:16 redis:7.4 valkey/valkey:8 memcached:1.6.41)
# Pulls what the test suite needs and records the digests in $HM_FACTS/image-digests.txt. An image already on the host is kept (same bytes for the smoke and the FINAL).
# A plain pull is tried first. Only when it fails, the dbservices role's workaround is used, line for line: the cluster's route to 172.64.66.1/.2 (the
# Cloudflare R2 host of Docker Hub's blobs) is black-holed, so the R2 host is pinned to 172.64.66.3 in /etc/hosts for the pulls and the pin is removed again
# (on exit, whatever happened). HM_HOSTS_FILE and HM_SUDO exist for the tests.
set -uo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
PIN="172.64.66.3 docker-images-prod.6aa30f8b08e16409b46e0173d6de2f56.r2.cloudflarestorage.com"
HOSTS=${HM_HOSTS_FILE:-/etc/hosts}
imgs=("$@")
[ ${#imgs[@]} -gt 0 ] || imgs=("${HM_IMAGES[@]}")
pinned=0
unpin() {
  [ "$pinned" = 1 ] || return 0
  local tmp
  tmp=$(mktemp)
  grep -vxF "$PIN" "$HOSTS" >"$tmp" || true
  # shellcheck disable=SC2086
  $HM_SUDO tee "$HOSTS" <"$tmp" >/dev/null
  if grep -qxF "$PIN" "$HOSTS"; then echo "WARNING: the R2 pin is still in $HOSTS" >&2; else hm_log "R2 pin removed from $HOSTS"; fi
  pinned=0
}
trap unpin EXIT
pin() {
  [ "$pinned" = 0 ] || return 0
  grep -qxF "$PIN" "$HOSTS" || printf '%s\n' "$PIN" | $HM_SUDO tee -a "$HOSTS" >/dev/null || return 1
  pinned=1
  hm_log "R2 host pinned to 172.64.66.3 in $HOSTS (the dbservices role's workaround)"
}
pull_tries() {  # image tries
  local i
  for ((i = 1; i <= $2; i++)); do
    docker pull "$1" && return 0
    [ "$i" -lt "$2" ] && sleep "${HM_PULL_PAUSE:-10}"
  done
  return 1
}
# The toolchain image of a final, a rerun, a supplementary run, a top-up or a control re-run is pulled BY THE DIGEST the smoke recorded (the "# golang-image" line of harshfinal/expected/BINARIES-<arch>.sha256), and
# tagged golang:1.27.4 for the frozen scripts. The teardown removes the images this run added, so the final pulls again; a tag that was pushed again in between would
# change the binaries and void the hash comparison. The digest cannot move.
pinned_ref() {  # image: prints the recorded repo@digest for the toolchain image, else nothing
  [ "$1" = golang:1.27.4 ] || return 0
  case "${HM_MODE:-}" in final | rerun | supplementary | topup | ctlrerun) ;; *) return 0 ;; esac
  local f=${HM_EXPECTED_DIR:-$HF/expected}/BINARIES-${HM_ARCH:-$(hm_arch)}.sha256
  [ -f "$f" ] || return 0
  sed -n 's/^# golang-image \(.*@sha256:[0-9a-f]\{64\}\)$/\1/p' "$f" | head -1
}
rc=0
for img in "${imgs[@]}"; do
  if docker image inspect "$img" >/dev/null 2>&1; then hm_log "image present: $img"; continue; fi
  ref=$(pinned_ref "$img"); ref=${ref:-$img}
  hm_log "pulling $ref"
  if pull_tries "$ref" 1 || { hm_log "plain pull of $ref failed; trying with the R2 pin"; pin && pull_tries "$ref" 3; }; then
    [ "$ref" = "$img" ] || { docker tag "$ref" "$img" && hm_log "tagged $ref as $img"; }
    continue
  fi
  echo "ERROR: could not pull $ref" >&2; rc=1
done
unpin
if [ -n "${HM_FACTS:-}" ]; then
  mkdir -p "$HM_FACTS"
  for img in "${imgs[@]}"; do
    printf '%s %s\n' "$img" "$(docker image inspect --format '{{index .RepoDigests 0}}' "$img" 2>/dev/null || echo unknown)"
  done >"$HM_FACTS/image-digests.txt"
  cat "$HM_FACTS/image-digests.txt"
fi
exit $rc
