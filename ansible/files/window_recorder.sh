#!/usr/bin/env bash
# window_recorder.sh: per-column placement and host-state recording for the GOB1583BRE r2 lane (columns gbe-*). Throwaway lane tool, not for merge.
#
#   pre  <cell_dir> <pid> <max_secs>   once per column, BEFORE the runner starts (so before the first warm-up): snapshot of the items below,
#                                      the once-per-run host file (first column of the run only), and the 1 Hz frequency sampler (and perf stat if perf exists)
#   post <cell_dir> <pid>              once per column, AFTER the runner returned (after the last window): stop the sampler, snapshot again
#   freq <cell_dir> <max_secs> [pid]   the 1 Hz sampler itself (started by pre, killed by post; bounded by max_secs): per-CPU frequency, and with a pid the per-thread utime, stime and last CPU
#
# Everything lands in <cell_dir>/window-recorder/ (the run's tarball carries it home with observer.sqlite and cpu.log); the host file lands in the run dir beside the cell dirs.
# Nothing here runs between the first warm-up and the last window except the 1 Hz sampler (frequency per CPU and, since round 2, the per-thread ticks and last CPU of the server, so that the thread series can be sliced by the stream window
# of results.json): no snapshot is taken during a window, the runner and the load generator are not touched. Cost of the thread reads: one read of /proc/PID/task/TID/stat per thread per second (about 20 threads, bash builtins, no fork
# beyond the one sleep and one date of the loop); on a heterogeneous host (cpu_capacity differs: msr1) the sampler is pinned with taskset to the lowest-capacity CPUs, which the server's loops avoid (msr1: little CPUs 2-5).
# ps, ethtool, ip and perf --version run under `timeout 10` (when timeout exists) so that a hang cannot stall a column.
# Items (the coordinator's list, from READ-HOSTSTATE-MSR1 section 5): (1) per-thread utime, stime, last CPU, schedstat and context switches of the server from /proc/PID/task/*;
# (3) /proc/interrupts and /proc/softirqs, ethtool -x of the NIC (and of the bond's slaves) once per run; (4) cpu_capacity, related_cpus, scaling_max_freq and friends per cpufreq policy once
# per run; (5) delivered frequency (cpuinfo_cur_freq next to scaling_cur_freq) at 1 Hz, and perf stat -a -A cycles,instructions at 1 s intervals when perf is installed; (6) thermal zones;
# (7) ps -eLo pid,tid,psr,pcpu,comm; (8) idle-state usage and time. Item (2), connections per loop, is NOT recorded: connections exist only while a cell runs, so a snapshot before the
# runner or after it sees none; see the lane README. A tool that is not installed (ethtool, perf) is recorded as such, never installed. Every read is best effort: a failed read writes
# its error into the file and the script goes on; the exit status is 0 so that a recorder fault can never stop a column.
# Test hooks: WR_PROC and WR_SYS replace /proc and /sys (ansible/tests/test_window_recorder.sh runs the script against a fixture).
set -u
PROC=${WR_PROC:-/proc}
SYS=${WR_SYS:-/sys}
sub=${1:-}
now_ms() { local t ms; if [ -n "${EPOCHREALTIME:-}" ]; then t=${EPOCHREALTIME/[.,]/}; echo "${t%???}"; else ms=$(date +%s%3N); case $ms in *N) ms=$(date +%s)000;; esac; echo "$ms"; fi; }
have() { command -v "$1" > /dev/null 2>&1; }
tmo() { if have timeout; then timeout 10 "$@"; else "$@"; fi; }
# CPUs for the sampler: the lowest-capacity CPUs when cpu_capacity differs between CPUs (msr1), else none (no pinning)
sampler_cpus() {
  local c v mn= mx= list=""
  for c in "$SYS"/devices/system/cpu/cpu[0-9]*; do read -r v 2> /dev/null < "$c/cpu_capacity" || return 0; [ -z "$mn" ] || [ "$v" -lt "$mn" ] && mn=$v; [ -z "$mx" ] || [ "$v" -gt "$mx" ] && mx=$v; done
  [ -n "$mn" ] && [ "$mn" != "$mx" ] || return 0
  for c in "$SYS"/devices/system/cpu/cpu[0-9]*; do read -r v < "$c/cpu_capacity"; [ "$v" = "$mn" ] && list="$list${list:+,}${c##*cpu}"; done
  echo "$list"
}

snap() { # snap <dir> <phase> <pid>
  local d=$1 ph=$2 pid=$3 t c f n z
  { echo "phase=$ph"; echo "epoch_ms=$(now_ms)"; echo "utc=$(date -u +%FT%TZ)"; echo "pid=$pid"; echo "host=$(hostname 2> /dev/null)"; echo "kernel=$(uname -r 2> /dev/null)"; } > "$d/$ph.meta"
  # (1) per-thread ticks and last CPU. /proc/PID/task/TID/stat: "tid (comm) state ppid ...": comm may hold spaces, so cut after the LAST ") ".
  # After the state field: utime is field 14 of the file = word 12 here, stime 13, processor (39) = word 37.
  { echo "# tid comm utime_ticks stime_ticks last_cpu run_ns wait_ns slices vol_ctxt nonvol_ctxt   (USER_HZ ticks; run/wait/slices from schedstat)"
    for t in "$PROC/$pid"/task/*; do
      [ -r "$t/stat" ] || continue
      local s rest comm tid rn wt sl vc nv
      s=$(cat "$t/stat" 2> /dev/null) || continue
      tid=${s%% *}; comm=${s#*(}; comm=${comm%)*}; comm=${comm// /_}; rest=${s##*) }
      set -- $rest
      read -r rn wt sl 2> /dev/null < "$t/schedstat" || { rn=-; wt=-; sl=-; }
      vc=$(sed -n 's/^voluntary_ctxt_switches:[[:space:]]*//p' "$t/status" 2> /dev/null); nv=$(sed -n 's/^nonvoluntary_ctxt_switches:[[:space:]]*//p' "$t/status" 2> /dev/null)
      echo "$tid $comm ${12:--} ${13:--} ${37:--} ${rn:--} ${wt:--} ${sl:--} ${vc:--} ${nv:--}"
    done; } > "$d/$ph.threads" 2>&1
  # the process totals beside them (utime, stime) so that the thread sum can be checked
  { cat "$PROC/$pid/stat" 2> /dev/null | sed 's/^.*) //' | awk '{print "process utime_ticks=" $12 " stime_ticks=" $13 " last_cpu=" $37}'; } > "$d/$ph.process" 2>&1
  # (3) interrupts and softirqs, system wide
  cat "$PROC/interrupts" > "$d/$ph.interrupts" 2>&1
  cat "$PROC/softirqs" > "$d/$ph.softirqs" 2>&1
  # (6) thermal zones
  { for z in "$SYS"/class/thermal/thermal_zone*; do [ -d "$z" ] || continue; echo "${z##*/} $(cat "$z/type" 2> /dev/null) $(cat "$z/temp" 2> /dev/null)"; done; } > "$d/$ph.thermal" 2>&1
  # (7) top threads by CPU and where they run
  { echo "# ps -eLo pid,tid,psr,pcpu,comm --sort=-pcpu | head -40"; tmo ps -eLo pid,tid,psr,pcpu,comm --sort=-pcpu 2>&1 | head -40; } > "$d/$ph.ps" 2>&1
  # (8) idle states per CPU: name, usage, time
  { echo "# cpu state name usage time_us"
    for c in "$SYS"/devices/system/cpu/cpu[0-9]*; do
      for f in "$c"/cpuidle/state*; do [ -d "$f" ] || continue
        echo "${c##*/} ${f##*/} $(cat "$f/name" 2> /dev/null) $(cat "$f/usage" 2> /dev/null) $(cat "$f/time" 2> /dev/null)"; done
    done; } > "$d/$ph.cpuidle" 2>&1
  # (5) one frequency reading per CPU at the snapshot
  { echo "# cpu cpuinfo_cur_freq_khz scaling_cur_freq_khz"
    for c in "$SYS"/devices/system/cpu/cpu[0-9]*; do n=${c##*cpu}
      echo "$n $(cat "$c/cpufreq/cpuinfo_cur_freq" 2> /dev/null || echo -) $(cat "$c/cpufreq/scaling_cur_freq" 2> /dev/null || echo -)"; done; } > "$d/$ph.freq" 2>&1
}

hostfile() { # hostfile <run_dir> : items (3) ethtool -x and (4) cpufreq policy once per run; the first column of a run writes it
  local rd=$1 out="$1/window-recorder-host.txt" tmp p c dev peer s
  [ -e "$out" ] && return 0
  tmp="$out.$$"
  { echo "# window-recorder host file, written $(date -u +%FT%TZ) by the first gbe column of the run"
    echo "== cpu_capacity per CPU (arm64: relative capacity of the core)"
    for c in "$SYS"/devices/system/cpu/cpu[0-9]*; do echo "${c##*/} $(cat "$c/cpu_capacity" 2> /dev/null || echo not-present)"; done
    echo "== cpufreq policies: related_cpus scaling_max_freq scaling_min_freq cpuinfo_max_freq scaling_governor scaling_driver"
    for p in "$SYS"/devices/system/cpu/cpufreq/policy*; do [ -d "$p" ] || continue
      echo "${p##*/} related_cpus=$(cat "$p/related_cpus" 2> /dev/null) scaling_max_freq=$(cat "$p/scaling_max_freq" 2> /dev/null) scaling_min_freq=$(cat "$p/scaling_min_freq" 2> /dev/null) cpuinfo_max_freq=$(cat "$p/cpuinfo_max_freq" 2> /dev/null) governor=$(cat "$p/scaling_governor" 2> /dev/null) driver=$(cat "$p/scaling_driver" 2> /dev/null)"; done
    echo "== NIC: every physical interface and bond master (ip -o link, then ethtool -x / -l of each, bond slaves listed)"
    if have ip; then tmo ip -o link 2>&1 | head -20; else echo "ip: not installed"; fi
    if have ethtool; then
      for dev in $(ls "$SYS/class/net" 2> /dev/null | grep -v '^lo$'); do
        [ -e "$SYS/class/net/$dev/device" ] || [ -d "$SYS/class/net/$dev/bonding" ] || continue  # physical NICs and bond masters only
        echo "-- ethtool -x $dev"; tmo ethtool -x "$dev" 2>&1 | head -30
        echo "-- ethtool -l $dev"; tmo ethtool -l "$dev" 2>&1 | head -12
        s="$SYS/class/net/$dev/bonding/slaves"; [ -r "$s" ] && echo "-- $dev slaves: $(cat "$s")"
      done
    else echo "ethtool: not installed (not recorded)"; fi
    echo "== perf: $(have perf && echo "installed ($(tmo perf --version 2>&1 | head -1)), perf_event_paranoid=$(cat "$PROC/sys/kernel/perf_event_paranoid" 2> /dev/null)" || echo "not installed")"
  } > "$tmp" 2>&1
  mv -f "$tmp" "$out" 2> /dev/null || rm -f "$tmp"
}

case "$sub" in
  pre)
    cd=${2:?cell_dir}; pid=${3:?pid}; max=${4:-3600}
    d="$cd/window-recorder"; mkdir -p "$d" || exit 0
    hostfile "$(dirname "$cd")"
    snap "$d" pre "$pid"
    # the 1 Hz sampler, in the background, bounded by max seconds; perf stat only when perf exists (never installed here)
    scpu=$(sampler_cpus)
    if [ -n "$scpu" ] && have taskset; then
      echo "sampler pinned to CPUs $scpu (the lowest cpu_capacity)" > "$d/freq.err"
      nohup taskset -c "$scpu" "$0" freq "$cd" "$max" "$pid" >> "$d/freq.err" 2>&1 < /dev/null &
    else
      echo "sampler not pinned" > "$d/freq.err"
      nohup "$0" freq "$cd" "$max" "$pid" >> "$d/freq.err" 2>&1 < /dev/null &
    fi
    echo $! > "$d/freq.pid"
    if have perf; then
      nohup perf stat -a -A -I 1000 -x, -e cycles,instructions -o "$d/perf-stat.csv" -- sleep "$max" > "$d/perf.err" 2>&1 < /dev/null &
      echo $! > "$d/perf.pid"
    else echo "perf: not installed (not recorded)" > "$d/perf.err"; fi
    exit 0 ;;
  post)
    cd=${2:?cell_dir}; pid=${3:?pid}
    d="$cd/window-recorder"; mkdir -p "$d" || exit 0
    for f in freq perf; do
      if [ -r "$d/$f.pid" ]; then p=$(cat "$d/$f.pid"); kill -INT "$p" 2> /dev/null; sleep 0.2; kill -TERM "$p" 2> /dev/null; fi
    done
    snap "$d" post "$pid"
    exit 0 ;;
  freq)
    cd=${2:?cell_dir}; max=${3:-3600}; spid=${4:-}
    d="$cd/window-recorder"; mkdir -p "$d" || exit 0
    out="$d/freq-1hz.log"; tout="$d/threads-1hz.log"
    [ -n "$spid" ] && echo "# epoch_ms then tid:utime_ticks:stime_ticks:last_cpu for every thread of pid $spid, one line per second" > "$tout"
    echo "# epoch_ms then cpu:cpuinfo_cur_freq_khz:scaling_cur_freq_khz for every CPU, one line per second ('-' = not readable)" > "$out"
    end=$((SECONDS + max))
    while [ "$SECONDS" -lt "$end" ]; do
      line=$(now_ms)
      for c in "$SYS"/devices/system/cpu/cpu[0-9]*; do
        n=${c##*cpu}; ci=-; sc=-
        read -r ci 2> /dev/null < "$c/cpufreq/cpuinfo_cur_freq" || ci=-
        read -r sc 2> /dev/null < "$c/cpufreq/scaling_cur_freq" || sc=-
        line="$line $n:$ci:$sc"
      done
      echo "$line" >> "$out"
      if [ -n "$spid" ]; then
        tl=$(now_ms)
        for t in "$PROC/$spid"/task/*; do
          read -r st 2> /dev/null < "$t/stat" || continue
          rest=${st##*) }; set -- $rest
          tl="$tl ${t##*/}:${12:--}:${13:--}:${37:--}"
        done
        echo "$tl" >> "$tout"
      fi
      sleep 1
    done
    exit 0 ;;
  *) echo "usage: window_recorder.sh pre <cell_dir> <pid> <max_secs> | post <cell_dir> <pid> | freq <cell_dir> <max_secs> [pid]" >&2; exit 2 ;;
esac
