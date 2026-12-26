#!/bin/bash
# usage: build.sh <tree: a checkout of celeris> <bindir>
# Copies the tree (mounted read-only) and ./hmx into a container, builds hm.test and hm-race.test
# (linux/arm64, golang:1.27.4) into <bindir>. The tree under test is never written.
# Needs docker volumes hm-gomod and hm-gocache (any names via GOMOD_VOL / GOCACHE_VOL).
set -e
H=$(cd "$(dirname "$0")" && pwd)
T=$(cd "$1" && pwd)
B=$2
mkdir -p "$B"
B=$(cd "$B" && pwd)
docker run --rm -e DEST=${HMX_DEST:-hmx} -e GOTOOLCHAIN=local -e GOFLAGS=-mod=mod \
  -v ${GOMOD_VOL:-hm-gomod}:/go/pkg/mod -v ${GOCACHE_VOL:-hm-gocache}:/root/.cache/go-build \
  -v "$T":/tree:ro -v "${HMX_DIR:-$H/hmx}":/hmx:ro -v "$H/hmd-extra":/hmd-extra:ro -v "$B":/out golang:1.27.4 bash -c '
    mkdir -p /w && cp -r /tree/. /w/ && mkdir -p /w/$DEST && cp /hmx/*.go /w/$DEST/ && { [ "$DEST" = hmx ] || cp /hmd-extra/*.go /w/$DEST/; } && cd /w &&
    go vet ./$DEST/ && go test -c -o /out/hm.test ./$DEST/ && go test -race -c -o /out/hm-race.test ./$DEST/ &&
    (git -C /tree rev-parse HEAD 2>/dev/null > /out/TREE.txt || true) && echo BUILT'
