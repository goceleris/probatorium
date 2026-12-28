#!/bin/bash
# usage: build.sh build | check          (host job; env: HM_S HM_OUT HM_SHA HM_MODE, HM_ARCH)
#   build  clones celeris (full history: the control builds need 12985d6, e8b5a6f and a1154a6), checks that the commit and the control commits are reachable from a
#          branch or tag, adds the worktrees the frozen scripts expect ($HM_S/final at the commit, $HM_S/w-t1old at 12985d6), and runs the frozen build_final.sh and
#          build_controls.sh (golang:1.27.5 in docker, the hm-gomod and hm-gocache volumes) for THIS host's architecture. Writes $HM_OUT/BINARIES.sha256.
#          mode final: the result must equal harshfinal/expected/BINARIES-<arch>.sha256 (the smoke's file, committed before the FINAL); a different hash, tree or
#          toolchain image fails the job, and a missing file fails it too. Other modes record only.
#          modes topup and ctlrerun: the same build as the FINAL (all eight binaries), and the comparison with the FINAL's recorded hashes is RECORDED in
#          $HM_OUT/BINARIES-COMPARISON.txt (never a refusal). The control re-run needs only the ctl-ca set; building the others keeps the comparison complete.
#          mode supplementary (the supplementary run, harshfinal/README.md): builds ONLY the binary set bin-amended (and bin-amended-d) from the frozen hmx with the
#          amended k_test.go laid over it (supp/assemble.sh, handed to the frozen build.sh as HMX_DIR); no control build, no comparison with expected/. It never
#          touches bin-final. The hashes of the four binaries and of the two source files that differ are recorded in BINARIES.sha256.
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
SUPP=""
if [ "${HM_MODE:-}" = supplementary ]; then
  SUPP=1
  BINS=(bin-amended/hm.test bin-amended/hm-race.test bin-amended-d/hm.test bin-amended-d/hm-race.test)
fi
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
commits=("$HM_SHA" "$CTL_CA" "$CTL_D")
[ -z "$SUPP" ] || commits=("$HM_SHA")
for c in "${commits[@]}"; do
  git -C "$integ" cat-file -e "$c^{commit}" 2>/dev/null || git -C "$integ" fetch -q origin "$c"
  held=$(git -C "$integ" for-each-ref --count=1 --contains "$c" --format='%(refname)' refs/remotes refs/tags)
  [ -n "$held" ] || hm_die "commit $c is contained in no branch or tag of goceleris/celeris: the cluster runs only code a maintainer pushed"
  hm_log "commit $c is contained in $held"
done
[ -d "$HM_S/final" ] || git -C "$integ" worktree add --detach "$HM_S/final" "$HM_SHA"
[ "$(git -C "$HM_S/final" rev-parse HEAD)" = "$HM_SHA" ] || hm_die "$HM_S/final is not at $HM_SHA"
[ -n "$SUPP" ] || [ -d "$HM_S/w-t1old" ] || git -C "$integ" worktree add --detach "$HM_S/w-t1old" "$CTL_CA"
mkdir -p "$HM_OUT/facts"
if [ -n "$SUPP" ]; then
  [ ! -e "$HM_S/bin-amended" ] || hm_die "$HM_S/bin-amended exists already: the supplementary run builds its own, new binary set"
  HMX_DIR=$(bash "$HF/supp/assemble.sh" "$HM_S/hmx-amended") || hm_die "supp/assemble.sh failed"
  export HMX_DIR
  { "$FH/build_final.sh" amended "$HM_S/final"; } 2>&1 | tee "$HM_OUT/facts/build.log"
else
  {
    "$FH/build_final.sh" final "$HM_S/final"
    "$FH/build_controls.sh" final
  } 2>&1 | tee "$HM_OUT/facts/build.log"
fi
[ "${PIPESTATUS[0]}" -eq 0 ] || hm_die "the frozen build scripts failed (see build.log)"
for b in "${BINS[@]}"; do [ -s "$HM_S/$b" ] || hm_die "binary missing after the build: $b"; done
img=$(docker image inspect --format '{{index .RepoDigests 0}}' golang:1.27.5 2>/dev/null || echo unknown)
{
  echo "# celeris $HM_SHA tree $(git -C "$HM_S/final" rev-parse 'HEAD^{tree}') arch $HM_ARCH"
  echo "# golang-image $img"
  if [ -n "$SUPP" ]; then
    echo "# supplementary run: binary set bin-amended; hmx = the frozen files with k_test.go and k_incrnext_test.go (sources: harshfinal/supp)"
    (cd "$HM_S/hmx-amended" && hm_sha256 k_test.go k_incrnext_test.go | sed 's/^/# source /')
  else
    echo "# controls ctl-ca $CTL_CA tree $(git -C "$HM_S/w-t1old" rev-parse 'HEAD^{tree}') ctl-d base $CTL_D patch $(hm_sha256 "$F/controls/ctl-d-revert-1438-on-a1154a6.patch" | cut -d' ' -f1)"
  fi
  echo "# built $(date -u +%FT%TZ) on $(hostname -s)"
  (cd "$HM_S" && hm_sha256 "${BINS[@]}" | sort -k2)
} >"$HM_OUT/BINARIES.sha256"
cat "$HM_OUT/BINARIES.sha256"
# the toolchain every binary was built with, into the artifact (release ruling of 11 Dec: every final-run leg prints go version)
docker run --rm -v "$HM_S":/s:ro "${HM_IMAGES[0]}" sh -c 'cd /s && go version "$@"' sh "${BINS[@]}" >"$HM_OUT/go-version.txt" || hm_die "go version of the built binaries failed"
cat "$HM_OUT/go-version.txt"
if [ ! -s "$HM_OUT/go-version.txt" ] || grep -vE '^[^:]+: go1\.27\.5( |$)' "$HM_OUT/go-version.txt"; then hm_die "a test binary was not built with go1.27.5: nothing is run"; fi
for b in "${BINS[@]}"; do grep -q "^$b: go1\.27\.5" "$HM_OUT/go-version.txt" || hm_die "$b is not in the Go version record: nothing is run"; done
if [ "${HM_MODE:-}" = final ]; then
  exp=$HF/expected/BINARIES-$HM_ARCH.sha256
  [ -f "$exp" ] || hm_die "mode final needs $exp: the smoke's BINARIES.sha256 for $HM_ARCH, committed before the FINAL (the same sources and toolchain must give the same hashes)"
  if ! diff <(compared "$exp") <(compared "$HM_OUT/BINARIES.sha256"); then
    hm_die "the FINAL build differs from the smoke's recorded hashes (diff above): the run is void"
  fi
  hm_log "binary hashes equal the smoke's ($exp)"
fi
# Modes topup and ctlrerun build exactly as the FINAL did (the frozen build scripts, the digest-pinned toolchain image) and RECORD the comparison with the binaries
# the FINAL recorded for this architecture (harshfinal/topup/FINAL-BINARIES-<arch>.sha256, a copy of the BINARIES.sha256 of run 47277496272). They never refuse on a
# difference: the comparison is part of the output (BINARIES-COMPARISON.txt, the step summary) and the reader decides.
if [ "${HM_MODE:-}" = topup ] || [ "${HM_MODE:-}" = ctlrerun ]; then
  ref=${HM_FINAL_BINARIES_REF:-$HF/topup/FINAL-BINARIES-$HM_ARCH.sha256}
  cmpf=$HM_OUT/BINARIES-COMPARISON.txt
  nbad=0; nsame=0; hbad=0
  {
    echo "mode $HM_MODE on $(hostname -s) ($HM_ARCH): the binaries built in this run against the binaries the FINAL recorded (run 47277496272)"
    if [ -f "$ref" ]; then
      echo "reference: $ref (sha256 $(hm_sha256 "$ref" | cut -d' ' -f1))"
      while read -r h n; do
        now=$(awk -v n="$n" '$2 == n { print $1 }' "$HM_OUT/BINARIES.sha256")
        if [ "$now" = "$h" ]; then echo "IDENTICAL  $n  $h"; nsame=$((nsame + 1))
        else echo "DIFFERENT  $n  FINAL $h  this run ${now:-missing}"; nbad=$((nbad + 1)); fi
      done < <(hashlines "$ref")
      # the header lines (commit, tree, toolchain image digest, control commits and patch), without the build time
      if ! diff <(compared "$ref" | grep -v -E '^[0-9a-f]{64}  ') <(compared "$HM_OUT/BINARIES.sha256" | grep -v -E '^[0-9a-f]{64}  ') >"$HM_OUT/BINARIES-HEADER-DIFF.txt" 2>&1; then
        hbad=$(grep -c '^[<>]' "$HM_OUT/BINARIES-HEADER-DIFF.txt" || true)
        echo "DIFFERENT header lines ($hbad, see BINARIES-HEADER-DIFF.txt):"; sed 's/^/  /' "$HM_OUT/BINARIES-HEADER-DIFF.txt"
      else
        echo "IDENTICAL header lines (celeris commit and tree, toolchain image digest, control commits and patch)"
      fi
      if [ "$nbad" -eq 0 ] && [ "$hbad" -eq 0 ] && [ "$nsame" -gt 0 ]; then echo "RESULT: BIT-IDENTICAL to the FINAL's: $nsame binaries, the same sources and toolchain"
      else echo "RESULT: NOT IDENTICAL to the FINAL's: $nbad of $((nbad + nsame)) binaries differ, $hbad header line(s) differ; the run goes on and records this"; fi
    else
      echo "RESULT: NO REFERENCE: $ref does not exist; nothing was compared"
    fi
  } >"$cmpf"
  cat "$cmpf"
  { echo "### binaries against the FINAL's ($HM_MODE, ${HM_HOST:-$(hostname -s)})"; echo '```'; cat "$cmpf"; echo '```'; } >>"${GITHUB_STEP_SUMMARY:-/dev/null}"
fi
