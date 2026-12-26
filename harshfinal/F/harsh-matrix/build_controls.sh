#!/bin/bash
# usage: build_controls.sh <name>
# The POSITIVE CONTROLS of the FINAL (D5), built from the FINAL harness sources (the frozen hmx/ next to this script) against two control trees:
#   close-after control (ctl-ca): tree c0 = #1459 head e8b5a6f + #1464 (before part 4), worktree $S/w-t1old (12985d6): binaries $S/bin-<name>-ctl-ca  (cells ctl-ca-kimm-after-pg-*)
#   D-shape control (ctl-d): a1154a6 (main with the #1438 memcached fix) with the fix reverted by controls/ctl-d-revert-1438-on-a1154a6.patch, worktree $S/ctl-d: binaries $S/bin-<name>-ctl-d (D-shape build, cells ctl-d300-*, ctl-d5000-*)
# The ctl-d worktree is created when it does not exist: git worktree add --detach $S/ctl-d a1154a6c998235d41d791be69731ab05e540e05c, then `git apply` of the patch (run from a clone that has a1154a6, e.g. $S/integ).
set -e
H=$(cd "$(dirname "$0")" && pwd)
S=${HM_S:-/laptop-path-removed/scratchpad/hm}
name=$1
if [ ! -d "$S/ctl-d" ]; then
  git -C "$S/integ" worktree add -f --detach "$S/ctl-d" a1154a6c998235d41d791be69731ab05e540e05c
  git -C "$S/ctl-d" apply "$H/../controls/ctl-d-revert-1438-on-a1154a6.patch"
fi
git -C "$S/w-t1old" merge-base --is-ancestor e8b5a6f HEAD
"$H/build.sh" "$S/w-t1old" "$S/bin-$name-ctl-ca"
HMX_DEST=driver/hmd "$H/build.sh" "$S/ctl-d" "$S/bin-$name-ctl-d"
{
  echo "ctl-ca tree $S/w-t1old commit $(git -C "$S/w-t1old" rev-parse HEAD) tree-id $(git -C "$S/w-t1old" rev-parse 'HEAD^{tree}')"
  echo "ctl-d tree $S/ctl-d base commit $(git -C "$S/ctl-d" rev-parse HEAD) + controls/ctl-d-revert-1438-on-a1154a6.patch (working tree diff sha256 $(git -C "$S/ctl-d" diff | shasum -a 256 | cut -d' ' -f1))"
  (cd "$S" && shasum -a 256 bin-$name-ctl-ca/hm.test bin-$name-ctl-ca/hm-race.test bin-$name-ctl-d/hm.test bin-$name-ctl-d/hm-race.test)
} | tee "$S/bin-$name-ctl-ca/BINARIES.sha256"
