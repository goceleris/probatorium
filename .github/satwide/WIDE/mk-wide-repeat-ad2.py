#!/usr/bin/env python3
"""mk-wide-repeat.py HOST ENGINE CELL[,CELL...]: the link-order repeat queue of the flagged cells of one engine (ENGINE ad, ep or io). v1.5.11 and main,
4 link orders on msa2-server and 8 on msr1, three windows. Never overwrites."""
import os, sys

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import wide_common_ad2 as wc  # copy: msa2 seeds 5..8 (SATXamd64-rep-ad2)

if len(sys.argv) != 4 or sys.argv[1] not in wc.HOSTS or sys.argv[2] not in wc.ENGINES:
    sys.exit(__doc__)
wc.write_repeat(sys.argv[1], sys.argv[2], sys.argv[3].split(","))
