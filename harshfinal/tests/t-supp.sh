#!/bin/bash
# shellcheck disable=SC2015,SC1091,SC2016,SC2329,SC2034,SC2086,SC2031,SC2030,SC1090,SC2153,SC2012,SC2013  # tests: `a && ok || fail` chains, sourced helpers, stub text
# The supplementary run (harshfinal/supp): the amended k_test.go differs from the frozen one only in the declared hunks; the twelve cells; the rule and its unit
# test, which must fail when the rule is replaced by the frozen condition; the assembled source directory; build.sh mode supplementary (a stub docker, a clone of
# this repository standing in for celeris, no network); run.sh supplementary end to end in dry mode; the frozen assembler on a log with the new summary field.
# shellcheck source=common.sh
. "$(dirname "${BASH_SOURCE[0]}")/common.sh"
echo "t-supp: the supplementary run"
S=$HF/supp

# ---------- the declared hunks, and the twelve cells
python3 "$S/check.py" diff >"$T/diff.out" 2>&1 && { ok "the amended k_test.go differs from the frozen one only in the declared hunks ($(grep -c '^@@' "$S/EXPECTED-DIFF.txt") hunks):"; grep '^@@' "$T/diff.out" | sed 's/^/         /'; } || { fail "check.py diff"; tail -20 "$T/diff.out"; }
python3 "$S/check.py" lists >"$T/lists.out" 2>&1 && ok "the twelve cells are frozen lines byte for byte and none that qualifies is missing" || { fail "check.py lists"; cat "$T/lists.out"; }
mkdir -p "$T/copy"; cp -R "$HF" "$T/copy/harshfinal"
c=$T/copy/harshfinal
printf '\n// an undeclared change\n' >>"$c/supp/hmx/k_test.go"
python3 "$c/supp/check.py" diff >/dev/null 2>&1 && fail "an undeclared change in the amended copy passed" || ok "an undeclared change in the amended k_test.go fails the diff check"
cp "$S/hmx/k_test.go" "$c/supp/hmx/k_test.go"
sed -i.bak 's/incrNextVerdict(r2.err/incrNextVerdictX(r2.err/' "$c/supp/hmx/k_test.go"; rm -f "$c/supp/hmx/k_test.go.bak" 2>/dev/null
python3 "$c/supp/check.py" diff >/dev/null 2>&1 && fail "a changed declared hunk passed" || ok "a changed declared hunk fails the diff check"
cp "$S/hmx/k_test.go" "$c/supp/hmx/k_test.go"
python3 "$c/supp/check.py" diff >/dev/null 2>&1 && ok "restored, the diff check passes again" || fail "diff check after restore"
head -3 "$S/lists/laneKAR.txt" >"$c/supp/lists/laneKAR.txt"
python3 "$c/supp/check.py" lists >/dev/null 2>&1 && fail "a list that lacks a cell passed" || ok "a list that lacks one of the twelve cells fails"
cp "$S/lists/laneKAR.txt" "$c/supp/lists/laneKAR.txt"
sed 's/HM_ITERS=40/HM_ITERS=41/' "$S/lists/laneKA.txt" >"$c/supp/lists/laneKA.txt"
python3 "$c/supp/check.py" lists >/dev/null 2>&1 && fail "an edited cell line passed" || ok "an edited cell line (not a frozen line) fails"

# ---------- the rule and its unit test (stdlib only, no celeris)
if command -v go >/dev/null 2>&1; then
  (cd "$HF" && go test -count=1 ./supp/rule/ >"$T/gotest.out" 2>&1) && ok "go test ./supp/rule/ passes (the rule and the table)" || { fail "go test ./supp/rule/"; tail -10 "$T/gotest.out"; }
  # the rule replaced by the frozen condition must fail the unit test (a mutation, on a copy)
  m=$T/mut; mkdir -p "$m/supp/rule"; cp "$HF/go.mod" "$m/go.mod"; cp "$S"/rule/*.go "$m/supp/rule/"
  sed -i.bak 's/returned == incrNextWant \&\& key == incrNextWant \&\& seenOnSecondConn/returned == "101" \&\& key == "101"/' "$m/supp/rule/incrnext.go"; rm -f "$m/supp/rule/incrnext.go.bak"
  grep -q 'returned == "101" && key == "101"' "$m/supp/rule/incrnext.go" && ok "the mutant carries the frozen condition (returned 101 and the key holds 101)" || fail "the mutation did not apply"
  (cd "$m" && go test -count=1 ./supp/rule/ >"$T/mut.out" 2>&1) && fail "the unit test PASSED with the frozen condition in place of the rule" || { grep -q -- '--- FAIL: TestIncrNextVerdict' "$T/mut.out" && ok "with the frozen condition in place of the rule the unit test FAILS (it can fail)"; } || fail "mutant failed for another reason: $(tail -3 "$T/mut.out")"
  # a rule that ignores what the proxy saw must fail too
  cp "$S/rule/incrnext.go" "$m/supp/rule/incrnext.go"
  sed -i.bak 's/ \&\& seenOnSecondConn {/ {/' "$m/supp/rule/incrnext.go"; rm -f "$m/supp/rule/incrnext.go.bak"
  (cd "$m" && go test -count=1 ./supp/rule/ >"$T/mut2.out" 2>&1) && fail "a rule that ignores the proxy's trace passed the unit test" || ok "a rule that ignores whether the server saw the request FAILS the unit test"
  cp "$S/rule/incrnext.go" "$m/supp/rule/incrnext.go"
  (cd "$m" && go test -count=1 ./supp/rule/ >/dev/null 2>&1) && ok "restored, the unit test passes again" || fail "restored copy fails"
  [ -z "$(cd "$HF" && gofmt -l supp/rule)" ] && ok "gofmt: supp/rule is clean" || fail "gofmt: supp/rule is not formatted"
else
  echo "  SKIP go is not installed here: run \`cd harshfinal && go test ./supp/rule/\`"
fi

# ---------- assemble.sh
a=$T/asm
bash "$S/assemble.sh" "$a" >/dev/null 2>&1 && ok "assemble.sh builds the source directory" || fail "assemble.sh"
bad=""
for f in "$F"/harsh-matrix/hmx/*.go; do b=$(basename "$f"); [ "$b" = k_test.go ] && continue; cmp -s "$f" "$a/$b" || bad="$bad $b"; done
[ -z "$bad" ] && ok "every frozen file but k_test.go is copied byte for byte" || fail "differs from frozen:$bad"
cmp -s "$S/hmx/k_test.go" "$a/k_test.go" && ! cmp -s "$F/harsh-matrix/hmx/k_test.go" "$a/k_test.go" && ok "k_test.go is the amended copy" || fail "k_test.go"
cmp -s "$S/rule/incrnext.go" "$a/k_incrnext_test.go" && ok "k_incrnext_test.go is the rule file the unit test runs, byte for byte (one source, compiled in two places)" || fail "rule file"
[ "$(ls "$a" | wc -l | tr -d ' ')" = "$(($(ls "$F"/harsh-matrix/hmx/*.go | wc -l) + 1))" ] && ok "the directory holds the frozen files plus the one rule file, nothing else" || fail "file count"
bash "$S/assemble.sh" "$a" >/dev/null 2>&1 && fail "assemble.sh wrote into a non-empty directory" || ok "assemble.sh refuses a non-empty directory"
[ "$(grep -E '^import|^\s+"' "$S/rule/incrnext.go" | tr -d ' \t')" = 'import"fmt"' ] && grep -q '^package hmx$' "$S/rule/incrnext.go" && ok "the rule file is package hmx and imports only fmt" || fail "the rule file imports something else"

# ---------- build.sh mode supplementary, with a stub docker and a clone of this repository standing in for celeris
b=$T/build; mkdir -p "$b/bin" "$b/hm" "$b/out"
if git -C "$REPO" rev-parse HEAD >/dev/null 2>&1 && git clone -q --no-hardlinks "$REPO" "$b/cel" >/dev/null 2>&1; then
  cat >"$b/bin/docker" <<'DK'
#!/bin/bash
echo "docker $*" >>"$STUB_LOG"
case "$1" in
  image) echo "golang@sha256:0000000000000000000000000000000000000000000000000000000000000001"; exit 0 ;;
  run) case "$*" in *'go version'*) for a in "$@"; do case "$a" in *.test) echo "$a: go1.27.5" ;; esac; done; exit 0 ;; esac
       out=""; hmx=""
       for a in "$@"; do case "$a" in *:/out) out=${a%:/out} ;; *:/hmx:ro) hmx=${a%:/hmx:ro} ;; esac; done
       echo "HMX $hmx" >>"$STUB_LOG"
       [ -n "$out" ] && { echo "bin" >"$out/hm.test"; echo "race" >"$out/hm-race.test"; }
       echo BUILT; exit 0 ;;
esac
exit 0
DK
  chmod +x "$b/bin/docker"
  bsha=$(git -C "$b/cel" rev-parse HEAD)
  ( export STUB_LOG=$b/stub.log PATH="$b/bin:$PATH" HM_S=$b/hm HM_OUT=$b/out HM_SHA=$bsha HM_MODE=supplementary HM_CELERIS_URL=$b/cel HM_ARCH=amd64; bash "$HF/build.sh" build >"$b/build.out" 2>&1 ); r=$?
  [ "$r" = 0 ] && ok "build.sh build in mode supplementary runs to the end (stub docker)" || { fail "build.sh supplementary: exit $r"; tail -8 "$b/build.out"; }
  [ -s "$b/hm/bin-amended/hm.test" ] && [ -s "$b/hm/bin-amended-d/hm.test" ] && ok "it built the binary sets bin-amended and bin-amended-d" || fail "no bin-amended"
  [ ! -e "$b/hm/bin-final" ] && [ ! -e "$b/hm/bin-final-d" ] && [ ! -e "$b/hm/bin-final-ctl-ca" ] && ok "it built nothing named bin-final*: the FINAL's binary sets are neither reused nor overwritten" || fail "bin-final exists"
  grep -q "^HMX $b/hm/hmx-amended\$" "$b/stub.log" && ! grep -q "^HMX $F" "$b/stub.log" && ok "the frozen build.sh was given the assembled directory (HMX_DIR), not the frozen one" || fail "HMX_DIR: $(grep '^HMX' "$b/stub.log" | sort -u)"
  [ "$(grep -c '^[0-9a-f]\{64\}  bin-amended' "$b/out/BINARIES.sha256")" = 4 ] && grep -q '^# source [0-9a-f]\{64\}  k_incrnext_test.go' "$b/out/BINARIES.sha256" && grep -q '^# source [0-9a-f]\{64\}  k_test.go' "$b/out/BINARIES.sha256" && ok "BINARIES.sha256 records the four bin-amended hashes and the two sources that differ" || fail "BINARIES.sha256: $(cat "$b/out/BINARIES.sha256")"
  [ ! -e "$b/hm/w-t1old" ] && ! grep -q 'build_controls' "$b/build.out" && ok "no control build and no control commit in the supplementary run" || fail "controls were built"
  ( export STUB_LOG=$b/stub.log PATH="$b/bin:$PATH" HM_S=$b/hm HM_OUT=$b/out HM_SHA=$bsha HM_MODE=supplementary HM_CELERIS_URL=$b/cel HM_ARCH=amd64; bash "$HF/build.sh" build >"$b/build2.out" 2>&1 ) && fail "a second build over an existing bin-amended passed" || ok "a second build refuses to write over an existing bin-amended"
else
  echo "  SKIP the repository is not a git checkout here: build.sh mode supplementary was not exercised"
fi

# ---------- run.sh supplementary end to end, dry
export HM_DRY=1 HM_DRY_SECS=0 HM_GATE_POLL=1 HM_TICK_SECONDS=100000 GITHUB_RUN_ID=93 GITHUB_RUN_ATTEMPT=1
SHA=0123456789abcdef0123456789abcdef01234567
W=$T/run; mkdir -p "$W/home"
(
  export HOME=$W/home HM_BASE=$W/home/harsh-matrix-final HM_MODE=supplementary HM_SHA=$SHA
  : >"$W/env"; GITHUB_ENV=$W/env bash "$HF/paths.sh" >/dev/null 2>&1
  set -a; . "$W/env"; set +a
  export HM_SHA=$SHA GITHUB_STEP_SUMMARY=$W/summary HM_TAG=S1
  mkdir -p "$HM_S/bin-amended" "$W/nodocker"; printf '#!/bin/bash\nexit 127\n' >"$W/nodocker/docker"; chmod +x "$W/nodocker/docker"
  PATH="$W/nodocker:$PATH" bash "$HF/run.sh" supplementary >"$W/run.out" 2>&1; echo $? >"$W/rc"
  echo "$HM_R" >"$W/R"; echo "$HM_OUT" >"$W/OUT"; echo "$HM_RUN_DIR" >"$W/RD"
)
R=$(cat "$W/R"); OUT=$(cat "$W/OUT")
case "$(cat "$W/RD")" in */supp-0123456789ab-93-1) ok "paths.sh names the run directory supp-<sha12>-<run>-<attempt>" ;; *) fail "run directory: $(cat "$W/RD")" ;; esac
[ "$(cat "$W/rc")" = 0 ] && ok "run.sh supplementary in dry mode exits 0" || { fail "run.sh supplementary: exit $(cat "$W/rc")"; tail -8 "$W/run.out"; }
n=$(grep -l -x 'rc=0' "$R"/*.log 2>/dev/null | wc -l | tr -d ' ')
[ "$n" = 12 ] && ok "twelve cells ran (and no other)" || fail "$n cells ran"
cut -d' ' -f1 "$S"/lists/lane*.txt | sort >"$T/want.txt"; (cd "$R" && ls ./*.log | sed 's|^\./||; s/\.log$//' | grep -v -x -e dry -e load | sort) >"$T/got.txt"
cmp -s "$T/want.txt" "$T/got.txt" && ok "exactly the cells of supp/lists" || fail "cells differ: $(diff "$T/want.txt" "$T/got.txt" | head -3)"
grep -q 'SUPPLEMENTARY phase 1 started' "$R.FINAL-RUN.txt" && grep -q 'binaries bin-amended\*' "$R.FINAL-RUN.txt" && ok "the run marker names the binary set bin-amended" || fail "marker: $(cat "$R.FINAL-RUN.txt")"
[ -s "$OUT/MASTER.md" ] && grep -q 'kimm-after-redis-bare' "$OUT/MASTER.md" && grep -q 'k-after-mc-text-epoll' "$OUT/MASTER.md" && ok "one master table, with the rows of the twelve cells" || fail "MASTER.md: $(head -5 "$OUT/MASTER.md" 2>&1)"
[ "$(grep -c 'DRY START' "$R/dry.log")" = 12 ] && ok "each cell started once; no re-run loop ran (no further cell starts)" || fail "dry.log"
! grep -q 'the re-run loop ended' "$W/run.out" && [ ! -e "$OUT/LOOP-RUNNING" ] && ok "no re-run loop in the supplementary run" || fail "the loop ran"
grep -q -- 'prefinal_run.py" amended "$L" "$R" laneKAR.txt laneKA.txt laneKAH.txt --workers 2' "$HF/run.sh" && ok "two workers, the binary set amended, the three lane files" || fail "runner line"

# ---------- the frozen assembler reads a log with the new summary field and the new sample lines
A=$T/asm-res; mkdir -p "$A"
mkdir -p "$T/lists-one"; grep '^kimm-after-redis-bare ' "$S/lists/laneKAR.txt" >"$T/lists-one/laneKAR.txt"
hm='HMK label=kimm-after-redis-bare kind=incr iters=40 calls=320 errors=0 retryOK=0 WRONG=0 hangs=0 slow=0 prepFail=0 undelivered=0 nilNoReqSeen=0 nilReplyForwarded=0 nilZeroBytesForwarded=0 completeBeforeCut=320 falseErrFIN=0 falseErrRST=0 noReplyObserved=0 nilErrReturned=320 wrongErrKind=0 race=false nextOK=12'
okline='HMK next-call-ok: [incr it=3 g=1] returned 102, the key holds "102", request seen on 1 connection(s) before and 2 after the next call: conn#1(req=30B fwd-to-client=4B held=0B) + conn#9(req=30B fwd-to-client=4B held=0B)'
{ echo "$hm"; echo "$okline"; echo "HM driver=k-redis mode=bare engine=none kinds=incr calls=320 race=false"; echo "rc=0"; } >"$A/kimm-after-redis-bare.log"
printf 'CELL kimm-after-redis-bare START 10:00:00 | 1.0 1 1\nCELL kimm-after-redis-bare END 10:10:00 | 1.0 1 1\n' >"$A/load.log"
python3 "$FH/prefinal_results.py" "$A" "$T/lists-one" "$T/m-ok.md" --tree t --load-limit 8 >"$T/m-ok.out" 2>&1; grep -q 'kimm-after-redis-bare' "$T/m-ok.md" && ! grep 'kimm-after-redis-bare' "$T/m-ok.md" | grep -q 'FAIL' && ok "the frozen assembler parses the HMK line with the appended nextOK field, and the passing sample line is not read as a failure: $(grep 'kimm-after-redis-bare' "$T/m-ok.md" | grep -o '\*\*[A-Z ]*\*\*')" || { fail "assembler on the new line"; grep 'kimm-after-redis-bare' "$T/m-ok.md"; tail -3 "$T/m-ok.out"; }
hm2=${hm/WRONG=0/WRONG=1}
{ echo "$hm2"; echo 'HMK wrong: [incr it=3 g=1 next-call] stale or wrong result on the call after a close-after-completion: ; STALE REPLY: 101 is the reply of the first call; returned 101, the key holds "101", request seen on 1 connection(s) before and 2 after the next call: conn#9'; echo "HM driver=k-redis mode=bare engine=none kinds=incr calls=320 race=false"; echo "rc=1"; } >"$A/kimm-after-redis-bare.log"
python3 "$FH/prefinal_results.py" "$A" "$T/lists-one" "$T/m-bad.md" --tree t --load-limit 8 >/dev/null 2>&1; grep 'kimm-after-redis-bare' "$T/m-bad.md" | grep -q 'FAIL (next-call failure' && ok "a failing amended next call (the sample line keeps the next-call] marker) is a FAIL row of the frozen assembler" || { fail "assembler on a failing sample"; grep 'kimm-after-redis-bare' "$T/m-bad.md"; }
summary
