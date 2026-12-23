# DECLARATION ITM98KA, ADDENDUM 1 (23 Dec 2026)

Written before any result of any run of this lane was opened (the smoke was dispatched at 18:18:29Z and had not been read). It changes
two reading rules found by an independent read of the test file and the reader (REVIEW-ITM98KA-SONNET-20261223.md), and names the
reader that implements them. The test file, the plan, the queue lines and the pins do not change.

1. **The control counts come from kept blocks only.** The declaration said "Failures are read from every log, whether or not the window
   is read". That stays true for the CHANGE. For the CONTROL (main, no forced switch) the counts and rounds are now taken only from
   windows of blocks that are read (both arms). A failure of main in a dropped window can no longer excuse a failure of the change
   (turning a FAIL into SHARED WITH MAIN).
2. **SMOKE: STANDS requires no failure at all in either arm**, failures before a server's first switch included (the declaration says the
   smoke shows no change failure; the v2 reader ignored failures before the first switch).

Reader: `itm98ka-read-v3.py` (sha256 in its sidecar), synthetic test `itm98ka-synth-test-v3.py` (all cases pass, two new: a main failure
in a dropped window; a change failure before the first switch in a smoke). v2 and v1 stay on file, superseded.

Stated, not changed (read findings the lead leaves as declared): a hung busy or think request is filed some rounds late, so late in a
server's life an up-switch hang can show under "down" (the failure is still counted); a crash or OOM of the test binary is seen only as a
voided window unless it leaves a CRASH line; a main crash on a host cancels the change-crash FAIL there; the same run directory given
twice doubles the sample (the lead gives each run once); movement of connections between engines is printed and not required: the smoke
is where the hand-off is checked.

CHG pin: 8c37ef3a. The PR head 7302091d adds only #1780's `handler.go` hunk, its tests and comment lines; the engine, conn and adaptive
code compiles identically (OBJDUMP-aa8fb3a1-vs-8c37ef3a-20261223).
