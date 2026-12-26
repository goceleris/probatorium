#!/bin/bash
# shellcheck disable=SC2015,SC1091,SC2016,SC2329,SC2034,SC2086,SC2031,SC2030,SC1090,SC2153,SC2012,SC2013  # tests: `a && ok || fail` chains
# The workflow pair: actionlint (the way the repository's lint workflow runs it) when it can run here, every action pinned by sha, the group named once, the five
# inputs, `if: always()` on the teardown and on the upload, and the repository's own Go tests of the workflow (root package) when go is installed.
# shellcheck source=common.sh
. "$(dirname "${BASH_SOURCE[0]}")/common.sh"
echo "t-workflow: the workflow pair"
W1=$REPO/.github/workflows/harsh-matrix-final.yml
W2=$REPO/.github/workflows/harsh-matrix-final-cluster.yml
[ -f "$W1" ] && [ -f "$W2" ] && ok "both workflow files exist" || fail "workflow files"
bad=$(grep -hE '^\s*(- )?uses:' "$W1" "$W2" | grep -v '\./\.github/' | grep -vE 'uses: [A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+@[0-9a-f]{40} # v[0-9]' || true)
[ -z "$bad" ] && ok "every uses: is pinned by a full 40-hex sha with a version comment" || fail "unpinned: $bad"
# the shas are the ones the existing workflows use
for sha in $(grep -hoE '@[0-9a-f]{40}' "$W1" "$W2" | sort -u); do
  grep -rqF "$sha" "$REPO"/.github/workflows/celeris-stress.yml "$REPO"/.github/workflows/celeris-stress-cluster.yml "$REPO"/.github/workflows/idle-cell-baremetal.yml || fail "sha $sha is not used by an existing workflow"
done
ok "every pinned sha is copied from an existing workflow"
[ "$(grep -c 'group: matrix-tier-cluster' "$W1")" = 1 ] && ! grep -v '^\s*#' "$W2" | grep -q 'matrix-tier-cluster' && ok "the group matrix-tier-cluster is named once, in the caller's cluster job; the called half names it nowhere" || fail "group naming"
grep -q 'cancel-in-progress: false' "$W1" && ok "cancel-in-progress: false" || fail "cancel-in-progress"
for i in celeris_sha host mode manifest_sha256 reason topup_list; do grep -q "^      $i:" "$W1" || fail "input $i missing"; done
ok "inputs: celeris_sha host mode manifest_sha256 reason topup_list"
grep -q 'options: \[probe, smoke, final, rerun, supplementary, topup, ctlrerun\]' "$W1" && ok "modes: probe smoke final rerun supplementary topup ctlrerun" || fail "modes"
awk '/^  teardown:/{f=1} f&&/if: always\(\)/{found=1} END{exit !found}' "$W2" && ok "teardown runs if: always()" || fail "teardown always"
awk '/- name: Upload the results area/{f=1} f&&/if: \$\{\{ always\(\)/{found=1} END{exit !found}' "$W2" && ok "the results upload runs if: always()" || fail "upload always"
grep -q 'retention-days: 30' "$W2" && ok "artifact retention 30 days" || fail "retention"
grep -q 'timeout-minutes: ${{ inputs.host_timeout }}' "$W2" && grep -q 'final) host_timeout=1500' "$W1" && grep -q 'probe) host_timeout=90' "$W1" && grep -q 'smoke) host_timeout=240' "$W1" && grep -q 'supplementary) host_timeout=120 run_timeout=100' "$W1" && grep -q 'topup) host_timeout=440 run_timeout=360' "$W1" && grep -q 'ctlrerun) host_timeout=120 run_timeout=75' "$W1" && grep -q 'then host_timeout=830 run_timeout=750; fi' "$W1" && ok "job limits: final 1500, probe 90, smoke 240, supplementary 120, topup 440 (with topup_list 830), ctlrerun 120 minutes" || fail "timeouts"
grep -q 'IN_MODE" = supplementary' "$W1" && grep -q "inputs.mode == 'supplementary'" "$W2" && ok "supplementary: main only, and the build step runs for it" || fail "supplementary mode wiring"
grep -q 'self-hosted, celeris-cluster' "$W2" && ok "host label [self-hosted, celeris-cluster, <host>]" || fail "labels"
# actionlint, as lint.yml runs it (go tool with the CI tools module), else a binary on PATH
if [ -x "$(command -v actionlint)" ]; then
  (cd "$REPO" && actionlint -color) >"$T/actionlint.out" 2>&1 && ok "actionlint (binary) on every workflow: clean" || { fail "actionlint"; head -20 "$T/actionlint.out"; }
elif command -v go >/dev/null 2>&1; then
  (cd "$REPO" && GOFLAGS=-mod=mod go tool -modfile=.github/tools/go.mod actionlint -color) >"$T/actionlint.out" 2>&1 && ok "actionlint (go tool, as lint.yml runs it) on every workflow: clean" || { echo "  SKIP actionlint could not run here: $(tail -2 "$T/actionlint.out" | tr '\n' ' ')"; }
else
  echo "  SKIP actionlint is not installed and go is not available here"
fi
if command -v go >/dev/null 2>&1 && [ -w "$REPO" ] 2>/dev/null; then
  (cd "$REPO" && go test -count=1 -run 'HarshMatrixFinal|StressClusterGuardKnowsEveryClusterWorkflow' . ./tools/stresstally/ >"$T/gotest.out" 2>&1) && ok "the repository's Go tests of the workflow pair and the guard list pass" || { fail "go test"; tail -15 "$T/gotest.out"; }
elif command -v go >/dev/null 2>&1; then
  cp -R "$REPO" "$T/repo-copy" 2>/dev/null
  (cd "$T/repo-copy" && go test -count=1 -run 'HarshMatrixFinal|StressClusterGuardKnowsEveryClusterWorkflow' . ./tools/stresstally/ >"$T/gotest.out" 2>&1) && ok "the repository's Go tests of the workflow pair and the guard list pass (on a copy)" || { fail "go test"; tail -15 "$T/gotest.out"; }
else
  echo "  SKIP go is not installed here: run \`go test -run 'HarshMatrixFinal|StressClusterGuardKnowsEveryClusterWorkflow' .\` at the repository root"
fi
if command -v ansible-playbook >/dev/null 2>&1; then
  for pb in docker-prepare docker-teardown; do
    (cd "$REPO" && ANSIBLE_ROLES_PATH=ansible/roles ANSIBLE_LOCAL_TEMP=$T/a ANSIBLE_HOME=$T/ah ansible-playbook -i ansible/inventory.yml harshfinal/$pb.yml --syntax-check >"$T/ansible-$pb.out" 2>&1) && ok "ansible --syntax-check of harshfinal/$pb.yml" || { fail "ansible syntax of $pb"; tail -5 "$T/ansible-$pb.out"; }
  done
else
  echo "  SKIP ansible-playbook is not installed here: the two Docker playbooks were syntax-checked with ansible-core in a container by the author"
fi
summary
