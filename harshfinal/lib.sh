#!/bin/bash
# Shared helpers of the harshfinal host scripts. Sourced, never run.
# HF = this directory (harshfinal), F = the frozen files, FH = the frozen harsh-matrix directory.
# shellcheck disable=SC2034  # FH and HM_IMAGES are used by the scripts that source this file
HF=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
F=$HF/F
FH=$F/harsh-matrix
HM_SUDO=${HM_SUDO-sudo -n}   # empty = no sudo (tests); unset = sudo -n, never a password prompt
# names the files of THIS dispatch inside a results area that a later rerun dispatch writes into again
HM_TAG=${HM_TAG:-${GITHUB_RUN_ID:-local}-${GITHUB_RUN_ATTEMPT:-1}}

hm_log() { printf '%s %s\n' "$(date -u +%FT%TZ)" "$*"; }
hm_die() { printf 'ERROR: %s\n' "$*" >&2; exit 1; }
hm_sha256() { if command -v sha256sum >/dev/null 2>&1; then sha256sum "$@"; else shasum -a 256 "$@"; fi; }
hm_arch() { case "$(uname -m)" in x86_64 | amd64) echo amd64 ;; aarch64 | arm64) echo arm64 ;; *) uname -m ;; esac; }
hm_cpus() { nproc 2>/dev/null || getconf _NPROCESSORS_ONLN; }
# filesystem type of the mount that holds a path
hm_fstype() { findmnt -no FSTYPE -T "$1" 2>/dev/null || stat -f -c %T "$1" 2>/dev/null || echo unknown; }
# free GiB (integer) on the filesystem of a path
hm_free_gib() { df -Pk "$1" | awk 'NR==2 { printf "%d", $4 / 1048576 }'; }
# the CPU facts the load rule depends on, and the refusal when nproc (what --load-limit, --high, --low and --alert are computed from) is below the online CPUs
hm_cpu_facts() { printf 'nproc=%s online=%s cpuinfo=%s allowed=%s' "$(hm_cpus)" "$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo ?)" "$(grep -c '^processor' /proc/cpuinfo 2>/dev/null || echo ?)" "$(awk '/^Cpus_allowed_list/ { print $2 }' /proc/self/status 2>/dev/null)"; }
hm_cpu_ok() {
  local n on ci
  n=$(hm_cpus); on=$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo "$n"); ci=$(grep -c '^processor' /proc/cpuinfo 2>/dev/null || echo 0)
  case "$n$on$ci" in *[!0-9]*) return 0 ;; esac
  [ "$n" -ge "$on" ] && [ "$n" -ge "$ci" ]
}
hm_memtotal_gib() { awk '/^MemTotal:/ { printf "%d", $2 / 1048576 }' /proc/meminfo 2>/dev/null || echo 0; }

# Every shipped script that starts a frozen script needs HM_S, an existing directory on disk. The frozen scripts default it to the
# laptop's scratchpad path (replaced by /laptop-path-removed/... in the copy), which must never be used.
hm_need_hms() {
  [ -n "${HM_S:-}" ] || hm_die "HM_S is not set: the frozen scripts would fall back to their laptop default"
  case "$HM_S" in *laptop-path-removed*) hm_die "HM_S names the laptop default: $HM_S" ;; esac
  [ -d "$HM_S" ] || hm_die "HM_S is not a directory: $HM_S"
  export HM_S
}
# a directory under which results are kept must be on disk, not tmpfs/ramfs (a reboot would wipe it, and memory would fill)
hm_need_disk() {
  local t
  t=$(hm_fstype "$1")
  case "$t" in
    tmpfs | ramfs | devtmpfs)
      if [ "${HM_MODE:-}" = probe ]; then echo "WARNING: $1 is on $t, not on disk (a probe records this; the other modes refuse)"; return 0; fi
      hm_die "$1 is on $t, not on disk" ;;
  esac
}
hm_arch_checked() {
  case "${HM_ARCH:-}" in amd64 | arm64) ;; *) HM_ARCH=$(hm_arch) ;; esac
  export HM_ARCH
}
# the images the test suite uses
HM_IMAGES=(golang:1.27.4 postgres:16 redis:7.4 valkey/valkey:8 memcached:1.6.41)
