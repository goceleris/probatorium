#!/usr/bin/env bash
# One observation of the celeris stress workflow's bench mode (cluster only,
# .github/workflows/celeris-stress.yml, mode bench): ONE process of ONE arm's
# prebuilt test binary, run as
#
#   taskset -c CPUSET BINARY -test.run '^$' -test.bench RE -test.benchmem \
#       -test.count N [-test.benchtime T] -test.timeout TIMEOUT
#
# in the arm's package directory (testdata and relative paths work), pinned to
# the CPUs the host script chose. tools/stresstally/cluster-host.sh calls it
# once per CASE:BLOCK token of the plan's sequence (the arms of a block in a
# Williams order, so no arm always runs first or last), after it has built
# every arm's binary once and waited for a quiet host.
#
# It writes ONE file, STRESS_LOG: comment lines that start with "# bench-" (what
# ran: arm, block, commit, binary sha256, CPUs, load), the binary's own
# stdout and stderr verbatim (the benchmark lines, in go's benchmark format),
# and a trailer comment with the exit status and wall time. tools/stresstally/
# benchreport.sh turns every observation of an arm into one benchstat input.
#
# Every STRESS_* value was validated by `stresstally plan`. It is used as one
# argv element or one exported NAME=VALUE: nothing is eval'd, and the token
# lists are split by `read -r -a` without globbing.
#
# Exit status: 0 whenever the binary ran (whatever it decided: the report and
# the host script's own checks judge), 1 when the observation could not run in
# the shape asked for (refused, no binary, no CPU set).
set -euo pipefail

: "${STRESS_LOG:?}" "${STRESS_CASE:?}" "${STRESS_SHARD:?}" "${STRESS_ARCH:?}" "${STRESS_CELERIS_SHA:?}"
: "${STRESS_BENCH_BIN:?}" "${STRESS_BENCH_DIR:?}" "${STRESS_RUN:?}" "${STRESS_COUNT:?}" "${STRESS_TIMEOUT:?}"
STRESS_FLAGS=${STRESS_FLAGS-}
STRESS_ENV=${STRESS_ENV-}
STRESS_CPUSET=${STRESS_CPUSET-}
STRESS_PRE_REFUSE=${STRESS_PRE_REFUSE-}
STRESS_QUIET=${STRESS_QUIET-}
STRESS_OBS_SEQ=${STRESS_OBS_SEQ-0}

mkdir -p "$(dirname "$STRESS_LOG")"
: >"$STRESS_LOG"
hdr() { printf '# bench-header: %s=%s\n' "$1" "$2" >>"$STRESS_LOG"; }

# A value that goes into a header is one line of plain characters.
clean() { printf '%s' "$1" | tr -c 'A-Za-z0-9_.,:<>+=/ -' '_'; }

hdr seq "$STRESS_OBS_SEQ"
hdr arm "$STRESS_CASE"
hdr block "$STRESS_SHARD"
hdr arch "$STRESS_ARCH"
hdr host "${STRESS_HOST-}"
hdr celeris_sha "$STRESS_CELERIS_SHA"
hdr bench "$STRESS_RUN"
hdr count "$STRESS_COUNT"
hdr flags "$STRESS_FLAGS"
hdr cpuset "${STRESS_CPUSET:-none}"
hdr quiet "$(clean "$STRESS_QUIET")"

refuse() {
	hdr refused "$(clean "$1")"
	printf '# bench-trailer: exit=refused\n' >>"$STRESS_LOG"
	echo "bench-obs: refused: $1" >&2
	exit 1
}

[ -z "$STRESS_PRE_REFUSE" ] || refuse "$STRESS_PRE_REFUSE"
[ -n "$STRESS_CPUSET" ] || refuse "no CPU set"
[ -x "$STRESS_BENCH_BIN" ] || refuse "no test binary for arm $STRESS_CASE at $STRESS_BENCH_BIN"
[ -d "$STRESS_BENCH_DIR" ] || refuse "no package directory $STRESS_BENCH_DIR"
# STRESS_TASKSET replaces taskset for the tests only; the workflow never sets it.
taskset_cmd=${STRESS_TASKSET:-taskset}
command -v "$taskset_cmd" >/dev/null || refuse "taskset is not installed"

# -benchtime is the one flag a bench takes besides -tags (a build flag, applied
# when the binary was built).
args=(-test.run '^$' -test.bench "$STRESS_RUN" -test.benchmem -test.count "$STRESS_COUNT" -test.timeout "$STRESS_TIMEOUT")
read -r -a flags <<<"$STRESS_FLAGS"
for f in ${flags[@]+"${flags[@]}"}; do
	case "$f" in
	-benchtime=*) args+=("-test.benchtime=${f#-benchtime=}") ;;
	-tags=*) ;;
	*) refuse "flag $f is not a bench flag" ;;
	esac
done
read -r -a envs <<<"$STRESS_ENV"

hdr binary_sha256 "$(sha256sum "$STRESS_BENCH_BIN" | awk '{print $1}')"
# How the binary was built (cluster-host.sh build_env_record), so it can be rebuilt bit for bit; only written when the host script passed them.
[ -z "${STRESS_GO_VERSION-}" ] || hdr go_version "$(clean "$STRESS_GO_VERSION")"
[ -z "${STRESS_BUILD_ENV-}" ] || hdr go_env "$(clean "$STRESS_BUILD_ENV")"
[ -z "${STRESS_CC_VERSION-}" ] || hdr cc_version "$(clean "$STRESS_CC_VERSION")"
[ -z "${STRESS_BUILD_INFO-}" ] || hdr build_info "$(clean "$STRESS_BUILD_INFO")"
# These four are for the header only: the benchmark process must start with exactly the environment it had before they existed.
unset STRESS_GO_VERSION STRESS_BUILD_ENV STRESS_CC_VERSION STRESS_BUILD_INFO
read -r l1b _ </proc/loadavg
hdr load1_before "$l1b"

t0=$(date +%s%N)
rc=0
# The binary's output goes into the log as it comes; its exit status is its
# own. The cd is the arm's package directory, in a subshell.
(
	cd "$STRESS_BENCH_DIR"
	exec "$taskset_cmd" -c "$STRESS_CPUSET" env ${envs[@]+"${envs[@]}"} "$STRESS_BENCH_BIN" "${args[@]}"
) >>"$STRESS_LOG" 2>&1 || rc=$?
t1=$(date +%s%N)
read -r l1a _ </proc/loadavg
printf '# bench-trailer: exit=%s wall_ns=%s load1_after=%s\n' "$rc" "$((t1 - t0))" "$l1a" >>"$STRESS_LOG"
exit 0
