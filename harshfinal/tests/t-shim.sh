#!/bin/bash
# shellcheck disable=SC2015,SC1091,SC2016,SC2329,SC2034,SC2086,SC2031,SC2030,SC1090,SC2153,SC2012  # tests: `a && ok || fail` chains, sourced helpers, stub text, subshell-local functions
# The uptime shim against the two frozen parsers (prefinal_run.py:56 and prefinal_watch.py:35), and the shasum shim.
# shellcheck source=common.sh
. "$(dirname "${BASH_SOURCE[0]}")/common.sh"
echo "t-shim: the uptime shim and the two frozen expressions"
printf '1.50 2.00 2.50 3/700 12345\n' >"$T/loadavg"
printf '93784.55 100000.00\n' >"$T/uptime"
line=$(HM_LOADAVG_FILE=$T/loadavg HM_UPTIME_FILE=$T/uptime "$HF/bin/uptime")
echo "  shim prints: $line"
case "$line" in *"up 1 day, "*"load averages: 1.50 2.00 2.50") ok "macOS spelling: day count, user count, 'load averages:' with spaces" ;; *) fail "shim spelling: $line" ;; esac
# the two exact frozen expressions, run with the shim first on PATH
run_py() { PATH="$HF/bin:$PATH" HM_LOADAVG_FILE=$T/loadavg HM_UPTIME_FILE=$T/uptime python3 -c "$1"; }
a=$(run_py 'import os; print(os.popen("uptime").read().strip().split("load averages:")[-1].strip())')
[ "$a" = "1.50 2.00 2.50" ] && ok "prefinal_run.py:56 expression gives '1.50 2.00 2.50'" || fail "prefinal_run.py:56 expression gave '$a'"
b=$(run_py 'import os; print(float(os.popen("uptime").read().split("load averages:")[-1].split()[0].replace(",", ".")))')
[ "$b" = "1.5" ] && ok "prefinal_watch.py:35 expression gives 1.5" || fail "prefinal_watch.py:35 expression gave '$b'"
# the frozen files really contain those expressions (so this test follows the frozen code)
grep -qF 'os.popen("uptime").read().strip().split("load averages:")[-1].strip()' "$FH/prefinal_run.py" && ok "prefinal_run.py still has the expression" || fail "prefinal_run.py expression moved"
grep -qF 'float(os.popen("uptime").read().split("load averages:")[-1].split()[0].replace(",", "."))' "$FH/prefinal_watch.py" && ok "prefinal_watch.py still has the expression" || fail "prefinal_watch.py expression moved"
# a load.log line written the way prefinal_run.py writes it parses with the assembler's regex
echo "CELL pg-x START 12:00:00 | $a" >"$T/load.log"
python3 -c "
import re,sys
m = re.match(r'CELL (\S+) (START|END) .*\| ([\d.]+) ', open('$T/load.log').read())
sys.exit(0 if m and float(m.group(3)) == 1.5 else 1)" && ok "load.log line parses with prefinal_results.py's regex" || fail "load.log line does not parse"
# without the shim (this host's own uptime) the frozen parsers do not work: the reason the shim exists
if uptime 2>/dev/null | grep -q 'load averages:'; then ok "(this host already prints the macOS spelling)"; else
  w=$(python3 -c 'import os; print(os.popen("uptime").read().strip().split("load averages:")[-1].strip())')
  case "$w" in *"load average:"*) ok "without the shim the first parser keeps the whole line ('$w')" ;; *) fail "unexpected: $w" ;; esac
  python3 -c 'import os; float(os.popen("uptime").read().split("load averages:")[-1].split()[0].replace(",", "."))' 2>/dev/null && fail "the second parser should fail on Linux's own spelling" || ok "without the shim prefinal_watch.py's parser raises"
fi
# the real /proc/loadavg
r=$(PATH="$HF/bin:$PATH" python3 -c 'import os; print(float(os.popen("uptime").read().split("load averages:")[-1].split()[0]))')
[ -n "$r" ] && ok "the shim reads this host's /proc/loadavg ($r)" || fail "shim on /proc/loadavg"
# shasum shim: maps -a 256 to sha256sum when no real shasum exists; passes through otherwise
echo hello >"$T/h.txt"
s=$(PATH="$HF/bin:$PATH" shasum -a 256 "$T/h.txt" | cut -d' ' -f1)
[ "$s" = "5891b5b522d5df086d0ff0b110fbd9d21bb4fc7163af34d08286a2e846f6be03" ] && ok "shasum -a 256 gives the sha256" || fail "shasum shim gave $s"
mkdir "$T/nosha"; ln -s "$(command -v sha256sum)" "$T/nosha/sha256sum"
s2=$(PATH="$HF/bin:$T/nosha" /bin/bash -c 'shasum -a 256 '"$T/h.txt"' | /usr/bin/cut -d" " -f1')
[ "$s2" = "$s" ] && ok "the shim also works when no real shasum is on PATH" || fail "shim without a real shasum gave $s2"
summary
