#!/bin/bash
# shellcheck disable=SC2015,SC1091,SC2016,SC2329,SC2034,SC2086,SC2031,SC2030,SC1090,SC2153,SC2012  # tests: `a && ok || fail` chains, sourced helpers, stub text, subshell-local functions
# Syntax and lint of every new script: bash -n and shellcheck (when installed) on every .sh, python3 syntax and the selftests of every new .py.
# shellcheck source=common.sh
. "$(dirname "${BASH_SOURCE[0]}")/common.sh"
echo "t-scripts: bash -n, shellcheck, python syntax and selftests"
shs=("$HF"/*.sh "$HF"/bin/uptime "$HF"/bin/shasum "$HF"/tests/*.sh "$HF"/supp/*.sh "$HF"/supp/e2e/run.sh)
for f in "${shs[@]}"; do bash -n "$f" 2>/dev/null || fail "bash -n $f"; done
ok "bash -n on ${#shs[@]} new shell scripts"
if command -v shellcheck >/dev/null 2>&1; then
  if shellcheck -x -P SCRIPTDIR "${shs[@]}" >"$T/shellcheck.out" 2>&1; then ok "shellcheck on ${#shs[@]} new shell scripts: clean"; else fail "shellcheck"; head -30 "$T/shellcheck.out"; fi
else
  echo "  SKIP shellcheck is not installed here (CI and the author's run use it)"
fi
for f in "$HF"/*.py "$HF"/smoke/select.py "$HF"/supp/check.py "$HF"/topup/*.py; do python3 -c "import ast,sys; ast.parse(open(sys.argv[1]).read())" "$f" 2>/dev/null || fail "python syntax $f"; done
ok "python3 syntax of the new .py files"
python3 "$HF/manifest.py" --selftest >/dev/null 2>&1 && ok "manifest.py selftest" || fail "manifest.py selftest"
python3 "$HF/merge-rerun.py" --selftest >/dev/null 2>&1 && ok "merge-rerun.py selftest" || fail "merge-rerun.py selftest"
python3 "$HF/smoke/select.py" --check >/dev/null 2>&1 && ok "select.py --check" || fail "select.py --check"
python3 "$HF/topup/expand.py" --selftest >/dev/null 2>&1 && ok "topup/expand.py selftest" || fail "topup/expand.py selftest"
python3 "$HF/supp/check.py" all >/dev/null 2>&1 && ok "supp/check.py all (the declared hunks, the twelve cells)" || fail "supp/check.py all"
python3 "$FH/prefinal_results.py" --selftest >/dev/null 2>&1 && ok "prefinal_results.py --selftest (frozen file, run unmodified)" || fail "prefinal_results.py --selftest"
for f in "$FH"/*.py "$F"/tools/*.py; do python3 -c "import ast,sys; ast.parse(open(sys.argv[1]).read())" "$f" 2>/dev/null || fail "python syntax of frozen $f"; done
ok "python3 syntax of the frozen .py files (parsed, not executed; nothing is written under F)"
for f in "$FH"/*.sh; do bash -n "$f" 2>/dev/null || fail "bash -n frozen $f"; done
ok "bash -n on the frozen shell scripts"
[ -z "$(find "$F" -name __pycache__ 2>/dev/null)" ] && ok "no __pycache__ under F" || fail "__pycache__ under F"
summary
