#!/bin/bash
# usage: probe.sh            (mode probe: facts only; no fixtures, no build, nothing of the test suite is started)
# Records what the final run depends on, for the declaration: kernel, CPUs, memory, boot id, runner user and sudo, whether /tmp and the home directory are tmpfs,
# the disks, Docker (installed? usable? what the install would take), one small image pulled (with the Cloudflare pin only if the plain pull fails) and a Docker
# network created and removed under a throwaway name, a tmpfs mount of the kind hm-pg uses, and the tools the scripts need.
set -uo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
: "${HM_FACTS:?HM_FACTS}" "${HM_RUN_DIR:?HM_RUN_DIR}"
mkdir -p "$HM_FACTS"
out=$HM_FACTS/probe-$HM_TAG.txt
sec() { echo; echo "== $*"; }
run() { echo "\$ $*"; "$@" 2>&1 | head -n "${HM_PROBE_LINES:-40}"; }
{
  echo "probe $(date -u +%FT%TZ) on $(hostname -s) arch $(hm_arch) cpus $(hm_cpus)"
  sec "kernel and boot"
  run uname -a
  echo "boot_id $(cat /proc/sys/kernel/random/boot_id 2>/dev/null)"
  run uptime
  sec "memory"
  run grep -E '^(MemTotal|MemFree|MemAvailable|SwapTotal|Shmem):' /proc/meminfo
  echo "memory_gib $(hm_memtotal_gib)"
  sec "runner user, sudo"
  echo "user $(id -un) uid $(id -u) groups $(id -Gn | tr ' ' ',') home ${HOME:-unset}"
  echo "passwordless sudo: $($HM_SUDO true >/dev/null 2>&1 && echo yes || echo no)"
  sec "filesystems"
  echo "tmp_fstype $(hm_fstype /tmp)"
  echo "home_fstype $(hm_fstype "${HOME:-/}")  run_dir $HM_RUN_DIR fstype $(hm_fstype "$HM_RUN_DIR") free_gib $(hm_free_gib "$HM_RUN_DIR")"
  echo "runner temp ${RUNNER_TEMP:-unset} fstype $(hm_fstype "${RUNNER_TEMP:-/tmp}")"
  run df -h
  sec "limits and kernel features"
  echo "ulimit -l $(ulimit -l)  io_uring_disabled $(cat /proc/sys/kernel/io_uring_disabled 2>/dev/null || echo n/a)  cgroup $(stat -fc %T /sys/fs/cgroup 2>/dev/null)"
  sec "tools"
  for t in docker git python3 jq curl shasum sha256sum perl awk findmnt pgrep xargs ansible-playbook; do echo "$t: $(command -v "$t" || echo missing)"; done
  echo "ansible venv: $([ -x "/tmp/actions-runner-$(hostname -s)/ansible-venv/bin/ansible-playbook" ] && echo present || echo missing)"
  sec "docker: who installed it, the pristine check as the host is now, whether an install would be refused (nothing is installed or removed here)"
  bash "$HF/docker-ready.sh" probe
  if docker info >/dev/null 2>&1; then
    run docker version
    run docker info --format 'root={{.DockerRootDir}} driver={{.Driver}} cgroup={{.CgroupVersion}} cpus={{.NCPU}} mem={{.MemTotal}} runtimes={{.Runtimes}}'
    echo "containers $(docker ps -aq | wc -l | tr -d ' ') volumes $(docker volume ls -q | wc -l | tr -d ' ') images $(docker image ls -q | wc -l | tr -d ' ')"
    run docker ps -a --format '{{.Names}} {{.Image}} {{.Status}}'
    run docker image ls --format '{{.Repository}}:{{.Tag}} {{.ID}}'
    docker_root=$(docker info --format '{{.DockerRootDir}}' 2>/dev/null)
    [ -z "$docker_root" ] || echo "docker root fstype $(hm_fstype "$docker_root") free_gib $(hm_free_gib "$docker_root")"
    sec "one small image (busybox), pulled the way images.sh pulls"
    HM_FACTS="" bash "$HF/images.sh" busybox:latest 2>&1 | tail -15
    sec "a Docker network created and removed, and a tmpfs mount of the kind hm-pg uses"
    net=hm-probe-$HM_TAG
    docker network create "$net" 2>&1 && docker network inspect "$net" --format 'network {{.Name}} created, driver {{.Driver}}' 2>&1
    docker network rm "$net" 2>&1
    docker run --rm --tmpfs /probe:rw,size=64m busybox:latest sh -c 'df -h /probe | tail -1' 2>&1
  else
    echo "docker is not usable: no image pull, network or tmpfs test"
  fi
  sec "end"
  echo "probe done $(date -u +%FT%TZ)"
} 2>&1 | tee "$out"
