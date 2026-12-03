#!/bin/bash
# usage: docker-ready.sh [probe]
# Is Docker usable by the runner user (docker info works)? Records what it finds in $HM_FACTS/docker-ready.txt.
#   probe            facts only: says what is missing and what would be done, never changes the host, exits 0.
#   (no argument)    exits 0 when Docker is ready. Otherwise: with HM_DOCKER_INSTALL=1 and a passwordless sudo it repairs the host ONLY the way the
#                    repository's dbservices role does it (docker-ready.yml runs the role on this host; an installed but unreachable Docker gets the
#                    role's own two steps, daemon started and socket opened). Without that it stops with a clear message.
set -uo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
mode=${1:-run}
facts=${HM_FACTS:-}
note() { echo "$*"; [ -z "$facts" ] || echo "$*" >>"$facts/docker-ready.txt"; }
[ -z "$facts" ] || mkdir -p "$facts"

docker_ok() { docker info >/dev/null 2>&1; }
have_bin=0; command -v docker >/dev/null 2>&1 && have_bin=1
ansible_bin=${HM_ANSIBLE_BIN:-/tmp/actions-runner-$(hostname -s)/ansible-venv/bin}
sudo_ok=0; $HM_SUDO true >/dev/null 2>&1 && sudo_ok=1

note "docker binary: $([ $have_bin = 1 ] && command -v docker || echo missing)"
note "docker.io package: $(dpkg -s docker.io 2>/dev/null | awk -F': ' '$1=="Status"{print $2}' | head -1 || true)"
note "daemon: $(systemctl is-active docker 2>&1 | head -1)"
note "socket: $(stat -c '%A %U:%G %n' /var/run/docker.sock 2>&1 | head -1)"
note "user: $(id -un) groups $(id -Gn | tr ' ' ',')"
note "passwordless sudo: $([ $sudo_ok = 1 ] && echo yes || echo no)"
note "ansible venv: $([ -x "$ansible_bin/ansible-playbook" ] && echo "$ansible_bin" || echo missing)"

if docker_ok; then
  note "docker usable: yes ($(docker version --format '{{.Server.Version}}' 2>/dev/null))"
  exit 0
fi
note "docker usable: NO ($(docker info 2>&1 | tail -1 | cut -c1-200))"
if [ "$mode" = probe ]; then
  if [ $have_bin = 0 ]; then
    note "would do: the dbservices role installs docker.io: $([ $sudo_ok = 1 ] && [ -x "$ansible_bin/ansible-playbook" ] && echo 'possible here (sudo and ansible are there)' || echo 'NOT possible here (needs passwordless sudo and the runner ansible)')"
  else
    note "would do: start the daemon and open the socket as the dbservices role does: $([ $sudo_ok = 1 ] && echo 'possible here' || echo 'NOT possible here (no passwordless sudo)')"
  fi
  exit 0
fi
[ "${HM_DOCKER_INSTALL:-0}" = 1 ] || hm_die "Docker is not usable for $(id -un) and HM_DOCKER_INSTALL is not 1. Fix the host (the dbservices role of the deploy installs it) or dispatch a probe to see why."
[ $sudo_ok = 1 ] || hm_die "Docker is not usable and the runner user has no passwordless sudo, so neither the install nor the socket step can run. Dispatch mode=probe for the facts."
if [ $have_bin = 0 ]; then
  [ -x "$ansible_bin/ansible-playbook" ] || hm_die "Docker is missing and the runner has no ansible ($ansible_bin): the dbservices role cannot be run here."
  note "installing docker through the dbservices role"
  PATH="$ansible_bin:$PATH" ANSIBLE_ROLES_PATH="$HF/../ansible/roles" ANSIBLE_COLLECTIONS_PATH="$(dirname "$ansible_bin")/../ansible-collections" \
    ansible-playbook -i localhost, "$HF/docker-ready.yml" || hm_die "the dbservices role failed"
else
  note "docker is installed but unreachable: the role's daemon and socket steps"
  $HM_SUDO systemctl start docker || true
  $HM_SUDO chmod 0666 /var/run/docker.sock || true
fi
docker_ok || hm_die "Docker is still not usable after the dbservices steps: $(docker info 2>&1 | tail -1 | cut -c1-200)"
note "docker usable: yes after repair ($(docker version --format '{{.Server.Version}}' 2>/dev/null)); the install is not manifest-tracked, so the teardown does not purge it"
