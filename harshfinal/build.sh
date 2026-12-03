#!/bin/bash
# usage: build.sh build | check          (host job; env: HM_S HM_OUT HM_SHA HM_MODE, HM_ARCH)
#   build  clones celeris (full history: the control builds need 12985d6, e8b5a6f and a1154a6), checks that the commit and the control commits are reachable from a
#          branch or tag, adds the worktrees the frozen scripts expect ($HM_S/final at the commit, $HM_S/w-t1old at 12985d6), and runs the frozen build_final.sh and
#          build_controls.sh (golang:1.27.4 in docker, the hm-gomod and hm-gocache volumes) for THIS host's architecture. Writes $HM_OUT/BINARIES.sha256.
#          mode final: the result must equal harshfinal/expected/BINARIES-<arch>.sha256 (the smoke's file, committed before the FINAL); a different hash, tree or
#          toolchain image fails the job, and a missing file fails it too. Other modes record only.
#   check  (mode rerun) recomputes the hashes of the binaries already in $HM_S and compares them with $HM_OUT/BINARIES.sha256.
set -euo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
hm_need_hms
: "${HM_OUT:?HM_OUT}"
export PATH="$HF/bin:$PATH"
hm_arch_checked
what=${1:-build}
CTL_CA=12985d6372f9fadb1c12940f30f5a21970855a36
CTL_D=a1154a6c998235d41d791be69731ab05e540e05c
BINS=(bin-final/hm.test bin-final/hm-race.test bin-final-d/hm.test bin-final-d/hm-race.test bin-final-ctl-ca/hm.test bin-final-ctl-ca/hm-race.test bin-final-ctl-d/hm.test bin-final-ctl-d/hm-race.test)
hashlines() { grep -E '^[0-9a-f]{64}  ' "$1" | sort -k2; }
compared() { grep -v -E '^# built ' "$1"; }

if [ "$what" = check ]; then
  [ -f "$HM_OUT/BINARIES.sha256" ] || hm_die "no $HM_OUT/BINARIES.sha256: nothing to check the binaries against"
  now=$(cd "$HM_S" && hm_sha256 "${BINS[@]}" | sort -k2)
  was=$(hashlines "$HM_OUT/BINARIES.sha256")
  [ "$now" = "$was" ] || hm_die "the binaries in $HM_S differ from the recorded BINARIES.sha256 (a void rule: binary not the recorded sha256)"
  hm_log "binaries match the recorded hashes"
  exit 0
fi
[ "$what" = build ] || hm_die "usage: build.sh build|check"
: "${HM_SHA:?HM_SHA}"
command -v git >/dev/null 2>&1 || hm_die "git is missing"
command -v shasum >/dev/null 2>&1 || hm_die "neither shasum nor sha256sum is available"
url=${HM_CELERIS_URL:-https://github.com/goceleris/celeris.git}
integ=$HM_S/integ
if [ -d "$integ/.git" ]; then git -C "$integ" fetch -q --tags origin; else git clone -q "$url" "$integ"; fi
for c in "$HM_SHA" "$CTL_CA" "$CTL_D"; do
  git -C "$integ" cat-file -e "$c^{commit}" 2>/dev/null || git -C "$integ" fetch -q origin "$c"
  held=$(git -C "$integ" for-each-ref --count=1 --contains "$c" --format='%(refname)' refs/remotes refs/tags)
  [ -n "$held" ] || hm_die "commit $c is contained in no branch or tag of goceleris/celeris: the cluster runs only code a maintainer pushed"
  hm_log "commit $c is contained in $held"
done
[ -d "$HM_S/final" ] || git -C "$integ" worktree add --detach "$HM_S/final" "$HM_SHA"
[ "$(git -C "$HM_S/final" rev-parse HEAD)" = "$HM_SHA" ] || hm_die "$HM_S/final is not at $HM_SHA"
[ -d "$HM_S/w-t1old" ] || git -C "$integ" worktree add --detach "$HM_S/w-t1old" "$CTL_CA"
mkdir -p "$HM_OUT/facts"
{
  "$FH/build_final.sh" final "$HM_S/final"
  "$FH/build_controls.sh" final
} 2>&1 | tee "$HM_OUT/facts/build.log"
[ "${PIPESTATUS[0]}" -eq 0 ] || hm_die "the frozen build scripts failed (see build.log)"
for b in "${BINS[@]}"; do [ -s "$HM_S/$b" ] || hm_die "binary missing after the build: $b"; done
img=$(docker image inspect --format '{{index .RepoDigests 0}}' golang:1.27.4 2>/dev/null || echo unknown)
{
  echo "# celeris $HM_SHA tree $(git -C "$HM_S/final" rev-parse 'HEAD^{tree}') arch $HM_ARCH"
  echo "# golang-image $img"
  echo "# controls ctl-ca $CTL_CA tree $(git -C "$HM_S/w-t1old" rev-parse 'HEAD^{tree}') ctl-d base $CTL_D patch $(hm_sha256 "$F/controls/ctl-d-revert-1438-on-a1154a6.patch" | cut -d' ' -f1)"
  echo "# built $(date -u +%FT%TZ) on $(hostname -s)"
  (cd "$HM_S" && hm_sha256 "${BINS[@]}" | sort -k2)
} >"$HM_OUT/BINARIES.sha256"
cat "$HM_OUT/BINARIES.sha256"
if [ "${HM_MODE:-}" = final ]; then
  exp=$HF/expected/BINARIES-$HM_ARCH.sha256
  [ -f "$exp" ] || hm_die "mode final needs $exp: the smoke's BINARIES.sha256 for $HM_ARCH, committed before the FINAL (the same sources and toolchain must give the same hashes)"
  if ! diff <(compared "$exp") <(compared "$HM_OUT/BINARIES.sha256"); then
    hm_die "the FINAL build differs from the smoke's recorded hashes (diff above): the run is void"
  fi
  hm_log "binary hashes equal the smoke's ($exp)"
fi
