# Unmatched requests and HTTP/2 response fields: cost of celeris #1690 and #1697 in v1.6.0, and of #1713

Measured on the benchmark cluster, amd64 (msa2-server) and arm64 (msr1), on 12 and 13 Dec 2026. Part 1 (celeris #1690, the unmatched chain is adaptive under the sync default) is measured in the probatorium runs [49028207617](https://github.com/goceleris/probatorium/actions/runs/49028207617) (amd64 cells), [49035316806](https://github.com/goceleris/probatorium/actions/runs/49035316806) (arm64 cells), [49046381113](https://github.com/goceleris/probatorium/actions/runs/49046381113) (amd64, with a layout control), [49061363751](https://github.com/goceleris/probatorium/actions/runs/49061363751) (arm64 repeat), [49044432702](https://github.com/goceleris/probatorium/actions/runs/49044432702) (go-benchmark of the unmatched request path) and [49100839847](https://github.com/goceleris/probatorium/actions/runs/49100839847) (router lookup go-benchmark). Part 2 (celeris #1697, no connection-specific response fields over HTTP/2) is measured in [49065292485](https://github.com/goceleris/probatorium/actions/runs/49065292485) and [49050131787](https://github.com/goceleris/probatorium/actions/runs/49050131787) (go-benchmarks of the encoder) and in [49052465145](https://github.com/goceleris/probatorium/actions/runs/49052465145) (amd64) and [49056500255](https://github.com/goceleris/probatorium/actions/runs/49056500255) (arm64), the cluster cells. Part 3 (celeris #1713, no connection-specific response fields over HTTP/2 on the std engine) is measured in [49140218033](https://github.com/goceleris/probatorium/actions/runs/49140218033) (go-benchmark of the std engine's HTTP/2 response write). Every figure below, except the server-CPU figures, is copied from the read file of its run or from the files listed with it (the file names are listed at the end); no figure is computed on this page: every difference and percentage is the one the read prints, except those of the server-CPU figures, which are re-derived from the raw samples of the runs listed above. The server-CPU figures on this page use the in-window statistic, corrected on 14 December 2026 ([probatorium #625](https://github.com/goceleris/probatorium/pull/625)).

The measured changes are celeris #1690 (merged as f17b4a73), celeris #1697 (merged as f7139a58) and celeris #1713 (merged as 3d116843 on 13 Dec 2026; measured before the merge on its head 4f717adc against main f17b4a73).

## Part 1: celeris #1690, the unmatched chain under the sync default

### What the change does
A request that no route matches (a 404, a 405, the automatic OPTIONS answer) runs the global middleware and any NotFound or MethodNotAllowed handler. When the server has at least one Async route and the default is sync, and the chain runs more than the built-in answer (a global middleware, or a custom NotFound or MethodNotAllowed handler), that chain is now adaptive: it runs inline until a run blocks, then it goes to the worker pool (for 5 s). A run moves it on any of three rules:
- a per-loop budget: 10 ms of slow runs (a slow run is one over 300 us) within 100 ms on one worker;
- one run of 10 ms or more;
- 8 slow runs in a row (one count for the whole server).

HTTP/2 streams carry no worker id, so on HTTP/2 the budget is one for the whole server; the std engine shares one slot too. Under the sync default, a server without an Async route, and a matched route, do not take this path.

Two other designs were measured and not shipped; their figures are not on this page (read files READ-ROWS56A2R6amd64-r1-20261212.txt, READ-ROWS56A2R6arm64-r1-20261213.txt, READ-ROWS56A2R6REParm64-r1-20261213.txt, READ-ROWS56amd64-r2-20261212.txt, READ-ROWS56arm64-r2-20261212.txt and READ-ROWS56amd64-r3-20261212.txt).

### What was measured
- Cluster cells, one fixed set of arms in each run, three windows per arm. The figure of an arm is the median of its three windows. The reads print the loop count of the server: 16 on amd64, and 8 on arm64 for the arms of the tables (12 on arm64 for the v1.5.11 arm).
  - The unmatched cell (`r56-miss`): HTTP/1.1, sync default, a server with an Async route and a global middleware, a 404-heavy load (every request matches no route; the server's NotFound handler answers it with status 200). The reads print the served requests: the response body is 13 bytes per request, with 0 errors and 0 connect errors, on every arm and window that was read.
  - The matched-route control (`get-simple`): the same server, a request that matches a route.
  - The HTTP/2 unmatched cell (`r56-miss-h2`): a 404-heavy HTTP/2 load, `AsyncHandlers` on, no control arm.
- Arms: base is #1689's head (the arm called r5 in the reads; #1689 is merged), twin is the base build run a second time (the A/A arm), A2 is the code of #1690, v1.5.11 is the tag. The layout control (run 49046381113, amd64; called A2L in the read) is, in the read's words, "A plus dead code and data placed as A2's". A is a design that was not shipped and that runs its own timing code on every unmatched request, so the control's rate includes that code and is not only layout. The control does not carry A2's own frame inside one function nor its data sections. In runs 49028207617, 49035316806 and 49061363751 the base, the twin, A2 and v1.5.11 ran in the same run, so each ratio comes from one run.
- Rate is requests per second. A cell reads CLEAR when the change is within the band, and COST when it is slower than the base by more than the band; the band is the larger of 2 % and the twin's spread, so it is 2.00 % unless a table says otherwise. Server CPU is CPU per request on the server, median of the windows.
- A go-benchmark of the request path alone (run 49044432702): no engine, the router's request path, 12 observations per arm and per host, base, twin and A2, five rows (below).
- A go-benchmark of the router lookup (run 49100839847): 14 rows per host, 12 observations per arm, arms base (A, celeris main b689384c, which has neither #1690 nor #1697), the same build again (B, the twin), the #1690 code (C) and a data-layout control (D) that carries C's router struct and none of C's code (D controls the data layout only, not the placement of the text).

### What was not measured
- A false promotion caused by the runs of other HTTP/2 streams on the shared slot (the one budget slot of the whole server). It is possible there and was not measured.
- A second, independent window order on arm64. The arm64 repeat (run 49061363751) used the same window order as the first arm64 run (run 49035316806) without the first version of the change, so the two arm64 readings are one plan read twice, not two orders. The repeat did not read the HTTP/2 cell: the read states `NOT JUDGED` for it, with 0 windows.
- A reason for the amd64 difference between runs. The A2 cell read -3.32 % in run 49028207617 and -1.02 % in run 49046381113. In run 49046381113 the layout control moved the cell by about as much as A2 (control -1.78 %, A2 -1.02 %), and the read's placement answer for A2 is `NOT ANSWERED` (A2 against the control +0.77 %, band 2.00 %), so that run does not separate A2's cost from layout. Run 49028207617 had no layout control of its own, so its -3.32 % is not placed. The control also runs A's timing code and does not carry A2's own frame inside one function nor its data sections.
- A layout control for A2 on arm64: there is none, so the arm64 unmatched COST (-4.84 %, -3.91 %) is not separated from layout.
- The v1.5.11 arm in the layout-control run: it has none, so that run gives no figure against v1.5.11.
- The p99 on arm64: it is not usable in these runs, because the twin moved by -18.23 % in run 49035316806 and by -36.07 % in run 49061363751.
- A server without an Async route has no cluster cell here. In the go-benchmark the `plain-404` row (sync default, no Async route, unmatched) reads -2.2 % on amd64 and +0.2 % on arm64 against the base, and the read prints it as not judged (the amd64 figure is outside the 2.0 % band, on the faster side). The basis for saying that matched requests and requests on a plain server show no cost beyond the 2.0 % band is the deciding rows of the router lookup run (`hs-miss`, the other `hs` rows and `as-matched`, all CLEAR on both hosts) and the matched-route control of the cluster runs (CLEAR in all four).
- A router lookup row for a shared prefix and a row for a nested route with two parameters: the router lookup run has neither.
- The placement of the text in the router lookup run: D controls the data layout only, and the binary of C also carries the test files that #1690 added, which A and D do not.
- The go-benchmarks run on one CPU (one goroutine) with no engine and no network; the cluster cells are the only measurements with an engine.
- On arm64 the v1.5.11 arm runs 12 loops against 8 for the others, so A2 against v1.5.11 on arm64 compares across loop counts.
- The cost of a slow unmatched run, that is, of the budget updates (atomics) that a slow run performs. How long a blocking unmatched chain holds a worker, with and without the change, is not part of these reads.

### Result: the unmatched cell, rate (HTTP/1.1, requests per second)

| host | run | base | A2 | A2 against base | read verdict | v1.5.11 | A2 against v1.5.11 | twin against base |
|---|---|---|---|---|---|---|---|---|
| amd64 | 49028207617 | 1038451 | 1003995 | -3.32 % | COST | 1029280 | -2.46 % | +0.60 % |
| amd64 | 49046381113 | 1040306 | 1029656 | -1.02 % | CLEAR | not in this run | not in this run | -0.43 % |
| arm64 | 49035316806 | 470574 | 447794 | -4.84 % | COST | 468850 | -4.49 % | +0.18 % |
| arm64 | 49061363751 | 470349 | 451970 | -3.91 % | COST | 472395 | -4.32 % | +0.15 % |

Notes on the table:
- In run 49046381113 the layout control read 1021784 req/s, -1.78 % against base (CLEAR for rate; its p99 read WORSE, +2.22 %, band 2.00 %). The twin read -0.43 %.
- In run 49061363751 the first window of A2 read 318111 req/s and the other two 451970 and 453111; the figure of the table is the median.
- A diagnostic build (A2 plus a log line at each promotion, a different binary, not judged) logged 0 promotions in the three amd64 windows of run 49028207617, and 3 and 5 promotions in the second and third arm64 windows of run 49035316806 (all by the budget rule; 2 and 3 of them inside the measured interval), the release lines show holds of 5 s. Its rates are not a comparison and are not given.

### Result: the unmatched cell, server CPU per request (ns, median)

| host | run | base | A2 | A2 minus base | twin minus base |
|---|---|---|---|---|---|
| amd64 | 49028207617 | 13271 | 13439 | +168 | -107 |
| amd64 | 49046381113 | 13176 | 13580 | +404 | -78 |
| arm64 | 49035316806 | 17545 | 18437 | +892 | -43 |
| arm64 | 49061363751 | 17534 | 18282 | +748 | -25 |

In run 49046381113 the layout control read 13498 ns, +322 ns against base.

### Result: the unmatched cell, p99 on amd64 (microseconds)

| run | base | A2 | A2 against base | read verdict | twin against base |
|---|---|---|---|---|---|
| 49028207617 | 511.2 | 541.2 | +5.86 % | COST | -0.25 % |
| 49046381113 | 508.2 | 516.9 | +1.71 % | CLEAR | +0.35 % |

In run 49028207617 the p99 of A2 read +5.54 % against v1.5.11. The p99 on arm64 is not given (see above).

### Result: the matched-route control (get-simple)

| host | run | base | A2 | A2 against base | read verdict | A2 against v1.5.11 |
|---|---|---|---|---|---|---|
| amd64 | 49028207617 | 1041783 | 1053210 | +1.10 % | CLEAR | +1.06 % |
| amd64 | 49046381113 | 1039125 | 1046421 | +0.70 % | CLEAR | not in this run |
| arm64 | 49035316806 | 502875 | 503215 | +0.07 % | CLEAR | +1.89 % |
| arm64 | 49061363751 | 499473 | 500788 | +0.26 % | CLEAR | +3.64 % |

The matched route did not move in any run (the read prints `MATCHED CONTROL A2: CLEAR` for each).

### Result: the HTTP/2 unmatched cell (r56-miss-h2)

| host | run | base | A2 | A2 against base | read verdict | v1.5.11 | A2 against v1.5.11 | twin against base | server CPU, A2 minus base |
|---|---|---|---|---|---|---|---|---|---|
| amd64 | 49028207617 | 602512 | 595919 | -1.09 % | CLEAR | 594636 | +0.22 % | -1.59 % | -855 ns |
| arm64 | 49035316806 | 380718 | 515273 | +35.34 % | CLEAR (better than the band) | 438553 | +17.49 % | -1.90 % | -6091 ns |

On amd64 the p99 of A2 read 833.0 us against 863.7 us for the base (-3.56 %, band 3.44 %). On arm64 the base arm itself read 13.19 % below v1.5.11 in the same run (380718 against 438553 req/s). The page does not read the arm64 figure as a gain of the change: the base arm is the one that sits low here. On the same host and cell, in the earlier run [49015216664](https://github.com/goceleris/probatorium/actions/runs/49015216664) (read file READ-ROWS56arm64-r2-20261212.txt, #1689's head against main), the rate read -10.91 % with its own placement control at -10.15 %, and the read's verdict was PLACEMENT. The arm64 repeat did not read this cell.

### Result: the go-benchmark of the unmatched request path (run 49044432702)

ns per request, median of 12 observations. Base against A2; the differences are the ones the read prints (from unrounded medians). The twin's spread is inside the 2.0 % band on every row (the largest is +1.7 %, `row6-routeasync` on arm64). Allocations are the same on all arms (192 B and 2 allocs on the unmatched rows, 0 on `row6-routeasync`, 232 B and 5 on `row6-matched`).

| row | what it runs | host | base | A2 | A2 minus base | A2 against base |
|---|---|---|---|---|---|---|
| row6-404 | sync default, one Async route, global middleware, a request no route matches | amd64 | 307.8 | 386.8 | +79.0 ns | +25.7 % |
| row6-404 | same | arm64 | 724.2 | 895.8 | +171.6 ns | +23.7 % |
| row6-routeasync | the dispatch question alone, same server | amd64 | 28.7 | 34.9 | +6.2 ns | +21.4 % |
| row6-routeasync | same | arm64 | 56.1 | 73.3 | +17.1 ns | +30.5 % |
| row6-matched | same server, a matched route | amd64 | 294.0 | 293.7 | -0.2 ns | -0.1 % |
| row6-matched | same | arm64 | 721.5 | 720.4 | -1.1 ns | -0.2 % |
| row5-404 | `AsyncHandlers` on, unmatched (timed on every arm already) | amd64 | 393.1 | 387.4 | -5.8 ns | -1.5 % |
| row5-404 | same | arm64 | 908.1 | 903.3 | -4.9 ns | -0.5 % |
| plain-404 | sync default, no Async route, unmatched | amd64 | 271.6 | 265.5 | -6.1 ns | -2.2 % |
| plain-404 | same | arm64 | 656.2 | 657.6 | +1.4 ns | +0.2 % |

The read marks `row6-404` as the row that decides and gives the verdict COST for it on both hosts (+79.0 ns, +25.7 % on amd64; +171.6 ns, +23.7 % on arm64); there is no control arm in this run.

### Result: the router lookup go-benchmark (run 49100839847)

Median ns of 12 observations per arm. The columns: A is the base, C the #1690 code, D the layout control. "C minus A" is the difference the read prints. The band is 2.0 % unless the last column says otherwise (`find-200-miss` on amd64: 3.2 %). The `find` rows call `router.find` alone (a 7-route tree, `small`, or a 200-route tree), no server, one goroutine. The `hs` rows run one request through `HandleStream` on a server without an Async route (static, param, catch-all, and a miss with the built-in 404). The `as` rows run the server of the cluster cells (global middleware, a NotFound handler, one Async route): `as-matched` is a matched route, `as-miss` an unmatched request, the row on which #1690 differs by design (it times the unmatched chain; the read marks it UNMATCHED and does not count it among the deciding rows).

amd64 (msa2-server; toolchain go1.27.5):

| row | A | C | C minus A | C against A | D against A | read verdict |
|---|---|---|---|---|---|---|
| find-small-static | 8.82 | 8.72 | -0.10 ns | -1.1 % | +0.0 % | CLEAR |
| find-small-param | 25.82 | 24.77 | -1.05 ns | -4.1 % | -0.1 % | CLEAR (faster than base beyond the band) |
| find-small-catchall | 46.05 | 47.69 | +1.64 ns | +3.6 % | -1.2 % | COST |
| find-small-miss | 18.56 | 18.94 | +0.38 ns | +2.0 % | +0.0 % | COST |
| find-200-static | 10.25 | 10.21 | -0.04 ns | -0.4 % | -0.1 % | CLEAR |
| find-200-param | 41.00 | 40.34 | -0.66 ns | -1.6 % | +0.6 % | CLEAR |
| find-200-catchall | 50.99 | 54.22 | +3.23 ns | +6.3 % | -0.5 % | COST |
| find-200-miss | 21.29 | 22.24 | +0.96 ns | +4.5 % | +0.1 % | COST (band 3.2 %) |
| hs-static | 274.60 | 271.25 | -3.35 ns | -1.2 % | -1.1 % | CLEAR |
| hs-param | 261.80 | 258.55 | -3.25 ns | -1.2 % | +0.4 % | CLEAR |
| hs-catchall | 301.70 | 287.70 | -14.00 ns | -4.6 % | -4.3 % | CLEAR (faster than base beyond the band) |
| hs-miss | 286.60 | 285.80 | -0.80 ns | -0.3 % | -0.5 % | CLEAR |
| as-matched | 292.15 | 291.25 | -0.90 ns | -0.3 % | -0.7 % | CLEAR |
| as-miss (unmatched) | 305.70 | 397.60 | +91.90 ns | +30.1 % | -3.2 % | COST (differs by design) |

arm64 (msr1; toolchain go1.27.5):

| row | A | C | C minus A | C against A | D against A | read verdict |
|---|---|---|---|---|---|---|
| find-small-static | 15.14 | 15.16 | +0.02 ns | +0.1 % | -0.1 % | CLEAR |
| find-small-param | 46.30 | 47.34 | +1.03 ns | +2.2 % | +0.4 % | COST |
| find-small-catchall | 99.94 | 101.60 | +1.66 ns | +1.7 % | -0.3 % | CLEAR |
| find-small-miss | 29.82 | 29.75 | -0.07 ns | -0.3 % | -0.1 % | CLEAR |
| find-200-static | 19.97 | 19.99 | +0.02 ns | +0.1 % | +0.0 % | CLEAR |
| find-200-param | 64.33 | 65.14 | +0.81 ns | +1.3 % | -0.1 % | CLEAR |
| find-200-catchall | 107.65 | 107.80 | +0.15 ns | +0.1 % | -0.4 % | CLEAR |
| find-200-miss | 37.00 | 37.27 | +0.27 ns | +0.7 % | +0.2 % | CLEAR |
| hs-static | 685.10 | 691.55 | +6.45 ns | +0.9 % | -2.4 % | CLEAR |
| hs-param | 628.25 | 631.45 | +3.20 ns | +0.5 % | -1.4 % | CLEAR |
| hs-catchall | 686.85 | 676.30 | -10.55 ns | -1.5 % | -2.4 % | CLEAR |
| hs-miss | 707.15 | 708.70 | +1.55 ns | +0.2 % | -0.6 % | CLEAR |
| as-matched | 727.55 | 735.40 | +7.85 ns | +1.1 % | -1.2 % | CLEAR |
| as-miss (unmatched) | 733.60 | 932.70 | +199.10 ns | +27.1 % | -1.2 % | COST (differs by design) |

Reading it:
- Five rows are slower than the base beyond the band: on amd64 `find-small-catchall`, `find-small-miss`, `find-200-catchall` and `find-200-miss`, on arm64 `find-small-param`. They are all bare `router.find` micro rows (+0.38 to +3.23 ns on amd64, +1.03 ns on arm64). `router.find` is not in the diff of #1690. The layout control D stayed inside the band on all five. The read's words for the four amd64 rows are: "COST here = C slower than base beyond the band and the data-layout control D not; A2's code or the placement of A2's text and test files, not separable by this run", and "SEPARATION: COST, D clear and C over D by more than the band". For the arm64 row the read prints the same COST sentence and "SEPARATION row find-small-param: IN BETWEEN, NOT SEPARATED".
- On arm64, C minus D (the code against the layout control) is above the band on two deciding rows: `hs-static` (+22.85 ns, +3.4 % of D; band 2.0 %: above the band) and `as-matched` (+16.85 ns, +2.3 % of D; band 2.0 %: above the band), while C against the base on these rows is CLEAR (+0.9 % and +1.1 %). On amd64 two other rows are faster than the base beyond the band: `find-small-param` (-4.1 %) and `hs-catchall` (-4.6 %, with the control at -4.3 %).
- Every whole-request row on a plain server (`hs`) and the matched row on the Async-route server (`as-matched`) is CLEAR on both hosts.
- Placement. In the disassembly of the test binaries of the three arms, `router.find` has the same instructions at the same offsets in the base and in the #1690 code (235 on amd64, 244 on arm64); the 4 (amd64) and 8 (arm64) instructions that differ are loads of the address of data, and the differences in the three functions it calls without inlining (`cleanPath`, `findRootCatchAll`, `search`; on arm64 two of them also differ in loads of `runtime.writeBarrier`, the same symbol with another page offset; the proof counts them as address-of-data loads or call targets), while the start of `find` moved, on amd64 from 0x972ae0 to 0x972b00 (32 to 0 modulo 64) and on arm64 from 0x4e1250 to 0x4e1290 (16 modulo 64 in both). The start of `find` in the layout control D is the base's (0x972ae0 and 0x4e1250), so D does not control the placement of `find`.
- Caveat: these binaries are laptop builds (`go test -c` cross-built with go 1.27.5), not the cluster's; the cluster job keeps no binaries, and the amd64 test binary of the base differs (sha256 b07de95c9ea13f89 on the laptop, 3cf44c90f5af3efb on the cluster).

## Part 2: celeris #1697, no connection-specific fields in an HTTP/2 response

### What the change does
An HTTP/2 response block no longer carries `connection`, `keep-alive`, `proxy-connection`, `transfer-encoding`, `upgrade`, or `te` with a value other than `trailers`, nor a field that a `connection` value names, in any letter case (RFC 9113, 8.2.2). The shipped shape is one pass over the block: each field passes a gate (an inline length test and a first-letter test) and only a name that can match gets the exact check; at the first forbidden field, what was written is discarded and the whole block is encoded again without the forbidden fields. A block with no such field never takes the second encoding. The pre-encoded fast path (a 200 with a known content type and a content length) does not run the changed code.

### What was measured
- The encoder alone, a go-benchmark (`BenchmarkHdr1695`, package `./internal/conn`, one CPU, 12 observations per arm and per host, median, interleaved by the job), in run 49065292485 for the shipped shape and in run 49050131787 for the first shape (a pass over the block to find a forbidden field, then the encode). Rows: `h3`, `h8`, `h16` are `:status` plus 3, 8 or 16 ordinary response headers; `route13` is the block of the cluster cell, 13 fields counting `:status`; `h3-conn`, `h8-conn`, `h16-conn` are the same blocks with the last header replaced by `connection: keep-alive`, the forbidden field placed last (the longest restart); `prefast` is a whole response on the pre-encoded path, which runs no changed code.
- Arms in run 49065292485: A is the base, B2 is the shipped shape, C2 is a control that is B2 with one line changed so that the gate never passes (nothing is filtered, no block is encoded again; it has the same function addresses as B2 on both architectures), D is the base again (the twin). "B2 minus C2" is the cost of the filter on top of the length test that the control still runs on each field; the two have the same function addresses.
- The tolerance rule: a row is inside when the difference between B2 and C2 is at most the larger of the row's noise (the twin's difference, |D - A|) and 1.0 ns. The read prints a two-sided and a one-sided reading; they give the same rows.
- LOSS rows: the read lists every row on which B2 is slower than the base by more than the row's noise (the floor, |D - A|), whatever the tolerance rule says; they are given below.
- The cluster cells of the first shape (runs 49052465145 and 49056500255): the `hdr1695-h2` cell, a header-heavy HTTP/2 response (13 fields with `:status`) on every request, three windows per arm, with a twin and a placement control; and two cells that run no changed code (`get-json-h2`, `get-simple`).

### What was not measured
- The cluster cell was not repeated for the shipped shape. The cluster figures below are those of the first shape.
- The go-benchmarks run one goroutine on one CPU, with no engine and no network.
- A forbidden field in the middle of a block. The forbidden-field rows put it last, the latest restart.
- The placement proof (same function addresses in B2 and C2) is a laptop cross-build, because the job keeps no binaries; it was not checked on the cluster's binaries.
- HTTP/1.1 is not part of #1697.

### Result: the shipped shape, a response with no forbidden field (run 49065292485)

ns per response, median of 12 observations. Tolerance is the larger of the row's noise and 1.0 ns.

amd64 (msa2-server):

| row | A (base) | B2 (shipped) | C2 (control) | D (twin) | B2 minus C2 | tolerance | B2 minus A | C2 minus A |
|---|---|---|---|---|---|---|---|---|
| h3 | 180.1 | 180.9 | 180.8 | 179.9 | +0.1 | 1.0 | +0.8 | +0.8 |
| h8 | 511.2 | 523.7 | 523.5 | 509.6 | +0.2 | 1.6 | +12.4 | +12.2 |
| h16 | 1028.5 | 1062.0 | 1056.0 | 1036.0 | +6.0 | 7.5 | +33.5 | +27.5 |
| route13 | 818.6 | 844.0 | 842.3 | 826.0 | +1.7 | 7.5 | +25.5 | +23.8 |
| prefast | 25.5 | 26.3 | 26.4 | 25.6 | -0.0 | 1.0 | +0.8 | +0.8 |

arm64 (msr1):

| row | A (base) | B2 (shipped) | C2 (control) | D (twin) | B2 minus C2 | tolerance | B2 minus A | C2 minus A |
|---|---|---|---|---|---|---|---|---|
| h3 | 395.6 | 398.4 | 396.1 | 395.8 | +2.3 | 1.0 | +2.8 | +0.5 |
| h8 | 1090.0 | 1084.0 | 1071.5 | 1083.0 | +12.5 | 7.0 | -6.0 | -18.5 |
| h16 | 2159.0 | 2125.5 | 2123.5 | 2151.5 | +2.0 | 7.5 | -33.5 | -35.5 |
| route13 | 1690.5 | 1670.5 | 1668.0 | 1690.0 | +2.5 | 1.0 | -20.0 | -22.5 |
| prefast | 60.1 | 60.7 | 60.6 | 60.2 | +0.0 | 1.0 | +0.5 | +0.5 |

What the read states:
- amd64: B2 minus C2 (the filter against its same-layout control) is inside the tolerance on every row. Nothing is measurable beyond the tolerance in that difference.
- arm64: B2 minus C2 is outside the tolerance, B2 slower, on `h3` (+2.3 ns, tolerance 1.0), `h8` (+12.5 ns, tolerance 7.0) and `route13` (+2.5 ns, tolerance 1.0); `h16` (+2.0 ns) and `prefast` are inside. The remainder is therefore +2.3 to +12.5 ns per HTTP/2 response on arm64. For scale, the base arm of the arm64 cluster cell (run 49056500255) spent 16982 ns of server CPU per request.
- B2 against the base (B2 minus A) is not the cost of the filter: the placement proof could not match the base's layout to B2's, so the difference mixes the change with the placement it brings. On amd64 C2 minus A, the control against the base, is close to B2 minus A (+12.2 against +12.4 on `h8`, +27.5 against +33.5 on `h16`). The read lists as LOSS rows (B2 slower than the base by more than the floor, whatever the tolerance rule says): on amd64 `h3` (+0.8 ns, floor 0.2), `h8` (+12.4, floor 1.6), `h16` (+33.5, floor 7.5), `route13` (+25.5, floor 7.5) and `prefast` (+0.8, floor 0.1); on arm64 `h3` (+2.8, floor 0.2) and `prefast` (+0.5, floor 0.1). On arm64 B2 is faster than the base on `h16` and `route13`, and on `h8` (-6.0 ns, which the read prints as not resolved against its floor of 7.0 ns).
- Every row has 0 B and 0 allocations per response on all arms.

### Result: a response that carries a forbidden field, field last (figures; not part of the tolerance rule)

ns per response, median of 12 observations; "minus A" is B2 minus the base, "minus C2" is B2 minus the control (the restart and the filtered pass). The base sends the forbidden field; B2 leaves it out. The read lists all six rows among its LOSS rows (B2 slower than the base by more than the floor): floors amd64 0.8, 2.5 and 7.0 ns, arm64 3.0, 3.0 and 10.0 ns for `h3-conn`, `h8-conn` and `h16-conn`.

| host | row | A | B2 | B2 minus A | B2 minus C2 |
|---|---|---|---|---|---|
| amd64 | h3-conn | 185.7 | 327.1 | +141.4 | +140.2 |
| amd64 | h8-conn | 538.3 | 1288.0 | +749.7 | +737.0 |
| amd64 | h16-conn | 1045.0 | 2761.5 | +1716.5 | +1689.0 |
| arm64 | h3-conn | 402.5 | 687.3 | +284.8 | +288.3 |
| arm64 | h8-conn | 1133.5 | 2490.0 | +1356.5 | +1371.5 |
| arm64 | h16-conn | 2181.5 | 5201.0 | +3019.5 | +3059.0 |

### Result: the first shape (run 49050131787), for comparison

This is the shape of #1697 before the one-pass change; it is not the shipped one. ns per response, median of 12 observations; "floor" is the twin's difference |D - A|. The first-shape read has no tolerance rule.

| host | row | A (base) | B (first shape) | C (control) | floor | B minus C | B minus A |
|---|---|---|---|---|---|---|---|
| amd64 | h3 | 179.9 | 198.9 | 192.2 | 0.3 | +6.6 | +19.0 |
| amd64 | h8 | 510.2 | 565.5 | 545.9 | 0.7 | +19.6 | +55.3 |
| amd64 | h16 | 1033.5 | 1129.0 | 1101.0 | 1.0 | +28.0 | +95.5 |
| amd64 | route13 | 822.2 | 902.4 | 877.8 | 0.2 | +24.6 | +80.1 |
| amd64 | h3-conn | 186.4 | 215.9 | 197.9 | 1.3 | +18.0 | +29.5 |
| amd64 | h8-conn | 537.1 | 833.9 | 581.5 | 2.1 | +252.4 | +296.7 |
| amd64 | h16-conn | 1051.5 | 1806.5 | 1120.0 | 2.5 | +686.5 | +755.0 |
| arm64 | h3 | 395.5 | 414.0 | 399.6 | 0.1 | +14.4 | +18.6 |
| arm64 | h8 | 1082.5 | 1125.0 | 1090.5 | 1.5 | +34.5 | +42.5 |
| arm64 | h16 | 2155.0 | 2180.0 | 2138.5 | 11.5 | +41.5 | +25.0 |
| arm64 | route13 | 1683.0 | 1726.5 | 1686.5 | 1.0 | +40.0 | +43.5 |
| arm64 | h3-conn | 402.6 | 426.8 | 407.3 | 2.4 | +19.5 | +24.2 |
| arm64 | h8-conn | 1130.0 | 1551.5 | 1133.0 | 0.0 | +418.5 | +421.5 |
| arm64 | h16-conn | 2177.0 | 3252.5 | 2161.5 | 7.5 | +1091.0 | +1075.5 |

### Result: the cluster cells, first shape (runs 49052465145 and 49056500255)

The cell `hdr1695-h2` sends a header-heavy HTTP/2 response (13 fields with `:status`) on every request. Rate is requests per second, median of three windows; "twin" is the base build run twice.

| host | run | base | first shape | against base | twin against base | control against base | read verdict (rate) |
|---|---|---|---|---|---|---|---|
| amd64 | 49052465145 | 604129 | 598541 | -0.92 % | -2.72 % | -0.96 % | CLEAR (band 2.72 %) |
| arm64 | 49056500255 | 468760 | 449706 | -4.06 % | -3.58 % | +1.83 % | COST (band 3.58 %) |

- The reads' host verdicts for the first shape are: "PR 1697 on msa2-server: NOT CLEAR (hdr1695-h2: COST; get-json-h2: PLACEMENT; get-simple: CLEAR)" and "PR 1697 on msr1: NOT CLEAR (hdr1695-h2: COST; get-json-h2: CLEAR; get-simple: CLEAR)". PLACEMENT is the reader's word for a cell where the control moved as the change did.
- p99, amd64: 676.9 us for the base, 856.6 us for the first shape (+26.55 %), and the twin moved +26.40 % (the read verdict is COST for p99, band 26.40 %). p99, arm64: 702.5 us to 757.8 us (+7.87 %), twin +26.38 %, CLEAR.
- Server CPU per request: amd64 base 11459 ns, first shape 12107 ns (+648 ns; twin +566, control +191). arm64 base 16982 ns, first shape 17046 ns (+64 ns; twin +124, control -134).
- The cells that run no changed code: `get-json-h2` (pre-encoded block) rate against base -2.65 % on amd64 with its control at -2.65 % (the read verdict is PLACEMENT) and -1.98 % on arm64 (CLEAR); `get-simple` (HTTP/1.1) +0.32 % on amd64 and +0.19 % on arm64 (CLEAR).
- These cells were not repeated for the shipped shape.

## Part 3: celeris #1713, the Std engine HTTP/2 response fields

celeris [#1713](https://github.com/goceleris/celeris/pull/1713) (Refs [#1712](https://github.com/goceleris/celeris/issues/1712)) was merged as main 3d116843 on 13 Dec 2026. That commit is the squash of 9066eeb3, which is 4f717adc with main merged into it; the merge changed none of #1713's own files (each of the eleven has the same content in 4f717adc, 9066eeb3 and 3d116843). The figures below were measured on 4f717adc against main f17b4a73, before the merge.

### What the change does
On the std engine, over HTTP/2, the response fields that RFC 9113 section 8.2.2 forbids are now left out of the handler's response fields before they reach Go's HTTP/2 server: `connection`, `keep-alive`, `proxy-connection`, `transfer-encoding`, `upgrade`, `te` with a value other than `trailers`, and a field that a `connection` value names (RFC 9110 section 7.6.1). Before the change the handler's fields were copied as they are. Go's HTTP/2 server removes `Connection` on its own (and acts on it with a GOAWAY when its first value is exactly `close`) and removes `Transfer-Encoding` unless the value is `trailers`, and passes the others through; this is what #1713 and issue #1712 say (the exact-value detail is in the issue), and it is the code of Go 1.27.4 that was read.

How the copy is done: `AddH2ResponseFields` (`internal/engine/std/bridge.go`) runs one loop that looks for a forbidden field and adds nothing. Each field passes a gate (a length test and a first-letter test, inlined), and only a name that can match gets the exact check. A response with no forbidden field then has its fields added by a second loop, the same Add loop as before. At the first forbidden field the looking stops and a filtered loop adds the fields once, leaving out the ones `OmittedOverH2` names, in place of the second loop. This is the look-first shape that Part 2 calls the first shape for the native encoder, not the one-pass shape the native engines ship. The classification is the one the native engines have used since #1697: its functions moved from `internal/conn` to `internal/protocol/h2/stream` and were exported, and `internal/conn` calls them by the new name (the native encoder changed by the package name only).

Six places copy the handler's fields, and each now reads `if s.ProtoMajor() == 2 { AddH2ResponseFields(...) } else { the old loop }`: `WriteResponse` and `WriteHeader` in `bridge.go`, `streamHeader` in `detached_writes.go`, and in `stdlib.go` (`celeris.ToHandler`) `WriteResponse`, the guarded `WriteResponse` and `WriteHeader`. Only the handler's fields are filtered, not the writer's own header map.

The behaviour change, as the diff and its tests show it:
- A handler's own `Connection: close` (the value `close`) over HTTP/2, on the std engine (and on `ToHandler`), used to reach Go's HTTP/2 server and end the connection with a GOAWAY. It is now dropped like every other connection field, as on the native engines since #1697: the response is delivered, no GOAWAY follows, and the next stream on the connection is served (the test checks that no GOAWAY follows within 400 ms).
- The `Connection: close` that the bridge sets itself over HTTP/2 (the GOAWAY of a drain, #878) is not among the handler's fields and is unchanged. A test (`TestH2CDrainGoAwayWithHandlerConnectionFields1712`) checks that the drain GOAWAY is still sent when the handler writes connection fields.
- HTTP/1 is unchanged: it runs the old loop, behind the protocol test.

### What was measured
- A go-benchmark of the std engine's HTTP/2 response write, `BenchmarkStdH2Cost`, package `./internal/engine/std`, run 49140218033 (workflow Celeris Stress, branch `stress/gobench-20261205`, created 2026-12-13T17:24:28Z, completed at 17:45:41Z by GitHub's record; the dispatcher ended at 17:50:35Z). One iteration calls `(*stdResponseWriter).WriteResponse` directly, with no server and no socket: a stream of the row's protocol, a response writer that discards what it is given and keeps its header map, the header map cleared before every call, a 27-byte body, and the fields as `Context.Blob` hands them to a writer (`content-type`, `content-length`, then the handler's own fields; no pseudo-header, because the writer receives the status as an argument). One CPU, 12 observations per arm and per host, median, interleaved by the job (12 blocks, every arm once per block, one process of the arm's pre-built test binary per observation, `-benchtime=1s`). The read prints `integrity: OK` for both hosts: 12 files and 12 observations per arm and row, the field count, the header bytes and the protocol of every row as the declaration fixed them, one test-binary sha256 for A and D, and B and C unlike A.
- Arms:

| arm | what it is | commit |
|---|---|---|
| A | base: main f17b4a73 plus the benchmark file | 9ddccd60 |
| B | #1713 head 4f717adc plus the same benchmark file | 5fbbb695 |
| C | same-placement control: B with the pass-1 screen compiled in at its place but run zero times (its range is `headers[:min(uint(len(os.Args))>>20, uint(len(headers)))]`, always empty), so what runs is the old Add loop | 11664dc7 |
| D | twin of A: the same commit and the same test binary | 9ddccd60 |

  The same `go 1.27.5` line is set in `go.mod` on every arm (main's own is 1.27.4). The benchmark file names no symbol that #1713 adds, so the same file builds on every arm.
- Rows. Judged: `h3`, `h8`, `h16` (HTTP/2, 3, 8 and 16 fields in the slice, none of them forbidden) and `route13` (HTTP/2, the 12 fields of the cluster route `GET /hdr1695`; 13 on the wire with `:status`). Forbidden-field rows, given and not judged: `h3-conn`, `h8-conn`, `h16-conn` (as `h3`, `h8`, `h16` with the last field replaced by `connection: keep-alive`). CHECK rows: `h8-h1` (HTTP/1, the fields of `h8`: the protocol test fails and the old loop runs, so this is the path the change leaves as it was; against A it adds the protocol test) and `ctl-upg` (`isH2CUpgrade` on five request fields, code that the change does not touch and no other row calls).
- The tolerance rule, as the declaration fixed it before the run and the read applies it: the floor of a row is the twin's difference, |D minus A|; the tolerance of a row is the larger of its floor and 1.0 ns; a judged row is a LOSS when B is slower than C by more than its tolerance (one-sided: B faster than C is not a LOSS). The criterion holds only when no judged row is a LOSS on either host. The reader encodes this rule and no other threshold.
- What B minus C is on the judged rows: no name of the judged rows (`h3`, `h8`, `h16`, `route13`) or of `h8-h1` passes the gate, so no judged row calls the exact check. So what B minus C is meant to contain on the judged rows is the inlined per-field gate test and the looking loop's own iteration, plus any effect of the plain loop's different alignment (see below). The exact check, the restart and the filtered loop run only on the three `-conn` rows; the plain loop runs on every row in C, and in B on every row except the `-conn` rows, where the filtered loop runs in its place.
- What B minus C does not contain: the call of `AddH2ResponseFields` (not inlined), the protocol test in `WriteResponse` and the set-up of the loop are in C as well as in B. They are in C minus A, together with the placement, and C minus A is printed and not judged.
- The placement proof, on the test binaries cross-built on a laptop (go1.27.5, linux amd64 and arm64): B against C has no text symbol at another address among the common ones on either architecture (11,225 common on amd64, 11,157 on arm64). `AddH2ResponseFields` is 998 bytes in B and 999 bytes in C on amd64 at the same address (the same 32-byte slot), and 800 bytes in both on arm64. A and D are byte-identical. A against B cannot be matched: on amd64 9,263 of 11,178 common text symbols are at another address, on arm64 9,239 of 11,110. B minus A therefore mixes the change with the placement it brings, which is the reason for C.

### What was not measured
- `celeris.ToHandler` is not measured. A benchmark run takes one package, and `toStdlibResponseWriter` is in the root package, which the std test binary does not link. `ToHandler` calls the same exported function behind the same protocol test (three of the six call sites); what the rows measure of it is that shared function, not its call sites nor its placement in the root test binary.
- No cluster cell (request rate with an engine and a network) was run for the Std change. The go-benchmark runs one goroutine on one CPU, with a discarding writer, no socket, no Go HTTP/2 framing, no HPACK and no goroutine hand-off. `http.Header.Add` (an allocation and a canonical key per field) is expected to be most of what each row costs (the declaration's reasoning; no profile was taken) and is the same on every arm, so it is also expected to be most of the noise: the floor of a row is what the twin shows. The share of the filter in a real Std HTTP/2 response is not measured.
- `route13` has 12 fields in the slice, not 13: the std writer never receives `:status`, and a thirteenth field would be one that no request produces.
- The control is not the same as B inside `AddH2ResponseFields`. Every function sits at the same address in B and C, but the head of the plain loop (the loop that both arms run) sits 17 bytes later in C on amd64 (+276 in B, +293 in C) and 16 bytes later on arm64 (+224 in B, +240 in C), with other registers and stack slots, a frame of 0x98 in B and 0x88 in C on amd64, and two padding NOPs in C's copy on amd64 (66 instructions against 64). A tie is not claimed for that loop: any effect of its alignment is inside B minus C, in either direction.
- C pays part of the change too (the call, the protocol test, the loop set-up), so B minus C leaves that part out; B minus A is the whole change plus the placement and cannot be separated from it.
- The placement proof is a laptop cross-build with `CGO_ENABLED=0`. The job builds on the hosts and keeps no binary (only its sha256), so the proof was not checked on the cluster's binaries.
- A forbidden field in the middle of a block. The `-conn` rows put it last, the latest restart.
- A handler with more than 16 fields: it pays more of the same per-field cost.
- A repeat of the run: this is one run, and none was declared or read. The read checks the hosts' toolchain from the job's host-facts files and prints a NOTE only for a version other than go1.27.5; it prints none, and the files show go1.27.5 on both hosts.
- The `-conn` rows are the figures of a response that carries a forbidden field, which is malformed on the wire today; their restart is quadratic in the number of fields. They are given and are not part of the criterion.

### Result: a response with no forbidden field (run 49140218033)

ns per response, median of 12 observations. The floor is |D minus A|; the tolerance is the larger of the floor and 1.0 ns. "read" is the read's word for B minus C against the tolerance (LOSS: B slower than C by more than the tolerance). `h8-h1` and `ctl-upg` are CHECK rows: the read never calls them a LOSS. The B minus A and C minus A columns carry the placement and are not judged. "B minus C per field" is the read's figure, B minus C over the number of fields in the slice, given for information.

amd64 (msa2-server):

| row | role | A | B | C | D | floor | tolerance | B minus C | B minus C per field | read | B minus A | C minus A |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| h3 | judged | 234.1 | 227.1 | 223.9 | 233.2 | 0.9 | 1.0 | +3.2 | +1.07 | LOSS | -7.0 | -10.2 |
| h8 | judged | 511.8 | 509.2 | 505.0 | 511.6 | 0.2 | 1.0 | +4.2 | +0.52 | LOSS | -2.6 | -6.8 |
| h16 | judged | 1178.0 | 1213.0 | 1198.5 | 1192.5 | 14.5 | 14.5 | +14.5 | +0.91 | within tolerance | +35.0 | +20.5 |
| route13 | judged | 905.0 | 908.2 | 903.1 | 904.3 | 0.7 | 1.0 | +5.2 | +0.43 | LOSS | +3.2 | -1.9 |
| h8-h1 | check | 511.8 | 499.6 | 498.1 | 511.7 | 0.1 | 1.0 | +1.6 | +0.20 | CHECK ROW OUTSIDE | -12.1 | -13.7 |
| ctl-upg | check | 16.4 | 16.5 | 16.5 | 16.5 | 0.0 | 1.0 | -0.0 | -0.02 | within tolerance | +0.1 | +0.1 |

arm64 (msr1):

| row | role | A | B | C | D | floor | tolerance | B minus C | B minus C per field | read | B minus A | C minus A |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| h3 | judged | 442.6 | 442.0 | 441.9 | 441.6 | 1.1 | 1.1 | +0.2 | +0.07 | within tolerance | -0.6 | -0.8 |
| h8 | judged | 1002.5 | 1007.0 | 999.7 | 1002.0 | 0.5 | 1.0 | +7.3 | +0.91 | LOSS | +4.5 | -2.8 |
| h16 | judged | 2192.0 | 2190.5 | 2175.5 | 2188.5 | 3.5 | 3.5 | +15.0 | +0.94 | LOSS | -1.5 | -16.5 |
| route13 | judged | 1728.5 | 1727.5 | 1726.0 | 1724.5 | 4.0 | 4.0 | +1.5 | +0.12 | within tolerance | -1.0 | -2.5 |
| h8-h1 | check | 998.6 | 1007.5 | 1017.5 | 1001.5 | 2.9 | 2.9 | -10.0 | -1.25 | CHECK ROW OUTSIDE | +8.9 | +18.9 |
| ctl-upg | check | 33.5 | 33.9 | 33.9 | 33.5 | 0.0 | 1.0 | +0.0 | +0.00 | within tolerance | +0.4 | +0.4 |

B/op and allocs/op are the same on all four arms and on both hosts for these rows: `h3` 48 B and 3 allocs, `h8` 132 B and 9, `h16` 333 B and 22, `route13` 264 B and 17, `h8-h1` 132 B and 9, `ctl-upg` 0 B and 0. The read prints no NOTE of a difference.

### Result: a response that carries a forbidden field, field last (figures; not part of the criterion)

ns per response, median of 12 observations. "B minus C" is, in the read's words, the restart and the filtered pass, one field fewer. The base and the control keep the forbidden field in the header map; B leaves it out, so B has one field fewer in the header map and allocates less: the allocations on these rows are not the same on all arms. The read marks all six rows `NOT JUDGED (forbidden-field row)`.

| host | row | A | B | C | B minus C | B minus A | B/op and allocs/op, A, C and D | B/op and allocs/op, B |
|---|---|---|---|---|---|---|---|---|
| amd64 | h3-conn | 232.1 | 233.5 | 220.2 | +13.3 | +1.4 | 48 B, 3 allocs | 32 B, 2 allocs |
| amd64 | h8-conn | 503.0 | 685.5 | 494.5 | +191.0 | +182.5 | 132 B, 9 allocs | 116 B, 8 allocs |
| amd64 | h16-conn | 1197.0 | 1734.5 | 1202.5 | +532.0 | +537.5 | 333 B, 22 allocs | 317 B, 21 allocs |
| arm64 | h3-conn | 445.5 | 484.3 | 448.1 | +36.2 | +38.8 | 48 B, 3 allocs | 32 B, 2 allocs |
| arm64 | h8-conn | 1008.0 | 1434.0 | 995.0 | +439.0 | +426.0 | 132 B, 9 allocs | 116 B, 8 allocs |
| arm64 | h16-conn | 2195.0 | 3330.5 | 2194.0 | +1136.5 | +1135.5 | 333 B, 22 allocs | 317 B, 21 allocs |

### What the read states

The criterion line: the criterion (no LOSS on the four judged rows, holding only when it holds on both hosts) does not hold. There are LOSS rows on both hosts:
- amd64 (msa2-server), LOSS rows (judged rows, B minus C over the larger of the floor and 1.0 ns, one-sided): `h3` B minus C +3.2 ns (tolerance 1.0, floor 0.9; +1.07 ns per field), `h8` +4.2 ns (tolerance 1.0, floor 0.2; +0.52 ns per field), `route13` +5.2 ns (tolerance 1.0, floor 0.7; +0.43 ns per field). `h16` reads +14.5 ns against a tolerance of 14.5 and is within tolerance.
- arm64 (msr1), LOSS rows: `h8` +7.3 ns (tolerance 1.0, floor 0.5; +0.91 ns per field), `h16` +15.0 ns (tolerance 3.5, floor 3.5; +0.94 ns per field). `h3` (+0.2) and `route13` (+1.5) are within tolerance.
- The read said that the remaining ns per response came back to the coordinator before the merge. The read derives no pass or fail of #1713, and the declaration says the same; the run was declared before it ran as answering one question, what the filter costs per HTTP/2 response of the std engine beyond what the placement of its code costs.

The remainder per response, B minus C in ns on the judged rows, as the read prints it:
- amd64: `h3` +3.2, `h8` +4.2, `h16` +14.5, `route13` +5.2.
- arm64: `h3` +0.2, `h8` +7.3, `h16` +15.0, `route13` +1.5.

So the four judged rows give a remainder of +3.2 to +14.5 ns per response on amd64 and +0.2 to +15.0 ns per response on arm64 (the smallest and the largest of the printed values).

The caveat the read prints: a CHECK row is outside its tolerance on both hosts. `h8-h1` (HTTP/1, a row on which B and C run the same instructions; against A it adds only the protocol test) reads B minus C +1.6 ns on amd64 (tolerance 1.0) and -10.0 ns on arm64 (tolerance 2.9), opposite signs. The read's words: the instrument or the placement moved on code the change does not touch; the figures above carry that. `ctl-upg` is within tolerance on both hosts.

B minus A carries the placement and is not the cost of the change; it is printed and not judged. The read lists, for information and not as a LOSS, the rows where B is slower than A beyond the floor: amd64 `h16` +35.0 ns (floor 14.5; B minus C +14.5), `route13` +3.2 (floor 0.7; B minus C +5.2) and `ctl-upg` +0.1 (floor 0.0; B minus C -0.0); arm64 `h8` +4.5 (floor 0.5; B minus C +7.3), `h8-h1` +8.9 (floor 2.9; B minus C -10.0) and `ctl-upg` +0.4 (floor 0.0; B minus C +0.0). On amd64 B is faster than A beyond the floor on `h3` (-7.0), `h8` (-2.6) and `h8-h1` (-12.1). The HTTP/1 remainder (`h8-h1`, B minus A, with its twin floor) reads, in the read's words, B not slower than A beyond the floor on amd64, and +8.9 ns (floor 2.9) on arm64.

The `-conn` rows: B minus C, the restart and the filtered pass, is +13.3, +191.0 and +532.0 ns on amd64 and +36.2, +439.0 and +1136.5 ns on arm64 (`h3-conn`, `h8-conn`, `h16-conn`). The read gives them with their numbers and leaves them out of the criterion. The read also states that the own call sites of `ToHandler` are not measured by this lane.

## Read files

Kept with the run records, not in a repository; named here by file name, with the run each one reads.

| read file | run | reader |
|---|---|---|
| READ-ROWS56A2R6amd64-r1-20261212.txt | 49028207617 | rows56-read-A2R6.py |
| READ-ROWS56A2R6arm64-r1-20261213.txt | 49035316806 | rows56-read-A2R6.py |
| READ-ROWS56A2LCTLamd64-r1-20261213.txt | 49046381113 | rows56-read-A2L.py |
| READ-ROWS56A2R6REParm64-r1-20261213.txt | 49061363751 | rows56-read-A2R6.py |
| READ-GOBROWS56A2-r1-20261213.txt | 49044432702 | gobrows56-read-A2.py |
| READ-GOBROUTERA2-r1-20261213.txt, with PLACEMENT-PROOF-GOBROUTERA2-20261213.txt | 49100839847 | gobrouter-read-A2.py |
| READ-GOBHDR95-r2-20261213.txt | 49065292485 | gobhdr95-read-r2.py |
| READ-GOBHDR95-r1-20261213.txt | 49050131787 | gobhdr95-read-oneoff-20261213-v2.py |
| READ-HDR95amd64-r1-20261213.txt | 49052465145 | hdr1695-read.py |
| READ-HDR95arm64-r1-20261213.txt | 49056500255 | hdr1695-read.py |
| READ-STDH2COST-r1-20261213.txt, with DECLARATION-STDH2COST-20261213.md, CORRECTIONS-2-STDH2COST-20261213.txt (which retracts a sentence of the declaration's section 5 that the page does not follow) and nm-proof-output-stdh2cost.txt | 49140218033 | stdh2cost-read.py |
