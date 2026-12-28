#!/bin/bash
# shellcheck disable=SC2015,SC1091,SC2016,SC2329,SC2034,SC2086,SC2031,SC2030,SC1090,SC2153,SC2012,SC2013,SC2046  # tests: `a && ok || fail` chains, sourced helpers, stub text
# The top-up and the control re-run (modes topup and ctlrerun, harshfinal/topup): the lists (the declared hashes, the frozen command lines byte for byte, the
# repetition counts), the plan job's refusals (the workflow's own script, run with the inputs), the host script end to end in dry mode (repetition counts per the list,
# distinct names, the FINAL's results untouched, refusals), the repetition rounds read by the frozen assembler, the frozen re-run loop on a repetition that hung under load,
# a FAIL reaching FAIL-ROWS.txt, and the comparison of the binaries with the FINAL's (recorded, never a refusal).
# shellcheck source=common.sh
. "$(dirname "${BASH_SOURCE[0]}")/common.sh"
echo "t-topup: the top-up and the control re-run"
TU=$HF/topup
SHA=0123456789abcdef0123456789abcdef01234567

# ---------- the lists: declared hashes (TOPUP-DECLARATION-20261205.md, section 7), header, frozen lines, counts
sha() { sha256sum "$@" 2>/dev/null || shasum -a 256 "$@"; }
[ "$(cd "$TU" && sha lists/msr1.runs.tsv | cut -d' ' -f1)" = 6f44125262fd5658bb496d0edc728d36178f50d8e1d67a421b48a70a7f1f3a94 ] && ok "lists/msr1.runs.tsv is the declared file (sha256 6f44...3a94)" || fail "msr1 list hash"
[ "$(cd "$TU" && sha lists/msa2-server.runs.tsv | cut -d' ' -f1)" = e3c1b84212ebc42fd0bb03f93884d753818400a12aa814ab82420e61e7ec5793 ] && ok "lists/msa2-server.runs.tsv is the declared file (sha256 e3c1...5793)" || fail "msa2-server list hash"
python3 "$TU/expand.py" --selftest >/dev/null 2>&1 && ok "expand.py selftest" || fail "expand.py selftest"
python3 "$TU/assemble.py" --selftest >"$T/asm-self.out" 2>&1 && ok "assemble.py selftest (two rounds; a hang under load is listed for the alone re-run, the same cell is not read as a hang in the other round)" || { fail "assemble.py selftest"; tail -5 "$T/asm-self.out"; }
python3 "$TU/expand.py" topup "$TU/lists/msa2-server.runs.tsv" "$T/x-amd" >"$T/x-amd.out" 2>&1 && ok "38 repetitions expand from the amd64 list (27 runs)" || fail "expand amd64: $(cat "$T/x-amd.out")"
[ "$(grep -c . "$T"/x-amd/EXPANDED.tsv)" = 38 ] || fail "amd64 expansion count"
python3 "$TU/expand.py" topup "$TU/lists/msr1.runs.tsv" "$T/x-arm" >/dev/null 2>&1 && [ "$(grep -c . "$T"/x-arm/EXPANDED.tsv)" = 24 ] && ok "24 repetitions expand from the arm64 list (17 runs)" || fail "arm64 expansion"
for nl in started-server:105:05953a27a4597f35c7507632bfc60bba4123e90a58431f2b220498e4ec77b21b routed-requests:78:a143451a258650b1a620643dcbb8b12c23621477739782aea18a66a7a36ebdfd; do
  IFS=: read -r n c h <<<"$nl"
  [ "$(cd "$TU" && sha lists/$n.runs.tsv | cut -d' ' -f1)" = "$h" ] && ok "lists/$n.runs.tsv is the file of the pull request (sha256 ${h:0:4}...${h: -4})" || fail "$n list hash"
  python3 "$TU/expand.py" topup "$TU/lists/$n.runs.tsv" "$T/x-$n" >/dev/null 2>&1 && [ "$(grep -c . "$T/x-$n/EXPANDED.tsv")" = "$c" ] && ok "$n.runs.tsv expands to $c repetitions, one per run, every line one frozen lane line" || fail "$n expansion"
done
awk -F'\t' 'NR == 1 { print; next } { split($5, a, " "); if (a[3] !~ /^TestK/) print }' "$TU/lists/started-server.runs.tsv" | cmp -s - "$TU/lists/routed-requests.runs.tsv" && ok "routed-requests.runs.tsv is started-server.runs.tsv without its K-lane runs (no HTTP request; the ctl-ca controls are K-lane runs too)" || fail "routed list is not the started-server list without K runs"
# the control guard (expand.py controls): both named lists carry their controls (started-server: CTLKA 5 and CTLD 4; routed-requests: CTLD 4), each list without any one
# control run is refused and names it, and a 5 December host list with D rows and no control is what the guard would refuse (it is not a named list: never checked)
python3 "$TU/expand.py" controls "$TU/lists/started-server.runs.tsv" >/dev/null && python3 "$TU/expand.py" controls "$TU/lists/routed-requests.runs.tsv" >/dev/null && ok "expand.py controls: both named lists carry the control runs of their close-after and D-shape runs" || fail "named lists fail the control guard"
[ "$(cut -f1 "$TU/lists/started-server.runs.tsv" | grep -c '^ctl-ca-')" = 5 ] && [ "$(cut -f1 "$TU/lists/started-server.runs.tsv" | grep -c '^ctl-d')" = 4 ] && [ "$(cut -f1 "$TU/lists/routed-requests.runs.tsv" | grep -c '^ctl-')" = 4 ] && ok "started-server carries the 5 CTLKA and 4 CTLD runs, routed-requests the 4 CTLD runs (it has no close-after run)" || fail "control counts"
gok=1
for n in started-server routed-requests; do
  for c in $(cut -f1 "$TU/lists/$n.runs.tsv" | grep '^ctl-'); do
    grep -v "^$c	" "$TU/lists/$n.runs.tsv" >"$T/cut-$n.tsv"
    python3 "$TU/expand.py" controls "$T/cut-$n.tsv" >"$T/cut.out" 2>&1 && { gok=0; fail "$n without $c passed the guard"; }
    grep -q "$c (laneCTL" "$T/cut.out" || { gok=0; fail "$n without $c: the refusal does not name it"; }
  done
done
[ $gok = 1 ] && ok "expand.py controls refuses each named list without any one of its control runs, and names the run" || true
! python3 "$TU/expand.py" controls "$TU/lists/msa2-server.runs.tsv" >/dev/null 2>&1 && ok "the guard would refuse the 5 December amd64 list (D rows, no control): host lists are not named lists and are not checked by it" || fail "the guard accepts D rows without CTLD"
python3 "$TU/expand.py" ctlrerun "$T/x-ctl" >/dev/null 2>&1 && [ "$(grep -c . "$T"/x-ctl/laneCTLKA.txt)" = 5 ] && ok "ctlrerun expands the five ctl-ca lines of laneCTLKA.txt" || fail "ctlrerun expansion"
python3 - "$TU" "$F/lanes" "$T/x-amd" "$T/x-arm" "$T/x-ctl" <<'PY' && ok "every list line is ONE frozen lane line byte for byte; each repetition line is that line with only the name changed; counts and names are as the list says; the lane files keep the FINAL's names" || fail "list/frozen line check (python above)"
import sys, os, glob
tu, lanes, *outs = sys.argv[1:]
frozen = {}
for f in glob.glob(os.path.join(lanes, "lane*.txt")):
    for l in open(f):
        l = l.rstrip("\n")
        if l.strip(): frozen.setdefault(l, []).append(os.path.basename(f))
for host, out in (("msa2-server", outs[0]), ("msr1", outs[1])):
    rows = [l.rstrip("\n").split("\t") for l in open(os.path.join(tu, "lists", host + ".runs.tsv"))][1:]
    got = {}
    for lane in glob.glob(os.path.join(out, "lane*.txt")):
        for l in open(lane): got[l.split()[0]] = (os.path.basename(lane), l.rstrip("\n"))
    assert sum(int(r[2]) for r in rows) == len(got), (host, len(got))
    for run, build, reps, box, cmd, cov in rows:
        assert frozen.get(cmd) and len(frozen[cmd]) == 1, run
        assert cmd.split(" ")[0] == run and cmd.split(" ")[1] == build
        for k in range(1, int(reps) + 1):
            lane, line = got["%s-t%d" % (run, k)]
            assert lane == frozen[cmd][0] and line == "%s-t%d" % (run, k) + cmd[len(run):], (run, k)
        assert "%s-t%d" % (run, int(reps) + 1) not in got
ctl = [l.rstrip("\n") for l in open(os.path.join(outs[2], "laneCTLKA.txt"))]
fro = [l.rstrip("\n") for l in open(os.path.join(lanes, "laneCTLKA.txt")) if l.strip()]
assert len(ctl) == 5 and all(c == f.split(" ")[0] + "-t1" + f[len(f.split(" ")[0]):] for c, f in zip(ctl, fro))
PY
# no list entry is generated from results: the expander and the host script read the list and the frozen lists only
! grep -q -E 'load\.log|rc=|os\.environ' "$TU/expand.py" && ok "expand.py reads nothing but the list and the frozen lane files (no log, no load reading, no environment)" || fail "expand.py reads something else"

# the line of a host-list top-up (topup/note.sh): printed, put on top of MASTER.md and each MASTER-t<k>.md after the assembler, once
NOTE=$(bash "$TU/note.sh" --print)
[ "$NOTE" = "Close-after and D-shape rows of this topup are read against the controls of the run named in the 5 Dec declaration (TOPUP-DECLARATION-20261205.md); they are not a verdict by themselves." ] && ok "note.sh --print gives the line of a host-list top-up" || fail "note line: $NOTE"
mkdir -p "$T/note"; printf '# master\n| row |\n' >"$T/note/MASTER.md"; printf '# round 1\n' >"$T/note/MASTER-t1.md"; cp "$T/note/MASTER.md" "$T/note/orig.md"
bash "$TU/note.sh" "$T/note/MASTER.md" && bash "$TU/note.sh" "$T/note/MASTER.md" && [ "$(head -n 1 "$T/note/MASTER.md")" = "$NOTE" ] && [ "$(head -n 1 "$T/note/MASTER-t1.md")" = "$NOTE" ] && [ "$(grep -cF "$NOTE" "$T/note/MASTER.md")" = 1 ] && [ "$(tail -n +3 "$T/note/MASTER.md")" = "$(cat "$T/note/orig.md")" ] && ok "note.sh puts the line on top of MASTER.md and MASTER-t1.md once (twice called), the table below it unchanged" || fail "note.sh on a master table"

# ---------- the plan job: the workflow's own script, run with the inputs
W1=$REPO/.github/workflows/harsh-matrix-final.yml
awk '/^        id: plan$/ { f = 1 } f && /^        run: \|$/ { g = 1; next } g { if ($0 ~ /^          / || $0 == "") { sub(/^          /, ""); print } else exit }' "$W1" >"$T/plan.sh"
[ -s "$T/plan.sh" ] && ok "the plan step's script was extracted from the workflow ($(wc -l <"$T/plan.sh" | tr -d ' ') lines)" || fail "plan script extraction"
msha=$(cd "$REPO" && sha harshfinal/MANIFEST-CLUSTER.sha256 | cut -d' ' -f1)
plan() {  # mode host ref -> exit status; the outputs in $T/plan.out
  : >"$T/plan.out"
  (cd "$REPO" && env IN_SHA=$SHA IN_HOST="$2" IN_MODE="$1" IN_MANIFEST=$msha IN_REASON="a test" IN_TOPUP_LIST="${4:-}" TMPDIR="$T" REF="$3" DEFAULT_BRANCH=main GITHUB_OUTPUT="$T/plan.out" GITHUB_STEP_SUMMARY="$T/plan.sum" bash "$T/plan.sh" >"$T/plan.log" 2>&1)
}
plan topup both refs/heads/main && ok "plan: topup for both hosts from main is accepted" || { fail "plan topup both"; tail -3 "$T/plan.log"; }
grep -q '^host_timeout=440$' "$T/plan.out" && grep -q '^run_timeout=360$' "$T/plan.out" && ok "plan: topup gets a host limit of 440 minutes and a run limit of 360 (the amd64 cells are about 184 minutes of box time at two workers)" || fail "topup limits: $(cat "$T/plan.out")"
plan ctlrerun msa2-server refs/heads/main && ok "plan: ctlrerun for msa2-server from main is accepted" || { fail "plan ctlrerun msa2-server"; tail -3 "$T/plan.log"; }
grep -q '^host_timeout=120$' "$T/plan.out" && grep -q '^run_timeout=75$' "$T/plan.out" && ok "plan: ctlrerun gets a host limit of 120 minutes and a run limit of 75" || fail "ctlrerun limits: $(cat "$T/plan.out")"
plan ctlrerun msr1 refs/heads/main && fail "plan accepted ctlrerun for msr1" || { grep -q 'ctlrerun runs on msa2-server only' "$T/plan.log" && ok "plan: ctlrerun for msr1 is refused"; } || fail "ctlrerun msr1 refused for another reason: $(tail -2 "$T/plan.log")"
plan ctlrerun both refs/heads/main && fail "plan accepted ctlrerun for both hosts" || { grep -q 'ctlrerun runs on msa2-server only' "$T/plan.log" && ok "plan: ctlrerun for both hosts is refused"; } || fail "ctlrerun both refused for another reason"
for m in topup ctlrerun; do
  plan $m msa2-server refs/heads/feat/x && fail "plan accepted $m from a branch" || { grep -q 'dispatched from main only' "$T/plan.log" && ok "plan: $m from a branch is refused"; } || fail "$m from a branch refused for another reason"
done
: >"$T/plan.sum"; plan topup msr1 refs/heads/main && ok "plan: topup for msr1 alone is accepted" || fail "plan topup msr1"
grep -qxF -- "- $NOTE" "$T/plan.sum" && ok "plan: a host-list top-up (no topup_list) writes the line about its control-dependent rows to the job summary" || fail "host-list note missing from the summary: $(cat "$T/plan.sum")"
grep -q '^topup_list=$' "$T/plan.out" && grep -q '^host_timeout=440$' "$T/plan.out" && ok "plan: without topup_list the output names no list and the limits stay 440 / 360 (each host runs its own list)" || fail "empty topup_list: $(cat "$T/plan.out")"
for n in started-server routed-requests; do
  : >"$T/plan.sum"; plan topup both refs/heads/main $n.runs.tsv && ! grep -qF "$NOTE" "$T/plan.sum" && grep -q "top-up list: $n.runs.tsv" "$T/plan.sum" && grep -q "^topup_list=$n.runs.tsv$" "$T/plan.out" && grep -q '^host_timeout=830$' "$T/plan.out" && grep -q '^run_timeout=750$' "$T/plan.out" && ok "plan: topup_list=$n.runs.tsv is accepted for both hosts, passed on, with the limits 830 / 750 minutes, and its job summary has no host-list line" || { fail "plan topup_list $n: $(cat "$T/plan.out")"; tail -3 "$T/plan.log"; }
done
plan final both refs/heads/main started-server.runs.tsv && fail "plan accepted topup_list with mode final" || { grep -q 'topup_list is for mode topup only' "$T/plan.log" && ok "plan: topup_list with another mode is refused"; } || fail "topup_list with final refused for another reason: $(tail -2 "$T/plan.log")"
for bad in ../lists/msr1.runs.tsv lists/msr1.runs.tsv msr1.tsv .runs.tsv 'started-server.runs.tsv x' MSR1.runs.tsv; do
  plan topup both refs/heads/main "$bad" && fail "plan accepted topup_list=$bad" || { grep -q 'topup_list must be the file name of a list' "$T/plan.log" || fail "topup_list=$bad refused for another reason: $(tail -1 "$T/plan.log")"; }
done
ok "plan: a topup_list that is not a plain file name ending in .runs.tsv (a path, .., another suffix, capitals, a space) is refused"
plan topup both refs/heads/main missing.runs.tsv && fail "plan accepted a missing list" || { grep -q 'there is no list harshfinal/topup/lists/missing.runs.tsv' "$T/plan.log" && ok "plan: a topup_list that does not exist is refused"; } || fail "missing list refused for another reason: $(tail -1 "$T/plan.log")"
plan supplement both refs/heads/main && fail "plan accepted an unknown mode" || ok "plan: an unknown mode is still refused"
grep -q 'options: \[probe, smoke, final, rerun, supplementary, topup, ctlrerun\]' "$W1" && ok "the dispatch options carry topup and ctlrerun" || fail "dispatch options"

# ---------- the host script, end to end in dry mode (no docker; each cell is a stand-in that writes rc=0)
export HM_DRY=1 HM_DRY_SECS=0 HM_GATE_POLL=1 HM_TICK_SECONDS=100000 HM_LOOP_PAUSE=0 GITHUB_RUN_ID=95 GITHUB_RUN_ATTEMPT=1
topup_run() {  # tag mode host arch [harshfinal dir] -> $W/{rc,R,OUT,RD}
  local tag=$1 mode=$2 host=$3 arch=$4 hf=${5:-$HF}
  W=$T/run-$tag; mkdir -p "$W/home" "$W/nodocker"
  printf '#!/bin/bash\nexit 127\n' >"$W/nodocker/docker"; chmod +x "$W/nodocker/docker"
  (
    export HOME=$W/home HM_BASE=$W/home/harsh-matrix-final HM_MODE=$mode HM_SHA=$SHA HM_HOST=$host HM_ARCH=$arch
    mkdir -p "$HM_BASE/final-${SHA:0:12}-47277496272-1/out/results"
    printf 'cell log of the FINAL\nrc=0\n' >"$HM_BASE/final-${SHA:0:12}-47277496272-1/out/results/d300-mc-text-std-norace.log"
    printf 'master\n' >"$HM_BASE/final-${SHA:0:12}-47277496272-1/out/MASTER.md"
    : >"$W/env"; GITHUB_ENV=$W/env bash "$hf/paths.sh" >/dev/null 2>&1
    set -a; . "$W/env"; set +a
    export HM_SHA=$SHA HM_HOST=$host HM_ARCH=$arch GITHUB_STEP_SUMMARY=$W/summary HM_TAG=$tag
    mkdir -p "$HM_S/bin-final"
    PATH="$W/nodocker:$PATH" bash "$hf/run.sh" "$mode" >"$W/run.out" 2>&1; echo $? >"$W/rc"
    echo "${HM_TOPUP_LIST:-}" >"$W/TL"; echo "$HM_R" >"$W/R"; echo "$HM_OUT" >"$W/OUT"; echo "$HM_RUN_DIR" >"$W/RD"; echo "$HM_BASE" >"$W/BASE"
  )
}
for host in msa2-server msr1; do
  case $host in msa2-server) arch=amd64; want=38; runs=27 ;; msr1) arch=arm64; want=24; runs=17 ;; esac
  topup_run tu-$host topup $host $arch
  R=$(cat "$W/R"); OUT=$(cat "$W/OUT")
  [ "$(cat "$W/rc")" = 0 ] && ok "$host: run.sh topup in dry mode exits 0" || { fail "$host: run.sh topup exit $(cat "$W/rc")"; tail -8 "$W/run.out"; }
  case "$(cat "$W/RD")" in */topup-0123456789ab-95-1) ok "$host: paths.sh names the run directory topup-<sha12>-<run>-<attempt>" ;; *) fail "run directory: $(cat "$W/RD")" ;; esac
  n=$(grep -l -x 'rc=0' "$R"/*.log 2>/dev/null | wc -l | tr -d ' ')
  [ "$n" = "$want" ] && ok "$host: $n repetition cells ran (the list says $want) and no other" || fail "$host: $n cells ran, want $want"
  [ "$(grep -c 'DRY START' "$R/dry.log")" = "$want" ] && ok "$host: each repetition started exactly once ($want starts)" || fail "$host: dry.log starts $(grep -c 'DRY START' "$R/dry.log")"
  (cd "$R" && ls ./*.log | sed 's|^\./||; s/\.log$//' | grep -v -x -e dry -e load -e RERUN-LOOP | sort) >"$T/got-$host.txt"
  cut -f1 "$OUT/TOPUP-EXPANDED.tsv" | sort >"$T/want-$host.txt"
  cmp -s "$T/got-$host.txt" "$T/want-$host.txt" && ok "$host: the logs are exactly the repetition names <run>-t<k> of the list, all distinct" || fail "$host: names differ: $(diff "$T/want-$host.txt" "$T/got-$host.txt" | head -3)"
  python3 - "$TU/lists/$host.runs.tsv" "$R" <<'PY' && ok "$host: per run, exactly extra_reps repetitions t1..tN; each one-<name>.txt is the FINAL's frozen line with only the name changed" || fail "$host: repetition counts per run (python above)"
import sys, os
rows = [l.rstrip("\n").split("\t") for l in open(sys.argv[1])][1:]
R = sys.argv[2]
for run, build, reps, box, cmd, cov in rows:
    mine = sorted(f for f in os.listdir(R) if f.startswith(run + "-t") and f.endswith(".log") and f[len(run) + 2:-4].isdigit())
    assert mine == ["%s-t%d.log" % (run, k) for k in range(1, int(reps) + 1)], (run, mine)
    for k in range(1, int(reps) + 1):
        one = open(os.path.join(R, "one-%s-t%d.txt" % (run, k))).read()
        assert one == "%s-t%d" % (run, k) + cmd[len(run):] + "\n", (run, k, one)
PY
  grep -q 'TOPUP phase 1 started' "$R.FINAL-RUN.txt" && grep -q 'binaries bin-final\*' "$R.FINAL-RUN.txt" && ok "$host: the run marker names the binary set bin-final* (the FINAL's names, in this run's own directory)" || fail "$host: marker"
  [ "$(cat "$OUT/TOPUP-LIST.sha256" | cut -d' ' -f1)" = "$(cd "$TU/lists" && sha $host.runs.tsv | cut -d' ' -f1)" ] && cmp -s "$OUT/TOPUP-LIST.tsv" "$TU/lists/$host.runs.tsv" && ok "$host: the list that ran and its hash are in the output" || fail "$host: TOPUP-LIST"
  [ -s "$OUT/MASTER.md" ] && grep -q 'REPETITION ROUND t1' "$OUT/MASTER.md" && ok "$host: MASTER.md holds the frozen assembler's reading of round t1" || fail "$host: MASTER.md: $(head -3 "$OUT/MASTER.md" 2>&1)"
  [ -s "$OUT/RESULTS-LISTING.txt" ] && [ -s "$OUT/RESULTS-LOGS.sha256" ] && ok "$host: the results directory listing and the hashes of the logs are written" || fail "$host: listing"
  [ "$(head -n 1 "$OUT/MASTER.md" 2>/dev/null)" = "$NOTE" ] && grep -qF "$NOTE" "$W/summary" && ok "$host: a host-list top-up's MASTER.md and its job summary start with the line about its control-dependent rows" || fail "$host: host-list line on MASTER.md / summary"
  [ -s "$OUT/FINAL-RESULTS-UNTOUCHED.txt" ] && [ ! -e "$OUT/FINAL-RESULTS-CHANGED.txt" ] && [ "$(cat "$(cat "$W/BASE")/final-${SHA:0:12}-47277496272-1/out/results/d300-mc-text-std-norace.log")" = "$(printf 'cell log of the FINAL\nrc=0')" ] && ok "$host: the FINAL's results directory is byte-identical afterwards (fingerprint before and after, and the file itself)" || fail "$host: FINAL results"
  [ ! -e "$R.views" ] && [ -z "$(find "$OUT" -name 'views.*' 2>/dev/null)" ] && ok "$host: no assembler view in the uploaded area (one name per repetition there)" || fail "$host: views in the upload area"
  [ ! -e "$(cat "$W/BASE")/final-${SHA:0:12}-47277496272-1/out/results-alone" ] && ok "$host: nothing was written next to the FINAL's results" || fail "$host: a sibling of the FINAL results appeared"
  ! grep -q 'the re-run loop ended with exit [^0]' "$W/run.out" && grep -q 'the re-run loop ended' "$W/run.out" && ok "$host: the frozen re-run loop ran after the cells (and found nothing to re-run)" || fail "$host: loop"
done
# the hang-class (-pb-) run starts after every other repetition has ended, and alone (arm64 list)
R=$(cat "$T/run-tu-msr1/R")
awk '/^CELL .* END / { ends[$2] = NR } /^CELL .*-pb-.* START / { pb = NR } END { bad = 0; for (c in ends) if (c !~ /-pb-/ && ends[c] > pb) bad = 1; exit bad }' "$R/load.log" && grep -q '^CELL pg-stm-sqlreg-bare-pb-norace-t1 START' "$R/load.log" && ok "msr1: the -pb- repetition starts after every other repetition has ended (phase 2 of the FINAL, one worker)" || fail "msr1: -pb- order"
grep -q -- '--workers 1 --only -pb-' "$HF/run.sh" && grep -q -- '--workers 2 $fresh --skip -pb-' "$HF/run.sh" && ok "run.sh: two workers with --skip -pb-, then one worker with --only -pb- (as run_final.sh phases 1 and 2)" || fail "run.sh phases"

# ctlrerun
topup_run cr ctlrerun msa2-server amd64
R=$(cat "$W/R"); OUT=$(cat "$W/OUT")
[ "$(cat "$W/rc")" = 0 ] && ok "ctlrerun on msa2-server in dry mode exits 0" || { fail "ctlrerun exit $(cat "$W/rc")"; tail -8 "$W/run.out"; }
case "$(cat "$W/RD")" in */ctlrerun-0123456789ab-95-1) ok "paths.sh names the run directory ctlrerun-<sha12>-<run>-<attempt>" ;; *) fail "ctlrerun run directory: $(cat "$W/RD")" ;; esac
(cd "$R" && ls ./*.log | sed 's|^\./||; s/\.log$//' | grep -v -x -e dry -e load -e RERUN-LOOP | sort) >"$T/got-ctl.txt"
awk '{ print $1 "-t1" }' "$F/lanes/laneCTLKA.txt" | sort >"$T/want-ctl.txt"
cmp -s "$T/got-ctl.txt" "$T/want-ctl.txt" && [ "$(wc -l <"$T/got-ctl.txt" | tr -d ' ')" = 5 ] && ok "ctlrerun: exactly the five ctl-ca cells of the FINAL's laneCTLKA, once each, as <run>-t1" || fail "ctlrerun cells: $(cat "$T/got-ctl.txt")"
for c in $(awk '{ print $1 }' "$F/lanes/laneCTLKA.txt"); do
  [ "$(cat "$R/one-$c-t1.txt")" = "$(grep "^$c " "$F/lanes/laneCTLKA.txt" | sed "s/^$c /$c-t1 /")" ] || fail "ctlrerun one-file of $c"
done
ok "ctlrerun: every one-<run>-t1.txt is the FINAL's line with only the name changed"
grep -q 'CTLRERUN phase 1 started' "$R.FINAL-RUN.txt" && ok "ctlrerun: the run marker" || fail "ctlrerun marker"
# refusals
topup_run cr2 ctlrerun msr1 arm64; [ "$(cat "$W/rc")" != 0 ] && grep -q 'ctlrerun runs on msa2-server (amd64) only' "$W/run.out" && [ ! -e "$(cat "$W/R")" ] && ok "run.sh ctlrerun refuses host msr1 before any cell" || fail "ctlrerun msr1 not refused: $(tail -2 "$W/run.out")"
topup_run cr3 ctlrerun msa2-server arm64; [ "$(cat "$W/rc")" != 0 ] && grep -q 'ctlrerun runs on msa2-server (amd64) only' "$W/run.out" && ok "run.sh ctlrerun refuses an arm64 host named msa2-server" || fail "ctlrerun arch not refused"
# a list without one control run, in a copy of the repository whose manifest lists it: the plan and run.sh refuse it (the guard, not the manifest)
RC=$T/repocopy; mkdir -p "$RC/.github"; cp -R "$HF" "$RC/harshfinal"; cp -R "$REPO/.github/workflows" "$RC/.github/workflows"
grep -v '^ctl-ca-kimm-after-pg-sql-bare	' "$TU/lists/started-server.runs.tsv" >"$RC/harshfinal/topup/lists/nocontrol.runs.tsv"
python3 "$RC/harshfinal/manifest.py" generate --root "$RC" >/dev/null
rmsha=$(cd "$RC" && sha harshfinal/MANIFEST-CLUSTER.sha256 | cut -d' ' -f1)
(cd "$RC" && env IN_SHA=$SHA IN_HOST=both IN_MODE=topup IN_MANIFEST=$rmsha IN_REASON="a test" IN_TOPUP_LIST=nocontrol.runs.tsv TMPDIR="$T" REF=refs/heads/main DEFAULT_BRANCH=main GITHUB_OUTPUT="$T/plan-nc.out" GITHUB_STEP_SUMMARY="$T/plan-nc.sum" bash "$T/plan.sh" >"$T/plan-nc.log" 2>&1) && fail "plan accepted a list without one control run" || { grep -q 'holds close-after or D-shape runs without their control runs' "$T/plan-nc.log" && grep -q 'ctl-ca-kimm-after-pg-sql-bare (laneCTLKA.txt' "$T/plan-nc.log" && ok "plan: a topup_list without one of its control runs (ctl-ca-kimm-after-pg-sql-bare) is refused, by name, with the manifest in order"; } || fail "no-control list refused for another reason: $(tail -2 "$T/plan-nc.log")"
HM_TOPUP_LIST=nocontrol.runs.tsv topup_run tnc topup msa2-server amd64 "$RC/harshfinal"; [ "$(cat "$W/rc")" != 0 ] && grep -q 'without their control runs' "$W/run.out" && [ ! -e "$(cat "$W/R")" ] && ok "run.sh topup refuses a named list without one of its control runs, before any cell" || fail "run.sh no-control list: $(tail -2 "$W/run.out")"
HM_TOPUP_LIST=started-server.runs.tsv topup_run tn topup msa2-server amd64
OUT=$(cat "$W/OUT")
[ "$(cat "$W/TL")" = started-server.runs.tsv ] && [ "$(grep -c . "$OUT/TOPUP-EXPANDED.tsv" 2>/dev/null)" = 105 ] && cmp -s "$OUT/TOPUP-LIST.tsv" "$TU/lists/started-server.runs.tsv" && grep -q '  harshfinal/topup/lists/started-server.runs.tsv$' "$OUT/TOPUP-LIST.sha256" && ok "run.sh topup with HM_TOPUP_LIST=started-server.runs.tsv: the named list ran on msa2-server (105 repetitions, the 9 control runs among them), and it and its hash are in the output" || fail "named list: $(tail -3 "$W/run.out")"
[ "$(cat "$W/rc")" = 0 ] && [ "$(grep -l -x 'rc=0' "$(cat "$W/R")"/*.log 2>/dev/null | wc -l | tr -d ' ')" = 105 ] && ok "run.sh topup with the named list exits 0 after 105 repetition cells" || fail "named list run: exit $(cat "$W/rc")"
[ -s "$OUT/MASTER.md" ] && ! grep -qF "$NOTE" "$OUT/MASTER.md" && ! grep -qF "$NOTE" "$W/summary" && ok "run.sh topup with a named list: no host-list line on MASTER.md or in the job summary" || fail "named list: MASTER.md missing or carries the host-list line"
HM_TOPUP_LIST=../lists/msr1.runs.tsv topup_run tn2 topup msr1 arm64; [ "$(cat "$W/rc")" != 0 ] && grep -q 'HM_TOPUP_LIST must be the file name of a list' "$W/run.out" && [ ! -e "$(cat "$W/R")" ] && ok "run.sh topup refuses an HM_TOPUP_LIST that is a path, before any cell" || fail "path not refused: $(tail -2 "$W/run.out")"
HM_TOPUP_LIST=missing.runs.tsv topup_run tn3 topup msr1 arm64; [ "$(cat "$W/rc")" != 0 ] && grep -q 'there is no list' "$W/run.out" && ok "run.sh topup refuses an HM_TOPUP_LIST that does not exist" || fail "missing named list not refused: $(tail -2 "$W/run.out")"
topup_run tb topup bogus amd64; [ "$(cat "$W/rc")" != 0 ] && grep -q 'has no list for host bogus' "$W/run.out" && [ ! -e "$(cat "$W/R")" ] && ok "run.sh topup refuses a host without a list" || fail "topup bogus host: $(tail -2 "$W/run.out")"
# a list that is not the manifest's: a copy of harshfinal with one repetition added
mkdir -p "$T/hfcopy"; cp -R "$HF" "$T/hfcopy/harshfinal"
sed 's/^\(d300-mc-text-std-race\t[a-z]*\t\)\([0-9]\)/\19/' "$T/hfcopy/harshfinal/topup/lists/msr1.runs.tsv" >"$T/hfcopy/edited.tsv"; cp "$T/hfcopy/edited.tsv" "$T/hfcopy/harshfinal/topup/lists/msr1.runs.tsv"
cmp -s "$T/hfcopy/harshfinal/topup/lists/msr1.runs.tsv" "$TU/lists/msr1.runs.tsv" && fail "the list copy was not edited"
topup_run tl topup msr1 arm64 "$T/hfcopy/harshfinal"; [ "$(cat "$W/rc")" != 0 ] && grep -q 'is not the one MANIFEST-CLUSTER.sha256 lists' "$W/run.out" && [ ! -e "$(cat "$W/R")" ] && ok "run.sh topup refuses a list whose sha256 is not the manifest's (no cell ran)" || fail "edited list not refused: $(tail -2 "$W/run.out")"

# ---------- a repetition that hangs above the load limit goes through the frozen re-run loop, alone, under its own name; a FAIL reaches FAIL-ROWS.txt
H=$T/hang; mkdir -p "$H/lists" "$H/hm" "$H/res"
cell=kimm-after-pg-native-bare
base=$(grep "^$cell " "$F/lanes/laneKA.txt")
[ -n "$base" ] || fail "the lane line of $cell is missing"
for k in 1 2; do echo "${base/$cell/$cell-t$k}"; done >"$H/lists/laneKA.txt"
lab="HMK label=$cell kind=commit iters=40 calls=320 errors=0 retryOK=0 WRONG=0 hangs=1 slow=0 prepFail=0 undelivered=0 nilNoReqSeen=0 nilReplyForwarded=0 nilZeroBytesForwarded=0 completeBeforeCut=320 falseErrFIN=0 falseErrRST=0 noReplyObserved=0 nilErrReturned=320 wrongErrKind=0 race=false nextOK=0"
printf '%s\nHM HANG [commit] a call did not return\nrc=1\n' "$lab" >"$H/res/$cell-t1.log"
printf '%s\nrc=0\n' "${lab/hangs=1/hangs=0}" >"$H/res/$cell-t2.log"
printf 'CELL %s-t1 START 10:00:00 | 30.0 9 9\nCELL %s-t1 END 10:10:00 | 30.0 9 9\nCELL %s-t2 START 10:10:00 | 1.0 1 1\nCELL %s-t2 END 10:20:00 | 1.0 1 1\n' $cell $cell $cell $cell >"$H/res/load.log"
echo "TOPUP phase 1 started test" >"$H/res.FINAL-RUN.txt"
(
  export HM_S=$H/hm HM_DRY=1 HM_DRY_SECS=0 HM_GATE_POLL=1 LOAD_LIMIT=16 LISTS=$H/lists MASTER=$H/MASTER.md FINAL_TREE=test HM_TAG=hang1 PATH="$HF/bin:$PATH"
  export HM_ASSEMBLER="python3 $TU/assemble.py"
  bash "$HF/final-rerun-loop.sh" "$H/res" 1 0 >"$H/loop.out" 2>&1; echo $? >"$H/loop.rc"
)
grep -q "^$cell-t1 " "$H/res/RERUN-ALONE.hang1.round1.txt" 2>/dev/null && [ "$(grep -c . "$H/res/RERUN-ALONE.hang1.round1.txt")" = 1 ] && ok "the frozen loop took the hang of the repetition $cell-t1 (load 30 > 16) into its round, under its own name, and no other cell" || { fail "re-run round: $(cat "$H/res/RERUN-ALONE.hang1.round1.txt" 2>&1)"; tail -5 "$H/loop.out"; }
grep -q "DRY START $cell-t1 " "$H/res-alone-hang1-r1/dry.log" 2>/dev/null && [ ! -e "$H/res-alone-hang1-r1/$cell-t2.log" ] && [ -f "$H/res-alone/$cell-t1.log" ] && ok "it was re-run alone (one worker, a new directory), merged into res-alone under the repetition's name; the FINAL-style logs of round t1 are untouched" || fail "alone re-run: $(ls "$H" "$H/res-alone-hang1-r1" 2>&1 | head -20)"
grep -q 'VOID (re-run)' "$H/MASTER-t1.md" && grep -q '\*\*CLEAN\*\*' "$H/MASTER-t2.md" && ! grep -q -E '(INCONCLUSIVE|FAIL) \(hang' "$H/MASTER-t2.md" && ok "after the loop the frozen assembler reads round t1 through the alone re-run (the dry stand-in has no result: VOID) and round t2 as CLEAN: rounds do not mix" || fail "round masters"
grep -q "^wrote .*cells to re-run alone: 1" "$H/res/rerun-loop-assemble-1.out" && ok "the loop's first assembly (before the re-run) counted one cell to re-run alone" || fail "first assembly: $(cat "$H/res/rerun-loop-assemble-1.out")"
# a wrong value in one repetition is a FAIL row in that round's master, and failrows.sh writes it
F2=$T/fail; mkdir -p "$F2/res"
cp "$H/lists/laneKA.txt" "$F2/laneKA.txt"; mkdir -p "$F2/lists"; cp "$F2/laneKA.txt" "$F2/lists/"
printf '%s\nrc=1\n' "${lab/hangs=1/hangs=0}" | sed 's/WRONG=0/WRONG=3/' >"$F2/res/$cell-t2.log"
printf 'CELL %s-t2 START 10:00:00 | 1.0 1 1\nCELL %s-t2 END 10:10:00 | 1.0 1 1\n' $cell $cell >"$F2/res/load.log"
HM_S=$H/hm python3 "$TU/assemble.py" "$F2/res" "$F2/lists" "$F2/MASTER.md" --tree t --load-limit 16 >/dev/null 2>&1
bash "$HF/failrows.sh" "$F2/MASTER.md" "$F2/res/FAIL-ROWS.txt" >"$F2/fr.out" 2>&1
grep -q "\[t2\] $cell" "$F2/res/FAIL-ROWS.txt" && grep -q 'FAIL' "$F2/res/FAIL-ROWS.txt" && ok "a wrong value in repetition t2 is a FAIL row tagged [t2] and is written to FAIL-ROWS.txt at any load (pooling does not dilute it: nothing is pooled here)" || { fail "FAIL row: $(cat "$F2/fr.out")"; grep "$cell" "$F2/MASTER.md" | head -3; }

# ---------- the comparison of the binaries with the FINAL's (the block of build.sh, on prepared files; recorded, never a refusal)
blk=$T/cmpblock.sh
awk '/^if \[ "\$\{HM_MODE:-\}" = topup \]/ { f = 1 } f { print } f && /^fi$/ { exit }' "$HF/build.sh" >"$blk"
[ "$(wc -l <"$blk" | tr -d ' ')" -gt 10 ] && ok "the comparison block of build.sh was extracted" || fail "comparison block"
grep -q 'hm_die' "$blk" && fail "the comparison block can refuse (hm_die)" || ok "the comparison block never calls hm_die: a difference is recorded, not a refusal"
cmpcase() {  # name reference-file -> runs the block against $T/c-<name>/BINARIES.sha256
  local d=$T/c-$1; mkdir -p "$d"; cp "$T/now.sha256" "$d/BINARIES.sha256"
  ( set -euo pipefail; . "$HF/lib.sh"; HM_OUT=$d HM_ARCH=amd64 HM_MODE=topup HM_HOST=msa2-server GITHUB_STEP_SUMMARY=$d/summary HM_FINAL_BINARIES_REF=$2
    hashlines() { grep -E '^[0-9a-f]{64}  ' "$1" | sort -k2; }; compared() { grep -v -E '^# built ' "$1"; }
    . "$blk" ) >"$d/out.txt" 2>&1; echo $? >"$d/rc"
}
{ echo "# celeris $SHA tree aaaa arch amd64"; echo "# golang-image golang@sha256:11"; echo "# built 2026-12-05T10:00:00Z on msa2-server"
  echo "1111111111111111111111111111111111111111111111111111111111111111  bin-final/hm-race.test"; echo "2222222222222222222222222222222222222222222222222222222222222222  bin-final/hm.test"; } >"$T/now.sha256"
sed 's/# built .*/# built 2026-12-04T03:00:00Z on msa2-server/' "$T/now.sha256" >"$T/ref-same.sha256"
cmpcase same "$T/ref-same.sha256"
[ "$(cat "$T/c-same/rc")" = 0 ] && grep -q '^RESULT: BIT-IDENTICAL' "$T/c-same/BINARIES-COMPARISON.txt" && ok "identical hashes (the build time differs): RESULT BIT-IDENTICAL" || { fail "identical case"; cat "$T/c-same/out.txt"; }
sed 's/^2222/3333/' "$T/ref-same.sha256" >"$T/ref-diff.sha256"
cmpcase diff "$T/ref-diff.sha256"
[ "$(cat "$T/c-diff/rc")" = 0 ] && grep -q '^DIFFERENT  bin-final/hm.test' "$T/c-diff/BINARIES-COMPARISON.txt" && grep -q '^IDENTICAL  bin-final/hm-race.test' "$T/c-diff/BINARIES-COMPARISON.txt" && grep -q '^RESULT: NOT IDENTICAL.*1 of 2 binaries differ' "$T/c-diff/BINARIES-COMPARISON.txt" && ok "one differing hash: named, counted, the script exits 0 (recorded, not refused)" || { fail "different case"; cat "$T/c-diff/out.txt"; }
sed 's/golang@sha256:11/golang@sha256:22/' "$T/ref-same.sha256" >"$T/ref-hdr.sha256"
cmpcase hdr "$T/ref-hdr.sha256"
[ "$(cat "$T/c-hdr/rc")" = 0 ] && grep -q '^RESULT: NOT IDENTICAL.*1 header line' "$T/c-hdr/BINARIES-COMPARISON.txt" || grep -q '^RESULT: NOT IDENTICAL' "$T/c-hdr/BINARIES-COMPARISON.txt" && ok "a different toolchain digest in the header is recorded as not identical" || fail "header case"
cmpcase none "$T/does-not-exist"
[ "$(cat "$T/c-none/rc")" = 0 ] && grep -q '^RESULT: NO REFERENCE' "$T/c-none/BINARIES-COMPARISON.txt" && ok "a missing reference file is recorded too, and does not stop the build" || fail "no reference case"
for a in amd64 arm64; do
  f=$TU/FINAL-BINARIES-$a.sha256
  [ "$(grep -c -E '^[0-9a-f]{64}  bin-final' "$f")" = 8 ] && grep -q "^# celeris 771ab5088cd9333056842431bd1bdee3c334bdea tree .* arch $a\$" "$f" && ok "FINAL-BINARIES-$a.sha256 holds the FINAL's eight hashes and its header (celeris 771ab508)" || fail "FINAL-BINARIES-$a"
  if ! grep -q '^# celeris 771ab5088cd9333056842431bd1bdee3c334bdea ' "$HF/expected/BINARIES-$a.sha256"; then ok "$a: expected/ is not for the FINAL's commit 771ab508 (the pin moved): not compared"; else
  diff <(grep -v '^# built ' "$f") <(grep -v '^# built ' "$HF/expected/BINARIES-$a.sha256") >/dev/null && ok "$a: the FINAL's recorded hashes equal the smoke's expected/ file but for the build time (the FINAL reproduced the smoke's binaries)" || fail "$a: FINAL differs from expected/"
  fi
done
grep -q 'build.sh build' "$REPO/.github/workflows/harsh-matrix-final-cluster.yml" && grep -q "inputs.mode == 'topup' || inputs.mode == 'ctlrerun'" "$REPO/.github/workflows/harsh-matrix-final-cluster.yml" && ok "the cluster half builds the binaries for topup and ctlrerun" || fail "cluster build step"
awk '/^  host:/ { h = 1 } h && /name: Upload the results area/ { u = 1 } u && /if: \$\{\{ always\(\)/ { ok_ = 1 } END { exit !ok_ }' "$REPO/.github/workflows/harsh-matrix-final-cluster.yml" && ok "the upload of the results area runs if: always() for every mode" || fail "upload always"
grep -q 'pg-native-std-pa-race' "$TU/lists/msr1.runs.tsv" && ! grep -q 'ctl' "$TU/lists/msa2-server.runs.tsv" && ok "no control cell is in a top-up list" || fail "controls in the lists"
summary
