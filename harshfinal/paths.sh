#!/bin/bash
# usage: paths.sh            (first step of the host job; the inputs come from the environment)
# Decides where this run keeps everything and writes it to $GITHUB_ENV (or prints it when GITHUB_ENV is unset):
#   HM_BASE      $HOME/harsh-matrix-final   (override HM_BASE). On disk, NOT under the runner's directory: the runner lives under /tmp (tmpfs)
#                and its teardown deletes it, and the cell containers leave root-owned files.
#   HM_RUN_DIR   <base>/<mode>-<sha12>-<run id>-<attempt>;  rerun: the newest final-<sha12>-* that has a results directory
#   HM_S         <run dir>/hm        celeris clone, worktrees, binaries (the frozen scripts' scratch directory)
#   HM_OUT       <run dir>/out       everything that is uploaded
#   HM_R         <out>/results       the results directory of the test suite (its siblings <R>.FINAL-RUN.txt and <R>-alone* sit in out/)
# Inputs: HM_MODE (probe|smoke|final|rerun|supplementary|topup|ctlrerun), HM_SHA (40 hex), HM_HOST, GITHUB_RUN_ID, GITHUB_RUN_ATTEMPT.
set -euo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
: "${HM_MODE:?HM_MODE}" "${HM_SHA:?HM_SHA}"
[[ $HM_SHA =~ ^[0-9a-f]{40}$ ]] || hm_die "celeris sha is not 40 hex characters: $HM_SHA"
base=${HM_BASE:-${HOME:?HOME is not set}/harsh-matrix-final}
sha12=${HM_SHA:0:12}
run=${GITHUB_RUN_ID:-local}-${GITHUB_RUN_ATTEMPT:-1}
mkdir -p "$base"
case "$HM_MODE" in
  probe) slug=probe-$run ;;
  smoke) slug=smoke-$sha12-$run ;;
  final) slug=final-$sha12-$run ;;
  supplementary) slug=supp-$sha12-$run ;;
  topup) slug=topup-$sha12-$run ;;
  ctlrerun) slug=ctlrerun-$sha12-$run ;;
  rerun)
    slug=""
    for d in "$base"/final-"$sha12"-*/; do
      d=${d%/}
      [ -e "$d/out/results.FINAL-RUN.txt" ] || continue
      if [ -z "$slug" ] || [ "$d" -nt "$base/$slug" ]; then slug=${d##*/}; fi
    done
    [ -n "$slug" ] || hm_die "mode rerun: no final-$sha12-* directory with a results.FINAL-RUN.txt under $base (a reboot or a wiped home loses it: the FINAL is then repeated)"
    ;;
  *) hm_die "unknown mode: $HM_MODE" ;;
esac
run_dir=$base/$slug
mkdir -p "$run_dir/hm" "$run_dir/out/facts"
hm_need_disk "$run_dir"
out=${GITHUB_ENV:-/dev/stdout}
{
  echo "HM_BASE=$base"
  echo "HM_RUN_DIR=$run_dir"
  echo "HM_S=$run_dir/hm"
  echo "HM_OUT=$run_dir/out"
  echo "HM_R=$run_dir/out/results"
  echo "HM_FACTS=$run_dir/out/facts"
  echo "HM_ARCH=$(hm_arch)"
  echo "HM_CPUS=$(hm_cpus)"
} >>"$out"
hm_log "run directory $run_dir ($(hm_fstype "$run_dir"), $(hm_free_gib "$run_dir") GiB free)"
