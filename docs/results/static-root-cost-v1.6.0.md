# Static files and FileFromDir: cost of opening beneath the Root, v1.5.11 against v1.6.0

Measured on the benchmark cluster, amd64 (msa2-server) and arm64 (msr1). Source: probatorium run https://github.com/goceleris/probatorium/actions/runs/49009815576 (Celeris Stress, cluster bench, 12 Dec 2026), read with row1cost-r3-read.py. The measured change is celeris #1691: the file and its validators are opened and checked beneath the Root, so a link or a directory swap can no longer serve or describe a file outside it.

## What was measured
- One dispatch-level benchmark, `BenchmarkRow1Cost` (celeristest context, no engine, so the engine does not matter), 26 rows per host: a 304 (the request carries If-None-Match) and a 200 (full response, 4096 bytes), for four cases (plain path; a relative link inside the Root; an absolute link inside the Root; the Root itself is a link), at depths 1, 3 and 5 (the Root-is-a-link case also at depths 2 and 4). Files on tmpfs, bare host, one CPU.
- Four arms in one run, 12 observations each: v1.5.11 (tag 1ff8feb4), main as it was when the run was made, the #1691 head, and main again as the A/A twin. The ratios come from this one run. The figures below are the median of the 12 observations, in nanoseconds per request.
- The harness is the same on all four arms. It takes the ETag of each row from one warm-up request of the arm itself, so no arm depends on the ETag format of another, and the status and body of every row are checked before it is timed: on all 26 rows v1.5.11, main and #1691 served the same status, body length and body CRC-32.
- Every link in the rows points inside the Root. What v1.5.11 serves for a link that points outside the Root is not measured here.
- The A/A twin spread is at most 1 % on every row.

## Result per case (ns per request; ratio = v1.6.0 over v1.5.11, below 1.00 is faster)


### 304

| case | depth | amd64 v1.5.11 | amd64 v1.6.0 | amd64 ratio | arm64 v1.5.11 | arm64 v1.6.0 | arm64 ratio |
|---|---|---|---|---|---|---|---|
| plain path | 1 | 2489 | 2626 | 1.06 | 2913 | 3122 | 1.07 |
| plain path | 3 | 2557 | 4021 | 1.57 | 2994 | 4416 | 1.47 |
| plain path | 5 | 2645 | 4136 | 1.56 | 3096 | 4574 | 1.48 |
| relative link inside the Root | 1 | 2606 | 9576 | 3.67 | 3018 | 9402 | 3.12 |
| relative link inside the Root | 3 | 2692 | 10944 | 4.07 | 3134 | 10874 | 3.47 |
| relative link inside the Root | 5 | 2768 | 11174 | 4.04 | 3235 | 11294 | 3.49 |
| absolute link inside the Root | 1 | 2835 | 34092 | 12.03 | 3190 | 33496 | 10.50 |
| absolute link inside the Root | 3 | 2908 | 38526 | 13.25 | 3307 | 38062 | 11.51 |
| absolute link inside the Root | 5 | 2983 | 41701 | 13.98 | 3394 | 41656 | 12.27 |
| the Root is a link | 1 | 2606 | 2741 | 1.05 | 3020 | 3230 | 1.07 |
| the Root is a link | 2 | 2639 | 7036 | 2.67 | 3071 | 7142 | 2.33 |
| the Root is a link | 3 | 2676 | 7106 | 2.66 | 3120 | 7291 | 2.34 |
| the Root is a link | 4 | 2726 | 7189 | 2.64 | 3164 | 7412 | 2.34 |
| the Root is a link | 5 | 2766 | 7244 | 2.62 | 3222 | 7542 | 2.34 |

### 200

| case | depth | amd64 v1.5.11 | amd64 v1.6.0 | amd64 ratio | arm64 v1.5.11 | arm64 v1.6.0 | arm64 ratio |
|---|---|---|---|---|---|---|---|
| plain path | 1 | 30478 | 15594 | 0.51 | 33974 | 19564 | 0.58 |
| plain path | 3 | 33519 | 15952 | 0.48 | 37078 | 19906 | 0.54 |
| plain path | 5 | 36900 | 16218 | 0.44 | 40546 | 20346 | 0.50 |
| relative link inside the Root | 1 | 33350 | 22926 | 0.69 | 36706 | 27156 | 0.74 |
| relative link inside the Root | 3 | 36342 | 23266 | 0.64 | 40096 | 27790 | 0.69 |
| relative link inside the Root | 5 | 39551 | 23681 | 0.60 | 43374 | 28590 | 0.66 |
| absolute link inside the Root | 1 | 39519 | 46260 | 1.17 | 42941 | 50010 | 1.16 |
| absolute link inside the Root | 3 | 42758 | 49390 | 1.16 | 46227 | 53490 | 1.16 |
| absolute link inside the Root | 5 | 46105 | 52843 | 1.15 | 49848 | 57405 | 1.15 |
| the Root is a link | 1 | 35750 | 19125 | 0.53 | 39270 | 22932 | 0.58 |
| the Root is a link | 3 | 38772 | 19502 | 0.50 | 42524 | 23314 | 0.55 |
| the Root is a link | 5 | 42052 | 19830 | 0.47 | 46148 | 23922 | 0.52 |

## Reading it
- A full response (200) is faster than in v1.5.11 for a plain path, a relative link and when the Root is a link; through an absolute link inside the Root it is slower (about 1.15 to 1.17 times).
- A 304 costs more than in v1.5.11: about 0.1 to 1.5 us for a plain path (0.1 us at depth 1), about 6 to 8.4 us through a relative link, up to about 4.5 us when the Root is a link (from a depth of 2), and about 30 to 39 us through an absolute link inside the Root.
- Against main (not released) the same run also shows one cell where v1.6.0 is slower: a 304 at depth 2 when the Root is a link (tracked in celeris#1706).

