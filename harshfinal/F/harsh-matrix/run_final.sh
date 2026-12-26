#!/bin/bash
# usage: run_final.sh <phase 1|2|3|4> <results dir> [name]      (FINAL, frozen 28 Nov 2026; name = the binary set bin-<name>*, default `final`)
# The phases of the FINAL (ruled: D5 controls in the last phase, D6 laneKAH last and never a gate, D13 the hang-class runs alone). ONE results directory for the whole FINAL, NEW and EMPTY when phase 1 starts
# (runlane.sh skips every cell whose log ends with rc=: an old directory would skip cells silently); phase 1 refuses a non-empty directory and writes <results dir>.FINAL-RUN.txt, phases 2-4 refuse to run without it.
#   1  both workers   every lane except the hang-class runs (-pb-), the controls and laneKAH:  A B C D DR DS K1 K1R K2 KA KAR KSTM MC5M STM
#   2  ONE worker     the hang-class runs alone, nothing else on the machine (D13): the -pb- runs of lane C (12) and of lane STM (4)
#   3  both workers   the positive controls (D5): laneCTLKA (ctl-ca-*, 5 runs) and laneCTLD (ctl-d*, 4 runs), run on the control binaries bin-<name>-ctl-ca and bin-<name>-ctl-d
#   4  both workers   laneKAH (close-after, HOLD realisation: recorded, never a gate; 15 runs)
# Start it in the foreground of ONE tracked terminal command or a tracked background command, never as an untracked process. The slot gate of cell.sh is off (HM_GATE_DIR unset): the runner bounds the workers.
set -e
H=$(cd "$(dirname "$0")" && pwd); L=$H/../lanes
phase=$1; R=$2; name=${3:-final}
export HM_S=${HM_S:-/laptop-path-removed/scratchpad/hm}
MARK="$R.FINAL-RUN.txt"
run() { python3 "$H/prefinal_run.py" "$name" "$L" "$R" "$@"; }
case "$phase" in
  1)
    if [ -n "$FINAL_RESUME" ]; then   # FINAL_RESUME=1: continue phase 1 in the SAME directory after a stopped runner (cells whose log ends with rc= are skipped; a cell that was running is void and starts again; say so on the page)
      [ -e "$MARK" ] || { echo "resume refused: no $MARK"; exit 1; }
      FRESH=""
      echo "RESUME of phase 1 $(date -u +%FT%TZ)" >> "$MARK"
    else
      [ -e "$MARK" ] && { echo "phase 1 refused: $MARK exists (FINAL was started); to continue a stopped phase 1 set FINAL_RESUME=1"; exit 1; }
      [ -d "$R" ] && [ -n "$(ls -A "$R")" ] && { echo "phase 1 refused: $R is not empty"; exit 1; }
      FRESH="--fresh"
      echo "FINAL phase 1 started $(date -u +%FT%TZ) results $R binaries bin-$name* manifest sha256 $(shasum -a 256 "$H/../MANIFEST.sha256" 2>/dev/null | cut -d' ' -f1)" > "$MARK"
    fi
    run laneA.txt laneB.txt laneC.txt laneD.txt laneDR.txt laneDS.txt laneK1.txt laneK1R.txt laneK2.txt laneKA.txt laneKAR.txt laneKSTM.txt laneMC5M.txt laneSTM.txt --workers 2 $FRESH --skip -pb- ;;
  2) [ -e "$MARK" ] || { echo "phase 2 refused: no $MARK (run phase 1 first)"; exit 1; }
     run laneC.txt laneSTM.txt --workers 1 --only -pb- ;;
  3) [ -e "$MARK" ] || { echo "phase 3 refused: no $MARK"; exit 1; }
     run laneCTLKA.txt laneCTLD.txt --workers 2 ;;
  4) [ -e "$MARK" ] || { echo "phase 4 refused: no $MARK"; exit 1; }
     run laneKAH.txt --workers 2 ;;
  *) echo "usage: run_final.sh <1|2|3|4> <results dir> [name]"; exit 2 ;;
esac
