#!/bin/bash
# usage: build_final.sh <name> <tree dir>
# FINAL harness build (frozen 28 Nov 2026). Builds from THIS directory's hmx/ and hmd-extra/ (the frozen harness sources, D9 patch included) against the tree <tree dir>:
#   $S/bin-<name>/hm.test and hm-race.test      (the no-race and the -race variant; build.sh also runs go vet on the harness)
#   $S/bin-<name>-d/hm.test and hm-race.test    (the D-shape build, HMX_DEST=driver/hmd: it adds hmd-extra/d_test.go, which installs the dispatch pause)
# then prints the tree commit, its tree id and sha256 of the four binaries into $S/bin-<name>/BINARIES.sha256. S = $HM_S (default: the scratchpad of the freeze).
# For the night: <name> = final, <tree dir> = a worktree of the final commit X (git -C $HM_S/integ fetch; git -C $HM_S/integ worktree add --detach $HM_S/final X): record `git rev-parse HEAD` and the tree id on the page.
# No runner may be active while this runs (it takes no slot-gate mutex; the machine must be idle): take a laptop-lock slot around it.
set -e
H=$(cd "$(dirname "$0")" && pwd)
S=${HM_S:-/laptop-path-removed/scratchpad/hm}
name=$1; tree=$(cd "$2" && pwd)
"$H/build.sh" "$tree" "$S/bin-$name"
HMX_DEST=driver/hmd "$H/build.sh" "$tree" "$S/bin-$name-d"
{
  echo "tree $tree commit $(git -C "$tree" rev-parse HEAD) tree-id $(git -C "$tree" rev-parse 'HEAD^{tree}')"
  (cd "$S" && shasum -a 256 bin-$name/hm.test bin-$name/hm-race.test bin-$name-d/hm.test bin-$name-d/hm-race.test)
} | tee "$S/bin-$name/BINARIES.sha256"
