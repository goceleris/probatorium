#!/bin/bash
# shellcheck disable=SC2015,SC1091,SC2016,SC2329,SC2034,SC2086,SC2031,SC2030,SC1090,SC2153,SC2012  # tests: `a && ok || fail` chains, sourced helpers, stub text, subshell-local functions
# The host scripts against a stub docker: fixtures.sh (every flag of servers.sh, the declared differences only, one at a time, in the freeze page's order),
# images.sh (plain pull first, the R2 pin only on failure and always removed), docker-ready.sh (probe changes nothing; no install without the switch),
# the tmpfs refusal of the results path, and the build's refusal of a final without the smoke's hashes.
# shellcheck source=common.sh
. "$(dirname "${BASH_SOURCE[0]}")/common.sh"
echo "t-host: fixtures, images, docker-ready, paths against a stub docker"
STUB=$T/stub; mkdir -p "$STUB"
cat >"$STUB/docker" <<'STUBEOF'
#!/bin/bash
# a stub docker: records every call; answers the health checks of fixtures.sh
echo "$*" >>"$STUB_LOG"
case "$1" in
  container) [ "$2" = inspect ] && exit 1 ;;           # nothing exists yet
  network | volume) [ "$2" = inspect ] && exit 1; exit 0 ;;
  run) shift; if [ "$1" = "--rm" ]; then echo "VERSION 1.6.41"; fi; exit 0 ;;
  exec)
    case "$*" in
      *redis-cli\ ping* | *valkey-cli\ ping*) echo PONG ;;
      *cluster\ info*) printf 'cluster_state:ok\r\ncluster_slots_assigned:16384\r\n' ;;
      *pg_database_size*) echo 7803651 ;;
      *) : ;;
    esac; exit 0 ;;
  inspect) echo false; exit 0 ;;
  ps) exit 0 ;;
  info) [ -e "$STUB_DIR/docker-broken" ] && { echo "permission denied" >&2; exit 1; }; exit 0 ;;
  version) echo 29.0.0; exit 0 ;;
  image) case "$2" in inspect) [ -e "$STUB_DIR/img-$(echo "$*" | tr -c 'a-z0-9\n' '_')" ] && exit 0; exit 1 ;; esac; exit 0 ;;
  pull)
    if [ -e "$STUB_DIR/pull-needs-pin" ] && ! grep -q '^172.64.66.3 docker-images-prod' "$HM_HOSTS_FILE"; then echo "dial tcp 172.64.66.1:443: i/o timeout" >&2; exit 1; fi
    exit 0 ;;
esac
exit 0
STUBEOF
chmod +x "$STUB/docker"
export STUB_LOG=$T/docker.log STUB_DIR=$STUB HM_FACTS=$T/facts HM_TAG=t PATH="$STUB:$PATH"
: >"$STUB_LOG"
# --- fixtures.sh
bash "$HF/fixtures.sh" >"$T/fixtures.out" 2>&1 && ok "fixtures.sh runs against the stub (every health check answered)" || { fail "fixtures.sh"; tail -5 "$T/fixtures.out"; }
runs=$(grep '^run -d' "$STUB_LOG")
order=$(echo "$runs" | grep -oE -- '--name hm-[a-z0-9]+' | cut -d' ' -f2 | tr '\n' ' ')
[ "$order" = "hm-pg hm-mc hm-mc2 hm-redis hm-valkey hm-rcl " ] && ok "started one at a time in the freeze page's order: $order" || fail "order: $order"
# every container of servers.sh with its image and arguments, as in the frozen script
sv=$FH/servers.sh
has() { echo "$runs" | grep -qF -- "$1"; }
has "--name hm-redis --network hm-net redis:7.4" && grep -qF 'docker run -d --name hm-redis  --network hm-net redis:7.4' "$sv" && ok "hm-redis: as servers.sh" || fail "hm-redis"
has "--name hm-valkey --network hm-net valkey/valkey:8" && grep -qF 'valkey/valkey:8' "$sv" && ok "hm-valkey: as servers.sh" || fail "hm-valkey"
has "--name hm-mc --network hm-net memcached:1.6.41 -m 256" && grep -qF 'memcached:1.6.41 -m 256' "$sv" && ok "hm-mc: memcached:1.6.41 -m 256 as servers.sh" || fail "hm-mc"
has "--name hm-mc2 --network hm-net memcached:1.6.41 -m 768" && ok "hm-mc2: memcached:1.6.41 -m 768 (declared: servers.sh never creates it)" || fail "hm-mc2"
grep -q 'hm-mc2' "$sv" && fail "servers.sh now creates hm-mc2" || ok "servers.sh indeed has no hm-mc2"
has "--name hm-pg --network hm-net -e POSTGRES_HOST_AUTH_METHOD=trust" && has "postgres:16 -c max_connections=300 -c fsync=off -c synchronous_commit=off" \
  && grep -qF -- '-e POSTGRES_HOST_AUTH_METHOD=trust postgres:16 -c max_connections=300 -c fsync=off -c synchronous_commit=off' "$sv" && ok "hm-pg: servers.sh's image and three -c settings" || fail "hm-pg flags"
has "--tmpfs /var/lib/postgresql/data:rw,size=16g -e PGDATA=/var/lib/postgresql/data/pgdata" && ok "hm-pg: the data directory on a 16 GiB tmpfs, PGDATA a subdirectory (the declared change)" || fail "hm-pg tmpfs"
has "redis:7.4 redis-server --port 6379 --cluster-enabled yes --cluster-announce-hostname hm-rcl --cluster-preferred-endpoint-type hostname --cluster-config-file /tmp/nodes.conf" \
  && grep -qF 'redis-server --port 6379 --cluster-enabled yes --cluster-announce-hostname hm-rcl --cluster-preferred-endpoint-type hostname --cluster-config-file /tmp/nodes.conf' "$sv" && ok "hm-rcl: servers.sh's cluster flags" || fail "hm-rcl flags"
grep -q 'cluster addslotsrange 0 16383' "$STUB_LOG" || grep -q 'cluster_slots_assigned:16384' <<<"$(docker exec hm-rcl redis-cli cluster info)" && ok "hm-rcl: slots 0 to 16383 (assigned when not yet)" || fail "hm-rcl slots"
[ "$(echo "$runs" | grep -c -- '--restart\|--log-opt\|--memory\|--cpus\|-p ')" = 0 ] && ok "no flag beyond servers.sh and the two declared ones (no restart policy, limits, log caps or published ports)" || fail "extra flags"
grep -q 'volume create hm-gomod' "$STUB_LOG" && grep -q 'volume create hm-gocache' "$STUB_LOG" && grep -q 'network create hm-net' "$STUB_LOG" && ok "hm-net, hm-gomod, hm-gocache created" || fail "network or volumes"
grep -q 'pg_database_size' "$STUB_LOG" && [ -s "$HM_FACTS/fixtures-t.txt" ] && ok "pg_database_size and the memory beside the tmpfs size are recorded" || fail "fixtures facts"
# --- the same with a fixture that already exists: refused
(PATH="$T/stub2:$PATH"; mkdir -p "$T/stub2"; printf '#!/bin/bash\n[ "$1 $2" = "container inspect" ] && exit 0\nexit 0\n' >"$T/stub2/docker"; chmod +x "$T/stub2/docker"; bash "$HF/fixtures.sh" >"$T/fx2.out" 2>&1) && fail "fixtures.sh ran over an existing fixture" || ok "fixtures.sh refuses fixtures that already exist (fresh at the start)"
# --- images.sh: plain pull first
: >"$STUB_LOG"; printf '172.17.0.2 host\n' >"$T/hosts"; export HM_HOSTS_FILE=$T/hosts HM_SUDO="" HM_PULL_PAUSE=0
bash "$HF/images.sh" busybox:latest >"$T/img1.out" 2>&1 && ! grep -q 172.64.66.3 "$T/hosts" && ok "images.sh: a plain pull works, /etc/hosts untouched" || fail "plain pull"
touch "$STUB/pull-needs-pin"
bash "$HF/images.sh" busybox:latest >"$T/img2.out" 2>&1 && ok "images.sh: the pull that fails without the pin succeeds with it" || { fail "pinned pull"; tail -5 "$T/img2.out"; }
grep -q 'R2 host pinned' "$T/img2.out" && ! grep -q '172.64.66.3' "$T/hosts" && grep -q '172.17.0.2 host' "$T/hosts" && ok "the pin is removed again, the other lines of the hosts file are kept" || fail "pin not removed: $(cat "$T/hosts")"
for im in golang:1.27.4 postgres:16 redis:7.4 valkey/valkey:8 memcached:1.6.41; do grep -qF -- "$im" "$HF/lib.sh" || fail "image $im missing from lib.sh"; done
ok "the five images of the plan are in lib.sh: golang:1.27.4 postgres:16 redis:7.4 valkey/valkey:8 memcached:1.6.41"
grep -qF '172.64.66.3 docker-images-prod.6aa30f8b08e16409b46e0173d6de2f56.r2.cloudflarestorage.com' "$HF/images.sh" && ok "the pin line is the dbservices role's line, character for character" || fail "pin line"
# --- images.sh: the toolchain image of a final is pulled by the digest the smoke recorded, and tagged
export HM_HOSTS_FILE=$T/hosts; mkdir -p "$T/exp"; D=sha256:$(printf 'a%.0s' $(seq 64))
printf '# celeris x\n# golang-image golang@%s\n' "$D" >"$T/exp/BINARIES-amd64.sha256"
: >"$STUB_LOG"; HM_MODE=final HM_ARCH=amd64 HM_EXPECTED_DIR=$T/exp bash "$HF/images.sh" golang:1.27.4 >"$T/img4.out" 2>&1
grep -q "^pull golang@$D\$" "$STUB_LOG" && grep -q "^tag golang@$D golang:1.27.4\$" "$STUB_LOG" && ok "F4: in mode final golang:1.27.4 is pulled by the recorded digest and tagged, not pulled by tag" || fail "F4: calls: $(cat "$STUB_LOG")"
: >"$STUB_LOG"; HM_MODE=smoke HM_ARCH=amd64 HM_EXPECTED_DIR=$T/exp bash "$HF/images.sh" golang:1.27.4 >/dev/null 2>&1
grep -q '^pull golang:1.27.4$' "$STUB_LOG" && ok "F4: the smoke pulls by tag (it is what records the digest)" || fail "F4: smoke pull"
: >"$STUB_LOG"; HM_MODE=final HM_ARCH=amd64 HM_EXPECTED_DIR=$T/exp bash "$HF/images.sh" postgres:16 >/dev/null 2>&1
grep -q '^pull postgres:16$' "$STUB_LOG" && ok "F4: the other images are pulled by tag, as the frozen servers.sh uses them" || fail "F4: others"
# --- images.sh: a pull that fails even with the pin leaves no pin behind (every exit path)
export HM_HOSTS_FILE=$T/hosts2; printf '172.17.0.2 host\n' >"$HM_HOSTS_FILE"; mkdir -p "$T/stub3"; printf '#!/bin/bash\n[ "$1" = image ] && exit 1\n[ "$1" = pull ] && { echo "i/o timeout" >&2; exit 1; }\nexit 0\n' >"$T/stub3/docker"; chmod +x "$T/stub3/docker"
(PATH="$T/stub3:$PATH"; bash "$HF/images.sh" busybox:latest >"$T/img3.out" 2>&1) && fail "a failing pull exited 0" || ok "images.sh exits non-zero when the pull fails even with the pin"
! grep -q 172.64.66.3 "$HM_HOSTS_FILE" && grep -q 'R2 pin removed' "$T/img3.out" && ok "the pin is removed on that failure path too" || fail "pin left after a failed pull: $(cat "$HM_HOSTS_FILE")"
# --- docker-ready.sh installs and repairs nothing
touch "$STUB/docker-broken"
out=$(HM_FACTS=$T/f2 bash "$HF/docker-ready.sh" probe 2>&1); r=$?
[ "$r" = 0 ] && echo "$out" | grep -q 'who installed Docker' && ok "probe: the Docker report, exit 0" || fail "probe: $out"
out=$(bash "$HF/docker-ready.sh" 2>&1); r=$?
[ "$r" -ne 0 ] && echo "$out" | grep -q 'The bootstrap prepares it' && ok "an unusable docker stops the host job with a message that names the bootstrap (nothing is repaired here)" || fail "unusable: $out"
! grep -v '^#' "$HF/docker-ready.sh" | grep -qE 'sudo|apt-get|ansible-playbook|chmod|systemctl' && ok "docker-ready.sh contains no install or repair command" || fail "docker-ready.sh changes the host"
rm -f "$STUB/docker-broken"
# --- paths: the results path may not be tmpfs (the function is the one verify.sh and paths.sh call)
( . "$HF/lib.sh"; hm_fstype() { echo tmpfs; }; hm_need_disk /x ) >/dev/null 2>&1 && fail "a tmpfs results path was accepted" || ok "a results path on tmpfs is refused"
( . "$HF/lib.sh"; HM_MODE=probe; hm_fstype() { echo tmpfs; }; hm_need_disk /x ) >/dev/null 2>&1 && ok "a probe records a tmpfs path instead of refusing" || fail "probe tmpfs"
( . "$HF/lib.sh"; hm_fstype() { echo ext4; }; hm_need_disk /x ) >/dev/null 2>&1 && ok "an ext4 path is accepted" || fail "ext4 path"
# paths.sh: rerun finds the newest final run of the commit, refuses when there is none
export HOME=$T/home; mkdir -p "$HOME/harsh-matrix-final/final-0123456789ab-1-1/out" "$HOME/harsh-matrix-final/final-0123456789ab-2-1/out"
: >"$HOME/harsh-matrix-final/final-0123456789ab-1-1/out/results.FINAL-RUN.txt"; sleep 1; : >"$HOME/harsh-matrix-final/final-0123456789ab-2-1/out/results.FINAL-RUN.txt"
touch "$HOME/harsh-matrix-final/final-0123456789ab-2-1"
r=$(HM_MODE=rerun HM_SHA=0123456789abcdef0123456789abcdef01234567 GITHUB_ENV=/dev/stdout bash "$HF/paths.sh" 2>&1 | grep '^HM_RUN_DIR=')
case "$r" in *final-0123456789ab-2-1) ok "mode rerun picks the newest final run of the commit" ;; *) fail "rerun picked: $r" ;; esac
HM_MODE=rerun HM_SHA=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa GITHUB_ENV=/dev/stdout bash "$HF/paths.sh" >/dev/null 2>&1 && fail "rerun without a prior run was accepted" || ok "mode rerun refuses when no final run of the commit is on the host"
# --- build.sh: mode final without the smoke's hashes file
grep -q 'needs \$exp: the smoke' "$HF/build.sh" && ok "build.sh refuses a final without harshfinal/expected/BINARIES-<arch>.sha256" || fail "build.sh final guard"
grep -q 'hm_die "the FINAL build differs from the smoke' "$HF/build.sh" && ok "build.sh fails the final on a hash difference" || fail "build.sh compare"
summary
