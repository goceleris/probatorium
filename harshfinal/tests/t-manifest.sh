#!/bin/bash
# shellcheck disable=SC2015,SC1091,SC2016,SC2329,SC2034,SC2086,SC2031,SC2030,SC1090,SC2153,SC2012  # tests: `a && ok || fail` chains, sourced helpers, stub text, subshell-local functions
# The manifests: MANIFEST-CLUSTER.sha256 against every shipped file, the copy of F against the laptop's own manifest (byte-identity of 44 files, the eight declared
# substitutions, the 27 declared not shipped), and the failure cases (an edited frozen file, an edited new file, a stray file, a wrong dispatch hash).
# shellcheck source=common.sh
. "$(dirname "${BASH_SOURCE[0]}")/common.sh"
echo "t-manifest: manifests and the byte-identity of F"
python3 "$HF/manifest.py" --selftest >/dev/null 2>&1 && ok "manifest.py --selftest (generate, verify, four failure cases)" || fail "manifest.py --selftest"
out=$(bash "$HF/check-manifest.sh" 2>&1); rc=$?
[ "$rc" = 0 ] && ok "check-manifest.sh passes on this tree" || { fail "check-manifest.sh: $out"; }
case "$out" in *"= 44 byte-identical + 8 declared substitutions + 27 declared not shipped"*) ok "the laptop manifest's 79 lines = 44 identical + 8 substituted + 27 not shipped (the freeze-check records)" ;; *) fail "unexpected counts: $out" ;; esac
msha=$(sha256sum "$HF/MANIFEST-CLUSTER.sha256" | cut -d' ' -f1)
bash "$HF/check-manifest.sh" "$msha" >/dev/null 2>&1 && ok "the dispatch input manifest_sha256 (= the manifest's own sha256) is accepted" || fail "own hash refused"
bash "$HF/check-manifest.sh" "$(printf '0%.0s' $(seq 64))" >/dev/null 2>&1 && fail "a wrong manifest hash was accepted" || ok "a wrong manifest hash is refused"
# the substituted files carry the replacement and nothing else carries it
subst=$(grep -v '^#' "$HF/F-SUBSTITUTED.txt" | cut -f1 | sort)
withpath=$(cd "$F" && grep -rl '/laptop-path-removed' . | sed 's|^\./||' | sort)
[ "$subst" = "$withpath" ] && ok "exactly the eight declared files contain /laptop-path-removed" || fail "files with the replacement differ from F-SUBSTITUTED.txt: $withpath"
[ "$(echo "$subst" | grep -c .)" = 8 ] && ok "eight substitutions declared" || fail "substitution count"
grep -qr '/Users/fuming' "$F" && fail "a laptop home path is left in F" || ok "no laptop home path is left in F"
# failure cases on a copy (the repository may be read-only)
mkdir -p "$T/copy/.github/workflows"
cp -R "$HF" "$T/copy/harshfinal"
cp "$REPO"/.github/workflows/harsh-matrix-final*.yml "$T/copy/.github/workflows/"
c=$T/copy/harshfinal
check "the copy passes" bash "$c/check-manifest.sh"
printf '\n# edited\n' >>"$c/F/harsh-matrix/cell.sh"
out=$(bash "$c/check-manifest.sh" 2>&1) && fail "an edited frozen file passed" || { echo "$out" | grep -q 'F is not byte-identical to the laptop' && ok "an edited frozen file (cell.sh) fails both manifests"; } || fail "edited frozen file: $out"
cp "$HF/F/harsh-matrix/cell.sh" "$c/F/harsh-matrix/cell.sh"
printf '\n# edited\n' >>"$c/run.sh"
bash "$c/check-manifest.sh" >/dev/null 2>&1 && fail "an edited new file passed" || ok "an edited new file (run.sh) fails"
cp "$HF/run.sh" "$c/run.sh"
echo x >"$c/stray.txt"
bash "$c/check-manifest.sh" >/dev/null 2>&1 && fail "a stray file passed" || ok "a file the manifest does not list fails"
cp "$c/stray.txt" "$c/F/stray.txt"; mv "$c/stray.txt" "$T/stray.moved"
out=$(bash "$c/check-manifest.sh" 2>&1) && fail "a stray file under F passed" || { echo "$out" | grep -q 'file under F that the laptop manifest does not list' && ok "a stray file under F is named"; } || fail "stray under F: $out"
mv "$c/F/stray.txt" "$T/stray2.moved"
mv "$c/F/lanes/laneA.txt" "$T/laneA.moved"
bash "$c/check-manifest.sh" >/dev/null 2>&1 && fail "a missing frozen file passed" || ok "a missing frozen file fails"
mv "$T/laneA.moved" "$c/F/lanes/laneA.txt"
check "restored, the copy passes again" bash "$c/check-manifest.sh"
# the F copy is writable-free: no file of F is executable differently from the frozen modes is not checked (git keeps only the x bit); content is
summary
