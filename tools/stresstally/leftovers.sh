#!/usr/bin/env bash
# The LAST check of a bench host job (.github/workflows/celeris-stress-cluster.yml,
# the step before the Go-state wipe): list every process the job started that is
# still alive, and FAIL the job if there is one. The job runs on the host, so no
# ssh is needed.
#
# A process is the job's when its working directory or its executable lies under
# one of the job's own roots:
#   - GITHUB_WORKSPACE: the checkouts (probatorium/, celeris-<ARM>/); every
#     `go test`, `go test -c`, compile and link process, and every observation's
#     test binary (bench-obs.sh runs it with that directory as its cwd), has its
#     cwd there;
#   - RUNNER_TEMP: the job's Go caches and the stress logs;
#   - the Go temporary directory (/tmp/cstress, gostate.sh): the prebuilt test
#     binaries live there, so a leftover binary is found by its exe even when its
#     cwd is elsewhere.
# taskset execs into the test binary, so its child is found the same way. This
# step's own shell, its ancestors (the runner's worker) and its descendants are
# never listed. Zombies are skipped (a zombie is no process of work). A process
# that is still exiting (the watchdog of cluster-host.sh sleeps up to two seconds
# after its script is gone) gets LEFTOVERS_WAIT_SECONDS (default 6) to go before
# it counts.
#
# What it does to a leftover: it lists it (pid, ppid, state, age, cwd, exe, command
# line) and SIGKILLs it, because nothing else would: cleanup.yml in the teardown
# names runner, loadgen, server and friends, not test binaries. The kill is of
# processes under the job's own roots only. The step then exits 1: a leftover is a
# failure of the job's own kill paths and the run is red. LEFTOVERS_KILL=0 (the
# tests) lists without killing.
#
# Exit status: 0 none left, 1 at least one was left, 2 a missing input.
# Environment: GITHUB_WORKSPACE, RUNNER_TEMP, STRESS_GO_TMPDIR (tests only, as in
# gostate.sh), LEFTOVERS_WAIT_SECONDS, LEFTOVERS_KILL, LEFTOVERS_PROCFS (tests).
set -uo pipefail

: "${GITHUB_WORKSPACE:?}" "${RUNNER_TEMP:?}"
procfs=${LEFTOVERS_PROCFS:-/proc}
gotmp=${STRESS_GO_TMPDIR:-/tmp/cstress}
wait_s=${LEFTOVERS_WAIT_SECONDS:-6}
kill_them=${LEFTOVERS_KILL:-1}

roots=()
for r in "$GITHUB_WORKSPACE" "$RUNNER_TEMP" "$gotmp"; do
	# A root is an absolute path with at least two components, never / or /tmp.
	case "$r" in
	/?*/?*) roots+=("${r%/}") ;;
	*)
		echo "::error::leftovers: refusing the root '$r'"
		exit 2
		;;
	esac
done

# under PATH: PATH is one of the roots or below it.
under() {
	local p=$1 r
	[ -n "$p" ] || return 1
	for r in "${roots[@]}"; do
		case "$p" in "$r" | "$r"/*) return 0 ;; esac
	done
	return 1
}

# This shell's ancestors, never listed.
declare -A skip=()
skip[$$]=1
pid=$$
while [ "$pid" -gt 1 ]; do
	ppid=$(awk '{ sub(/^.*\) /, "", $0); split($0, f, " "); print f[2] }' "$procfs/$pid/stat" 2>/dev/null) || break
	[[ $ppid =~ ^[0-9]+$ ]] || break
	skip[$ppid]=1
	pid=$ppid
done

# below_me PID: PID is a descendant of this shell (the awk, readlink and cut it
# starts itself run in the job's work dir and must not count).
below_me() {
	local q=$1 n=0
	while [ "$q" -gt 1 ] && [ "$n" -lt 64 ]; do
		[ "$q" != "$$" ] || return 0
		q=$(awk '{ sub(/^.*\) /, "", $0); split($0, f, " "); print f[2] }' "$procfs/$q/stat" 2>/dev/null) || return 1
		[[ $q =~ ^[0-9]+$ ]] || return 1
		n=$((n + 1))
	done
	return 1
}

# alive_ones prints one line per leftover: pid ppid state etimes cwd exe cmd.
alive_ones() {
	local d p st ppid cwd exe cmd et hz
	for d in "$procfs"/[0-9]*; do
		p=${d##*/}
		[ -z "${skip[$p]-}" ] || continue
		[ -r "$d/stat" ] || continue
		st=$(awk '{ sub(/^.*\) /, "", $0); print $1 }' "$d/stat" 2>/dev/null) || continue
		[ "$st" != Z ] || continue
		cwd=$(readlink "$d/cwd" 2>/dev/null) || cwd=""
		exe=$(readlink "$d/exe" 2>/dev/null) || exe=""
		if under "$cwd" || under "${exe% (deleted)}"; then
			ppid=$(awk '{ sub(/^.*\) /, "", $0); split($0, f, " "); print f[2] }' "$d/stat")
			# A descendant of this shell (a command of this very step) is not a leftover.
			! below_me "$p" || continue
			cmd=$(tr '\0' ' ' <"$d/cmdline" 2>/dev/null | cut -c1-200)
			hz=$(getconf CLK_TCK 2>/dev/null || echo 100)
			et=$(awk -v hz="$hz" -v up="$(cut -d' ' -f1 "$procfs/uptime" 2>/dev/null || echo 0)" '{ sub(/^.*\) /, "", $0); split($0, f, " "); printf "%d", up - f[20] / hz }' "$d/stat" 2>/dev/null || echo 0)
			echo "$p $ppid $st ${et}s cwd=${cwd:--} exe=${exe:--} cmd=${cmd:--}"
		fi
	done
}

deadline=$((SECONDS + wait_s))
left=$(alive_ones)
while [ -n "$left" ] && [ "$SECONDS" -lt "$deadline" ]; do
	sleep 0.5
	left=$(alive_ones)
done

if [ -z "$left" ]; then
	echo "leftovers: no process of this job is alive (roots: ${roots[*]})"
	exit 0
fi

echo "::error::leftovers: the job started process(es) that are still alive after its last step (roots: ${roots[*]}):"
echo "pid ppid state age details"
echo "$left"
if [ "$kill_them" = 1 ]; then
	while read -r p _; do
		kill -KILL "$p" 2>/dev/null && echo "leftovers: SIGKILL sent to $p"
	done <<<"$left"
fi
exit 1
