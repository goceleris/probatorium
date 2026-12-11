#!/usr/bin/env bash
# pg_writes.sh: per-column upkeep of the shared Postgres fixture of a bench run
# (probatorium#589). One container serves every column, with its data on a
# tmpfs, and driver-pg-write only ever inserts: without this the table grows
# until the tmpfs is full and the columns that follow collapse.
#
#   reset <cell_dir>             before the column's server starts: empty
#                                bench_writes, record what the column starts from
#   watch <cell_dir> <max_secs>  sample the tmpfs use into <cell_dir>/pg-tmpfs.log
#                                until killed (verdict) or <max_secs> passed
#   verdict <cell_dir>           after the column: stop the sampler and write
#                                <cell_dir>/pg-tmpfs-guard.json
#
# The guard: "tripped": true when the tmpfs use passed PG_LIMIT_PCT (80), when
# bench_writes could not be emptied, or when the use was not watched (the
# sampler never ran, or no reading succeeded). mage Bench reads the file and
# fails the column's driver-pg-* cells with it
# (mage_bench_pgguard.go). reset writes a tripped record first, so a column that
# never reaches its verdict fails too.
#
# PG_EPHEMERAL=false (bench_db_ephemeral=false: the data is on disk, there is no
# tmpfs) still empties the table and turns the use limit off.
#
# Runs as root on the bench target: the sampler reads the container's mount
# through /proc/<pid>/root with one statfs per sample, so nothing is started
# inside the container while a cell is being measured.
set -u

C=${PG_CONTAINER:-probatorium-pg}
DATA=${PG_DATA:-/var/lib/postgresql/data}
LIMIT=${PG_LIMIT_PCT:-80}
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

# sample <container_pid>: prints "<unix> <used_bytes> <size_bytes>", or
# "<unix> unreadable".
sample() {
	local now blocks free bsize
	now=$(date +%s)
	if [ -n "$1" ] && [ "$1" != 0 ] &&
		read -r blocks free bsize < <(stat -f -c '%b %f %S' "$PROC/$1/root$DATA" 2>/dev/null) &&
		[ -n "${bsize:-}" ] && [ "$blocks" -gt 0 ]; then
		echo "$now $(((blocks - free) * bsize)) $((blocks * bsize))"
	else
		echo "$now unreadable"
	fi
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
	read -r _ used size <<<"$line"
	[ "$used" = unreadable ] && used=0 size=0
	{
		echo "started_unix=$started"
		echo "reset_ok=$ok"
		echo "rows_after_reset=${rows:--1}"
		echo "start_used_bytes=${used:-0}"
		echo "size_bytes=${size:-0}"
		echo "error=$err"
	} >"$state"
	if [ "$ok" = 1 ]; then
		echo "pg-writes reset: bench_writes emptied; tmpfs use at column start $(pct "${used:-0}" "${size:-0}")% (${used:-0} of ${size:-0} bytes)"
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
	# first: the first sample past the limit; under: the last one before it.
	# The use passed the limit somewhere between the two.
	read -r samples unreadable peak size first_over under < <(awk -v limit="$LIMIT" '
		$2 == "unreadable" { u++; next }
		NF == 3 {
			n++
			if ($2 + 0 >= peak + 0) { peak = $2; size = $3 }
			if (first == 0) { if ($2 * 100 > limit * $3) first = $1; else under = $1 }
		}
		END { printf "%d %d %.0f %.0f %d %d\n", n, u, peak, size, first, under }' "$log" 2>/dev/null)
	samples=${samples:-0}
	unreadable=${unreadable:-0}
	peak=${peak:-0}
	size=${size:-0}
	first_over=${first_over:-0}
	under=${under:-0}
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
	[ "$EPHEMERAL" = true ] || EPHEMERAL=false
	printf '{"guard":"pg-tmpfs-guard","tripped":%s,"reason":"%s","limit_pct":%d,"ephemeral":%s,"rows_after_reset":%d,"rows_inserted":%d,"start_used_bytes":%d,"start_used_pct":%s,"peak_used_bytes":%d,"peak_used_pct":%s,"size_bytes":%d,"samples":%d,"unreadable_samples":%d,"first_over_limit_unix":%d,"last_under_limit_unix":%d}\n' \
		"$tripped" "$reason" "$LIMIT" "$EPHEMERAL" "${rows_after:--1}" "$inserted" "${start_used:-0}" "$(pct "${start_used:-0}" "$size")" "$peak" "$(pct "$peak" "$size")" "$size" "$samples" "$unreadable" "$first_over" "$under" >"$record"
	word=ok
	[ "$tripped" = true ] && word=FAILED
	echo "pg-tmpfs-guard $word: start $(pct "${start_used:-0}" "$size")% peak $(pct "$peak" "$size")% limit ${LIMIT}% rows_inserted $inserted samples $samples${reason:+ reason: $reason}"
	;;
*)
	echo "pg_writes.sh: unknown command $cmd" >&2
	exit 2
	;;
esac
