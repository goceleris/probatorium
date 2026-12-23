# DECLARATION ITM98KA, ADDENDUM 2 (23 Dec 2026): the smoke

Run 51404927383 (ITM98KASMOKE-r1, dispatched 18:18:29Z, ended 18:34:42Z), read with itm98ka-read-v3.py after v3 and ADDENDUM1 were committed.
SMOKE: STANDS. Every window read (8 of 8: 2 blocks x 2 arms x 2 hosts), no alarm, no failure line, no failed request in any arm
(change cycle set 2,140,206 ok / 0 on msr1 and 5,916,377 / 0 on msa2; main none and up sets 0 failed).
Forced switches landed: 8 up and 8 down per host (32 in all). Movement during the hold: down switches moved all 496 connections
(joined and left); up switches joined 496 (msr1) and 463 (msa2), left 427 and 314 (connections mid-request stay until they finish).
Time per window: change 20 to 23 s (8 forced switches), main 29 to 32 s (12 rounds), about 2.4 s a round; a run window is 200 rounds
(change) or 260 (main) = about 8 to 11 minutes, under the 18-minute limit. So ITM98KA-r1 may be dispatched as declared.
