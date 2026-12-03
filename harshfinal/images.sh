#!/bin/bash
# usage: images.sh [image ...]        (default: golang:1.27.4 postgres:16 redis:7.4 valkey/valkey:8 memcached:1.6.41)
# Pulls what the matrix needs and records the digests in $HM_FACTS/image-digests.txt. An image already on the host is kept (same bytes for the smoke and the FINAL).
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
rc=0
for img in "${imgs[@]}"; do
  if docker image inspect "$img" >/dev/null 2>&1; then hm_log "image present: $img"; continue; fi
  hm_log "pulling $img"
  if pull_tries "$img" 1; then continue; fi
  hm_log "plain pull of $img failed; trying with the R2 pin"
  if pin && pull_tries "$img" 3; then continue; fi
  echo "ERROR: could not pull $img" >&2; rc=1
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
