#!/bin/bash
# usage: fixtures.sh            (host job; docker must be ready and the images pulled)
# The servers of the test suite, as F/harsh-matrix/servers.sh runs them (one container each on the docker network hm-net), started ONE AT A TIME in the freeze page's
# order with its health checks: hm-pg, hm-mc, hm-mc2, hm-redis, hm-valkey, hm-rcl. Every flag is servers.sh's, with two declared differences:
#   - hm-pg keeps its data directory on a 16 GiB tmpfs (declared change; the same pattern as ansible/bench.yml: PGDATA is a subdirectory of the tmpfs mount,
#     because Docker mounts the tmpfs world-writable and Postgres refuses such a data directory). The host's memory is printed beside it.
#   - hm-mc2 (memcached -m 768) is created here: servers.sh never creates it (FINAL-MATRIX-PLAN: hm-mc2 is memcached -m 768; lanes K1, K2, KA, MC5M use it).
# Also creates the volumes hm-gomod and hm-gocache (build.sh's module and build caches). A fixture that already exists is an error: the run starts on fresh fixtures.
set -euo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
facts=${HM_FACTS:-}
[ -n "$facts" ] || facts=$(mktemp -d)
mkdir -p "$facts"
PG_TMPFS=${HM_PG_TMPFS:-16g}
NET=hm-net

for c in hm-pg hm-mc hm-mc2 hm-redis hm-valkey hm-rcl; do
  if docker container inspect "$c" >/dev/null 2>&1; then hm_die "container $c already exists: the test suite starts on fresh fixtures (the teardown of the previous run removes them)"; fi
done
docker network inspect "$NET" >/dev/null 2>&1 || docker network create "$NET"
for v in hm-gomod hm-gocache; do docker volume inspect "$v" >/dev/null 2>&1 || docker volume create "$v"; done

wait_for() {  # description, tries, command...
  local what=$1 tries=$2 i
  shift 2
  for ((i = 1; i <= tries; i++)); do
    if "$@" >/dev/null 2>&1; then hm_log "$what: ready after ${i} check(s)"; return 0; fi
    sleep 2
  done
  hm_die "$what: not ready after $tries checks"
}
mc_version() {  # container: prints the first line of the version reply
  docker run --rm --network "$NET" golang:1.27.4 bash -c "exec 3<>/dev/tcp/$1/11211; printf 'version\r\n' >&3; head -1 <&3" | tr -d '\r'
}
mc_ready() { [ "$(mc_version "$1")" = "VERSION 1.6.41" ]; }
redis_ready() { [ "$(docker exec "$1" "$2" ping)" = PONG ]; }
not_oom() { [ "$(docker inspect -f '{{.State.OOMKilled}}' "$1")" = false ]; }

hm_log "host memory $(hm_memtotal_gib) GiB; hm-pg data directory on a ${PG_TMPFS} tmpfs"
[ "$(hm_memtotal_gib)" -ge 32 ] || echo "WARNING: less than 32 GiB of memory on this host for a ${PG_TMPFS} tmpfs plus two workers"

docker run -d --name hm-pg --network "$NET" -e POSTGRES_HOST_AUTH_METHOD=trust \
  --tmpfs "/var/lib/postgresql/data:rw,size=${PG_TMPFS}" -e PGDATA=/var/lib/postgresql/data/pgdata \
  postgres:16 -c max_connections=300 -c fsync=off -c synchronous_commit=off
wait_for "hm-pg (pg_isready over TCP: the init-time server listens on the socket only)" 60 docker exec hm-pg pg_isready -U postgres -h 127.0.0.1
docker exec hm-pg pg_isready -U postgres
docker exec hm-pg psql -U postgres -c 'SELECT 1'

docker run -d --name hm-mc --network "$NET" memcached:1.6.41 -m 256
wait_for "hm-mc (version 1.6.41)" 30 mc_ready hm-mc

docker run -d --name hm-mc2 --network "$NET" memcached:1.6.41 -m 768
wait_for "hm-mc2 (version 1.6.41)" 30 mc_ready hm-mc2

docker run -d --name hm-redis --network "$NET" redis:7.4
wait_for "hm-redis (PONG; LOADING is retried)" 30 redis_ready hm-redis redis-cli

docker run -d --name hm-valkey --network "$NET" valkey/valkey:8
wait_for "hm-valkey (PONG)" 30 redis_ready hm-valkey valkey-cli

# a single-node Redis Cluster owning all 16384 slots (the cluster cells run against it)
docker run -d --name hm-rcl --network "$NET" redis:7.4 redis-server --port 6379 --cluster-enabled yes --cluster-announce-hostname hm-rcl --cluster-preferred-endpoint-type hostname --cluster-config-file /tmp/nodes.conf
wait_for "hm-rcl (PONG)" 30 redis_ready hm-rcl redis-cli
if ! docker exec hm-rcl redis-cli cluster info | grep -q '^cluster_slots_assigned:16384'; then
  docker exec hm-rcl redis-cli cluster addslotsrange 0 16383
fi
wait_for "hm-rcl (cluster_state:ok and 16384 slots)" 30 bash -c "docker exec hm-rcl redis-cli cluster info | tr -d '\r' | grep -q '^cluster_state:ok' && docker exec hm-rcl redis-cli cluster info | tr -d '\r' | grep -q '^cluster_slots_assigned:16384'"

for c in hm-pg hm-mc hm-mc2 hm-redis hm-valkey hm-rcl; do
  not_oom "$c" || hm_die "$c was OOM-killed"
done
{
  echo "time $(date -u +%FT%TZ)"
  echo "host memory GiB $(hm_memtotal_gib); hm-pg tmpfs size $PG_TMPFS"
  docker ps --format '{{.Names}} {{.Image}} {{.Status}}' | sort
  echo "hm-pg data directory:"; docker exec hm-pg df -h /var/lib/postgresql/data | tail -n +1
  echo "pg_database_size(postgres) at start: $(docker exec hm-pg psql -U postgres -Atc "select pg_database_size('postgres')") bytes"
  echo "hm-rcl: $(docker exec hm-rcl redis-cli cluster info | tr -d '\r' | grep -E '^(cluster_state|cluster_slots_assigned)' | tr '\n' ' ')"
} | tee "$facts/fixtures-$HM_TAG.txt"
hm_log "fixtures ready"
