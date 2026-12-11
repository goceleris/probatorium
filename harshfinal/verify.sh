#!/bin/bash
# usage: verify.sh            (host job step 2; needs HM_S, HM_FACTS, HM_RUN_DIR from paths.sh; HM_MANIFEST_SHA256 = the dispatch input)
# 1. check-manifest.sh: the shipped files and F against the manifests (the dispatch is refused on a different manifest hash);
# 2. records the host as found: kernel, CPUs, memory, boot id, docker version, free disk, runner user, whether /tmp is tmpfs, df of the results path;
# 3. refuses a results path on tmpfs/ramfs, and less than HM_MIN_FREE_GIB (default 60) free on it.
set -euo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
hm_need_hms
: "${HM_FACTS:?HM_FACTS}" "${HM_RUN_DIR:?HM_RUN_DIR}"
mkdir -p "$HM_FACTS"
hm_log "manifest check"
bash "$HF/check-manifest.sh" "${HM_MANIFEST_SHA256:-}" | tee "$HM_FACTS/manifest-check.txt"
hm_sha256 "$HF/MANIFEST-CLUSTER.sha256" | tee -a "$HM_FACTS/manifest-check.txt"
for tool in git python3 awk docker; do
  command -v "$tool" >/dev/null 2>&1 || echo "tool missing: $tool" | tee -a "$HM_FACTS/manifest-check.txt"
done
hm_need_disk "$HM_RUN_DIR"
if ! hm_cpu_ok; then
  msg="nproc ($(hm_cpus)) is below the online CPUs ($(hm_cpu_facts)): the load rule would be computed from too few CPUs and would excuse hangs too easily"
  if [ "${HM_MODE:-}" = probe ]; then echo "WARNING: $msg" | tee -a "$HM_FACTS/manifest-check.txt"; else hm_die "$msg"; fi
fi
free=$(hm_free_gib "$HM_RUN_DIR")
min=${HM_MIN_FREE_GIB:-60}
{
  echo "time $(date -u +%FT%TZ)"
  echo "host $(hostname -s) arch $(hm_arch) cpus (nproc) $(hm_cpus) online $(getconf _NPROCESSORS_ONLN) allowed $(grep -E '^Cpus_allowed_list' /proc/self/status | cut -f2)"
  echo "kernel $(uname -srvm)"
  echo "boot_id $(cat /proc/sys/kernel/random/boot_id 2>/dev/null || echo unknown)"
  echo "memory_gib $(hm_memtotal_gib)  ($(grep -E '^(MemTotal|MemAvailable|SwapTotal):' /proc/meminfo 2>/dev/null | tr -s ' ' | tr '\n' ';'))"
  echo "runner_user $(id -un) uid $(id -u) groups $(id -Gn | tr ' ' ',')"
  echo "home ${HOME:-unset}"
  echo "tmp_fstype $(hm_fstype /tmp)  (tmpfs: nothing of the test suite may live there)"
  echo "run_dir $HM_RUN_DIR fstype $(hm_fstype "$HM_RUN_DIR") free_gib $free (minimum $min)"
  echo "docker_version $(docker version --format 'client {{.Client.Version}} server {{.Server.Version}} {{.Server.Os}}/{{.Server.Arch}}' 2>&1 | head -1)"
  echo "df_run_dir"; df -h "$HM_RUN_DIR"
  echo "df_all"; df -h 2>/dev/null | grep -v -E 'tmpfs|overlay|^udev' | head -20
  echo "python3 $(python3 --version 2>&1)"
  echo "git $(git --version 2>&1)"
} >"$HM_FACTS/host-facts-$HM_TAG.txt"
cat "$HM_FACTS/host-facts-$HM_TAG.txt"
[ "$free" -ge "$min" ] || hm_die "only $free GiB free on the results disk; the run needs at least $min GiB (void below 40)"
cp /proc/sys/kernel/random/boot_id "$HM_FACTS/boot-id-start.txt" 2>/dev/null || true
hm_log "verify ok (manifest $(hm_sha256 "$HF/MANIFEST-CLUSTER.sha256" | cut -d' ' -f1))"
