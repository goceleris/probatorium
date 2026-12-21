#!/usr/bin/env bash
# userns.sh: an -exec wrapper for ONE test run that needs CAP_NET_RAW (item 98's
# steering test). shard.sh adds `-exec=<this file>` only when the dispatch sets
# STRESS_USERNS=1. go test runs it as `userns.sh BINARY ARGS...`.
#
# It changes nothing on the host: no sudo, no sysctl, no AppArmor profile, no
# runner-user change. It only asks the kernel for an unprivileged user and
# network namespace (unshare --user --map-root-user --net), in which the test
# process holds CAP_NET_RAW for that namespace alone, brings loopback up there
# and runs the test binary inside it.
#   probe refused (the kernel or AppArmor refuses unprivileged user namespaces):
#     it prints `stress-userns: probe=refused ...` and exits 0 WITHOUT running
#     the binary. Nothing else is tried.
#   probe ok: it prints `stress-userns: probe=ok`, then runs the binary inside
#     the namespace and returns the binary's exit status.
set -u
bin=${1:?usage: userns.sh TEST_BINARY [ARGS...]}
err=$(unshare --user --map-root-user --net true 2>&1) && rc=0 || rc=$?
if [ "$rc" != 0 ]; then
	echo "stress-userns: probe=refused rc=$rc: $err"
	exit 0
fi
echo "stress-userns: probe=ok uname=$(uname -sr) arch=$(uname -m)"
exec unshare --user --map-root-user --net -- bash -c '
	if ! ip link set lo up 2>&1; then echo "stress-userns: lo-up=failed"; exit 99; fi
	echo "stress-userns: lo-up=ok uid=$(id -u) capeff=$(grep -m1 CapEff /proc/self/status | cut -f2)"
	exec "$@"' userns "$@"
