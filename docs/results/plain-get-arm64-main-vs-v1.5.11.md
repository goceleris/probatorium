# Plain GET on an ARM64 host: rate and CPU per request, celeris main against v1.5.11

Measured on the benchmark cluster: the server on msr1 (arm64, 4 little and 8 big CPUs), the load from msa2-client. The run belongs to celeris#1036 and was declared before any data, on 24 Dec 2026. It is a table without a verdict: nothing in it passes or fails.

## Runs and versions

| connections | run |
|---|---|
| 256 | [51525283934](https://github.com/goceleris/probatorium/actions/runs/51525283934) |
| 512 | [51509610026](https://github.com/goceleris/probatorium/actions/runs/51509610026) |
| 1,024 | [51516990809](https://github.com/goceleris/probatorium/actions/runs/51516990809) |

- celeris main: commit d6494fc3 (version v1.5.12-0.20261224031452-d6494fc3fe26 as the reads print it).
- Compared against: the v1.5.11 release.
- probatorium: commit 1b57ec16f9aaffd9e77ad4bda80f8056b5c13f63 (branch `ab/loops1036-20261224`), workflow `benchmark-tier.yml`, `profile=fast`.
- Kernel on msr1: `7.0.0-38-generic #38-Ubuntu SMP PREEMPT_DYNAMIC` (the reads cut the line there).
- loadgen 1.4.16.
- Window: 35 s of saturation load per cell.

## What was measured

- Plain GET (`get-simple`) at 256, 512 and 1,024 connections, with the columns `epoll-h1-async`, `iouring-h1-async` and `adaptive-h1-async`. The sync columns were not run.
- Four arms, in this order in each window: v1.5.11; main; main with `Config.Workers = 12`; the same v1.5.11 binary again (the twin).
- Three windows per arm, one server process per cell. One run per connection level, in the order 512, 1,024, 256. Each read covers the 36 cells of its run and marks none of them as not clean.
- "Server log" in the tables is what the server itself logged about pinned CPUs, loops and workers. On all three engines, v1.5.11 logged 12 loops or workers, main logged 8 and main with Workers 12 logged 12. So "main" against v1.5.11 compares different loop counts, and "main, Workers 12" against v1.5.11 compares the same count.
- Rate is in thousands of requests per second. CPU per request is the server process CPU % per 1,000 requests per second; lower is better.
- p99 and the longest request are reported, not judged.

## Two v1.5.11 windows at 256 connections ran at less than half rate

| engine | arm | window | rate k/s | the arm's other two windows | CPU per request | the arm's other two windows |
|---|---|---|---|---|---|---|
| epoll | v1.5.11 | 2 | 203 | 480, 489 | 4.39 | 2.43, 2.38 |
| Adaptive | v1.5.11 twin | 2 | 204 | 484, 483 | 4.37 | 2.41, 2.41 |

The reads give no cause. The ratio declared for this run divides by the mean of the two v1.5.11 arms, so each of these windows pulls that mean down (rate) or up (CPU). It also shows in the twin against the first v1.5.11 arm: 1.242 (epoll) and 0.808 (Adaptive) for rate, against 0.993 for io_uring, which has no such window.

For 256 connections this page therefore also gives each ratio with the median of the six v1.5.11 windows (both arms) as the base. The main arms keep the mean of their three windows; taking their median instead changes these ratios by at most 0.008. This base was chosen after the data was seen. It was not part of the declaration.

## 256 connections

| engine | arm | server log | rate k/s (w1, w2, w3) | CPU per request (w1, w2, w3) | p99 ms (w1, w2, w3) | longest ms (w1, w2, w3) |
|---|---|---|---|---|---|---|
| epoll | v1.5.11 | loops=12 | 480, 203, 489 | 2.43, 4.39, 2.38 | 3.64, 4.24, 4.42 | 41, 11, 52 |
| epoll | main | pinned=8; loops=8 | 458, 457, 456 | 1.80, 1.81, 1.81 | 3.58, 3.09, 2.88 | 8, 9, 16 |
| epoll | main, Workers 12 | pinned=12; loops=12 | 459, 453, 458 | 1.84, 1.87, 1.85 | 4.53, 4.34, 4.33 | 14, 14, 11 |
| epoll | v1.5.11 twin | loops=12 | 485, 482, 489 | 2.41, 2.42, 2.38 | 4.44, 4.07, 4.35 | 32, 33, 43 |
| io_uring | v1.5.11 | workers=12 | 500, 496, 499 | 2.31, 2.32, 2.33 | 3.57, 3.65, 3.96 | 43, 42, 36 |
| io_uring | main | pinned=8; workers=8 | 537, 520, 534 | 1.54, 1.58, 1.54 | 3.74, 3.34, 3.27 | 9, 9, 9 |
| io_uring | main, Workers 12 | pinned=12; workers=12 | 512, 521, 508 | 1.65, 1.62, 1.66 | 5.44, 4.43, 5.02 | 14, 12, 15 |
| io_uring | v1.5.11 twin | workers=12 | 497, 494, 494 | 2.30, 2.32, 2.33 | 3.30, 3.56, 3.13 | 33, 30, 39 |
| Adaptive | v1.5.11 | loops=12 | 479, 484, 487 | 2.43, 2.41, 2.40 | 4.14, 4.30, 4.29 | 31, 26, 37 |
| Adaptive | main | pinned=8; loops=8; workers=8 | 530, 536, 534 | 1.56, 1.54, 1.55 | 4.61, 3.86, 4.61 | 12, 8, 10 |
| Adaptive | main, Workers 12 | pinned=12; loops=12 | 459, 462, 457 | 1.85, 1.83, 1.85 | 5.26, 4.60, 4.62 | 12, 12, 11 |
| Adaptive | v1.5.11 twin | loops=12 | 484, 204, 483 | 2.41, 4.37, 2.41 | 4.08, 4.22, 4.33 | 23, 11, 31 |

### Ratios to v1.5.11

The declared columns are copied from the read. The "median base" columns are computed for this page from the rounded per-window figures above, so their third digit is approximate. A ratio above 1.000 is more requests (rate) or more CPU per request (CPU).

| engine | quantity | v1.5.11, median of six windows | main: median base | main: declared (mean base) | main, Workers 12: median base | main, Workers 12: declared (mean base) | twin: declared |
|---|---|---|---|---|---|---|---|
| epoll | rate | 483.5 k/s | 0.945 | 1.044 | 0.945 | 1.043 | 1.242 |
| epoll | CPU per request | 2.415 | 0.748 | 0.661 | 0.767 | 0.678 | 0.784 |
| io_uring | rate | 496.5 k/s | 1.068 | 1.068 | 1.035 | 1.035 | 0.993 |
| io_uring | CPU per request | 2.320 | 0.670 | 0.670 | 0.708 | 0.708 | 0.999 |
| Adaptive | rate | 483.5 k/s | 1.103 | 1.220 | 0.950 | 1.052 | 0.808 |
| Adaptive | CPU per request | 2.410 | 0.643 | 0.566 | 0.765 | 0.673 | 1.269 |

## 512 connections

| engine | arm | server log | rate k/s (w1, w2, w3) | CPU per request (w1, w2, w3) | p99 ms (w1, w2, w3) | longest ms (w1, w2, w3) |
|---|---|---|---|---|---|---|
| epoll | v1.5.11 | loops=12 | 469, 462, 459 | 2.49, 2.53, 2.54 | 9.14, 8.47, 7.91 | 36, 36, 37 |
| epoll | main | pinned=8; loops=8 | 423, 425, 423 | 1.95, 1.94, 1.95 | 4.15, 5.41, 4.98 | 7, 10, 9 |
| epoll | main, Workers 12 | pinned=12; loops=12 | 434, 422, 424 | 1.95, 2.01, 2.00 | 6.90, 5.66, 5.81 | 16, 17, 12 |
| epoll | v1.5.11 twin | loops=12 | 459, 463, 463 | 2.55, 2.52, 2.52 | 8.84, 9.01, 7.68 | 33, 27, 31 |
| io_uring | v1.5.11 | workers=12 | 475, 528, 528 | 2.22, 2.21, 2.20 | 6.08, 7.29, 6.71 | 131, 117, 196 |
| io_uring | main | pinned=8; workers=8 | 519, 519, 517 | 1.59, 1.59, 1.60 | 5.77, 5.32, 5.88 | 12, 11, 17 |
| io_uring | main, Workers 12 | pinned=12; workers=12 | 520, 521, 517 | 1.62, 1.62, 1.63 | 7.07, 7.01, 7.02 | 18, 43, 21 |
| io_uring | v1.5.11 twin | workers=12 | 525, 527, 475 | 2.22, 2.20, 2.19 | 6.65, 6.73, 6.39 | 136, 206, 10461 |
| Adaptive | v1.5.11 | loops=12; workers=12 | 526, 508, 529 | 2.22, 2.26, 2.21 | 6.81, 6.54, 6.68 | 97, 3003, 72 |
| Adaptive | main | pinned=8; loops=8; workers=8 | 522, 520, 520 | 1.58, 1.59, 1.59 | 6.15, 6.31, 7.60 | 10, 13, 16 |
| Adaptive | main, Workers 12 | pinned=12; loops=12; workers=12 | 520, 520, 518 | 1.62, 1.62, 1.63 | 7.54, 7.14, 7.41 | 25, 18, 28 |
| Adaptive | v1.5.11 twin | loops=12; workers=12 | 497, 528, 518 | 2.23, 2.21, 2.26 | 6.52, 6.83, 6.68 | 15049, 85, 92 |

### Ratios to v1.5.11

Copied from the read: each arm's mean over the mean of both v1.5.11 arms; "twin" is the twin over the first v1.5.11 arm.

| engine | rate: main | rate: main, Workers 12 | rate: twin | CPU: main | CPU: main, Workers 12 | CPU: twin |
|---|---|---|---|---|---|---|
| epoll | 0.916 | 0.923 | 0.997 | 0.773 | 0.786 | 1.004 |
| io_uring | 1.016 | 1.018 | 0.998 | 0.722 | 0.736 | 0.997 |
| Adaptive | 1.005 | 1.003 | 0.986 | 0.711 | 0.728 | 1.001 |

At 512 connections on io_uring, one window of each v1.5.11 arm read 475 k/s, against 525 to 528 in that arm's other two. The declared mean is kept here.

## 1,024 connections

| engine | arm | server log | rate k/s (w1, w2, w3) | CPU per request (w1, w2, w3) | p99 ms (w1, w2, w3) | longest ms (w1, w2, w3) |
|---|---|---|---|---|---|---|
| epoll | v1.5.11 | loops=12 | 422, 425, 421 | 2.77, 2.75, 2.77 | 15.78, 16.01, 19.50 | 34, 44, 47 |
| epoll | main | pinned=8; loops=8 | 378, 380, 378 | 2.19, 2.18, 2.18 | 9.20, 7.88, 7.07 | 14, 11, 11 |
| epoll | main, Workers 12 | pinned=12; loops=12 | 388, 385, 393 | 2.18, 2.20, 2.15 | 10.52, 10.97, 12.00 | 20, 19, 21 |
| epoll | v1.5.11 twin | loops=12 | 422, 422, 428 | 2.76, 2.77, 2.73 | 16.31, 14.23, 16.84 | 41, 37, 44 |
| io_uring | v1.5.11 | workers=12 | 515, 514, 515 | 2.27, 2.28, 2.27 | 14.42, 13.78, 14.84 | 141, 91, 69 |
| io_uring | main | pinned=8; workers=8 | 485, 484, 484 | 1.70, 1.71, 1.71 | 12.31, 11.69, 10.90 | 17, 18, 18 |
| io_uring | main, Workers 12 | pinned=12; workers=12 | 488, 487, 487 | 1.73, 1.73, 1.73 | 14.16, 11.93, 12.70 | 27, 23, 24 |
| io_uring | v1.5.11 twin | workers=12 | 512, 513, 514 | 2.28, 2.28, 2.28 | 15.17, 14.19, 13.93 | 157, 101, 81 |
| Adaptive | v1.5.11 | loops=12; workers=12 | 511, 508, 508 | 2.28, 2.30, 2.31 | 13.34, 13.41, 13.28 | 894, 81, 67 |
| Adaptive | main | pinned=8; loops=8; workers=8 | 482, 478, 480 | 1.71, 1.73, 1.72 | 10.38, 11.87, 12.62 | 33, 28, 19 |
| Adaptive | main, Workers 12 | pinned=12; loops=12; workers=12 | 483, 484, 483 | 1.74, 1.74, 1.75 | 12.12, 12.48, 13.61 | 23, 23, 26 |
| Adaptive | v1.5.11 twin | loops=12; workers=12 | 508, 508, 510 | 2.29, 2.29, 2.29 | 13.75, 13.06, 13.27 | 159, 2041, 88 |

### Ratios to v1.5.11

As for 512 connections.

| engine | rate: main | rate: main, Workers 12 | rate: twin | CPU: main | CPU: main, Workers 12 | CPU: twin |
|---|---|---|---|---|---|---|
| epoll | 0.895 | 0.918 | 1.002 | 0.791 | 0.790 | 0.997 |
| io_uring | 0.943 | 0.949 | 0.996 | 0.749 | 0.760 | 1.004 |
| Adaptive | 0.943 | 0.950 | 1.000 | 0.750 | 0.761 | 0.999 |

## Reading it

These statements compare single windows, so they do not depend on how the v1.5.11 windows are averaged.

- CPU per request: on all three engines and all three connection levels, every window of main, with 8 loops and with Workers 12, is below every v1.5.11 window of the same engine and level.
- Rate at 1,024 connections: on all three engines, every window of both main arms is below every v1.5.11 window.
- Rate at 512 connections, epoll: every window of both main arms is below every v1.5.11 window.
- Rate at 512 connections, io_uring and Adaptive: the windows of both main arms lie inside the range of the six v1.5.11 windows of the same engine (io_uring: 517 to 521 inside 475 to 528; Adaptive: 518 to 522 inside 497 to 529). The declared ratios there, 1.003 to 1.018, are within the spread of the v1.5.11 windows.
- Rate at 256 connections, io_uring: every window of both main arms is above every v1.5.11 window.
- Rate at 256 connections, epoll: every window of both main arms is below five of the six v1.5.11 windows and above the sixth, the half-rate one.
- Rate at 256 connections, Adaptive: every window of main with 8 loops is above all six v1.5.11 windows. Every window of main with Workers 12 is below five of them and above the half-rate one.
- Main with 8 loops against main with Workers 12, rate: at 1,024 connections Workers 12 served more in every window on all three engines. At 256 on Adaptive, 8 loops served more in every window. In the other cases the two either differ by at most 2 k/s or neither is ahead in every window.
- Main with 8 loops against main with Workers 12, CPU per request: at 256 connections 8 loops used less in every window on all three engines. At 512 and 1,024 the two differ by at most 0.07 in any window.

## Limits

- Three windows of 35 s per arm, and one run per connection level.
- One host and one request type (plain GET over HTTP/1.1). Nothing here is measured on amd64 or with the sync columns.
- When the run was declared, io_uring and Adaptive with Workers 12 had not run on this host in the cluster before.
- The run does not change the rule that decides which CPUs are pinned.

## Recomputing the ratios

All declared ratios were recomputed from the per-window figures on this page. Because those figures are rounded (1 k/s, 0.01 for CPU), some results differ from the declared ratio by 0.001 or 0.002 in the third decimal. Every declared ratio is within what that rounding allows. The tables show the declared values.
