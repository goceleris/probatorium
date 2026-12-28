# harshfinal: the frozen harsh test suite on the bench cluster

This directory runs the frozen harsh test suite (239 runs against real Postgres, Redis, Valkey and memcached servers) on a cluster host instead
of a laptop. It adds a workflow, a layer of host scripts around the frozen runner, and tests. It does not change the test suite: the
test sources, the lane lists, the sizes and the verdict rules are the frozen files, byte for byte.

## What is here

| path | what |
|---|---|
| `F/` | the frozen files: the Go test sources of the test suite (`harsh-matrix/hmx`), the runner and assembler scripts, the lane lists, the controls' patches, the definition. **Never edited.** |
| `F/MANIFEST.sha256` | the manifest the laptop froze (79 lines), as given |
| `F-SUBSTITUTED.txt`, `F-NOT-SHIPPED.txt` | the only two differences between `F/` and that manifest (see below) |
| `MANIFEST-CLUSTER.sha256` | sha256 of every shipped file (`F/` and the new files) and of the two workflow files |
| `bin/uptime`, `bin/shasum` | Linux shims, first on `PATH` inside `run.sh` and `build.sh` only |
| `paths.sh verify.sh docker-ready.sh images.sh fixtures.sh build.sh run.sh probe.sh lib.sh failrows.sh` | the host layer, one step each |
| `docker-state.sh`, `docker-prepare.yml`, `docker-teardown.yml` | Docker left exactly as the benchmark flow leaves it (below) |
| `final-rerun-loop.sh`, `merge-rerun.py` | the re-run rounds of hang rows that load excused |
| `topup/` | the top-up and the control re-run (below): the host lists and the named lists, the expander and its control guard, the round-by-round assembler, the host-list line (`note.sh`), the FINAL's recorded binary hashes |
| `supp/` | the supplementary run (below): the amended copy of `k_test.go`, the rule and its unit test, the twelve cells, and the checks that prove the amended copy differs from the frozen one only in the declared hunks |
| `smoke/` | `select.py` and the lists it produced: a few real cells of every lane |
| `expected/` | per-architecture binary hashes of the smoke, committed before the final (`BINARIES-<arch>.sha256`) |
| `tests/` | `run-all.sh` is the one entry point |
| `go.mod` | makes this directory a module of its own, so the root module's `go vet`, `go test` and lint do not descend into `F/` |

The workflows are `.github/workflows/harsh-matrix-final.yml` (the caller: plan, guard, summary) and
`.github/workflows/harsh-matrix-final-cluster.yml` (bootstrap, host job, teardown). They are a pair for the reason `celeris-stress.yml` and
`idle-cell-baremetal.yml` are: the cluster group `matrix-tier-cluster` has to be held by one job across bootstrap, host job and teardown, after a guard that
looked at the open runs, and a workflow-level group would queue the run before any guard ran.

## How it is dispatched

By workflow inputs only; there is no free-form environment (the lane lines carry their own `HM_*` settings).

| input | meaning |
|---|---|
| `celeris_sha` | the celeris commit under test, 40 hex characters, contained in a branch or tag of goceleris/celeris (the plan job proves it, and the two control commits) |
| `host` | `msa2-server` (amd64), `msr1` (arm64) or `both` (one host job each, in parallel, one hold of the group) |
| `mode` | `probe`, `smoke`, `final`, `rerun`, `supplementary`, `topup` or `ctlrerun` (below) |
| `manifest_sha256` | the sha256 of `harshfinal/MANIFEST-CLUSTER.sha256` at the dispatched ref; the dispatch is refused on any other value |
| `reason` | one line, recorded in the step summary |
| `topup_list` | optional, `mode=topup` only: the file name of a list in `topup/lists` (below), run on every planned host; empty = each host's own `<host>.runs.tsv` |

```
gh workflow run harsh-matrix-final.yml --repo goceleris/probatorium --ref main \
  -f mode=probe -f host=msa2-server -f celeris_sha=<40 hex> \
  -f manifest_sha256=$(sha256sum harshfinal/MANIFEST-CLUSTER.sha256 | cut -d' ' -f1) -f reason="host facts"
```

`final`, `rerun`, `supplementary`, `topup` and `ctlrerun` are accepted from `main` only; `probe` and `smoke` also from a branch, so the machinery can be tried before a merge.

| mode | what runs | job limit |
|---|---|---|
| `probe` | facts only: kernel, CPUs, memory, boot id, runner user and sudo, whether `/tmp` and the home directory are tmpfs, disks, Docker (present? who installed it? the pristine check as it is now; would an install be refused?), one small image pulled, a Docker network created and removed, a tmpfs mount. No fixtures, no build, nothing installed. | 90 min |
| `smoke` | the whole path on the smoke lists (32 real cells, about one hour on two workers): verify, Docker, images, databases, build, the four phases, one re-run round, the master table. Records the binary hashes. | 240 min |
| `final` | the same on the frozen lane lists: phases 1 to 4 of `run_final.sh` (phase 2, the hang-class runs, on ONE worker), then up to 8 re-run rounds. Needs `expected/BINARIES-<arch>.sha256`. About 20 hours (arm64 took 22.7 h on 4 Dec). | 1800 min |
| `rerun` | only the re-run rounds, on the results of the newest `final` run of that commit that is still on the host, with fresh databases and the binaries checked against the recorded hashes | 600 min |

| `supplementary` | the twelve close-after cells that carry the incr kind, on the binary set `bin-amended`, with the amended next-call check (below). Fresh databases, its own build, two workers, one master table per host, the usual teardown. No re-run loop. About 15 minutes of cells. | 120 min |

| `topup` | the repeated runs of the cells listed in `topup/lists/<host>.runs.tsv` (below), on the binaries built from the FINAL's commit. `host=both` runs both hosts in one dispatch. The limit is set for amd64 (about 3.1 hours of cells at two workers, 38 repetitions; arm64 is about 1 hour, 24 repetitions) with a margin for the build and the re-run rounds. With `topup_list` the named list runs instead, and the limit is set for the longer of the two named lists (`started-server.runs.tsv` with its control runs: 9.54 of the FINAL's 24.79 cell-hours on msa2-server, 529 minutes of its 22 h 54 min wall time; msr1 519 minutes): 529 minutes plus a margin of about 40 percent. | 440 min (run step 360); with `topup_list` 830 min (run step 750) |
| `ctlrerun` | the one re-run of the five `ctl-ca` cells of the FINAL, `host=msa2-server` only (the plan refuses any other host, and so does `run.sh`). About 25 minutes with the build. | 120 min (run step 75) |

The run step of every mode has its own limit, shorter than the job's, so the upload that follows always has time.

## The supplementary run

In the frozen `k_test.go`, the `incr` case of `TestKRedis` and of `TestKMC` sets the key to 100, and its `verify` demands "returned 101 and the key holds 101". The
next call after a close-after-completion runs the same `verify` again. A second INCR that succeeds returns 102, so every correct success counted as WRONG, and a
stale reply (101 handed to the second call) would have passed. Twelve cells of the FINAL carry that kind with the next-call block: `kimm-after-redis-bare`,
`-unstarted`, `-std`, `-epoll` (lane KAR), `kimm-after-mc-text-*` (lane KA) and `k-after-mc-text-*` (lane KAH, recorded, never a gate). The supplementary run exists
only to decide those twelve rows after the FINAL. It runs them again on the same celeris commit and the same hosts, from a copy of the test package in `supp/`; the
frozen files in `F/` are not touched and the FINAL does not use the copy.

**The amended rule, for the next call of the incr kind only:** a success must have been executed by the server (the proxy trace shows the request on a connection
that had not carried it before the next call), must return 102, and the key must hold 102; a success that returns 101, or that the server never saw, is a FAIL.
An error return is not judged by this rule, exactly as in the frozen block, and every other kind and every other check of the next-call block is the frozen code.
The sample line of a failure prints the returned value, the key's value and the proxy trace; the first three passing next calls are printed as `HMK next-call-ok:` lines.
Each kind's summary line (`HMK label=...`) keeps every field in its place and gets `nextOK=<n>` at its end: the number of next calls that got through with a nil error.
The frozen assembler reads the line with `dict(re.findall(r'(\w+)=(\S+)'))`, so the extra field does not disturb it (`tests/t-supp.sh` shows this on a log).

| file | what |
|---|---|
| `supp/rule/incrnext.go`, `incrnext_test.go` | the decision as a pure function (no network, no clock) and its unit test: 102/102 seen passes; 101/101, 101/102, 102/101 and a success the server never saw fail; an error is not a verdict. The test also fails if the rule is replaced by the frozen condition. `cd harshfinal && go test ./supp/rule/` |
| `supp/hmx/k_test.go` | the amended copy of the frozen `k_test.go` |
| `supp/EXPECTED-DIFF.txt`, `supp/check.py` | the declared hunks, and the check that the amended copy differs from the frozen file in nothing else (it prints the diff and fails on any other hunk); it also checks the twelve cells |
| `supp/assemble.sh` | the frozen `hmx/*.go`, the amended `k_test.go` over it, and `rule/incrnext.go` copied as `k_incrnext_test.go`: the source directory of the amended binaries. Copies only |
| `supp/e2e/` | an offline end-to-end proof, run by hand (`supp/e2e/run.sh <scratch checkout of celeris>`, no Docker, no network service): a fake Redis server behind the real proxy and the real `runK`, three behaviours of a stand-in driver (a correct second INCR, a stale reply from the server, a stale reply from the client). The amended copy passes the first and fails the other two; the frozen file fails the first and passes the other two. Not part of the test binaries and not run by CI (it needs celeris) |
| `supp/lists/` | `laneKAR.txt`, `laneKA.txt`, `laneKAH.txt` with the twelve frozen lines, byte for byte (the frozen lane file names, so the runner and the assembler read them as they read the real lists) |

In mode `supplementary`, `build.sh` builds only the set `bin-amended` (and `bin-amended-d`, which the frozen build script always makes next to it) for the host's
architecture through the frozen `build.sh`, with `HMX_DIR` pointing at the assembled directory, and records the binary hashes and the hashes of the two source files that
differ in `BINARIES.sha256`. It builds no control and never touches `bin-final`; it fails if `bin-amended` already exists. `run.sh` runs the three lane files with two workers
and builds one master table. A hang that load excuses stays INCONCLUSIVE; there is no re-run loop.

## The top-up and the control re-run

Declared in `TOPUP-DECLARATION-20261205.md` (kept with the release evidence, not here). Both modes run the FINAL's cells again, from the FINAL's commit, with the FINAL's
runner, load watcher, ONE-WORKER rule, 20-minute cap and re-run loop. They read no result of the FINAL and write nothing into its directories; a fingerprint of every
`final-<sha12>-*/out` directory on the host is taken before the first cell and after the last one and recorded (`FINAL-RESULTS-UNTOUCHED.txt`).

- **Lists.** `topup/lists/<host>.runs.tsv` is a copy of the declared file (its hash is in the declaration and in `tests/t-topup.sh`). A line is: run, build, extra repetitions,
  box seconds, the frozen command line (one line of one lane file of `F/lanes`, byte for byte), the rows the run covers. `run.sh` checks the list's sha256 against its line
  of `MANIFEST-CLUSTER.sha256` and refuses on any difference or a host without a list. `topup/expand.py` writes the repetitions: the line of the list with only the first
  field (the name) changed to `<run>-t<k>`, `k` = 1 to the extra repetitions. Each line goes into the lane file the frozen lists keep it in (`laneC.txt`, `laneDS.txt`, ...). No entry is
  computed from any result. `ctlrerun` takes the five `ctl-ca` lines of `F/lanes/laneCTLKA.txt` as `<run>-t1`.
- **Named lists (`topup_list`).** Two more lists, the same format, one repetition per run, for a re-run after a change that a started server executes (the reason, in the last
  column, names the server the run starts, or the runs a control is read with):
  - `started-server.runs.tsv`: the 96 runs of `F/lanes` whose `HM_MODE` is `std`, `epoll` or `adaptive`, the only modes in which `startServer` (`F/harsh-matrix/hmx/common_test.go`)
    starts the server (control runs aside), and the 9 control runs of lanes CTLKA and CTLD: 105 runs.
  - `routed-requests.runs.tsv`: the 74 of the 96 whose calls are HTTP requests through the started server's router (lanes A, B, C, D, DR, DS; the 22 K-lane runs left out
    start the server but send no HTTP request), and the 4 control runs of lane CTLD: 78 runs.
  - **The controls ride along.** A close-after run (lanes KA, KAR, KAH) is read against lane CTLKA and a D-shape run (lanes DS, DR) against lane CTLD, as the frozen
    definition states (D5; `topup/expand.py` reads the pairs from that sentence). A named list that holds such a run carries every run of its control lane, with at least
    as many repetitions, so a top-up reads as the harsh run reads; `expand.py controls` refuses one that does not. The 5 December host lists are not named lists and are
    not held to this (their rows pool with the FINAL's own; the D rows of `msa2-server.runs.tsv` carry no control). A top-up of the host lists therefore says so
    in one line (`topup/note.sh`): in the plan's job summary, and on top of `MASTER.md` and each `MASTER-t<k>.md`, put there by `run.sh` after the assembler (which is
    not touched): "Close-after and D-shape rows of this topup are read against the controls of the run named in the 5 Dec declaration
    (TOPUP-DECLARATION-20261205.md); they are not a verdict by themselves." A named list gets no such line.
  Which one a run uses is decided with the change it re-runs for. The plan job refuses `topup_list` for any other mode, a name that is not a plain file name ending in
  `.runs.tsv`, a missing file, a wrong header, a list that does not expand and a list without its control runs; `run.sh` (`HM_TOPUP_LIST`) checks the name, the file, its
  manifest line and the control runs again.
- **Running.** One new results directory (`<run dir>/out/results`), the logs `<run>-t<k>.log`, `one-<run>-t<k>.txt`, `hang-stack-<run>-t<k>.txt`, `load.log` as the frozen runner writes
  them; two workers (`--skip -pb-`), then the hang-class runs alone on one worker (`--only -pb-`), as phases 1 and 2 of `run_final.sh`; the binary set is `bin-final*`, built in this
  run's own directory (`build.sh`). The re-run loop (`final-rerun-loop.sh`) follows, as in the FINAL.
- **Reading.** The frozen assembler cannot read two logs of one run side by side (`table.py` needs a name ending in `-norace` or `-race` and keeps one log per path, mode, kind and
  build). `topup/assemble.py` therefore gives it one view per repetition round `k` (a new `views.XXXXXX/t<k>/` under `$HM_S` on every call, outside the uploaded area: the logs of `<run>-t<k>` linked as `<run>`, the cell lines of `load.log`
  renamed, the lane files with the FINAL's lines), runs it unmodified on each view, and writes `MASTER.md` (one section per round, rows tagged `[t<k>]`), `MASTER-t<k>.md` and `RERUN-ALONE.txt` (the
  cells that hung above the load limit, under their `<run>-t<k>` names, which the loop re-runs alone). Nothing is pooled by the machinery.
- **Binaries.** `build.sh` builds as for the FINAL (frozen scripts, toolchain image pulled by the recorded digest) and writes `BINARIES-COMPARISON.txt`: each of the eight hashes
  and the header lines (commit, tree, image digest, control commits and patch) against `topup/FINAL-BINARIES-<arch>.sha256`, a copy of the FINAL's own `BINARIES.sha256`. A
  difference is recorded and the run goes on.
- **Output (uploaded whatever happened).** The results directory with its re-run directories, `MASTER.md` and the per-round masters, `TOPUP-LIST.tsv` and its hash, `TOPUP-EXPANDED.tsv`,
  `BINARIES.sha256`, `BINARIES-COMPARISON.txt`, `RESULTS-LISTING.txt`, `RESULTS-LOGS.sha256`, the fingerprints, the load and watcher logs.

## What a host job does

1. `paths.sh` decides where everything lives and exports it (`HM_S`, `HM_OUT`, `HM_R`, ...). The directory is `$HOME/harsh-matrix-final/<mode>-<sha12>-<run id>-<attempt>` on the runner user's disk: **never under `/tmp`** (the cluster's `/tmp`, and the runner directory inside it, are tmpfs and are wiped), and never inside the runner directory.
2. `verify.sh` checks the shipped files against both manifests, records the host, and refuses a results path on tmpfs or with less than 60 GiB free.
3. `docker-ready.sh` checks that the runner user can use Docker, and installs or repairs nothing: Docker is prepared by the bootstrap (see "Docker on the hosts").
4. `images.sh` pulls `golang:1.27.5`, `postgres:16`, `redis:7.4`, `valkey/valkey:8`, `memcached:1.6.41`. If a plain pull fails, it pins the Cloudflare R2 host in `/etc/hosts` exactly as the `dbservices` role does, and removes the pin on exit.
5. `fixtures.sh` creates the network `hm-net`, the volumes `hm-gomod` and `hm-gocache`, and starts `hm-pg`, `hm-mc`, `hm-mc2`, `hm-redis`, `hm-valkey`, `hm-rcl` one at a time with the health checks of the freeze procedure. Every flag is that of `F/harsh-matrix/servers.sh`, with two declared differences: the Postgres data directory sits on a 16 GiB tmpfs (the cluster's own history says a durable Postgres on a docker volume wears the NVMe), and `hm-mc2` (`memcached -m 768`), which `servers.sh` never creates, is created here.
6. `build.sh` clones celeris, adds the worktrees the frozen build scripts expect, and runs `build_final.sh` and `build_controls.sh` for the host's own architecture in `golang:1.27.5`. It writes `BINARIES.sha256`. In `final` mode the result must equal `expected/BINARIES-<arch>.sha256` (the smoke's file, committed in a small change before the final); any difference fails the job.
7. `run.sh` runs the test suite, prints a status line and the head of the master table to the job log every 20 minutes, writes every new FAIL row of the master table, with the time, to `results/FAIL-ROWS.txt` (uploaded with the results; the summary job prints its tail), and ends with the re-run loop. The loop starts a round only if its estimated length (the boxes of the runs to repeat) plus 15 minutes fits before the run step's limit; otherwise it stops and names the open cells in `RERUN-STILL-OPEN.txt`. They stay INCONCLUSIVE; a later `mode=rerun` can take them up.
8. `docker-state.sh remove` takes out what this run created, by exact name, whatever happened. Then the results area (`out/`: results, `FAIL-ROWS.txt`, re-run directories, master table, facts, binary hashes) is uploaded with `if: always()`, kept 30 days.

## Docker on the hosts

The bench hosts produce the release's benchmark figures, so a run leaves them exactly as the benchmark flow leaves them. The benchmark flow brings Docker up for its database containers through the `dbservices` role (installs `docker.io` if missing, starts the daemon, opens the socket), records what it installed in the install manifest (`/tmp/celeris-bench-manifest.json`), and `cleanup.yml` (run by every teardown) apt-purges what the manifest lists, kills every container, prunes dangling images and unused volumes, and drops the manifest. A host is pristine when the manifest is gone and nothing it listed is left (`mage Status`: "no manifest (pristine)"). This run uses that mechanism and nothing new (`docker-state.sh` has the rules, `docker-prepare.yml` and `docker-teardown.yml` the steps):

- **Docker is already on the host:** it stays as found. If it is installed but not usable by the runner user, the role's own two steps are done (daemon started, socket opened), and the daemon state and socket mode found are recorded, so the teardown stops the daemon again and restores the mode.
- **Docker is absent:** the bootstrap writes `docker.io` into the same install manifest (merged with what is there) BEFORE it installs it through the `dbservices` role, so a failed or cancelled install is purged by the cleanup's apt-purge too. **Before installing anything**, the bootstrap checks that the removal can be proven (passwordless sudo, an apt candidate and a simulated install that resolves, no other Docker package, a manifest that can be read and written). When it cannot, the bootstrap fails with the reasons, nothing is installed, the host jobs are skipped and the teardown runs. Smoke, final and rerun refuse that way; a probe reports it (it installs and removes nothing).
- **The start record** is written before anything is installed or pulled: Docker binary, package, daemon, `docker.socket` unit and socket mode, the install manifest, the hosts pin, and the images, containers, networks and volumes on the host. If Docker is there but not usable yet, the objects are recorded as soon as the daemon is up, still before anything of ours exists. `$HOME/harsh-matrix-final` is created for the runner user, not for root.
- **A removal only ever removes what the record shows this run added.** An object of ours that was on the host at the start is kept. If the record is missing, empty or incomplete, the teardown removes nothing and fails loudly: exit 2, a line in the log, in `FAIL-ROWS.txt` and in the state directory; it never guesses.
- **Our own objects**, on a host where Docker was there: removed by exact name, by the host job when it ends (whatever happened) and again by the teardown: the containers `hm-pg hm-mc hm-mc2 hm-redis hm-valkey hm-rcl` and `hmrun-pf-*`, the network `hm-net`, the volumes `hm-gomod` and `hm-gocache`, and the tagged images this run pulled that were not on the host at the start (the image ids are recorded at the start; an image that was there stays). Nothing is pruned.
- **The Cloudflare pin** in `/etc/hosts`: removed by `images.sh` on every exit path (a trap), and again by the removal step if a run was killed; the pristine check fails if it is still there.
- **The proof:** after `cluster-runner-down` (the cleanup), the teardown runs the pristine check on every planned host: no manifest entry for `docker.io`; Docker as it was at the start (absent: not installed, no daemon, no binary; present: same package, daemon state and socket mode); none of our objects, none of the images this run added, no pin. A host that is not pristine fails the teardown job, and so the run.
- **The probe** reports, for each host: whether Docker is present, who installed it (the install manifest), the pristine check as the host is now, the decision (nothing to install, install, or refused and why), and that the removal path was not exercised.

**What stays, by design:** the results under `$HOME/harsh-matrix-final/` of the runner user (the results area of each run, and `.start-state/`, a few small records of the start state). They are outside the bench root (`/tmp/celeris-*`, which the cleanup wipes), so they survive the teardown: that is the point, `mode=rerun` and the artifact fallback depend on it. Everything else of ours is removed or proven absent. The tmpfs of `hm-pg` and the container-private mounts go with their container. The cleanup, the runner teardown and the runner-down composite sweep `/tmp/celeris-*`, the runner directory and Docker state, not the runner user's home. A host reboot or a lost runner in the middle loses the run; it is repeated. There are no interim uploads.

## During the run

- **The CPU count of the load rule** is checked before the first cell: `nproc` must not be below the online CPUs (`getconf _NPROCESSORS_ONLN`) or the processors of `/proc/cpuinfo`; otherwise `verify.sh` and `run.sh` stop with a message, before the databases and before any cell. `run.sh` writes `LOAD-RULE.txt` (host, `nproc`, online CPUs, the allowed CPU list, and the `--load-limit`, `--high`, `--low` and `--alert` values used) to the results area and to the results directory.
- **The databases are watched** once a minute (`fixture-watch.sh`; not in a dry run). A fixture that is not running, was OOM-killed or restarted, or a Postgres log showing a crash inside a running container (`PANIC`, "terminated by signal", "not properly shut down", "No space left"), voids the cells that use it and were in flight or finished since: their logs are moved to `<cell>.log.void-N` (both logs are kept), the dead fixture is started again, and the runner continues in the same results directory (phase 1 with the frozen `FINAL_RESUME=1`, so finished cells are skipped and the voided ones run again), at most three times. The void applies to the results directory and to every re-run directory (the merged one and each round's): if a database dies while the re-run loop runs, the loop is stopped, the cells it ran against the dead database are voided (logs kept, their readings leave `load.log`), and the loop starts again under a new round prefix (`<tag>-vN`). A cell of another database that the void kills in flight keeps its first log too. Each event is a line in `FAIL-ROWS.txt`, in `VOID-EVENTS.txt` and in the summary; it is never read as slow cells. A restarted Postgres starts empty (its data directory is a tmpfs).
- **The 16 GiB Postgres tmpfs** and the disk of Docker's root are in the status line. At 85 % of the tmpfs, or Docker's root disk below 40 GiB free, the runner is stopped between cells (the cells in flight finish, up to ten minutes), `STOPPED-BY-DISK.txt` and a FAIL row say so, no re-run loop starts, what exists is uploaded, and the job is red. Below 40 GiB free on the results disk the run is void and stopped.
- **A failed last assembly** of the master table writes `ASSEMBLE-FAILED.txt` and a FAIL row (the `MASTER.md` of the artifact is then from an earlier tick) and the job is red.
- **mode=rerun** names its round directories with the dispatch's tag (`results-alone-<run id>-<attempt>-r1`), so a rerun dispatch re-runs the INCONCLUSIVE hang rows again instead of finding the earlier rounds' finished logs. The toolchain image of a final or a rerun is pulled by the digest the smoke recorded (the final removes the images it added, so it pulls again; a tag pushed again in between cannot change the binaries).

## What the manifests verify

`MANIFEST-CLUSTER.sha256` lists every shipped file and the two workflow files. Its own sha256 is the `manifest_sha256` input; it is written in the pull request, never inside a file the manifest lists. `check-manifest.sh` (run by the plan job, by `verify.sh` and by a Go test) checks:

- every line of `MANIFEST-CLUSTER.sha256` matches its file, and no shipped file is missing from it;
- the copy of `F/` against the laptop's own manifest: 44 files are byte-identical, 8 carry one declared mechanical substitution (the laptop's home and scratchpad path prefix replaced by `/laptop-path-removed/`; the hashes before and after are in `F-SUBSTITUTED.txt`), and 27 lines name files that are not shipped (the freeze-check records of 28 and 29 November and `BINARIES-FREEZECHECK.sha256`; `F-NOT-SHIPPED.txt`). The manifest file itself is the 53rd file of `F/`.

The eight substituted files all default `HM_S` (the scratch directory) to that path. `HM_S` is exported by `paths.sh` to every later step and by `run.sh` to the frozen scripts; every shipped script that starts a frozen one refuses to run without it, and a test greps every output of the dry runs for `/laptop-path-removed`.

## The load rule, in two sentences

A hang is excused only by a load reading above the host's CPU count (`nproc`, read at run time; the frozen thresholds are command-line arguments: `prefinal_results.py --load-limit`, `prefinal_watch.py --high/--low/--alert`), so on an idle host a hang is a FAIL at once; above it the cell is INCONCLUSIVE and is re-run alone by the loop. ONE-WORKER engages when the load stays above the CPU count for ten consecutive minutes while the Postgres lane runs, and ends below 0.8 times the CPU count. A wrong value, a panic, a false success, a next-call failure and a race are a FAIL at any load; SLOW is recorded only.

`prefinal_watch.py` rebuilds the master table by calling the assembler without `--load-limit`, which would judge at the frozen default of 7. `run.sh` therefore starts the watcher with `--no-master`. With that flag the watcher still samples the load once a minute, applies ONE-WORKER (`ONE-WORKER`, `WORKER-EVENTS.log`) and writes the load alerts to `ALERTS.log` (load above the CPU count for ten consecutive samples). It no longer writes the FAIL alerts, the mail file of FAIL cells, or the quick rebuild of the master table when a FAIL marker appears in a log: `run.sh` builds the master table itself, with the host's limit, every 20 minutes and once at the end, names every new FAIL row in the job log and writes it, with the time, to `results/FAIL-ROWS.txt`. A FAIL is therefore seen within 20 minutes, not within 3, and the file replaces what the watcher would have written. While the re-run loop runs, only the loop builds the master table (both rewrite `RERUN-ALONE.txt`).

## What the smoke can and cannot show

The smoke runs a few of the shortest cells of every lane, including a hang-class `-pb-` run, a Redis Cluster run, a memcached run on `hm-mc2`, a `ctl-ca` and a `ctl-d` control, through the same frozen runner, the same four phases and the same assembler, on its own lane lists (`smoke/lists`, the frozen lines unedited; `smoke/select.py --check` proves it).

It can show that the machinery works on the host: the manifest check, Docker and the image pulls, every fixture and its health check, the builds and their hashes, the load readings and the `uptime` shim, the watcher, the master table, the re-run round, the upload, and the teardown. It records the load readings of the two workers of the test suite itself on that host.

It cannot show the verdict of the final run. The cells are the shortest ones, at their frozen sizes, so most rows are far short of the failure counts the size rule needs and read INCONCLUSIVE by name. A smoke without a FAIL is not evidence that the final has none. It cannot show how the 20-hour run behaves (disk growth, a reboot, fixture memory over time), and its Postgres is fresh.

## Linux audit of the frozen scripts

Found by reading every frozen script and by running the frozen runner on Linux in its dry mode (`tests/t-dry-run.sh`: `run_final.sh` phases 1 to 4 over all 239 frozen lines, `prefinal_run.py`, `runlane.sh`, `cell.sh`, the watcher and the assembler, with no Docker).

| script | construct | status on Linux |
|---|---|---|
| `prefinal_run.py:56` | `os.popen("uptime")` split on `load averages:` | **breaks**: Linux prints `load average:`, every `load.log` line would hold the whole uptime text and the assembler could not read any reading. Met by `bin/uptime`; the dry run shows 0 of 8 lines parse without it, 8 of 8 with it |
| `prefinal_watch.py:35` | the same, then `float()` of the first token | **breaks** (raises). Met by the same shim |
| `prefinal_watch.py` `master()` | calls the assembler without `--load-limit` | works, but judges at 7. Met by `--no-master` and the master built by `run.sh` |
| `prefinal_results.py` | reads `load.log`; `--load-limit`, `--scratch` default `HM_S` | works; the limit is passed as an argument |
| `final-rerun-loop.sh` (laptop copy) | assembler called without `--load-limit` | the copy here passes `LOAD_LIMIT`; it refuses to run without it |
| `run_final.sh`, `prefinal_run.py`, `build_final.sh`, `build_controls.sh` | default `HM_S` is the laptop's scratchpad path | work with `HM_S` exported; every shipped script that starts one refuses to run without it |
| `run_final.sh:26`, `build_final.sh:17`, `build_controls.sh:20-21` | `shasum -a 256` | works where the perl `shasum` exists (Debian and Ubuntu ship it); `bin/shasum` maps it to `sha256sum` when it does not. In `build_final.sh` the `shasum` runs inside a `{ ... } \| tee` pipeline, so its failure is swallowed: `build.sh` checks the tool first and verifies all eight binaries afterwards |
| `build_controls.sh` | `git merge-base --is-ancestor e8b5a6f`, worktree of `a1154a6` | needs a full-history clone of celeris: `build.sh` clones in full and proves the three commits are contained in a branch or tag |
| `cell.sh` | `docker run`, `seq`, `kill -0`, `mv`, `date -u +%H:%M:%S`, `ls`, `grep -c` | works (GNU and BusyBox tools alike); the dry mode runs the whole gate logic |
| `cell.sh` | the cell container runs as root and writes root-owned files into the results directory | works (the results directory is owned by the runner user, which can still rename them); `run.sh` ends with a `chmod -R a+rX` in a container so the upload can read everything |
| `runlane.sh` | `set -f`, `read` loop | works |
| `table.py`, `final_lanes.py`, `final_sizes.py` | pure Python | work (parsed with warnings as errors on Python 3.13; the hosts' Python was not available to test) |
| `servers.sh` | not run; replaced by `fixtures.sh` | `hm-mc2` is not created by it; the hm-pg data directory is on tmpfs here |
| `hmx/k_outq_linux_test.go`, `k_outq_other_test.go` | build-tagged by OS | the Linux file builds in `golang:1.27.5` (the frozen builds were made in the laptop's Linux VM) |
| `tools/laptop-lock.sh` | BSD `stat -f %m` | **not used on the cluster**: the concurrency group is the lock; not started |
| freeze page, night procedure | `pmset`, `caffeinate`, the 10-minute idle gate | not part of any frozen script; replaced by the void rules (host reboot, boot id change, fixture restart or OOM, binary hash mismatch, disk below 40 GiB), which `run.sh` records |

No frozen file needed an edit.

## Declared elsewhere

The dated declaration of the final on the cluster (host, binaries and hashes, fixtures, the `uptime` shim, the load rule, void rules, the new manifest hash) is a separate document. Not changed: assertions, cells, lane lists, sizes, boxes, verdict rules, the one percent close-after bound, the known-race exception.

## Tests

```
docker run --rm -v "$PWD":/repo:ro golang:1.27.5 bash /repo/harshfinal/tests/run-all.sh
```

Read-only on purpose: any write into `F/` fails. About three minutes. `go test` of the root package also runs the workflow tests
(`workflow_harsh_matrix_final_test.go`) and the manifest check. After any change to a shipped file, regenerate the manifest with
`bash harshfinal/make-manifest.sh` and use the new hash as `manifest_sha256`.
