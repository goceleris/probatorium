# DECLARATION ITM98KA 23 Dec 2026: keep-alive connections held open across engine switches (celeris item 98, PR #1758)

Written before any cluster data of this lane exists. The reader implements these rules. A later addendum may change reading rules and facts only, never the test file, the plan or the pins.

## The question

HARD line (merge condition row 2): every request sent on a connection that is open across a switch, in either direction (epoll to io_uring, io_uring to epoll), gets its complete and correct response, on both hosts. No error, reset, timeout or short body that main does not also have without a switch.

Hosts: msr1 (arm64) and msa2-server (x86).

## Pins

- MAIN `e3bf955e8b57fc9d03d0bae4d6497cab9106e33e`. CHG `8c37ef3a0880911fc8c01782538472c21d2f090b`. The reader refuses another main; another change head needs `--chg <sha>` and an addendum.
- Test file `l_keepalive_switch_linux_test.go`, sha256 `23e29a59314afcf5733cf7a214facf70d06561d40eb84d42cfcf9c8ff88740e7`, package `adaptive`, test `TestKeepAliveAcrossSwitch98`. It uses only API both commits have (New, ForceSwitch, ActiveEngine, FreezeSwitching, SwitchRejectedCount, Metrics, Listen, newFromEngines, newSyntheticSampler, ctrl.cooldown, ctrl.loadDownRevert) and reads the change-only `ResumeAborts` through an interface assertion. One file for both commits, no build tag. `go vet` passed for linux/amd64 and linux/arm64 on both commits; `go test -c` passed for linux/arm64 on both.
- Lane branch (the lead makes and pushes it): name `stress/itm98-keepalive-20261223`, base `stress/itm98-validate-20261221` at `cb78deb576f484b5faa4a258acb47b8c464cf6e1`, ONE commit that (a) deletes `tools/stresstally/_overlay/internal/adaptive/l_switchloss_linux_test.go` and (b) adds the test file as `tools/stresstally/_overlay/internal/adaptive/l_keepalive_switch_linux_test.go`. Nothing else. A forgotten delete makes every window NOT READ (the reader wants `overlay_files=1`).
- No workflow or tool edit. The base branch's timing host job keeps the job's own CPU set when the env token matches `CELERIS_SWLOSS_PLAN=itm98val*`, so this lane's two tokens (`itm98valka`, `itm98valkasmoke`) carry the SWLOSS name on purpose: without the unpin, msr1 would pin to one CPU. The base branch also takes comma-separated timing arms.

## Arms, and why two main sets

Both arms run in ONE timing dispatch, interleaved on each host (plan order MAIN CHG CHG MAIN MAIN CHG CHG MAIN). The arm is told by `STRESS_CASE`; the test refuses to run if the role does not match the code (the change must have `ResumeAborts`, main must not), and the reader checks `load_down_revert` (main 0, change 1).

- CHG, set `cycle`: every round is a forced switch, alternating up and down (from the epoll start).
- MAIN, set `none` (THE CONTROL of the HARD line): the same rounds and traffic with no forced switch. Main never switches back.
- MAIN, set `up` (descriptive only): one forced up switch per server, then one round without. Main switches up in production, so this arm was added: it shows whether a failure seen in the change's up direction already exists in main's up switch. It never enters a verdict; its count is printed beside every up-direction decision line.

## One server, one round

A server is one `adaptive.New` engine (default config, HTTP/1.1, 127.0.0.1, controller frozen, cooldown 0; only `ForceSwitch` switches it). Half the servers run inline handlers and half async handlers (per-connection dispatch goroutine).

Connections (60 per inline server, 64 per async server), each completing one exchange before anything is counted:

| class | n | what it does around the switch |
|---|--:|---|
| busy | 16 | back-to-back requests the whole server life (64 B, 4 KiB, 32 KiB) |
| think | 12 | the same with 5 to 50 ms gaps (often at a clean request boundary while a drain runs) |
| idle | 16 | silent across the switch; 8 send 20 ms after it, 8 after the 2.2 s hold |
| split | 8 | half a request before the switch (4 cut in the header, 4 cut in an 8 KiB POST body), the rest after |
| slow | 4 | a 1 MiB response through an 8 KiB receive buffer, not read until 200 ms after the switch |
| pipe | 4 | four requests back to back before the switch |
| inh | 4 | async only: the handler is sleeping 150 ms while the switch runs |

A round: arm split, slow, pipe and inh; wait 30 ms; switch (or not); release and read; hold to 2.2 s after the switch (longer than the 1.5 s linger of the outgoing listeners); the second idle half sends. Every response must have status 200, the request's own id, the declared length equal to the asked size, the exact bytes (a function of the id), no byte past the length, and the CRC of the request body it was sent; deadline 10 s per write and per response. Any other outcome is a failure in one class: dial, write, eof, reset, short, timeout, badbody, badid, badlen, badreqbody, status, extra, other. A failed connection is closed and redialled; redial failures are counted too. A short body on a connection the server keeps open is seen as `timeout` (or `badbody` when another response follows), not `short`.

A forced switch LANDED when the active engine object and its type changed and `AdaptiveSwitches` rose by exactly 1; the rejected-switch delta and the connections held by the outgoing and incoming engine right after the switch and after the hold are printed per round (`conns_old*`, `conns_new*`), so the movement of idle connections between engines is visible.

A counted failure or a switch that did not land makes the test FAIL, so the run is red. That is the expected form of a failure here. `shard.sh` still uploads the logs and the reader reads exit 1 when the only failing test is this one and it counted something.

## Sample size (planned), and what zero failures in it would exclude

Per observation: CHG 20 servers x 10 rounds = 200 forced switches (100 up, 100 down). MAIN 20 servers x 10 no-switch rounds, plus 30 servers x 2 rounds of the up set (30 forced up switches). Four observations per arm per host.

Per host and per direction, change arm: n = 400 landed switches. Main per host: 800 no-switch rounds, 120 up-only switches.

| unit (per host, per direction) | n | 95 % upper bound on the failure probability, 3/n |
|---|--:|--:|
| switches (the honest bound) | 400 | 0.75 % |
| connection crossings (about 62 per switch) | about 24,800 | 0.012 % (they are NOT independent) |
| split requests in flight | 3,200 | 0.094 % (not independent within a switch) |
| slow responses pending | 1,600 | 0.19 % (same) |
| switches, one block dropped | 300 | 1.0 % |

Requests run into millions; they are printed and are not a sample size for a switch-caused failure, because one bad switch takes many requests at once. Both hosts pooled per direction (800 switches, 0.38 %) is only meaningful if the two hosts behave alike; the verdict does not pool them. The lane CANNOT see a failure rarer than about 1 switch in 133 per host and direction.

## The verdict (per host and direction: up, down)

The unit is the failing switch round: a round with at least one failure of a class, class = (connection class)/(failure class), for example `split/reset`. Failures are read from every log, whether or not the window is read: a void never hides a failure.

- FAIL when the change has k > 0 failing rounds of a class and main's no-switch control has none of that class on that host (either round label, pooled), OR has some but the change's rate is higher with one-sided Fisher p < 0.05.
- A class that main also has without a switch and that is not significantly higher is printed as `SHARED WITH MAIN` for the coordinator; it does not fail.
- A crash or test timeout of a CHG window with none on main FAILs both directions of that host.
- Otherwise NOT JUDGEABLE when fewer than 300 landed switches of that host and direction are in read windows, or no main no-switch round is read; else PASS.
- Overall: PASS iff all four (2 hosts x 2 directions) PASS. FAIL if any FAIL. Else NOT JUDGEABLE. Reader exit 0, 1, 2.
- Failures before a server's first switch are printed apart; they are not on a connection that crossed a switch. Failures of any later round, redials included, are counted (a superset of the HARD line's connections).
- A/A (both arms main) and main-only reads give no verdict.

## Void conditions (a window NOT READ drops its block, both arms)

A skip; a refused shard; no trailer, no SUMMARY or no `stress-obs` line; a panic or timeout; boxed; fewer servers than planned; under 95 % of the forced switches landed; more than 5 % of landed switches with under 80 % of the connections crossing; exit 1 with anything but this test's own counted failures; a header or ENV line that does not match the plan, pins, overlay sha256 or role; the Docker pair variant. A read in which the pair variant or a skip is all there is can never PASS.

## Order, time, job limits

1. Dispatch `ITM98KASMOKE-r1` alone (shards=2: 4 observations per host, 1 server per mode, 4 rounds; box 8 min, timeout 10m). Read it with the reader: it must print `SMOKE: STANDS` (every window read, both hosts, every switch landed, no change failure and no main failure). A smoke gives no verdict.
2. ADDENDUM 1 records the smoke: elapsed seconds per window, which give the per-server time, the async-cancel landing on both hosts, and `conns_old/new` movement. If a run window would take over 18 minutes by that measure, the run line is NOT dispatched and the plan is redone as a new file and hash.
3. Dispatch `ITM98KA-r1` (shards=4, timeout 25m, box 22 min). Read with the reader.
A FAIL in the smoke is a result and is reported at once; the run still goes if the lead wants the rate.

Estimated (NOT measured on the cluster; Docker gave about 0.25 s of overhead per round beyond the hold): a round about 2.45 s, a change observation about 9 min, a main observation about 13 min, about 2.1 h per host for the run including 15 setup, up to 10 quiet wait and 6 prebuild; hosts in parallel. The smoke is about 25 min of job time. The plan tool computes the job limits: run line 15 + 10 + 2 x 3 + 8 x (25 + 1) = 239 min, smoke 15 + 10 + 6 + 4 x (10 + 1) = 75 min, both under 480. The main observation makes 50 real engines per process, which is the risk against the 22-minute box.

## What ran in Docker (validity only, numbers count for nothing)

linux/arm64, no io_uring, so the plan `itm98valkapair` (two real epoll engines behind the adaptive engine): the change and main binaries ran clean (0 failures); a product copy that closes every open connection at the switch's pause close was detected (384 failures: eof and write, in all seven classes); a product copy that truncates bodies by 7 bytes after the first pause was detected (956 failures: timeout and badbody); `TestKeepAliveChecker98` counted each crafted fault under its class (short, timeout, badbody, badid, badlen, status, eof, reset) and counted a correct response as none. Pair-variant logs never count as evidence.

The pair variant has NO transplant (`applyTransplant` does nothing for epoll with epoll): connections never move between engines in Docker. Handing idle keep-alives between epoll and io_uring is exercised ONLY on the cluster. The fault runs prove the checker and the line format, not that the lane can find a transplant defect.

## What this lane cannot tell

Loopback TCP only; HTTP/1.1 only (no h2c, WebSocket, SSE, TLS, driver FDs); no connection limit; forced switches only (the controller's own decisions are frozen out); switches spaced more than the 1.5 s linger apart (no flap inside the linger); connections live about 30 s; two kernels; a response of the slow class may wait in kernel or user space, which is not measured; a failure with probability under about 0.75 % per switch can pass.
