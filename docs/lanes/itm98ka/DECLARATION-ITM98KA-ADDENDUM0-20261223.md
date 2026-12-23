# DECLARATION ITM98KA, ADDENDUM 0 (23 Dec 2026, before any cluster data): printing only; the reader is v2

ADDENDUM 1 stays reserved for the smoke record, as the declaration says. This addendum changes no verdict rule, no threshold, no plan, no pin and no test file. It names `itm98ka-read-v2.py` as the reader of this lane. `itm98ka-read-v1.py` is superseded and kept.

v2 adds, all printed and none of them part of the verdict:
- The A/A band: per host, failing switch rounds by block, for main's no-switch control and for the change's cycle set, all classes together and per class. Main's blocks against each other are the band. A band of zeros is a valid band.
- Movement during the hold: per host and direction, over landed switches, the connections that joined the incoming engine between the switch call and the end of the hold (`conns_new_hold - conns_new`), and those that left the outgoing one. This is the only evidence that idle keep-alives really moved between epoll and io_uring; Docker cannot show it.
- The change's up direction split into the standby-build switch (k=0) and the later resume switches (k>0). Main's up-only set only ever does the build switch, so its count compares with k=0.
- Each decision line names its control (main with no switch).
- A line that cannot be parsed is reported and exits 2 (NOT JUDGEABLE), never 1 (FAIL).

What the verdict counts, against what was asked. The request was to report failures by whether the connection was open across a switch. The FAIL lines do not carry the switch count at the connection's dial, so no reader can split them that way. The verdict therefore counts every failure in a switch round, redials included. A redial only ever follows a failure already counted on the same connection slot. So the superset can raise a class's count, but no FAIL can come only from connections that did not cross a switch.
