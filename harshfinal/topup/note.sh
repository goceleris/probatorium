#!/bin/bash
# usage: note.sh --print | note.sh <MASTER.md>
# The one line a top-up of the host lists (mode topup without topup_list: topup/lists/<host>.runs.tsv, the 5 December lists) carries: their close-after
# and D-shape rows run without the control lanes and are read against the controls of the run the 5 December declaration names. A named list carries its
# controls (topup/expand.py controls) and gets no line.
#   --print      print the line (the plan step writes it to the job summary)
#   <MASTER.md>  put the line at the top of the assembled master table and of each round's MASTER-t<k>.md next to it, AFTER the assembler wrote them (the
#                frozen assembler is not touched); a file that already starts with the line is left as it is. A missing file is skipped.
set -euo pipefail
LINE="Close-after and D-shape rows of this topup are read against the controls of the run named in the 5 Dec declaration (TOPUP-DECLARATION-20261205.md); they are not a verdict by themselves."
case "${1:-}" in
  --print) printf '%s\n' "$LINE" ;;
  '') echo "usage: note.sh --print | note.sh <MASTER.md>" >&2; exit 2 ;;
  *)
    m=$1
    for f in "$m" "$(dirname "$m")"/MASTER-t*.md; do
      [ -f "$f" ] || continue
      [ "$(head -n 1 "$f")" = "$LINE" ] && continue
      { printf '%s\n\n' "$LINE"; cat "$f"; } >"$f.note.$$"
      mv "$f.note.$$" "$f"
    done
    ;;
esac
