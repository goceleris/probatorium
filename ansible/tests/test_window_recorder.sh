#!/usr/bin/env bash
# Runs ansible/files/window_recorder.sh against a fixture /proc and /sys (WR_PROC, WR_SYS) with stub ps, ethtool and ip, and checks: the per-thread table (a comm with a space
# and a closing parenthesis), the second snapshot, the once-per-run host file (written by the first pre only), the 1 Hz sampler (started by pre, stopped by post), the files a
# column leaves, that perf absent is recorded and not installed, and that a missing server pid or a missing /sys still exits 0 (a recorder fault never stops a column).
#   bash ansible/tests/test_window_recorder.sh
set -u
here=$(cd "$(dirname "$0")/.." && pwd); S=$here/files/window_recorder.sh
work=$(mktemp -d); trap 'rm -rf "$work"' EXIT
fail=0; ok() { echo "OK   $*"; }; bad() { echo "FAIL $*"; fail=1; }
P=$work/proc Y=$work/sys; run=$work/run; cell=$run/00-gbe-test; mkdir -p "$cell" "$work/bin"
mkdir -p "$P/4242/task/4242" "$P/4242/task/4243" "$P/4242/task/4244"
# fields after the state: ppid..; utime is field 14, stime 15, processor 39
mk() { printf '%s (%s) S 1 1 1 0 -1 4194560 10 0 0 0 %s %s 0 0 20 0 3 0 100 1000 100 18446744073709551615 0 0 0 0 0 0 0 0 0 0 0 0 17 %s 0 0 0 0 0\n' "$1" "$2" "$3" "$4" "$5" > "$P/4242/task/$1/stat"; }
mk 4242 "celeris main" 120 30 3
mk 4243 "loop (a)" 4000 900 8
mk 4244 "w2" 5 6 1
for t in 4242 4243 4244; do echo "1000 20 7" > "$P/4242/task/$t/schedstat"; printf 'voluntary_ctxt_switches:\t11\nnonvoluntary_ctxt_switches:\t2\n' > "$P/4242/task/$t/status"; done
cp "$P/4242/task/4242/stat" "$P/4242/stat"
printf '           CPU0       CPU1\n 25:    100    200   enp1s0-8\n' > "$P/interrupts"; printf '                CPU0       CPU1\n    NET_RX:     5     6\n' > "$P/softirqs"
mkdir -p "$P/sys/kernel"; echo 4 > "$P/sys/kernel/perf_event_paranoid"
for c in 0 1; do d=$Y/devices/system/cpu/cpu$c; mkdir -p "$d/cpufreq" "$d/cpuidle/state0"; echo $((1024 - c * 500)) > "$d/cpu_capacity"; echo $((2000000 + c)) > "$d/cpufreq/cpuinfo_cur_freq"; echo 2100000 > "$d/cpufreq/scaling_cur_freq"; echo LPI-0 > "$d/cpuidle/state0/name"; echo 9 > "$d/cpuidle/state0/usage"; echo 99 > "$d/cpuidle/state0/time"; done
mkdir -p "$Y/devices/system/cpu/cpufreq/policy0"; echo "0 1" > "$Y/devices/system/cpu/cpufreq/policy0/related_cpus"; echo 2400000 > "$Y/devices/system/cpu/cpufreq/policy0/scaling_max_freq"
mkdir -p "$Y/class/thermal/thermal_zone0" "$Y/class/net/enp1s0/device" "$Y/class/net/docker0"; echo cpu-thermal > "$Y/class/thermal/thermal_zone0/type"; echo 51000 > "$Y/class/thermal/thermal_zone0/temp"
printf '#!/bin/bash\necho "  PID  TID PSR %%CPU COMMAND"; echo " 4242 4243   8 99.0 loop"\n' > "$work/bin/ps"; printf '#!/bin/bash\necho "ethtool $*"\n' > "$work/bin/ethtool"; printf '#!/bin/bash\necho "ip $*"\n' > "$work/bin/ip"; chmod +x "$work/bin/"*
export WR_PROC=$P WR_SYS=$Y PATH="$work/bin:$PATH"
t0=$(date +%s); bash "$S" pre "$cell" 4242 30; rc=$?; t1=$(date +%s)
[ $rc = 0 ] && [ $((t1 - t0)) -le 3 ] && ok "pre returned rc 0 in $((t1 - t0)) s with the sampler left running" || bad "pre rc=$rc time $((t1 - t0))"
d=$cell/window-recorder
grep -q '^4243 loop_(a) 4000 900 8 1000 20 7 11 2$' "$d/pre.threads" && grep -q '^4242 celeris_main 120 30 3 ' "$d/pre.threads" && ok "per-thread table: utime, stime, last CPU, schedstat, context switches; comm with a space and a parenthesis parsed" || { bad "pre.threads"; cat "$d/pre.threads"; }
grep -q 'utime_ticks=120 stime_ticks=30 last_cpu=3' "$d/pre.process" && ok "process totals" || bad "pre.process: $(cat "$d/pre.process")"
[ -s "$d/pre.interrupts" ] && [ -s "$d/pre.softirqs" ] && grep -q 'cpu-thermal 51000' "$d/pre.thermal" && grep -q 'cpu0 state0 LPI-0 9 99' "$d/pre.cpuidle" && grep -q '^1 2000001 2100000' "$d/pre.freq" && grep -q 'loop' "$d/pre.ps" && ok "interrupts, softirqs, thermal, idle states, one frequency reading, ps" || bad "snapshot files"
[ -s "$run/window-recorder-host.txt" ] && grep -q 'cpu1 524' "$run/window-recorder-host.txt" && grep -q 'policy0 related_cpus=0 1 scaling_max_freq=2400000' "$run/window-recorder-host.txt" && grep -q 'ethtool -x enp1s0' "$run/window-recorder-host.txt" && ! grep -q docker0 "$run/window-recorder-host.txt" && grep -q '^== perf: ' "$run/window-recorder-host.txt" && ok "host file once per run: cpu_capacity, cpufreq policy, ethtool -x of the physical NIC only, perf state recorded" || { bad "host file"; cat "$run/window-recorder-host.txt"; }
echo marker > "$run/window-recorder-host.txt"; cell2=$run/01-gbe-test2; mkdir -p "$cell2"; bash "$S" pre "$cell2" 4242 30; [ "$(cat "$run/window-recorder-host.txt")" = marker ] && ok "a second column does not rewrite the host file" || bad "host file rewritten"
sleep 3
n=$(grep -vc '^#' "$d/freq-1hz.log"); [ "$n" -ge 2 ] && grep -v '^#' "$d/freq-1hz.log" | head -1 | grep -q ' 0:2000000:2100000 1:2000001:2100000$' && ok "1 Hz sampler wrote $n lines" || bad "freq log ($n lines)"
grep -v '^#' "$d/threads-1hz.log" | head -1 | grep -q ' 4242:120:30:3 4243:4000:900:8 4244:5:6:1$' && ok "1 Hz sampler also wrote the per-thread utime, stime, last CPU of the server ($(grep -vc '^#' "$d/threads-1hz.log") lines)" || { bad "threads-1hz.log"; head -3 "$d/threads-1hz.log"; }
grep -q -E 'sampler pinned to CPUs 1 |sampler not pinned' "$d/freq.err" && ok "sampler pinning decision recorded: $(head -1 "$d/freq.err")" || bad "freq.err: $(cat "$d/freq.err")"
fp=$(cat "$d/freq.pid"); kill -0 "$fp" 2> /dev/null && ok "sampler alive before post" || bad "sampler not alive before post"
bash "$S" post "$cell" 4242; rc=$?; sleep 1
[ $rc = 0 ] && ! kill -0 "$fp" 2> /dev/null && [ -s "$d/post.threads" ] && grep -q phase=post "$d/post.meta" && ok "post stopped the sampler and wrote the second snapshot" || bad "post rc=$rc"
bash "$S" post "$cell2" 4242 > /dev/null
rm -rf "$P/4242"; bash "$S" pre "$run/02-gbe-dead" 99999 5; rc=$?; bash "$S" post "$run/02-gbe-dead" 99999; rc2=$?; [ $rc = 0 ] && [ $rc2 = 0 ] && ok "a vanished server pid still exits 0" || bad "dead pid rc $rc $rc2"
WR_SYS=$work/nonexistent bash "$S" pre "$run/03-gbe-nosys" 4242 5; [ $? = 0 ] && ok "a missing /sys still exits 0" || bad "missing sys"
bash "$S" post "$run/03-gbe-nosys" 4242 > /dev/null
bash "$S" nonsense 2> /dev/null; [ $? = 2 ] && ok "unknown subcommand exits 2" || bad "usage"
echo "WINDOW-RECORDER SELFTEST rc=$fail"; exit $fail
