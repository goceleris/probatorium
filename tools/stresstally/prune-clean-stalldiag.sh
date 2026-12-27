#!/usr/bin/env bash
# prune-clean-stalldiag.sh LOGDIR: before the closing run uploads its logs, delete the runtime traces
# (stalldiag/<dir>/trace-*.out) of every process whose shard log shows a clean run, and nothing else.
#
# Why: the recorder (celeris#1859, CELERIS_STALLDIAG=1) writes a trace of about 50 to 100 MiB whenever its
# watcher triggers, which the sequence oracle does in most healthy processes; a dispatch of 105 shards would
# upload gigabytes that rec633-read.py never opens. That reader judges an oracle with no failed dial or
# handshake (dialFail + hsFail = 0), no failure record and no failed subtest from the log alone, and needs a
# trace only for a process with a failure (a missing one is RED) or under --traces, which the closing reads do
# not use. So a process is PRUNED only when its log shows:
#   - exactly two "rec633: done" lines, one for each oracle (TestBackpressureInboundSequenceIntegrity and
#     TestBackpressurePauseDoesNotCancelInflightSend), each with failures=0 and testFailed=false, and
#   - none of: "rec633: fail", "rec633: fault", "WARNING: DATA RACE", "panic:", "--- FAIL",
#     "engine shutdown did not complete".
# Any other process (failed, stopped, not armed, one oracle missing, unclear) keeps everything. Snapshot text
# files, the logs and every directory stay. The step never fails the job: a problem here leaves the upload whole.
#
# Output (the job log; each read names it): one line per log, then
#   prune-clean-stalldiag: processes pruned=P kept=K; trace bytes removed=B remaining=R
set -u
LOGDIR=${1:-${STRESS_LOG_DIR:-}}
if [ -z "$LOGDIR" ] || [ ! -d "$LOGDIR" ]; then
	echo "prune-clean-stalldiag: no log directory ($LOGDIR): nothing pruned"
	exit 0
fi
SD="$LOGDIR/stalldiag"
pruned=0 kept=0 removed=0

size() { wc -c <"$1" 2>/dev/null | tr -d ' '; }

for log in "$LOGDIR"/*.log; do
	[ -f "$log" ] || continue
	name=${log##*/}
	reason=""
	done_lines=$(grep -a 'rec633: done oracle=' "$log" || true)
	n=0
	[ -n "$done_lines" ] && n=$(printf '%s\n' "$done_lines" | grep -c .)
	if [ "$n" != 2 ]; then
		reason="$n rec633 done lines, want 2"
	elif [ "$(printf '%s\n' "$done_lines" | grep -c 'oracle=TestBackpressureInboundSequenceIntegrity')" != 1 ] ||
		[ "$(printf '%s\n' "$done_lines" | grep -c 'oracle=TestBackpressurePauseDoesNotCancelInflightSend')" != 1 ]; then
		reason="the two done lines are not one per oracle"
	elif [ "$(printf '%s\n' "$done_lines" | grep -c ' failures=0 ')" != 2 ] ||
		[ "$(printf '%s\n' "$done_lines" | grep -c ' testFailed=false ')" != 2 ]; then
		reason="an oracle shows failures or a failed subtest"
	elif grep -a -q -e 'rec633: fail' -e 'rec633: fault' -e 'WARNING: DATA RACE' -e 'panic:' -e '--- FAIL' -e 'engine shutdown did not complete' "$log"; then
		reason="the log holds a failure, fault, race or panic line"
	fi
	if [ -n "$reason" ]; then
		kept=$((kept + 1))
		echo "prune-clean-stalldiag: $name: KEPT ($reason)"
		continue
	fi
	files=0 bytes=0
	# the directories the two done lines name (dir=<path>): the last path component only
	for d in $(printf '%s\n' "$done_lines" | sed -n 's/.* dir=\([^ ]*\).*/\1/p'); do
		d=${d%/}
		d=${d##*/}
		case "$d" in
		"" | . | ..) continue ;;
		esac
		[ -d "$SD/$d" ] || continue
		for t in "$SD/$d"/trace-*.out; do
			[ -f "$t" ] || continue
			b=$(size "$t")
			if rm -f -- "$t"; then
				files=$((files + 1))
				bytes=$((bytes + ${b:-0}))
			fi
		done
	done
	pruned=$((pruned + 1))
	removed=$((removed + bytes))
	echo "prune-clean-stalldiag: $name: PRUNED $files trace files, $bytes bytes"
done

remaining=0
if [ -d "$SD" ]; then
	for t in "$SD"/*/trace-*.out; do
		[ -f "$t" ] || continue
		b=$(size "$t")
		remaining=$((remaining + ${b:-0}))
	done
fi
echo "prune-clean-stalldiag: processes pruned=$pruned kept=$kept; trace bytes removed=$removed remaining=$remaining"
exit 0
