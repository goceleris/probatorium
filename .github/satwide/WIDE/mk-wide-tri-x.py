#!/usr/bin/env python3
"""mk-wide-tri-x.py (a copy of mk-wide-repeat-ep2.py for the loop-count split) HOST CELL[,CELL...]. Original text: mk-wide-repeat.py HOST ENGINE CELL[,CELL...]: the link-order repeat queue of the flagged cells of one engine (ENGINE ad, ep or io). v1.5.11 and main,
4 link orders on msa2-server and 8 on msr1, three windows. Never overwrites."""
import os, sys

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import wide_common_x as wc  # copy: the three-arm loop-count split on msr1 epoll

if len(sys.argv) != 3 or sys.argv[1] != "msr1":
    sys.exit("usage: mk-wide-tri-x.py msr1 CELL[,CELL...]: the three-arm loop-count split (v1.5.11, main, main with Workers 12), epoll only")
wc.write_tri(sys.argv[1], sys.argv[2].split(","))
