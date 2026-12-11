#!/usr/bin/env bash
# pg_writes.sh: per-column upkeep of the shared Postgres fixture of a bench run
# (probatorium#589). One container serves every column, with its data on a
# tmpfs, and driver-pg-write only ever inserts: without this the table grows
# until the tmpfs is full and the columns that follow collapse.
#
#   reset <cell_dir>             before the column's server starts: empty
#                                bench_writes, record what the column starts from
#   watch <cell_dir> <max_secs>  sample the tmpfs use and the host MemAvailable
#                                into <cell_dir>/pg-tmpfs.log until killed
#                                (verdict) or <max_secs> passed
#   verdict <cell_dir>           after the column: stop the sampler and write
#                                <cell_dir>/pg-tmpfs-guard.json
#
# Two guards, both in pg-tmpfs-guard.json; mage Bench reads the file and fails
# cells with it (mage_bench_pgguard.go):
#
#   tmpfs   "tripped": the tmpfs use passed PG_LIMIT_PCT (80), bench_writes could
#           not be emptied, or the use was not watched (the sampler never ran, or
#           any reading could not be read). Fails the column's driver-pg-* cells. reset
#           writes a tripped record first, so a column that never reaches its
#           verdict fails too.
#   memory  "mem_tripped": MemAvailable of the host fell under PG_MEM_FLOOR_BYTES
#           (8 GiB), or was not watched (the sampler never ran, or any reading
#           could not be read). The tmpfs lives in that memory, and so
#           does the server under test. Fails every cell, of any scenario, that
#           was running while it was under the floor.
#
# PG_EPHEMERAL=false (bench_db_ephemeral=false: the data is on disk, there is no
# tmpfs) still empties the table and turns the tmpfs limit off. The memory guard
# stays on.
#
# Runs as root on the bench target: the sampler reads the container's mount
# through /proc/<pid>/root with one statfs per sample, and the host's
# /proc/meminfo, so nothing is started inside the container while a cell is
# being measured.
set -u

C=${PG_CONTAINER:-probatorium-pg}
DATA=${PG_DATA:-/var/lib/postgresql/data}
LIMIT=${PG_LIMIT_PCT:-80}
MEM_FLOOR=${PG_MEM_FLOOR_BYTES:-8589934592}
INTERVAL=${PG_SAMPLE_SECONDS:-2}
EPHEMERAL=${PG_EPHEMERAL:-true}
PROC=${PG_PROC_ROOT:-/proc}

cmd=${1:?usage: pg_writes.sh reset|watch|verdict <cell_dir> [max_secs]}
dir=${2:?usage: pg_writes.sh reset|watch|verdict <cell_dir> [max_secs]}
log=$dir/pg-tmpfs.log
state=$dir/pg-tmpfs-reset.txt
record=$dir/pg-tmpfs-guard.json
pidfile=$dir/pg-watch.pid

psql_c() { docker exec "$C" psql -U bench -d bench -v ON_ERROR_STOP=1 "$@"; }

container_pid() { docker inspect -f '{{.State.Pid}}' "$C" 2>/dev/null; }

# mem_available: MemAvailable of the host in bytes, or "-".
mem_available() {
	local key kb _
	while read -r key kb _; do
		if [ "$key" = MemAvailable: ]; then
			case "$kb" in '' | *[!0-9]*) break ;; esac
			echo $((kb * 1024))
			return
		fi
	done 2>/dev/null <"$PROC/meminfo"
	echo -
}

# sample <container_pid>: prints "<unix> <used> <size> <mem_available>", all in
# bytes, with "-" for what could not be read. The two readings do not depend on
# each other: a container that is gone still leaves the memory reading.
sample() {
	local now blocks free bsize used=- size=-
	now=$(date +%s)
	if [ -n "$1" ] && [ "$1" != 0 ] &&
		read -r blocks free bsize < <(stat -f -c '%b %f %S' "$PROC/$1/root$DATA" 2>/dev/null) &&
		[ -n "${bsize:-}" ] && [ "$blocks" -gt 0 ]; then
		used=$(((blocks - free) * bsize))
		size=$((blocks * bsize))
	fi
	echo "$now $used $size $(mem_available)"
}

# gib <bytes>: GiB with one decimal, rounded down.
gib() {
	local t=$(($1 * 10 / 1073741824))
	echo "$((t / 10)).$((t % 10))"
}

# pct <used> <size>: percent with one decimal.
pct() {
	local p=0
	[ "${2:-0}" -gt 0 ] && p=$(($1 * 1000 / $2))
	echo "$((p / 10)).$((p % 10))"
}

field() { sed -n "s/^$1=//p" "$state" 2>/dev/null | head -1; }

case "$cmd" in
reset)
	started=$(date +%s)
	printf '{"guard":"pg-tmpfs-guard","tripped":true,"reason":"the column ended without a guard verdict","first_over_limit_unix":0}\n' >"$record"
	: >"$log"
	ok=0
	rows=-1
	err=""
	if out=$(psql_c -c "SET lock_timeout = '30s'" \
		-c "TRUNCATE TABLE bench_writes RESTART IDENTITY" \
		-c "CHECKPOINT" 2>&1); then
		rows=$(psql_c -Atc "SELECT count(*) FROM bench_writes" 2>/dev/null)
		if [ "$rows" = 0 ]; then ok=1; else err="bench_writes holds ${rows:-an unknown number of} rows after TRUNCATE"; fi
	else
		err=$(printf '%s' "$out" | tr -c 'A-Za-z0-9 _.,:;()/=-' ' ' | cut -c1-200)
	fi
	line=$(sample "$(container_pid)")
	echo "$line" >>"$log"
	read -r _ used size mem <<<"$line"
	[ "$used" = - ] && used=0 size=0
	[ "$mem" = - ] && mem=0
	{
		echo "started_unix=$started"
		echo "reset_ok=$ok"
		echo "rows_after_reset=${rows:--1}"
		echo "start_used_bytes=${used:-0}"
		echo "size_bytes=${size:-0}"
		echo "error=$err"
	} >"$state"
	if [ "$ok" = 1 ]; then
		echo "pg-writes reset: bench_writes emptied; tmpfs use at column start $(pct "${used:-0}" "${size:-0}")% (${used:-0} of ${size:-0} bytes); host MemAvailable $(gib "${mem:-0}") GiB"
	else
		echo "pg-writes reset FAILED: $err"
		exit 1
	fi
	;;
watch)
	max=${3:?usage: pg_writes.sh watch <cell_dir> <max_secs>}
	echo $$ >"$pidfile"
	cpid=$(container_pid)
	end=$(($(date +%s) + max))
	while [ "$(date +%s)" -lt "$end" ]; do
		sample "$cpid" >>"$log"
		sleep "$INTERVAL"
	done
	;;
verdict)
	sampler=0
	if [ -s "$pidfile" ]; then
		sampler=1
		wpid=$(cat "$pidfile")
		# Only if that pid is still the sampler.
		case "$(ps -o args= -p "$wpid" 2>/dev/null)" in
		*pg_writes.sh*) kill "$wpid" 2>/dev/null ;;
		esac
	fi
	sample "$(container_pid)" >>"$log"
	# tmpfs: first is the first sample past the limit and under the last one
	# before it; the use passed the limit somewhere between the two.
	# memory: low_from is the last sample at or above the floor before the first
	# one under it, low_to the first one back at or above it after the last one
	# under it (0: from the start, to the end).
	read -r samples unreadable peak size first_over under mem_samples mem_unreadable mem_min mem_min_used dipped low_from low_to < <(awk -v limit="$LIMIT" -v floor="$MEM_FLOOR" '
		NF != 4 { next }
		$2 == "-" { u++ }
		$2 != "-" {
			n++
			if ($2 + 0 >= peak + 0) { peak = $2; size = $3 }
			if (first == 0) { if ($2 * 100 > limit * $3) first = $1; else under = $1 }
		}
		$4 == "-" { mu++ }
		$4 != "-" {
			m++
			if (m == 1 || $4 + 0 < low + 0) { low = $4; lowused = ($2 == "-" ? 0 : $2) }
			if ($4 + 0 < floor + 0) {
				if (!dipped) { dipped = 1; from = ok }
				inlow = 1
				to = 0
			} else {
				if (inlow) { to = $1; inlow = 0 }
				ok = $1
			}
		}
		END { printf "%d %d %.0f %.0f %d %d %d %d %.0f %.0f %d %d %d\n", n, u, peak, size, first, under, m, mu, low, lowused, dipped, from, to }' "$log" 2>/dev/null)
	samples=${samples:-0}
	unreadable=${unreadable:-0}
	peak=${peak:-0}
	size=${size:-0}
	first_over=${first_over:-0}
	under=${under:-0}
	mem_samples=${mem_samples:-0}
	mem_unreadable=${mem_unreadable:-0}
	mem_min=${mem_min:-0}
	mem_min_used=${mem_min_used:-0}
	dipped=${dipped:-0}
	low_from=${low_from:-0}
	low_to=${low_to:-0}
	started=$(field started_unix)
	reset_ok=$(field reset_ok)
	rows_after=$(field rows_after_reset)
	start_used=$(field start_used_bytes)
	# The sequence was restarted by reset, so its last value is the number of
	# rows this column inserted (-1: not readable).
	inserted=$(psql_c -Atc "SELECT CASE WHEN is_called THEN last_value ELSE 0 END FROM bench_writes_id_seq" 2>/dev/null)
	case "$inserted" in '' | *[!0-9]*) inserted=-1 ;; esac
	docker logs --since "${started:-0}" "$C" >"$dir/pg-container.log" 2>&1

	tripped=false
	reason=""
	by_limit=false
	if [ "${reset_ok:-0}" != 1 ]; then
		tripped=true
		reason="bench_writes was not emptied before this column: $(field error)"
	elif [ "$EPHEMERAL" = true ] && [ "$samples" -eq 0 ]; then
		tripped=true
		reason="the tmpfs use was never read during this column"
	elif [ "$EPHEMERAL" = true ] && [ "$unreadable" -gt 0 ]; then
		# A reading that could not be taken may have been the one over the
		# limit: no silent pass on partly unreadable data. Whole column.
		tripped=true
		reason="$unreadable of $((samples + unreadable)) tmpfs readings could not be read during this column"
		[ "$first_over" -gt 0 ] && reason="$reason; the use also reached $(pct "$peak" "$size")%, past the ${LIMIT}% limit"
	elif [ "$EPHEMERAL" = true ] && [ "$first_over" -gt 0 ]; then
		tripped=true
		by_limit=true
		reason="tmpfs use reached $(pct "$peak" "$size")% during this column, past the ${LIMIT}% limit"
	elif [ "$EPHEMERAL" = true ] && [ "$sampler" = 0 ]; then
		tripped=true
		reason="the tmpfs sampler did not run during this column"
	fi
	# The two times let the merge keep a cell that was over before the limit
	# was reached. Any other failure is of the whole column.
	[ "$by_limit" = true ] || { first_over=0 under=0; }

	mem_tripped=false
	mem_reason=""
	if [ "$mem_samples" -eq 0 ]; then
		mem_tripped=true
		mem_reason="MemAvailable was never read during this column"
		low_from=0 low_to=0
	elif [ "$sampler" = 0 ]; then
		mem_tripped=true
		mem_reason="the memory sampler did not run during this column"
		low_from=0 low_to=0
	elif [ "$mem_unreadable" -gt 0 ]; then
		# Same rule as the tmpfs: a reading that could not be taken may have been
		# the low one. Whole column.
		mem_tripped=true
		mem_reason="$mem_unreadable of $((mem_samples + mem_unreadable)) MemAvailable readings could not be read during this column"
		[ "$dipped" = 1 ] && mem_reason="$mem_reason; it also fell to $(gib "$mem_min") GiB, under the $(gib "$MEM_FLOOR") GiB floor"
		low_from=0 low_to=0
	elif [ "$dipped" = 1 ]; then
		mem_tripped=true
		mem_reason="MemAvailable on the Postgres host fell to $(gib "$mem_min") GiB, under the $(gib "$MEM_FLOOR") GiB floor (the tmpfs held $(gib "$mem_min_used") GiB then)"
	else
		low_from=0 low_to=0
	fi
	[ "$EPHEMERAL" = true ] || EPHEMERAL=false
	{
		printf '{"guard":"pg-tmpfs-guard","tripped":%s,"reason":"%s","limit_pct":%d,"ephemeral":%s,' "$tripped" "$reason" "$LIMIT" "$EPHEMERAL"
		printf '"rows_after_reset":%d,"rows_inserted":%d,' "${rows_after:--1}" "$inserted"
		printf '"start_used_bytes":%d,"start_used_pct":%s,"peak_used_bytes":%d,"peak_used_pct":%s,"size_bytes":%d,' "${start_used:-0}" "$(pct "${start_used:-0}" "$size")" "$peak" "$(pct "$peak" "$size")" "$size"
		printf '"samples":%d,"tmpfs_unreadable_samples":%d,"first_over_limit_unix":%d,"last_under_limit_unix":%d,' "$samples" "$unreadable" "$first_over" "$under"
		printf '"mem_tripped":%s,"mem_reason":"%s","mem_floor_bytes":%d,"mem_min_available_bytes":%d,"tmpfs_used_at_mem_min_bytes":%d,' "$mem_tripped" "$mem_reason" "$MEM_FLOOR" "$mem_min" "$mem_min_used"
		printf '"mem_samples":%d,"mem_unreadable_samples":%d,"mem_low_from_unix":%d,"mem_low_to_unix":%d}\n' "$mem_samples" "$mem_unreadable" "$low_from" "$low_to"
	} >"$record"
	word=ok
	[ "$tripped" = true ] && word=FAILED
	echo "pg-tmpfs-guard $word: start $(pct "${start_used:-0}" "$size")% peak $(pct "$peak" "$size")% ($(gib "$peak") of $(gib "$size") GiB) limit ${LIMIT}% rows_inserted $inserted samples $samples${reason:+ reason: $reason}"
	word=ok
	[ "$mem_tripped" = true ] && word=FAILED
	echo "pg-memavail-guard $word: host MemAvailable minimum $(gib "$mem_min") GiB, floor $(gib "$MEM_FLOOR") GiB, samples $mem_samples${mem_reason:+ reason: $mem_reason}"
	;;
*)
	echo "pg_writes.sh: unknown command $cmd" >&2
	exit 2
	;;
esac
