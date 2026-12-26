#!/bin/bash
# The real servers of the harsh matrix, exactly as run for HARSH-MATRIX-MAIN (one container each, on docker network hm-net).
# usage: servers.sh up | down      (down stops and removes only these containers and the network)
set -e
case "$1" in
up)
  docker network create hm-net
  docker volume create hm-gomod
  docker volume create hm-gocache
  docker run -d --name hm-redis  --network hm-net redis:7.4
  docker run -d --name hm-valkey --network hm-net valkey/valkey:8
  docker run -d --name hm-pg     --network hm-net -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16 -c max_connections=300 -c fsync=off -c synchronous_commit=off
  docker run -d --name hm-mc     --network hm-net memcached:1.6.41 -m 256
  # a single-node Redis Cluster owning all 16384 slots (the cluster cells run against it)
  docker run -d --name hm-rcl    --network hm-net redis:7.4 redis-server --port 6379 --cluster-enabled yes --cluster-announce-hostname hm-rcl --cluster-preferred-endpoint-type hostname --cluster-config-file /tmp/nodes.conf
  sleep 5
  docker exec hm-rcl redis-cli cluster addslotsrange 0 16383
  ;;
down)
  for c in hm-redis hm-valkey hm-pg hm-mc hm-rcl; do docker stop -t 2 $c; done
  echo "remove them one command per call: docker rm <name> (x5), docker network rm hm-net, docker volume rm hm-gomod hm-gocache"
  ;;
esac
