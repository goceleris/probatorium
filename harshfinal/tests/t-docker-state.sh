#!/bin/bash
# shellcheck disable=SC2015,SC1091,SC2016,SC2329,SC2034,SC2086,SC2031,SC2030,SC1090,SC2153,SC2012,SC2013  # tests: `a && ok || fail` chains, stub text
# docker-state.sh against stub commands (docker, dpkg-query, apt-cache, apt-get, systemctl): the host is left exactly as found.
#   A  Docker absent: recorded, the install decided, installed (simulated), written into the install manifest, purged by the cleanup the manifest drives
#      (simulated), pristine check run; and the check FAILS when the manifest step was skipped.
#   B  Docker present: only our named objects are removed, nothing is pruned, images that were there stay.
#   C  Docker present but stopped: started, then stopped again; socket mode restored.
#   D  The install is refused when its removal cannot be proven (nothing is installed).
#   E  The Cloudflare pin; the probe's report changes nothing; the playbooks' order.
# shellcheck source=common.sh
. "$(dirname "${BASH_SOURCE[0]}")/common.sh"
echo "t-docker-state: Docker left exactly as the benchmark flow leaves it"
if [ "$(id -u)" != 0 ]; then echo "  SKIP needs root (run it in the container, as run-all.sh does)"; exit 0; fi
DS=$HF/docker-state.sh
new_env() {  # name: a fresh stub world under $T/<name>
  W=$T/$1; S=$W/s; BIN=$W/bin; mkdir -p "$S/containers" "$S/networks" "$S/volumes" "$S/images" "$BIN" "$W/base" "$W/tmp"
  export STUB_S=$S STUB_LOG=$W/calls.log HM_BASE=$W/base HM_TAG=t1 HM_MANIFEST=$W/tmp/manifest.json HM_SOCK=$W/tmp/docker.sock HM_HOSTS_FILE=$W/tmp/hosts HM_OWNER=""
  : >"$STUB_LOG"; echo "127.0.0.1 localhost" >"$HM_HOSTS_FILE"
  cat >"$BIN/dpkg-query" <<'STUB'
#!/bin/bash
p=${@: -1}; [ -e "$STUB_S/pkg-$p" ] && printf 'install ok installed' || exit 1
STUB
  cat >"$BIN/apt-cache" <<'STUB'
#!/bin/bash
[ -e "$STUB_S/no-candidate" ] && echo "  Candidate: (none)" || echo "  Candidate: 26.1.5-0ubuntu1"
STUB
  cat >"$BIN/apt-get" <<'STUB'
#!/bin/bash
echo "apt-get $*" >>"$STUB_LOG"
[ -e "$STUB_S/apt-broken" ] && exit 100
case "$*" in *purge*) echo "Purg docker.io [1.0]" ;; esac
exit 0
STUB
  cat >"$BIN/systemctl" <<'STUB'
#!/bin/bash
echo "systemctl $*" >>"$STUB_LOG"
case "$1" in
  is-active) [ -e "$STUB_S/daemon-active" ] && echo active || echo inactive ;;
  is-enabled) [ -e "$STUB_S/socket-activation" ] && echo enabled || echo disabled ;;
  start) touch "$STUB_S/daemon-active" "$STUB_S/docker-up" ;;
  stop) rm "$STUB_S/daemon-active" "$STUB_S/docker-up" 2>/dev/null; true ;;
esac
exit 0
STUB
  cat >"$W/docker.stub" <<'STUB'
#!/bin/bash
echo "docker $*" >>"$STUB_LOG"
case "$1" in
  info) if [ ! -e "$STUB_S/docker-up" ] && [ -e "$STUB_S/socket-activation" ]; then touch "$STUB_S/docker-up" "$STUB_S/daemon-active"; fi
        [ -e "$STUB_S/docker-up" ] && exit 0 || { echo "Cannot connect to the Docker daemon" >&2; exit 1; } ;;
  version) echo 26.1.5; exit 0 ;;
  ps) ls "$STUB_S/containers" ;;
  images) cat "$STUB_S"/images/* 2>/dev/null ;;
  container) [ "$2" = inspect ] && [ -e "$STUB_S/containers/$3" ] ;;
  network) case "$2" in inspect) [ -e "$STUB_S/networks/$3" ] ;; rm) rm "$STUB_S/networks/$3" ;; ls) ls "$STUB_S/networks" ;; esac ;;
  volume) case "$2" in inspect) [ -e "$STUB_S/volumes/$3" ] ;; rm) rm "$STUB_S/volumes/$3" ;; ls) ls "$STUB_S/volumes" ;; esac ;;
  rm) rm "$STUB_S/containers/${@: -1}" ;;
  image) a=${@: -1}; f="$STUB_S/images/$(echo "$a" | tr '/:' '__')"
         if [ -e "$f" ]; then cat "$f"; else m=$(grep -lx "$a" "$STUB_S"/images/* 2>/dev/null | head -1); [ -n "$m" ] && cat "$m" || exit 1; fi ;;
  rmi) f="$STUB_S/images/$(echo "$2" | tr '/:' '__')"; if [ -e "$f" ]; then rm "$f"; else m=$(grep -lx "$2" "$STUB_S"/images/* 2>/dev/null | head -1); [ -n "$m" ] && rm "$m" || exit 1; fi ;;
  *) exit 0 ;;
esac
STUB
  chmod +x "$BIN"/* "$W/docker.stub"
  export PATH="$BIN:$ORIG_PATH"
}
ORIG_PATH=$PATH
install_docker_stub() { cp "$W/docker.stub" "$BIN/docker"; touch "$S/docker-up" "$S/daemon-active"; }
mkimg() { echo "$2" >"$S/images/$(echo "$1" | tr '/:' '__')"; }

# ---------- A: Docker absent -> recorded in the manifest BEFORE the install -> removed -> pristine check
new_env A
bash "$DS" record >"$T/A.rec" 2>&1; grep -q '^DOCKER_PKG=not-installed' "$HM_BASE/.start-state/t1/start.env" && grep -q '^DOCKER_BIN=0' "$HM_BASE/.start-state/t1/start.env" && grep -q '^RECORD=complete' "$HM_BASE/.start-state/t1/start.env" && ok "A: the start state says Docker is absent, and the record is complete" || fail "A: record: $(cat "$T/A.rec")"
bash "$DS" decide >"$T/A.dec" 2>&1; r=$?
[ "$r" = 10 ] && ok "A: decide says install (exit 10): the removal can be proven" || fail "A: decide exit $r: $(cat "$T/A.dec")"
bash "$DS" check >/dev/null 2>&1 && ok "A: the pristine check before the install is OK" || fail "A: check before"
bash "$DS" manifest >"$T/A.man" 2>&1
python3 -c "import json,sys; m=json.load(open('$HM_MANIFEST')); assert m['installed_packages']==['docker.io'] and 'prior_sysctl' in m and 'installed_toolchains' in m" && [ ! -e "$S/pkg-docker.io" ] && ok "A: docker.io is in the install manifest BEFORE anything is installed, with the schema the deploy writes" || fail "A: manifest: $(cat "$HM_MANIFEST" 2>&1)"
# the role starts: docker.io is installed, the daemon runs, the socket is open (simulated)
touch "$S/pkg-docker.io"; install_docker_stub; : >"$HM_SOCK"; chmod 660 "$HM_SOCK"
bash "$DS" check >"$T/A.chk" 2>&1 && fail "A: the check passed while Docker and a manifest entry are there" || { grep -q 'still lists docker.io' "$T/A.chk" && ok "A: while docker.io is installed the pristine check FAILS and names the manifest entry"; }
python3 - <<PY
import json; m=json.load(open('$HM_MANIFEST')); m['installed_packages'].insert(0,'sysstat'); m['prior_sysctl']={'a':'1'}; json.dump(m,open('$HM_MANIFEST','w'))
PY
bash "$DS" manifest >/dev/null 2>&1
python3 -c "import json; m=json.load(open('$HM_MANIFEST')); assert m['installed_packages']==['sysstat','docker.io'] and m['prior_sysctl']=={'a':'1'}" && ok "A: an existing manifest is merged (no duplicate, other entries kept)" || fail "A: merge"
echo x >"$S/containers/hm-pg"; echo x >"$S/networks/hm-net"; echo x >"$S/volumes/hm-gomod"
bash "$DS" remove >"$T/A.rm" 2>&1
[ ! -e "$S/containers/hm-pg" ] && [ ! -e "$S/networks/hm-net" ] && [ ! -e "$S/volumes/hm-gomod" ] && ok "A: remove took our container, network and volume out by name" || fail "A: remove: $(cat "$T/A.rm")"
cleanup_sim() {
  python3 -c "import json; print(' '.join(json.load(open('$HM_MANIFEST'))['installed_packages']))" 2>/dev/null | tr ' ' '\n' | while read -r p; do
    [ -n "$p" ] && [ "$p" != sysstat ] && rm -f "$S/pkg-$p"
    [ "$p" = docker.io ] && { rm -f "$BIN/docker" "$S/daemon-active" "$S/docker-up" "$HM_SOCK"; }
  done
  rm -f "$HM_MANIFEST"
}
cleanup_sim
bash "$DS" check >"$T/A.chk2" 2>&1 && ok "A: after the manifest-driven cleanup the pristine check is OK: $(grep 'pristine check' "$T/A.chk2")" || { fail "A: check after cleanup"; cat "$T/A.chk2"; }
# the install FAILS (or the run is cancelled) after the role installed docker.io: the manifest already lists it, so the cleanup purges it
new_env A3; bash "$DS" record >/dev/null 2>&1; bash "$DS" decide >/dev/null 2>&1; bash "$DS" manifest >/dev/null 2>&1
touch "$S/pkg-docker.io"; install_docker_stub   # the role installed the package, then failed at the image pull: no further step ran
cleanup_sim
bash "$DS" check >"$T/A3.chk" 2>&1 && ok "A3: a failed install is purged by the cleanup because the manifest listed docker.io first: pristine check OK" || { fail "A3: failed install left Docker behind"; cat "$T/A3.chk"; }
# the same, if the manifest had been written AFTER the install (the old order): the failure leaves Docker installed and nothing purges it
new_env A4; bash "$DS" record >/dev/null 2>&1; touch "$S/pkg-docker.io"; install_docker_stub; cleanup_sim
bash "$DS" check >"$T/A4.chk" 2>&1 && fail "A4: the old order left Docker behind and passed" || ok "A4: (the old order) a failure between install and record leaves Docker installed, and the check FAILS: why the record comes first"
# the second case of the earlier test: the manifest step skipped altogether
new_env A2; bash "$DS" record >/dev/null 2>&1; touch "$S/pkg-docker.io"; install_docker_stub; rm -f "$HM_MANIFEST"
bash "$DS" check >"$T/A2.chk" 2>&1 && fail "A2: Docker left installed and running passed the check" || { grep -q 'docker.io is installed; it was not at the start' "$T/A2.chk" && grep -q 'a Docker daemon is running' "$T/A2.chk" && ok "A2: Docker left installed and running FAILS the check (installed and daemon both named)"; }

# ---------- S1: the base directory belongs to the runner user, though the bootstrap runs as root
new_env S1; d=$W; while [ "$d" != / ]; do chmod a+rx "$d" 2>/dev/null; d=$(dirname "$d"); done; rm_base=$W/newbase; export HM_BASE=$rm_base HM_OWNER=nobody
bash "$DS" record >/dev/null 2>&1
[ "$(stat -c %U "$HM_BASE")" = nobody ] && [ "$(stat -c %U "$HM_BASE/.start-state")" = nobody ] && ok "S1: record creates HM_BASE and .start-state owned by the runner user (not root)" || fail "S1: owners: $(stat -c %U "$HM_BASE") $(stat -c %U "$HM_BASE/.start-state")"
if command -v runuser >/dev/null 2>&1; then
  : >"$W/ghenv"; chown nobody "$W/ghenv"
  out=$(runuser -u nobody -- env HM_MODE=smoke HM_SHA=0123456789abcdef0123456789abcdef01234567 HM_BASE="$HM_BASE" GITHUB_ENV="$W/ghenv" bash "$HF/paths.sh" 2>&1); r=$?
  [ "$r" = 0 ] && ok "S1: paths.sh, run as the runner user, can use the directory the bootstrap created" || fail "S1: paths.sh as the runner user failed: $out"
else echo "  SKIP runuser is not installed"; fi
export HM_OWNER=""

# ---------- B: Docker present -> only our named objects are removed
new_env B; install_docker_stub; touch "$S/pkg-docker.io"; : >"$HM_SOCK"; chmod 660 "$HM_SOCK"
mkimg golang:1.27.4 sha256:aaa1; mkimg alpine:3 sha256:aaa2
bash "$DS" record >/dev/null 2>&1; grep -q '^DOCKER_PKG=installed' "$HM_BASE/.start-state/t1/start.env" && ok "B: the start state says Docker was there (and which images)" || fail "B: record"
bash "$DS" decide >/dev/null 2>&1 && ok "B: decide says nothing to install (exit 0)" || fail "B: decide"
# the run's objects, and objects of someone else
for c in hm-pg hm-mc hm-mc2 hm-redis hm-valkey hm-rcl hmrun-pf-pg-native-bare-pb-norace other-db; do echo x >"$S/containers/$c"; done
echo x >"$S/networks/hm-net"; echo x >"$S/networks/otherNet"; echo x >"$S/volumes/hm-gomod"; echo x >"$S/volumes/hm-gocache"; echo x >"$S/volumes/other-vol"
mkimg postgres:16 sha256:bbb1; mkimg redis:7.4 sha256:bbb2; mkimg busybox:latest sha256:bbb3
bash "$DS" check >"$T/B.chk0" 2>&1 && fail "B: the check passed with our objects still there" || ok "B: with our objects there the pristine check FAILS ($(grep -c 'NOT PRISTINE' "$T/B.chk0") findings)"
: >"$STUB_LOG"
bash "$DS" remove >"$T/B.rm" 2>&1; r=$?
[ "$r" = 0 ] && ok "B: remove exits 0" || fail "B: remove exit $r: $(cat "$T/B.rm")"
gone=1; for c in hm-pg hm-mc hm-mc2 hm-redis hm-valkey hm-rcl hmrun-pf-pg-native-bare-pb-norace; do [ -e "$S/containers/$c" ] && gone=0; done
[ "$gone" = 1 ] && [ ! -e "$S/networks/hm-net" ] && [ ! -e "$S/volumes/hm-gomod" ] && [ ! -e "$S/volumes/hm-gocache" ] && ok "B: every container, the network and both volumes of ours are gone" || fail "B: something of ours is left: $(cat "$T/B.rm")"
[ -e "$S/containers/other-db" ] && [ -e "$S/networks/otherNet" ] && [ -e "$S/volumes/other-vol" ] && ok "B: another container, network and volume are untouched" || fail "B: someone else's object was removed"
[ ! -e "$S/images/postgres_16" ] && [ ! -e "$S/images/redis_7.4" ] && [ ! -e "$S/images/busybox_latest" ] && ok "B: the images this run added (postgres:16, redis:7.4, busybox) are removed" || fail "B: added images left"
[ -e "$S/images/golang_1.27.4" ] && [ -e "$S/images/alpine_3" ] && ok "B: golang:1.27.4 (there at the start) and alpine:3 (not ours) stay" || fail "B: a pre-existing image was removed"
grep -qE 'prune|system|rm -f$' "$STUB_LOG" && fail "B: a prune ran: $(grep -E 'prune' "$STUB_LOG")" || ok "B: no docker prune, and no system command, was called"
grep -E '^docker (rm|rmi|network rm|volume rm)' "$STUB_LOG" | grep -vE 'hm-|hmrun-pf-|postgres:16|redis:7.4|busybox:latest' && fail "B: an object that is not ours was named" || ok "B: every removal named an object of ours by exact name"
bash "$DS" check >"$T/B.chk" 2>&1 && ok "B: the pristine check after the removal is OK" || { fail "B: check after remove"; cat "$T/B.chk"; }
bash "$DS" remove >/dev/null 2>&1 && ok "B: remove is idempotent" || fail "B: second remove"
grep -q "stays by design: $HM_BASE" "$T/B.chk" && ok "B: the check says what stays by design (the results directory)" || fail "B: stays line"

# an object that was on the host at the start is not ours, even with a name of ours
new_env B2; install_docker_stub; touch "$S/pkg-docker.io"; echo x >"$S/containers/hm-pg"; echo x >"$S/volumes/hm-gomod"; mkimg golang:1.27.4 sha256:aaa1
bash "$DS" record >/dev/null 2>&1; echo x >"$S/containers/hm-mc"; : >"$STUB_LOG"
bash "$DS" remove >"$T/B2.rm" 2>&1
[ -e "$S/containers/hm-pg" ] && [ -e "$S/volumes/hm-gomod" ] && [ ! -e "$S/containers/hm-mc" ] && ok "B2: a container and a volume that were on the host at the start stay even with our names; the one this run added goes" || fail "B2: $(cat "$T/B2.rm")"
bash "$DS" check >"$T/B2.chk" 2>&1 && ok "B2: and the pristine check accepts what was there at the start" || { fail "B2: check"; cat "$T/B2.chk"; }
# a removal without a complete start record removes nothing and fails loudly
new_env B3; install_docker_stub; touch "$S/pkg-docker.io"; echo x >"$S/containers/hm-pg"; echo x >"$S/networks/hm-net"; mkimg postgres:16 sha256:bbb1
export HM_FAIL_ROWS=$W/results/FAIL-ROWS.txt; : >"$STUB_LOG"
bash "$DS" remove >"$T/B3.rm" 2>&1; r=$?
[ "$r" = 2 ] && grep -q 'TEARDOWN REMOVED NOTHING' "$T/B3.rm" && ok "B3: no start record: remove exits 2 with a clear line" || fail "B3: exit $r: $(cat "$T/B3.rm")"
[ -e "$S/containers/hm-pg" ] && [ -e "$S/networks/hm-net" ] && [ -e "$S/images/postgres_16" ] && ! grep -qE 'docker (rm|rmi|network rm|volume rm)' "$STUB_LOG" && ok "B3: nothing was removed, no removal command was even called" || fail "B3: something was removed"
grep -q 'TEARDOWN REMOVED NOTHING' "$HM_FAIL_ROWS" && grep -q 'TEARDOWN REMOVED NOTHING' "$HM_BASE/.start-state/t1/TEARDOWN-FAILED.txt" && ok "B3: the line is in FAIL-ROWS.txt and in the state directory" || fail "B3: failure not recorded"
# an incomplete record (Docker unusable, the objects not recorded yet) is refused the same way
new_env B4; install_docker_stub; rm "$S/docker-up" "$S/daemon-active"; touch "$S/pkg-docker.io"; export HM_FAIL_ROWS=$W/FAIL-ROWS.txt
bash "$DS" record >/dev/null 2>&1; grep -q '^RECORD=pending' "$HM_BASE/.start-state/t1/start.env" && ok "B4: Docker present but unusable at the start: the record is pending, not guessed (no image list)" || fail "B4: record state"
bash "$DS" remove >"$T/B4.rm" 2>&1; r=$?; [ "$r" = 2 ] && ok "B4: remove on a pending record exits 2" || fail "B4: exit $r"
bash "$DS" recorded >/dev/null 2>&1 && fail "B4: recorded passed on a pending record" || ok "B4: 'recorded' (the playbook's gate) fails on a pending record"
mkimg golang:1.27.4 sha256:aaa1; mkimg alpine:3 sha256:aaa2; export HM_FAIL_ROWS=""
bash "$DS" open >/dev/null 2>&1; bash "$DS" recorded >/dev/null 2>&1 && grep -qx 'sha256:aaa1' "$HM_BASE/.start-state/t1/images-before.txt" && ok "B4: open makes Docker usable and records the images that were there, before anything of ours is pulled" || fail "B4: open did not complete the record"
mkimg postgres:16 sha256:bbb1; bash "$DS" remove >/dev/null 2>&1
[ -e "$S/images/golang_1.27.4" ] && [ -e "$S/images/alpine_3" ] && [ ! -e "$S/images/postgres_16" ] && ok "B4: after that, an image added by the run goes and the earlier ones stay" || fail "B4: images"
# a pull by digest leaves the image untagged once the tag is removed: the id goes too
new_env B5; install_docker_stub; touch "$S/pkg-docker.io"; mkimg alpine:3 sha256:aaa2; bash "$DS" record >/dev/null 2>&1
mkimg golang:1.27.4 sha256:ddd1; echo sha256:ddd1 >"$S/images/golang_at_sha256_ddd1"
bash "$DS" remove >"$T/B5.rm" 2>&1
[ ! -e "$S/images/golang_1.27.4" ] && [ ! -e "$S/images/golang_at_sha256_ddd1" ] && [ -e "$S/images/alpine_3" ] && ok "B5: the tag AND the untagged id of an image pulled by digest are removed; another image stays" || fail "B5: $(cat "$T/B5.rm"; ls "$S/images")"

# ---------- C: Docker present, daemon stopped
new_env C; install_docker_stub; rm "$S/docker-up" "$S/daemon-active"; touch "$S/pkg-docker.io"; : >"$HM_SOCK"; chmod 660 "$HM_SOCK"
bash "$DS" record >/dev/null 2>&1; grep -q '^DAEMON=inactive' "$HM_BASE/.start-state/t1/start.env" && ok "C: the start state says the daemon was stopped" || fail "C: record"
bash "$DS" open >"$T/C.open" 2>&1; [ -e "$S/docker-up" ] && [ "$(stat -c %a "$HM_SOCK")" = 666 ] && ok "C: open started the daemon and opened the socket (the role's two steps)" || fail "C: open: $(cat "$T/C.open")"
bash "$DS" check >/dev/null 2>&1 && fail "C: the check passed with the daemon we started still running" || ok "C: with the daemon we started still running the check FAILS"
bash "$DS" remove >"$T/C.rm" 2>&1
[ ! -e "$S/docker-up" ] && [ "$(stat -c %a "$HM_SOCK")" = 660 ] && ok "C: remove stopped the daemon and restored the socket mode 660" || fail "C: remove: $(cat "$T/C.rm")"
bash "$DS" check >/dev/null 2>&1 && ok "C: the pristine check is OK" || fail "C: check"

# the daemon that `docker info` itself starts (socket activation) while recording is ours to stop again
new_env C2; install_docker_stub; rm "$S/docker-up" "$S/daemon-active"; touch "$S/pkg-docker.io" "$S/socket-activation"; mkimg golang:1.27.4 sha256:aaa1
bash "$DS" record >/dev/null 2>&1
grep -q '^DAEMON=inactive' "$HM_BASE/.start-state/t1/start.env" && grep -q '^DAEMON_STARTED=1' "$HM_BASE/.start-state/t1/start.env" && grep -q 'enabled=enabled' "$HM_BASE/.start-state/t1/start.env" && ok "C2: socket activation started the daemon during the record: noted as ours, the docker.socket unit state recorded" || fail "C2: $(cat "$HM_BASE/.start-state/t1/start.env")"
bash "$DS" remove >/dev/null 2>&1; [ ! -e "$S/docker-up" ] && ok "C2: remove stopped that daemon" || fail "C2: daemon left"
bash "$DS" check >/dev/null 2>&1 && ok "C2: no false NOT PRISTINE afterwards" || fail "C2: check"

# ---------- D: the install is refused when its removal cannot be proven
new_env D; touch "$S/no-candidate"; bash "$DS" record >/dev/null 2>&1
out=$(bash "$DS" decide 2>&1); r=$?
[ "$r" = 20 ] && echo "$out" | grep -q 'REFUSED' && echo "$out" | grep -q 'no candidate for docker.io' && ok "D: no apt candidate: refused (exit 20), the reason is named, nothing was installed" || fail "D1: exit $r: $out"
[ ! -e "$BIN/docker" ] && [ ! -e "$S/pkg-docker.io" ] && ok "D: nothing was installed" || fail "D: something was installed"
new_env D2; touch "$S/apt-broken"; bash "$DS" record >/dev/null 2>&1; out=$(bash "$DS" decide 2>&1); r=$?
[ "$r" = 20 ] && echo "$out" | grep -q 'simulated install failed' && ok "D: apt cannot resolve the install: refused" || fail "D2: exit $r: $out"
new_env D3; echo '{broken' >"$HM_MANIFEST"; bash "$DS" record >/dev/null 2>&1; out=$(bash "$DS" decide 2>&1); r=$?
[ "$r" = 20 ] && echo "$out" | grep -q 'cannot be read' && ok "D: an unreadable install manifest cannot be merged into: refused" || fail "D3: exit $r: $out"
new_env D4; mkdir -p "$W/nodir"; HM_MANIFEST=$W/nodir/sub/manifest.json bash "$DS" record >/dev/null 2>&1; out=$(HM_MANIFEST=$W/nodir/sub/manifest.json bash "$DS" decide 2>&1); r=$?
[ "$r" = 20 ] && echo "$out" | grep -q 'manifest directory' && ok "D: no directory for the manifest: refused" || fail "D4: exit $r: $out"
new_env D5; touch "$S/pkg-docker-ce"; bash "$DS" record >/dev/null 2>&1; out=$(bash "$DS" decide 2>&1); r=$?
[ "$r" = 20 ] && echo "$out" | grep -q 'another docker package' && ok "D: another docker package installed (the purge covers docker.io only): refused" || fail "D5: exit $r: $out"
# the playbook stops on exit 20 BEFORE the role runs, and the role runs only on 10, and only for an install
P=$HF/docker-prepare.yml
l_fail=$(grep -n 'Refuse to install when the removal cannot be proven' "$P" | cut -d: -f1); l_role=$(grep -n 'ansible.builtin.include_role' "$P" | cut -d: -f1); l_man=$(grep -n 'docker-state.sh manifest' "$P" | cut -d: -f1); l_rec=$(grep -n 'docker-state.sh record$' "$P" | cut -d: -f1)
[ -n "$l_rec" ] && [ "$l_rec" -lt "$l_fail" ] && [ "$l_fail" -lt "$l_man" ] && [ "$l_man" -lt "$l_role" ] && ok "playbook order: record the start state, refuse if removal cannot be proven, record docker.io in the manifest, THEN install" || fail "playbook order $l_rec $l_fail $l_man $l_role"
grep -A3 'include_role' "$P" | grep -q "hm_prepare == 'install' and hm_decide.rc == 10" && ok "the role runs only for an install decided with exit 10" || fail "role condition"
grep -B1 -A4 'docker-state.sh report' "$P" | grep -q "hm_prepare == 'report'" && ok "a probe (report) runs the report script only" || fail "probe branch"
! grep -A6 "docker-state.sh record" "$P" | grep -q "hm_prepare == 'report'" && ok "a probe records and installs nothing" || fail "probe records"

# ---------- E: the pin and the probe's report
new_env E; install_docker_stub; touch "$S/pkg-docker.io"; : >"$HM_SOCK"; chmod 660 "$HM_SOCK"
bash "$DS" record >/dev/null 2>&1
echo "172.64.66.3 docker-images-prod.6aa30f8b08e16409b46e0173d6de2f56.r2.cloudflarestorage.com" >>"$HM_HOSTS_FILE"
bash "$DS" check >"$T/E.c" 2>&1 && fail "E: a pin left in the hosts file passed" || ok "E: a pin left in the hosts file FAILS the check"
bash "$DS" remove >/dev/null 2>&1; ! grep -q 172.64.66.3 "$HM_HOSTS_FILE" && grep -q 'localhost' "$HM_HOSTS_FILE" && ok "E: remove takes the pin out and keeps the other lines" || fail "E: pin"
new_env E2; install_docker_stub; touch "$S/pkg-docker.io"
echo "172.64.66.3 docker-images-prod.6aa30f8b08e16409b46e0173d6de2f56.r2.cloudflarestorage.com" >>"$HM_HOSTS_FILE"; bash "$DS" record >/dev/null 2>&1; bash "$DS" remove >/dev/null 2>&1
grep -q 172.64.66.3 "$HM_HOSTS_FILE" && ok "E: a pin that was there before the run is not ours and stays" || fail "E: removed a foreign pin"
new_env E3; install_docker_stub; touch "$S/pkg-docker.io"; mkimg golang:1.27.4 sha256:aaa1
before=$(find "$W" -type f ! -name calls.log | sort | xargs md5sum | md5sum)
bash "$DS" report >"$T/E.rep" 2>&1; r=$?
after=$(find "$W" -type f ! -name calls.log | sort | xargs md5sum | md5sum)
[ "$r" = 0 ] && [ "$before" = "$after" ] && ok "E: the probe's report changes nothing (no state, no manifest, no object)" || fail "E: report changed files"
for k in "who installed Docker" "pristine check" "removal path exercised by this report: no" "decide:" "stays after a run"; do grep -q "$k" "$T/E.rep" || fail "E: report lacks '$k'"; done; ok "E: the report says who installed Docker, the pristine check, the decision, that no removal was exercised, and what stays"
grep -qE 'docker (rm|rmi|pull|run)|systemctl (start|stop)' "$STUB_LOG" && fail "E: the report called a changing command" || ok "E: the report called no changing command"
summary
