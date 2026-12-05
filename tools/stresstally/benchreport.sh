#!/usr/bin/env bash
# The report of a bench run (.github/workflows/celeris-stress.yml, mode bench),
# made on a hosted runner after the cluster job, never on the bare-metal host:
# every host's raw observations -> one benchstat input per arm and arch ->
# benchstat -> a Markdown report. It judges nothing: the benchstat tables are
# the evidence a reader weighs, and a run whose measurement completed is green
# whatever they show.
#
#   bash benchreport.sh LOGDIR OUTDIR
#
# LOGDIR holds the bench logs of the host jobs (stress-log-cluster-<arch>
# artifacts, merged): <ARM>__<arch>__<block>.bench, as bench-obs.sh writes
# them. STRESS_PLAN (the plan's JSON) names the arms in their order and the
# regexp; without it the arms are the file names' arms in alphabetical order.
# OUTDIR gets, per arch, <ARM>.txt (one benchstat input per arm: the goos,
# goarch, pkg and cpu lines of its first observation and every benchmark
# line of every observation, in block order), benchstat.txt and summary.md;
# OUTDIR/report.md is the concatenation, for the step summary.
#
# benchstat is the version pinned here (BENCHSTAT_VERSION; golang.org/x/perf has
# no tagged release, so this is the pseudo-version celeris's own
# .github/tools/go.mod pins for .github/scripts/bench-ab.sh), run with
# `go run`. BENCHSTAT (a command) replaces it for the tests only.
#
# Reading a result:
#   - the first arm is the baseline; benchstat prints every other arm's delta
#     against it, with the p-value of its test and `~` when the difference is not
#     significant at alpha 0.05;
#   - when an arm names the same commit as the baseline (an A/A arm), its delta
#     is this host's FLOOR: a B-vs-A difference not larger than the floor is
#     inconclusive;
#   - B/op and allocs/op vary a little between processes (sync.Pool, the GC):
#     compare them with the floor too;
#   - a benchmark named in one arm only (new in the candidate) is listed, not
#     compared.
set -euo pipefail

logs=${1:?usage: benchreport.sh LOGDIR OUTDIR}
out=${2:?usage: benchreport.sh LOGDIR OUTDIR}
BENCHSTAT_VERSION=${BENCHSTAT_VERSION:-v0.0.0-20261009192801-be2c69fb417e}
mkdir -p "$out"
: >"$out/report.md"

benchstat() {
	if [ -n "${BENCHSTAT-}" ]; then
		"$BENCHSTAT" "$@"
	else
		go run "golang.org/x/perf/cmd/benchstat@$BENCHSTAT_VERSION" "$@"
	fi
}

# hdr FILE KEY: the value of "# bench-header: KEY=VALUE" in FILE.
hdr() { sed -n "s/^# bench-header: $2=//p" "$1" | head -n 1; }
# trailer FILE: the exit status of the observation.
trailer_exit() { sed -n 's/^# bench-trailer: exit=\([^ ]*\).*/\1/p' "$1" | tail -n 1; }
names() { awk '/^Benchmark/ { sub(/-[0-9]+$/, "", $1); print $1 }' "$1" | LC_ALL=C sort -u; }

# Log files are ARM__ARCH__BLOCK.bench. arch_arms ARCH prints the arms with a
# log for ARCH; arm_files ARM ARCH the logs, in block order.
arch_arms() {
	local f b
	for f in "$logs"/*__"$1"__*.bench; do
		[ -e "$f" ] || continue
		b=${f##*/}
		echo "${b%%__*}"
	done | LC_ALL=C sort -u
}
arm_files() {
	local f b
	for f in "$logs/$1__$2__"*.bench; do
		[ -e "$f" ] || continue
		b=${f##*__}
		echo "${b%.bench} $f"
	done | sort -n | cut -d' ' -f2-
}
arches=$(
	for f in "$logs"/*.bench; do
		[ -e "$f" ] || continue
		b=${f##*/}
		b=${b#*__}
		echo "${b%%__*}"
	done | LC_ALL=C sort -u
)
if [ -z "$arches" ]; then
	echo "no bench logs in $logs" | tee -a "$out/report.md"
	exit 1
fi

arms_in_order() {
	if [ -n "${STRESS_PLAN-}" ] && command -v jq >/dev/null; then
		jq -r '.arms[]?.name' <<<"$STRESS_PLAN"
	else
		arch_arms "$1"
	fi
}

problems=0
for arch in $arches; do
	d="$out/$arch"
	mkdir -p "$d"
	md="$d/summary.md"
	arms=$(arms_in_order "$arch")
	first=$(head -n 1 <<<"$arms")
	{
		echo "## $arch"
		echo
		if [ -n "${STRESS_PLAN-}" ] && command -v jq >/dev/null; then
			echo "Benchmarks \`$(jq -r '.cases[0].run' <<<"$STRESS_PLAN")\` of \`$(jq -r '.cases[0].packages | join(" ")' <<<"$STRESS_PLAN")\`, $(jq -r '.cases[0].shards' <<<"$STRESS_PLAN") blocks, \`go test -c\` binaries pinned to $(jq -r '.cases[0].cpus' <<<"$STRESS_PLAN") CPU(s) of the host's fastest core class."
			echo
		fi
		echo "| arm | commit | observations | failed | test binary sha256 | load1 before (max) | load1 after (max) |"
		echo "|---|---|---|---|---|---|---|"
	} >"$md"
	inputs=()
	declare -A sha_of=() commit_of=()
	for arm in $arms; do
		f="$d/$arm.txt"
		: >"$f"
		n=0 failed=0 lmaxb=0 lmaxa=0 shas=""
		first_file=1
		# block order, numerically
		while IFS= read -r p; do
			n=$((n + 1))
			ex=$(trailer_exit "$p")
			[ "$ex" = 0 ] || failed=$((failed + 1))
			if [ "$first_file" = 1 ]; then
				grep -E '^(goos|goarch|pkg|cpu): ' "$p" >>"$f" || true
				first_file=0
				commit_of[$arm]=$(hdr "$p" celeris_sha)
			fi
			[ "$ex" = 0 ] && grep -E '^Benchmark' "$p" >>"$f" || true
			s=$(hdr "$p" binary_sha256)
			case " $shas " in *" $s "*) ;; *) shas="${shas:+$shas }$s" ;; esac
			lb=$(hdr "$p" load1_before)
			la=$(sed -n 's/^# bench-trailer: .*load1_after=\([0-9.]*\).*/\1/p' "$p" | tail -n 1)
			lmaxb=$(awk -v a="$lmaxb" -v b="${lb:-0}" 'BEGIN { print (b + 0 > a + 0) ? b : a }')
			lmaxa=$(awk -v a="$lmaxa" -v b="${la:-0}" 'BEGIN { print (b + 0 > a + 0) ? b : a }')
		done < <(arm_files "$arm" "$arch")
		sha_of[$arm]=$shas
		inputs+=("$arm=$f")
		[ "$failed" = 0 ] || problems=$((problems + 1))
		several=""
		[ "$(wc -w <<<"$shas")" -le 1 ] || several=" (SEVERAL)"
		# shellcheck disable=SC2016 # the backticks are Markdown
		printf '| %s | `%s` | %s | %s | `%s%s` | %s | %s |\n' "$arm" "${commit_of[$arm]:-?}" "$n" "$failed" "${shas:0:16}" "$several" "$lmaxb" "$lmaxa" >>"$md"
		[ "$(wc -w <<<"$shas")" -le 1 ] || problems=$((problems + 1))
	done
	{
		echo
		# Same commit must be the same bytes; different commits that gave the same
		# bytes mean the change did not reach this test binary.
		for a in $arms; do
			for b in $arms; do
				[[ $a < $b ]] || continue
				if [ "${sha_of[$a]}" = "${sha_of[$b]}" ] && [ -n "${sha_of[$a]}" ]; then
					if [ "${commit_of[$a]}" = "${commit_of[$b]}" ]; then
						echo "- arms $a and $b are the same commit and the same test binary (an A/A pair: the difference between them is this host's floor)."
					else
						echo "- arms $a and $b are DIFFERENT commits with a BYTE-IDENTICAL test binary: the change is not in this package's test binary, so any difference is run noise."
					fi
				elif [ "${commit_of[$a]}" = "${commit_of[$b]}" ]; then
					echo "- WARNING: arms $a and $b are the same commit but their test binaries differ (the build was not reproducible): their difference is not only noise."
					problems=$((problems + 1))
				fi
			done
		done
		echo
	} >>"$md"

	# The benchmarks each arm holds.
	allnames=$(for a in $arms; do names "$d/$a.txt"; done | LC_ALL=C sort -u)
	for a in $arms; do
		mine=$(names "$d/$a.txt")
		missing=$(comm -13 <(printf '%s\n' "$mine") <(printf '%s\n' "$allnames") | paste -sd' ' -)
		if [ -z "$mine" ]; then
			echo "- arm $a has NO benchmark result." >>"$md"
			problems=$((problems + 1))
		elif [ -n "$missing" ]; then
			echo "- arm $a has no result for: $missing" >>"$md"
		fi
	done

	{
		echo
		echo "### benchstat ($arch), first arm \`$first\` is the baseline; golang.org/x/perf $BENCHSTAT_VERSION"
		echo
		echo '```'
	} >>"$md"
	if benchstat "${inputs[@]}" >"$d/benchstat.txt" 2>&1; then :; else
		echo "benchstat exited non-zero" >>"$d/benchstat.txt"
		problems=$((problems + 1))
	fi
	cat "$d/benchstat.txt" >>"$md"
	echo '```' >>"$md"
	cat "$md" >>"$out/report.md"
	unset sha_of commit_of
done
echo "problems noted: $problems" >>"$out/report.md"
cat "$out/report.md"
# A noted problem (a failed observation, several binaries for one arm, an arm without results) is in the report; the run stays green so the
# measurement it did make is kept. The step summary says so.
exit 0
