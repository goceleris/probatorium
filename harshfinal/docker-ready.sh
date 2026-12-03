#!/bin/bash
# usage: docker-ready.sh [probe]
# The host job's check that Docker is usable by the runner user. It installs and repairs NOTHING: Docker is prepared by the bootstrap (docker-prepare.yml: the
# repository's dbservices role, recorded in the install manifest, removed by the teardown), so that the host is left exactly as the benchmark flow leaves it.
#   probe          the facts and the checks of docker-state.sh report (who installed Docker, the pristine check as the host is now, whether the install
#                  would be refused); exits 0.
#   (no argument)  exits 0 when `docker info` works; otherwise stops with a clear message.
set -uo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
facts=${HM_FACTS:-}
if [ "${1:-}" = probe ]; then
  out=$(bash "$HF/docker-state.sh" report 2>&1)
  echo "$out"
  [ -z "$facts" ] || { mkdir -p "$facts"; echo "$out" >"$facts/docker-ready.txt"; }
  exit 0
fi
if docker info >/dev/null 2>&1; then
  echo "docker usable: yes ($(docker version --format '{{.Server.Version}}' 2>/dev/null))"
  exit 0
fi
hm_die "Docker is not usable for $(id -un): $(docker info 2>&1 | tail -1 | cut -c1-200). The bootstrap prepares it (harshfinal/docker-prepare.yml); a probe says what the host offers."
