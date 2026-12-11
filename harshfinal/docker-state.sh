#!/bin/bash
# shellcheck disable=SC2015  # `a && b || c` chains below report a failure of b; c does not fail
# usage: docker-state.sh record|decide|open|manifest|ready|remove|check|report
# Leaves a bench host exactly as the benchmark flow leaves it. Self-contained on purpose: the playbooks copy this one file to the host and run it there
# (ansible.builtin.script), the host job runs it from the checkout, and the tests run it against stub commands.
#
# The benchmark flow, which this follows and does not extend:
#   - ansible/roles/dbservices installs docker.io when it is missing, starts the daemon and opens the socket (deploy.yml: "ONLY the dbservices role may install docker");
#   - the deploy writes what it installed into the install manifest ($HM_MANIFEST, /tmp/celeris-bench-manifest.json: installed_packages, prior_sysctl, ...);
#   - the teardown's cleanup.yml reads that manifest and apt-purges what WE installed, kills every container, prunes dangling images and unused volumes, and
#     drops the manifest. A host is pristine when the manifest is gone (mage Status: "no manifest (pristine)") and nothing the manifest listed is left.
# So here: Docker present on the host stays exactly as found; Docker absent is installed by the same role, recorded in the same manifest, and removed by the same cleanup.
# Our own objects are removed by EXACT NAME (nothing is pruned): the containers hm-* and hmrun-pf-*, the network hm-net, the volumes hm-gomod and hm-gocache, the
# tagged images we pulled that were not on the host at the start (ids recorded at the start). The results under $HM_BASE are meant to stay.
#
#   record    write the start state ($HM_BASE/.start-state/$HM_TAG) BEFORE anything is installed or pulled: docker binary and package, daemon, socket unit and mode,
#             manifest, hosts pin, and the images, containers, networks and volumes on the host. Creates $HM_BASE for the runner user (HM_OWNER). When Docker is there
#             but not usable, the objects are recorded by `open`, still before anything of ours exists.
#   decide    exit 0: nothing to install (Docker is there); 10: Docker must be installed and its removal can be proven; 20: it must be installed and removal CANNOT
#             be proven, so nothing is installed (the reasons are printed). The probe and the playbooks use this.
#   open      Docker is installed but not usable: start the daemon and open the socket, as the dbservices role does, noting what was changed.
#   manifest  Docker was absent at the start: record docker.io in the install manifest (merged with what is there) BEFORE the install, so a failed or cancelled install is purged.
#   ready     exit 0 when `docker info` works.
#   recorded  exit 0 when the start record is complete (the playbook checks it before the run goes on).
#   remove    remove our objects by name when the start record does not list them, stop the daemon if we started it, restore the socket mode, take the hosts pin out.
#             Idempotent. Never prunes. Without a complete start record it removes NOTHING and fails (exit 2), with a line in the log, in $STATE/TEARDOWN-FAILED.txt and
#             in $HM_FAIL_ROWS (the FAIL-ROWS.txt of the results) when that is set: it never guesses.
#   check     the pristine check: exit 1 and say what is left when the host is not as the start state (or, without one, as a host nothing ran on).
#   report    facts and the checks, changing nothing (the probe).
# Environment: HM_BASE, HM_TAG, HM_OWNER (chown the state to this user), HM_FAIL_ROWS, HM_MANIFEST, HM_SOCK, HM_HOSTS_FILE, HM_SUDO (empty = none; default sudo -n unless root).
set -uo pipefail
cmd=${1:-}
HM_BASE=${HM_BASE:-${HOME:-/root}/harsh-matrix-final}
HM_TAG=${HM_TAG:-${GITHUB_RUN_ID:-local}-${GITHUB_RUN_ATTEMPT:-1}}
HM_MANIFEST=${HM_MANIFEST:-/tmp/celeris-bench-manifest.json}
HM_SOCK=${HM_SOCK:-/var/run/docker.sock}
HM_HOSTS_FILE=${HM_HOSTS_FILE:-/etc/hosts}
if [ "$(id -u)" = 0 ]; then HM_SUDO=""; else HM_SUDO=${HM_SUDO-sudo -n}; fi
STATE=$HM_BASE/.start-state/$HM_TAG
PIN="172.64.66.3 docker-images-prod.6aa30f8b08e16409b46e0173d6de2f56.r2.cloudflarestorage.com"
FIXTURES="hm-pg hm-mc hm-mc2 hm-redis hm-valkey hm-rcl"
NETWORK=hm-net
VOLUMES="hm-gomod hm-gocache"
TAGS="golang:1.27.4 postgres:16 redis:7.4 valkey/valkey:8 memcached:1.6.41 busybox:latest"

say() { printf '%s\n' "$*"; }
priv() { $HM_SUDO "$@"; }
usable() { docker info >/dev/null 2>&1; }
pkg_state() { dpkg-query -W -f='${Status}' "$1" 2>/dev/null | grep -q 'install ok installed' && echo installed || echo not-installed; }
daemon_state() { if command -v systemctl >/dev/null 2>&1; then systemctl is-active docker 2>/dev/null | head -1 || true; else echo unknown; fi; }
sock_mode() { if [ -e "$HM_SOCK" ]; then stat -c %a "$HM_SOCK" 2>/dev/null || echo unknown; else echo none; fi; }
manifest_state() {  # absent | empty | lists-docker | other-installs | unreadable
  [ -f "$HM_MANIFEST" ] || { echo absent; return; }
  python3 - "$HM_MANIFEST" <<'PY' 2>/dev/null || echo unreadable
import json, sys
m = json.load(open(sys.argv[1]))
pk = m.get("installed_packages") or []
if "docker.io" in pk: print("lists-docker")
elif pk or m.get("installed_toolchains") or m.get("prior_sysctl"): print("other-installs")
else: print("empty")
PY
}
image_ids() { docker images -q --no-trunc 2>/dev/null | sort -u; }
get() { sed -n "s/^$1=//p" "$STATE/start.env" 2>/dev/null | tail -1; }
setkv() { local tmp; tmp=$(mktemp); grep -v "^$1=" "$STATE/start.env" >"$tmp" 2>/dev/null; echo "$1=$2" >>"$tmp"; cat "$tmp" >"$STATE/start.env"; }
socket_state() { echo "enabled=$(systemctl is-enabled docker.socket 2>/dev/null | head -1) active=$(systemctl is-active docker.socket 2>/dev/null | head -1)"; }
# the objects on the host before this run puts anything there: the only thing a removal is ever allowed to compare with
record_objects() {
  image_ids >"$STATE/images-before.txt"
  docker ps -a --format '{{.Names}}' 2>/dev/null | sort -u >"$STATE/containers-before.txt"
  docker network ls --format '{{.Name}}' 2>/dev/null | sort -u >"$STATE/networks-before.txt"
  docker volume ls -q 2>/dev/null | sort -u >"$STATE/volumes-before.txt"
  setkv OBJECTS known; setkv RECORD complete
}
# a removal needs a complete start record; without one it removes nothing and fails loudly (never a guess)
fail_loudly() {
  local msg="TEARDOWN REMOVED NOTHING: $*"
  say "$msg"
  mkdir -p "$STATE" 2>/dev/null; printf '%s\t%s\n' "$(date -u +%FT%TZ)" "$msg" >>"$STATE/TEARDOWN-FAILED.txt" 2>/dev/null
  [ -z "${HM_FAIL_ROWS:-}" ] || { mkdir -p "$(dirname "$HM_FAIL_ROWS")" 2>/dev/null; printf '%s\t%s\n' "$(date -u +%FT%TZ)" "$msg" >>"$HM_FAIL_ROWS" 2>/dev/null; }
  return 0
}
listed() { grep -qxF "$2" "$STATE/$1-before.txt" 2>/dev/null; }

case "$cmd" in
record)
  mkdir -p "$STATE"
  if [ "$(get RECORD)" = complete ]; then say "start state already recorded: $STATE"; exit 0; fi   # the first complete record of a dispatch wins
  : >"$STATE/start.env"
  {
    echo "TIME=$(date -u +%FT%TZ)"
    echo "DOCKER_BIN=$(command -v docker >/dev/null 2>&1 && echo 1 || echo 0)"
    echo "DOCKER_PKG=$(pkg_state docker.io)"
    echo "DAEMON=$(daemon_state)"
    echo "DOCKER_SOCKET_UNIT=$(socket_state)"
    echo "SOCK_MODE=$(sock_mode)"
    echo "MANIFEST=$(manifest_state)"
    echo "PIN=$(grep -qxF "$PIN" "$HM_HOSTS_FILE" 2>/dev/null && echo present || echo absent)"
  } >>"$STATE/start.env"
  d0=$(daemon_state)
  if usable; then
    # `docker info` can start the daemon through socket activation: that daemon is ours to stop again
    [ "$d0" = active ] || { [ "$(daemon_state)" != active ] || setkv DAEMON_STARTED 1; }
    setkv USABLE 1; record_objects
  elif [ "$(get DOCKER_BIN)" = 0 ] && [ "$(get DOCKER_PKG)" = not-installed ]; then
    setkv USABLE 0; setkv OBJECTS none; setkv RECORD complete; : >"$STATE/images-before.txt"; : >"$STATE/containers-before.txt"; : >"$STATE/networks-before.txt"; : >"$STATE/volumes-before.txt"
  else
    setkv USABLE 0; setkv OBJECTS pending; setkv RECORD pending   # Docker is there but not usable yet: `open` completes the record, before anything of ours is pulled
  fi
  if [ -n "${HM_OWNER:-}" ]; then chown "$HM_OWNER" "$HM_BASE" 2>/dev/null; chown -R "$HM_OWNER" "$HM_BASE/.start-state" 2>/dev/null; fi
  chmod -R a+rX "$HM_BASE/.start-state" 2>/dev/null
  say "start state recorded in $STATE:"; cat "$STATE/start.env"; say "images before: $(wc -l <"$STATE/images-before.txt" 2>/dev/null | tr -d ' ')"
  ;;
decide)
  if command -v docker >/dev/null 2>&1 || [ "$(pkg_state docker.io)" = installed ]; then say "decide: Docker is on the host; nothing to install"; exit 0; fi
  why=()
  [ "$(id -u)" = 0 ] || priv true >/dev/null 2>&1 || why+=("no passwordless sudo: the install and its removal need it")
  cand=$(apt-cache policy docker.io 2>/dev/null | sed -n 's/^ *Candidate: *//p' | head -1)
  { [ -n "$cand" ] && [ "$cand" != "(none)" ]; } || why+=("apt has no candidate for docker.io")
  if [ "$(pkg_state containerd.io)" = installed ] || [ "$(pkg_state docker-ce)" = installed ] || [ "$(pkg_state podman-docker)" = installed ]; then why+=("another docker package is installed (docker-ce, containerd.io or podman-docker): the manifest purge covers docker.io only"); fi
  case "$(manifest_state)" in unreadable) why+=("the install manifest $HM_MANIFEST exists but cannot be read: a record cannot be merged into it") ;; esac
  [ -d "$(dirname "$HM_MANIFEST")" ] || why+=("the manifest directory $(dirname "$HM_MANIFEST") does not exist")
  [ -w "$(dirname "$HM_MANIFEST")" ] || [ "$(id -u)" = 0 ] || priv test -w "$(dirname "$HM_MANIFEST")" || why+=("the manifest directory is not writable")
  apt-get -s install docker.io >/dev/null 2>&1 || why+=("apt cannot resolve an install of docker.io (a simulated install failed)")
  if [ ${#why[@]} -gt 0 ]; then
    say "decide: REFUSED. Docker is not on the host and removing it again cannot be proven, so nothing is installed:"
    printf '  - %s\n' "${why[@]}"
    exit 20
  fi
  say "decide: Docker is absent; the dbservices role installs it, the install manifest records it, cleanup.yml purges it (removal provable)"
  exit 10
  ;;
open)
  if ! usable; then
    if [ "$(daemon_state)" != active ]; then
      priv systemctl start docker && setkv DAEMON_STARTED 1 && say "open: daemon started (was $(get DAEMON))"
    fi
    if [ -e "$HM_SOCK" ]; then priv chmod 0666 "$HM_SOCK" && say "open: socket opened (was $(get SOCK_MODE))"; fi
    usable || { say "open: Docker is still not usable"; exit 1; }
  else
    say "open: Docker is usable already"
  fi
  # Docker is usable now and nothing of ours has been pulled or started yet: this is the start state of the objects
  if [ "$(get RECORD)" != complete ]; then record_objects; say "open: the objects of the start state are recorded now"; fi
  ;;
manifest)
  # Recorded BEFORE the install: cleanup.yml's purge of a package that was never installed does nothing, and a failed or cancelled install is still purged.
  if [ "$(get DOCKER_PKG)" != not-installed ]; then say "manifest: docker.io was on the host before; not ours, not recorded"; exit 0; fi
  priv python3 - "$HM_MANIFEST" <<'PY'
import json, os, sys
p = sys.argv[1]
m = json.load(open(p)) if os.path.exists(p) else {}
m.setdefault("installed_packages", [])
if "docker.io" not in m["installed_packages"]:
    m["installed_packages"].append("docker.io")
for k, v in (("prior_sysctl", {}), ("prior_limits_conf", ""), ("installed_toolchains", []), ("fetched_versions", {})):
    m.setdefault(k, v)
json.dump(m, open(p, "w"), indent=2)
PY
  say "manifest: docker.io recorded in $HM_MANIFEST before the install ($(manifest_state))"
  ;;
ready)
  usable
  ;;
recorded)
  [ "$(get RECORD)" = complete ] && { say "recorded: the start record is complete"; exit 0; }
  say "recorded: the start record is missing or incomplete"; exit 1
  ;;
remove)
  rc=0
  if [ ! -f "$STATE/start.env" ] || [ "$(get RECORD)" != complete ] || [ ! -f "$STATE/images-before.txt" ] || [ ! -f "$STATE/containers-before.txt" ]; then
    fail_loudly "the start record $STATE is missing, empty or incomplete; a removal only ever removes what the record shows this run added, so nothing was removed"
    exit 2
  fi
  if usable; then
    for c in $FIXTURES $(docker ps -a --format '{{.Names}}' 2>/dev/null | grep '^hmrun-pf-' || true); do
      docker container inspect "$c" >/dev/null 2>&1 || continue
      if listed containers "$c"; then say "container $c was on the host at the start: kept"; continue; fi
      docker rm -f -v "$c" >/dev/null && say "removed container $c" || { say "could not remove container $c"; rc=1; }
    done
    if docker network inspect "$NETWORK" >/dev/null 2>&1; then
      if listed networks "$NETWORK"; then say "network $NETWORK was on the host at the start: kept"
      else docker network rm "$NETWORK" >/dev/null && say "removed network $NETWORK" || { say "could not remove network $NETWORK"; rc=1; }; fi
    fi
    for v in $VOLUMES; do
      docker volume inspect "$v" >/dev/null 2>&1 || continue
      if listed volumes "$v"; then say "volume $v was on the host at the start: kept"; continue; fi
      docker volume rm "$v" >/dev/null && say "removed volume $v" || { say "could not remove volume $v"; rc=1; }
    done
    for t in $TAGS; do
      id=$(docker image inspect -f '{{.Id}}' "$t" 2>/dev/null) || continue
      if grep -qxF "$id" "$STATE/images-before.txt"; then say "image $t was on the host at the start: kept"; continue; fi
      docker rmi "$t" >/dev/null && say "removed image $t (not there at the start)" || { say "could not remove image $t"; rc=1; }
      # a pull by digest leaves the image with no tag once the tag is gone: remove that id too (it was not there at the start)
      docker image inspect -f '{{.Id}}' "$id" >/dev/null 2>&1 && { docker rmi "$id" >/dev/null && say "removed the untagged image $id" || rc=1; }
    done
  else
    say "remove: Docker is not usable here; nothing of ours to remove through it"
  fi
  if [ "$(get DAEMON_STARTED)" = 1 ]; then priv systemctl stop docker docker.socket >/dev/null 2>&1; say "stopped the daemon we started"; fi
  orig=$(get SOCK_MODE)
  if [ -n "$orig" ] && [ "$orig" != none ] && [ "$orig" != unknown ] && [ -e "$HM_SOCK" ] && [ "$(sock_mode)" != "$orig" ]; then priv chmod "$orig" "$HM_SOCK" && say "socket mode restored to $orig"; fi
  if grep -qxF "$PIN" "$HM_HOSTS_FILE" 2>/dev/null && [ "$(get PIN)" != present ]; then
    tmp=$(mktemp); grep -vxF "$PIN" "$HM_HOSTS_FILE" >"$tmp"; priv tee "$HM_HOSTS_FILE" <"$tmp" >/dev/null; say "removed the Cloudflare pin from $HM_HOSTS_FILE"
  fi
  exit $rc
  ;;
check | report)
  bad=0
  problem() { say "NOT PRISTINE: $*"; bad=1; }
  have_start=0; [ -f "$STATE/start.env" ] && have_start=1
  if [ "$cmd" = report ]; then
    say "docker binary: $(command -v docker || echo absent)"
    say "docker.io package: $(pkg_state docker.io)"
    say "daemon: $(daemon_state); docker.socket unit: $(socket_state); socket mode: $(sock_mode); usable by $(id -un): $(usable && echo yes || echo no)"
    say "install manifest $HM_MANIFEST: $(manifest_state)"
    case "$(manifest_state)" in lists-docker) say "who installed Docker: the benchmark flow (the manifest lists docker.io; cleanup.yml purges it)" ;; *) [ "$(pkg_state docker.io)" = installed ] && say "who installed Docker: not the benchmark flow (docker.io is installed and no manifest lists it)" || say "who installed Docker: nobody (docker.io is not installed)" ;; esac
    [ "$(pkg_state docker.io)" = installed ] && say "apt purge simulation: $(apt-get -s purge docker.io 2>&1 | grep -c '^Purg') package(s) would be purged"
    bash "$0" decide | sed 's/^/decide: /'
    say "removal path exercised by this report: no (a probe installs and removes nothing)"
    say "what stays after a run: $HM_BASE (the results), outside the bench root /tmp/celeris-*"
  fi
  if [ "$have_start" = 1 ]; then
    start_pkg=$(get DOCKER_PKG)
    [ "$(get RECORD)" = complete ] || problem "the start record is incomplete: the teardown could not tell what this run added"
    [ "$cmd" = report ] && say "start state: found in $STATE" || say "check against the start state recorded at $(get TIME)"
  else
    start_pkg=""
    [ "$cmd" = report ] || say "no start state recorded: judging by what a host nothing ran on looks like"
  fi
  case "$(manifest_state)" in
    absent | empty) say "manifest: $(manifest_state) (pristine)" ;;
    lists-docker) problem "the install manifest still lists docker.io: the cleanup did not run, or did not purge" ;;
    *) say "manifest: $(manifest_state) (belongs to the benchmark flow, not to this run)" ;;
  esac
  if [ "$start_pkg" = not-installed ]; then
    [ "$(pkg_state docker.io)" = not-installed ] || problem "docker.io is installed; it was not at the start"
    [ "$(daemon_state)" != active ] || problem "a Docker daemon is running; there was none at the start"
    command -v docker >/dev/null 2>&1 && problem "a docker binary is on the host; there was none at the start"
  elif [ "$start_pkg" = installed ]; then
    [ "$(pkg_state docker.io)" = installed ] || problem "docker.io was installed at the start and is not now"
    [ "$(daemon_state)" = "$(get DAEMON)" ] || problem "the daemon is $(daemon_state); at the start it was $(get DAEMON)"
    o=$(get SOCK_MODE); { [ "$o" = none ] || [ "$o" = unknown ] || [ "$(sock_mode)" = "$o" ]; } || problem "the socket mode is $(sock_mode); at the start it was $o"
  fi
  if usable; then
    for c in $FIXTURES $(docker ps -a --format '{{.Names}}' 2>/dev/null | grep '^hmrun-pf-' || true); do docker container inspect "$c" >/dev/null 2>&1 && ! listed containers "$c" && problem "container $c is still there"; done
    docker network inspect "$NETWORK" >/dev/null 2>&1 && ! listed networks "$NETWORK" && problem "network $NETWORK is still there"
    for v in $VOLUMES; do docker volume inspect "$v" >/dev/null 2>&1 && ! listed volumes "$v" && problem "volume $v is still there"; done
    if [ "$have_start" = 1 ]; then
      for t in $TAGS; do
        id=$(docker image inspect -f '{{.Id}}' "$t" 2>/dev/null) || continue
        grep -qxF "$id" "$STATE/images-before.txt" || problem "image $t is still there; it was not at the start"
      done
    fi
  fi
  if grep -qxF "$PIN" "$HM_HOSTS_FILE" 2>/dev/null && [ "$(get PIN)" != present ]; then problem "the Cloudflare pin is still in $HM_HOSTS_FILE"; fi
  if [ -d "$HM_BASE" ]; then say "stays by design: $HM_BASE ($(du -sh "$HM_BASE" 2>/dev/null | cut -f1): the results; not under the bench root /tmp/celeris-*)"; fi
  [ "$bad" = 0 ] && say "pristine check: OK" || say "pristine check: FAILED"
  [ "$cmd" = report ] && exit 0
  exit $bad
  ;;
*)
  sed -n '2,/^set -u/p' "$0" | sed '$d' | cut -c3- >&2
  exit 2
  ;;
esac
