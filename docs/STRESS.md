# Stress-testing celeris on GitHub-hosted runners and on the cluster

`.github/workflows/celeris-stress.yml` runs celeris tests many times, in
parallel, on GitHub-hosted runners: x86 (`ubuntu-24.04`) and arm64
(`ubuntu-24.04-arm`), the same Ubuntu release on both. celeris is public, so
both cost nothing. Use it to measure a flake and its rate in minutes instead
of hours on a laptop. A local timing is not the runner's timing: for a CI
flake, the runner is the truth.

With `target: cluster` the same shards run on the bare-metal cluster instead:
msa2-server (x86) and msr1 (arm64), native io_uring, no 8 MiB memlock cap, in
the `matrix-tier-cluster` concurrency group like every tier; and
`mode: timing` there runs pre-registered A/B timings, and `mode: bench` the
interleaved `go test -bench` of two or more commits, reported with benchstat.
See [The cluster target](#the-cluster-target), [Timing mode](#timing-mode) and
[Bench mode](#bench-mode).
The default, `target: github`, never touches the cluster.

## What a run does

1. **plan** refuses a dispatch on the default branch (see below), checks every
   input against an allow-list (`tools/stresstally plan`) and resolves
   `celeris_ref` to one commit, so every shard tests the same code even if the
   branch moves during the run. The plan also records the probatorium commit
   the run came from (`github.sha`): the workflow and the tally are that
   commit's.
2. **shard**, one job per shard per arch, checks out celeris at that commit,
   sets `RLIMIT_MEMLOCK` with `sudo prlimit` on its shell (as celeris
   `ci.yml` does), and runs
   `go test -v -count=<count> -shuffle=<seed> -timeout=<timeout> -run=<run> [-race] <extra flags> <packages>`.
   The log header records the machine, kernel, `nproc`, runner image, the
   memlock the runner started with and the one actually in force, the commit,
   the job limit and the exact command. A shard that finds itself in another
   shape (memlock not applied, another commit, another arch) refuses to run.
   The raw log is uploaded as `stress-log-<case>-<arch>-<shard>`.
3. **summary** downloads every log and tallies it (`tools/stresstally summarize`).
   The job summary and the `stress-summary` artifact (`summary.md`,
   `report.json`, `tests.tsv`) hold:
   - per test (subtests included) and arch: the processes in which it failed
     and in which it ran, the per-process fail rate with an exact
     (Clopper-Pearson) 95% interval, and the PASS, FAIL, SKIP and no-verdict
     iteration counts;
   - every FAIL with its first failure lines, the shard and its `-shuffle` seed;
   - every shard's status;
   - any test that ran on one arch and never on the other, and any kernel or
     OS image that differs between the arches.

The summary job is red unless the run PASSed: on every arch at least one test
passed, no test failed, every shard is `complete`, and every test that
reached a verdict on one arch reached one on the other.

### Processes, not iterations

A **process** is one test binary: one package in one shard. go test runs a
package's `-count` iterations one after another inside that one process, so
they share its state: a leaked goroutine or descriptor, a package-level
variable, and the `RLIMIT_MEMLOCK` budget. That last one matters for
io_uring: Linux gives a ring's locked memory back only when a work item
queued at close has run (`io_ring_exit_work` in `io_uring/io_uring.c`), not
when the ring's descriptor is closed, so a test that starts engines back to
back can leave the next test without budget. Iterations are therefore not
independent trials, and a rate over them with an interval would be too
narrow.

Processes are independent: each shard is its own job on its own runner. So
the rate the summary puts an interval on is **per process**: processes in
which the test failed at
least once, over processes in which it reached a PASS or FAIL. The iteration
counts are reported beside it, with no interval. To get more processes, add
shards (up to 20 per arch); `count` makes each process longer, and the
per-process rate then means "fails at least once in `count` iterations".

### How the tally counts

Only `--- PASS: `, `--- FAIL: ` and `--- SKIP: ` lines count, subtests
included. A SKIP is its own column: it is never a pass, and a process in
which a test only skipped is not a process that ran it. A run in which
nothing but skips happened on an arch does not PASS (`nothing-ran`),
whatever the other arch did.

**Both arches.** A test that reached a PASS or FAIL on one arch and never on
the other fails the case (`arch-gap`): the run has no evidence for it on that
arch. The summary names each such test. It also warns, without failing the
case, when the kernel or the Ubuntu release differs between the arches, or
when one arch's shards ran on more than one kernel or image: a difference
between the arches may then be the environment's. (The two arches' runner
images are built separately, so their version numbers always differ; only
the release, `ubuntu24`, is compared.)

A shard is one of:

| status | meaning | counted? |
|---|---|---|
| `complete` | header, go test output closed by a package result line, trailer; every test that started has a verdict | yes |
| `UNPARSED` | no verdict lines at all, a panic, a go test timeout, a fatal error, a build failure, no trailer (the log was cut short), a test that started and never reported, a verdict glued onto a test's own output, or an exit status the verdicts do not explain | the verdicts it has, yes; the case fails |
| `MISSING` | the plan expected the shard and no log arrived | no; the case fails |
| `WRONG-SHAPE` | the shard ran with another memlock, commit, arch or configuration than planned (or refused to run) | no; the case fails |

None of the last three is ever a pass. `go test -count` does not repeat
examples; an `Example` runs once per shard.

### Seeds

Shard `n` of run `R` uses `-shuffle=R*100+n` (on the cluster, which allows
up to 200 shards, `R*1000+n`; a timing's block `n` gives every arm that
seed). Every shard tests a different order; the same shard number on x86 and
arm64 tests the same order, so an arch difference is not an order difference. To replay an order, pass the seed
from the summary: `extra=-shuffle=<seed>`.

## Inputs

| input | allowed | default |
|---|---|---|
| `celeris_ref` | branch, tag, full 40-hex commit sha, or `refs/pull/N/head` (github only); `mode: timing`: 2 to 4 arms, `NAME=REF NAME=REF ...`; `mode: bench`: 1 to 4 arms, `NAME=REF,NAME=REF,...` (commas or spaces) | `main` |
| `packages` | up to 16 patterns under the celeris module: `.` (the root package), `./dir`, `./dir/...`, `./...` | `./internal/engine/iouring` |
| `run` | a Go regexp, printable ASCII without spaces, up to 2048 characters; empty runs every test; `mode: bench`: the `-bench` regexp, required | empty |
| `count` | 1 to 1000: `-count`, the iterations inside each process | 10 |
| `shards` | 1 to 20 per arch: one job, and one process per package, each (cluster: 1 to 200, run in turn; timing and bench: blocks) | 5 |
| `arches` | `both`, `x86`, `arm64` | `both` |
| `memlock` | `default` (the target's shape: `8m` on github, celeris CI's unit job; `unlimited` on the cluster), `8m`, `128m`, `unlimited` | `default` |
| `race` | `true`, `false` | `false` |
| `timeout` | a go test `-timeout` from `1s` to `5h30m`; see below | `30m` |
| `extra` | space-separated, each token one of: `-short`, `-failfast`, `-cpu=N[,N]`, `-parallel=N`, `-skip=REGEXP`, `-tags=LIST`, `-shuffle=off\|N`, or `NAME=VALUE` for a variable celeris's tests read (below); `mode: bench` takes only `-benchtime=DUR\|Nx`, `-tags=LIST` and `NAME=VALUE` | empty |
| `target` | `github`, `cluster` | `github` |
| `mode` | `stress`, `timing` (cluster only), `bench` (cluster only) | `stress` |
| `timing` | `mode: timing` and `mode: bench`: `cpus=N` (1 to 16) and `pmu=required\|optional` (bench does not count) | empty (`cpus=4 pmu=optional`) |

Anything else is refused by name before any shard starts. `-run`, `-count`,
`-timeout`, `-race` and `-v` have their own inputs (or are always set) and are
refused in `extra`.

**timeout.** go test applies `-timeout` to each test binary on its own, one
binary per package, and runs binaries side by side up to `-p` (the runner's
CPU count). So a shard of `n` packages can run up to `n` timeouts end to
end. The job limit is `n` timeouts plus 20 minutes (checkout, toolchain,
compiling with `-race`), capped at the 360 minutes a hosted job may run; with
a `...` pattern the number of packages is not known in advance and the limit
is 360. A binary that overruns its timeout prints go test's goroutine dump and
its shard is `UNPARSED` (`timeout`).

**Packages across celeris#443's move.** celeris#443 moves `engine`,
`engine/{epoll,iouring,std}`, `adaptive`, `probe`, `resource` and
`protocol/...` under `internal/`, and each `driver/X/protocol` to
`internal/driver/X/protocol` (an earlier proposal had
`driver/X/internal/protocol`). One row works for a celeris commit on either
side of the move: each pattern runs where the commit under test keeps the
package (`tools/stresstally/pkgpaths.sh`, called by `shard.sh` for every
shard and by `cluster-host.sh` for every arm's prebuild). The first of these
that is a Go package in the checkout wins: the pattern as written, then `./P`,
`./internal/P` (which for a driver is `./internal/driver/X/protocol`) and, for
a driver, `./driver/X/internal/protocol`, where `P` is the pattern with a
leading `internal/` dropped and `driver/X/internal/protocol` read as
`driver/X/protocol`. So `./engine/iouring` runs `./engine/iouring` at a commit
before the move and `./internal/engine/iouring` after it, and a row that
names the new path still runs at an old commit. The `packages` default is the
new path, `./internal/engine/iouring`, and the examples below name the new
path for `main` or a branch; an example pinned to a full sha from before the
move names the package as that commit has it. A pattern that is a package as
written is never rewritten, `.` and `./...` never are, and a pattern that no
candidate matches is passed to go test as written, which reports it as
before. Each shard's log header keeps `packages` as asked (the summary checks
it against the plan) and records what ran in `packages_resolved`; the job log
prints each rewritten pattern, and a timing's host facts each arm's.
`compare` matches packages by the same move-free name, so a base arm before
the move and a branch arm after it join test by test; it notes the packages
that moved, and that the arms named them differently, if they did (an arm
whose commit has both `P` and `internal/P` joins by package as named, and the
comparison says so). Timings compare arms within one run, so a timing whose
arms straddle the move needs nothing more. A `...` pattern that matches a
package as written is kept, so it can cover other packages on each side of the
move (`./driver/...` loses the three protocol packages after it,
`./internal/...` gains every moved one), and a comparison across the move
shows those tests in one arm only.

**Environment settings.** `NAME=VALUE` is accepted for the variables celeris's
own tests read, and nothing else (`celerisTestEnv` in
`tools/stresstally/plan.go`, built from
`git grep -nE 'os\.(Getenv|LookupEnv)\(' -- '*_test.go'` at celeris
`9f4d89b`, with every name passed through a constant or a helper resolved):

- `CELERIS_*`, by prefix: celeris's own namespace, where a branch under test
  adds its knobs before `main` has them. `CELERIS_REQUIRE_IOURING_WORKERS=1`
  and `CELERIS_REQUIRE_UPSWITCH=1` turn an environment skip into a failure,
  the way celeris CI runs its skipping-forbidden steps.
- By name: `GOTEST_BACKPRESSURE` (`=1` runs
  `TestWriteBufBackpressureClosesSlowConsumer` in `./internal/engine/epoll`, which
  otherwise skips as "non-deterministic on CI", so CI never runs it),
  `TESTING_STRICT_ALLOC_BUDGETS`, `DRAIN583_REPS`, the WebSocket rig knobs
  `WS482_*`, `WS484_*` and `WS583_*`, `SOAK_DURATION`, `SOAK_CLIENTS`,
  `CHAOS_CONC`, `CHAOS_DURATION`, `CHAOS_P99_CEILING_MS`, `DEBUG_TOKEN` and
  `PPROF_TOKEN`.
- Never, whatever the lists say: `PATH` and `LD_*`, which choose the binaries
  and libraries that run, and the runner's own `GITHUB_*`, `RUNNER_*` and
  `ACTIONS_*`.

A knob outside `CELERIS_*` that a later celeris adds must be added to the
list, with the grep that found it.

## Sharing the organization's runners

goceleris is on GitHub's Free plan: at most 20 GitHub-hosted jobs run at once
across the whole organization, and celeris and probatorium CI draw on the same
20. Without a cap, one dispatch of 20 shards on both arches would ask for 40
at once and hold every slot until its shards finished, so required CI of any
pull request would wait behind it.

The shard matrix is capped at `max-parallel: 4`. The cap is sized for the
largest use this document describes, a base-vs-branch pair (two runs side by
side): the pair holds at most 8 slots (a run's `plan` and `summary` never
overlap its own shards), which leaves at least 12. A push to a celeris pull
request is 11 jobs: `ci.yml`'s 9 (lint, unit, adaptive, iouring,
conformance, driver-conformance, vulncheck and build on Linux, build on
macOS) and CodeQL default setup's 2 (`actions`, `go`). A push to celeris
`main` adds Scorecard: 12. Either still starts in full while a pair runs. A
celeris pull request that touches the driver paths also runs `drivers.yml`,
24 more jobs (a gate and 23 conformance jobs), 35 in all; like a probatorium
pull request's CI (25 jobs: Test 18, Coverage 2, Lint 1, CodeQL 4), it queues
on its own, pair or no pair, and the cap keeps a pair from taking more than 8
of its slots. (Counted on 2026-09-26 from celeris `main` `9f4d89b`'s
workflow files and from the jobs GitHub ran for the heads of celeris#696 and
probatorium#412.)

The price is time: 40 shard jobs run in 10 waves of 4. Do not dispatch more
than one pair at a time; the cap is per run, and GitHub has no cap across
runs.

## Where to dispatch from

A shard runs the celeris code under test, which may be anyone's pull request,
and code a job runs holds that job's runtime token. Two walls keep that code
away from what other workflows trust:

1. **`cache-mode: none`**, on the workflow and again on the shard job. The
   token of every job in the run has no Actions cache access at all, neither
   restore nor save; GitHub enforces it with scoped cache tokens, so it holds
   against the code under test itself, not only against actions that honour
   it. Every job's log shows `Cache mode: none` under "Set up job". No job
   needs a cache: `setup-go` runs with `cache: false` and nothing uses
   `actions/cache`. That also matters within the workflow: a shard that
   restored what an earlier run's code under test had saved could have its
   test binary, and so its verdicts, forged.
2. **Not from `main`.** `plan` refuses a dispatch on the default branch, and
   the shard job carries the same rule. This is defence in depth: if
   `cache-mode` were ever dropped from the file, a run on another branch could
   still reach only that branch's cache scope, never the one every workflow
   here restores from (the cluster tiers included); and no run on `main` is
   ever the code under test's.

CodeQL's `actions/cache-poisoning/poisonable-step` still reports the shard
job. Its model (CodeQL 2.27.1, and `github/codeql` main as of 2026-09-26)
does not read `cache-mode`, treats every `workflow_dispatch` run as a run on
the default branch, and honours no `if:`, environment or other check for that
event (`ControlChecks.qll`). So neither wall above is visible to it, and it
cannot be satisfied by anything short of dropping `workflow_dispatch` or
hiding the checkout from it. By its source, a checkout whose ref is a field
named like `*sha*`, `*head*` or `*commit*` counts as untrusted
(`UntrustedCheckoutQuery.qll`); renaming `celeris_sha` might silence the
alert and would change nothing, which is why it is not done. The alert it
raised on this workflow is dismissed as a false positive for these reasons.

Keep a standing branch for it. Refresh it from `main` when the workflow changes
(the run uses the branch's copy of the workflow and of `tools/stresstally`):

```sh
gh api repos/goceleris/probatorium/git/refs -f ref=refs/heads/stress/runs \
  -f sha="$(gh api repos/goceleris/probatorium/commits/main --jq .sha)"      # once
gh api -X PATCH repos/goceleris/probatorium/git/refs/heads/stress/runs \
  -f sha="$(gh api repos/goceleris/probatorium/commits/main --jq .sha)" -F force=true   # refresh
```

Do not re-run failed shard jobs to "fix" a run: retrying only the shards that
failed selects for passes and biases the rate. Dispatch a new run instead.

## The cluster target

`target: cluster` runs the plan's shards on bare metal: every x86 shard on
msa2-server, every arm64 shard on msr1, never msa2-client. What changes:

- **Hosts, not VMs.** One runner per host takes one job at a time, so a
  cluster plan is one job per arch that runs its shards one after another,
  each a fresh `go test` process with its own seed and its own log (the
  process independence the per-process rate rests on is kept; only the
  per-job setup goes). The logs, the summary, `tally` and `compare` are the
  GitHub target's. The log header adds the host, CPU model, governor, boost,
  `perf_event_paranoid`, PMU devices and the load before the shard; a
  `stress-after:` line adds the load after it. The summary adds a host-facts
  table, and the `stress-host-<arch>` artifact holds the host's full record
  (cores and their classes, frequencies, the busiest processes before and
  after).
- **Native io_uring.** `memlock: default` is the host's own unlimited there.
  `8m` still applies celeris CI's shape when a dispatch asks for it; the
  header's `memlock_in_force` shows what the shard ran with, and a shard that
  could not get it refuses to run.
- **The group.** The run holds `matrix-tier-cluster` for its whole length
  (bootstrap, host jobs, teardown), like every tier, so it never shares the
  cluster with a tier. That group keeps one running and one pending run, and
  a run queued into it cancels the pending one. So a `cluster-guard` job
  first lists every open run and refuses this one if anything is pending in
  the group (`stresstally guard`; the lists and the decision are the
  `stress-cluster-guard` artifact). If a tier holds the group, this run waits
  as the pending one, and a later tier dispatch cancels this run, never the
  other way round. The guard builds its tool before it looks, so its look
  and its verdict are seconds apart. The first job inside the group reports,
  as an error, any cluster run cancelled between the guard's look and two
  minutes after the guard's job ended (when this run's cluster job entered
  the group): each may be an eviction, or a cancel for another reason.
- **Never re-run.** "Re-run failed jobs" re-runs a failed cluster job but
  reuses the verdict of a `cluster-guard` that succeeded, possibly hours
  ago, and would enter the group on it, cancelling whatever is pending there
  now; a re-run host job would queue for a runner the first attempt's
  teardown already removed. So the `cluster` job runs only when its guard
  ran in the same attempt, and each host job only on runners its own
  attempt's bootstrap registered. Otherwise they are skipped (teardown still
  runs), and the summary fails with "a re-run never enters the cluster's
  concurrency group on an old guard verdict". "Re-run all jobs" runs the
  guard again, but do not re-run a cluster run at all: dispatch a new one.
- **Bounded.** The plan refuses a `...` pattern (the bound needs the package
  count) and any plan whose host job could run over 480 minutes: 15 for
  setup, plus 10 for a timing's quiet wait and 3 per arm to build it, plus
  per shard one `timeout` per package and 1 more. The plan log prints the bound and how long the group
  can be held (bootstrap 25 + the bound + teardown 15). Teardown always runs.
  A cancel or a timeout kills the running shard (its whole session: go
  test, the test binary and what they started) before the host job's
  always() steps run, the Go-state wipe among them, and so does the deletion
  of the host job's runner dir under it (a lost runner's teardown).
  Two waits are not bounded: the wait to enter the group (as for every
  tier), and a host job's wait for its runner. Each host job can run only on
  its host's one runner, so the bootstrap fails (host jobs skipped, teardown
  run) unless every planned host's runner is online; a runner that drops
  after that check still leaves its job queued, for up to the 24 h GitHub
  keeps a self-hosted job queued.
- **Only maintainers' code.** A cluster shard runs on bare metal as a user
  with sudo. `refs/pull/*` is refused for the cluster, and the plan job
  proves every commit is contained in a goceleris/celeris branch or tag (a
  fork's commit can be fetched by sha through its pull ref). The four
  secrets the cluster composites need are read only by the hosted bootstrap
  and teardown jobs; the host job gets none, a read-only token,
  `cache-mode: none`, and Go caches under its own `RUNNER_TEMP`, never the
  host's shared `~/go` or `~/.cache/go-build`.

```sh
gh workflow run celeris-stress.yml --repo goceleris/probatorium --ref stress/runs \
  -f target=cluster -f celeris_ref=9f4d89b171db7838dbcc3ece2107191bc15b25f8 -f packages=./engine/iouring \
  -f run='^TestListenCloses(ListenSocketsWhenEveryWorkerRingSetupFails|ListenSocketWhenOneWorkerRingSetupFails|ListenSocketRingAndEventfdWhenInitialSubmitFails)$' \
  -f count=10 -f shards=5 -f arches=both -f timeout=10m -f extra='CELERIS_REQUIRE_IOURING_WORKERS=1'
```

Queue it: dispatch only when no cluster run is pending (the guard refuses
otherwise), and add it to `evidence/_queue/cluster.tsv` with its ETA:

    ETA = bootstrap (about 2 min; 12-15 on a cold runner-tarball cache)
        + the slower host: setup (2-4 min; +2 with -race) + quiet wait (timing: 1-3, at most 10)
                           + the sum of its shards' go test time
        + teardown (about 3 min)

A shard's go test time is its first compile (20 to 60 s) plus the test run;
later shards of the same case only re-link. The bare-metal time per shard is
measured by the first cluster runs; until then use the GitHub run's
`elapsed_s` as an upper estimate.

## Timing mode

`mode: timing` (cluster only) measures two to four arms, each a celeris ref
named in `celeris_ref` (`A=<ref> B=<ref>`), for a pre-registered A/B
question. Two arms may name the same commit: an A/A control.

- **One process per observation.** A timing runs exactly one package. Each
  observation is one `go test` process of one arm; go test runs the test
  binary through `-exec tools/stresstally/obs.sh`, which measures only the
  binary (go test re-links it every time): wall time, user and system CPU,
  the load before and after, the binary's sha256, and, when `perf` works on
  the host, user-mode instructions, cycles and task clock (`perf stat`; on a
  heterogeneous host such as msr1's big.LITTLE SoC, perf counts each core
  type on its own PMU and the observation records the sum). It
  writes one `stress-obs:` line into the shard's log; a shard with no such
  line, two, or one without its wall time, binary or (under
  `pmu=required`) instruction count is UNPARSED (reason `observation`), not
  an observation. Every timing `go test`
  builds with `-trimpath`, so each arm's checkout directory is not in its
  binary and two arms of one commit build the same bytes.
- **Counterbalanced.** A block runs every arm once, in a Williams order:
  every arm comes first equally often and follows every other arm equally
  often (two arms: AB, BA, AB, BA, ...). `shards` is the number of blocks and
  must be a multiple of the order's period (2 for two arms, 6 for three, 4 for
  four). All arms of a block share one `-shuffle` seed.
- **Exclusive, pinned, quiet.** The group keeps every other cluster run off
  the hosts. Before the first observation the host job builds every arm's
  test binary once (so the build cache holds every compile and no
  observation directly follows one), then waits up to 10 minutes
  for a quiet host (busy CPU under 5 % over 5 s and a 1-minute load under
  1.0); a host that never gets quiet refuses every observation, so no data is
  taken, and none is ever dropped afterwards. Every observation is pinned
  (`taskset`) to `cpus` primary SMT threads of the host's fastest core class,
  never cpu0's core; their SMT siblings stay idle. GOMAXPROCS follows. A
  class is one `cpu_capacity` and, on arm64 (where a kernel may report every
  core of a big.LITTLE SoC at 1024), one core type and cluster frequency;
  the host facts list every class found, and too few CPUs in the fastest
  one refuses every observation. Governor, boost and `perf_event_paranoid`
  are recorded, never changed. `pmu=required` refuses every observation when
  `perf` cannot count (not installed, or `perf_event_paranoid` above 2). A
  refused timing builds nothing and waits for nothing: each shard's log says
  why, and go test never starts.
- **Output.** Each arm is a case that must PASS, judged against its own
  commit. The summary adds `observations.tsv` (one row per observation in run
  order: arch, host, block, arm, its position in the block, commit, binary
  sha256, exit, wall_ns, user_s, sys_s, loads, perf counts, CPU set, shard
  status), `arms/<ARM>/` (a single-case summary per arm, so
  `stresstally compare out/arms/A out/arms/B` compares the arms' failures),
  and a descriptive table. The verdict on the A/B question is the
  pre-registered analysis of `observations.tsv`, never that table.
- **The binaries are checked.** On each host every observation of an arm
  must have run one binary (else the arm fails with `binary-drift`), and two
  arms of one commit the same binary as each other (else both fail with
  `aa-binaries-differ`: the build was not reproducible, so a difference
  between them need not be a code difference). An A/A control therefore
  shows one sha256 per host, the same for both arms; the two hosts' differ,
  being two architectures. The summary lists what it found.

```sh
gh workflow run celeris-stress.yml --repo goceleris/probatorium --ref stress/runs \
  -f target=cluster -f mode=timing \
  -f celeris_ref='A=9f4d89b171db7838dbcc3ece2107191bc15b25f8 B=9f4d89b171db7838dbcc3ece2107191bc15b25f8' \
  -f packages=./engine/iouring -f run='^(TestSockaddrString|TestParseSendZCResult|TestUseSendZC)$' \
  -f count=50 -f shards=4 -f arches=both -f timeout=2m -f timing='cpus=4 pmu=optional'
```

This is an A/A run (one commit in both arms): both arms PASS, eight
observations per arch in the order A B B A A B B A, and one binary sha256
across all of them.

## Bench mode

`mode: bench` (cluster only) is `go test -bench` of one package at one to four
celeris commits, taken the way a timing is taken: the same arms, the same
counterbalanced blocks, the same quiet host and pinned CPUs. It is the
before/after of a pull request's cost claim (benchstat on the cluster, not on a
laptop). Use `celeris_ref` for the arms (`A=<base>,B=<candidate>`), `packages`
for the one package, `run` for the `-bench` regexp, `shards` for the number of
blocks (one sample of every benchmark per block, per arm), `count` for the
`-count` of each observation (leave it at 1: a sample per process, interleaved),
`extra` for `-benchtime=DUR|Nx` (default go's 1s) and `timing=cpus=N`.

- **One process per observation, from a prebuilt binary.** Every arm's test
  binary is built once (`go test -c -trimpath`, the toolchain of the first arm's
  `go.mod`, the same for every arm) before the quiet check and kept. An
  observation is one run of one arm's binary, `-test.run '^$' -test.bench RE
  -test.benchmem -test.count N`, pinned (`taskset`) to the CPU set a timing
  would use (the fastest core class, never cpu0's core), in the arm's own
  package directory, by `tools/stresstally/bench-obs.sh`. Two arms of one commit
  build the same bytes.
- **Interleaved.** A block runs every arm once, in the Williams order of a
  timing (two arms: AB, BA, ...; three: a period of 6; four: a period of 4), so
  `shards` is a multiple of that period.
- **A floor: name the baseline twice.** `celeris_ref='A=<base>,B=<head>,C=<base>'`
  makes C an A/A arm: its delta against A is what this host does to identical
  code, and a B-versus-A difference not larger than it is inconclusive.
  Three arms: `shards` 18 or 24, not 20.
- **A tree with no result is refused early.** After the first block an arm
  with no benchmark line (the regexp matches nothing at that commit) stops the
  host job with an error naming it, instead of after every block. A benchmark
  that exists only in some arms is listed in the report and not compared;
  benchmarks that exist only in the candidate are measured in their own run
  with ONE arm (`celeris_ref=B=<head>`).
- **Nothing is judged, the run is green when the measurement completed.**
  `summarize` does not run. The summary job runs
  `tools/stresstally/benchreport.sh` on a hosted runner: per arch, one benchstat
  input per arm (every observation, in block order), the arms' commits, test
  binary hashes (the same commit must give one hash; two commits with one hash
  mean the change is not in this test binary) and the highest load seen, and
  `benchstat A=A.txt B=B.txt C=C.txt` (the first arm is the baseline) of
  golang.org/x/perf at the pseudo-version celeris's `.github/tools/go.mod` pins
  for `bench-ab.sh` (`v0.0.0-20261009192801-be2c69fb417e`; built with go 1.27.3
  and 1.27.4). It goes to the step summary and the `stress-summary` artifact
  (`<arch>/benchstat.txt`, `<arch>/<ARM>.txt`, `report.md`); the raw outputs are
  in `stress-log-cluster-<arch>` (`<ARM>__<arch>__<block>.bench`), the host
  record in `stress-host-<arch>`. A failed observation, an arm with several
  binaries or without results is a line in the report, never a red run: the
  dispatcher stops its queue on a red run, and a benchstat table is not a
  cluster fault.
- **No process left behind.** The host job's last step before the Go-state
  wipe (`tools/stresstally/leftovers.sh`, bench only) lists every process whose
  working directory or executable is under the job's work dir, its temp dir or
  `/tmp/cstress` (test binaries, `go test`, compile and link children, taskset
  children), SIGKILLs it (the teardown's `cleanup.yml` does not name test
  binaries) and FAILS the job. This step's own shell, its ancestors and its own
  commands are never listed.
- **Time.** A block of three arms is three processes, each the sum of the
  matching benchmarks' times (about 1.4 s each at `-benchtime=1s`): twelve
  benchmarks are about 17 s. The host job is the cluster fixed cost (checkout,
  toolchain, a cold module and build cache: 2 to 4 min; the bootstrap 2 min,
  12 to 15 cold; the quiet wait 1 to 3; the three prebuilds; the teardown 3)
  plus blocks x arms x that time: 18 blocks of three arms is about 15 min, so
  about 25 to 30 min of cluster per dispatch, both hosts in parallel; halve
  the blocks' part with `-benchtime=500ms`. The plan's bound (printed in the
  plan log) is the job's `timeout-minutes`: fixed + quiet wait + 3 per arm +
  blocks x arms x (`timeout` + 1). `timeout` is the `-test.timeout` of each
  observation: set it to about three times one observation (`1m` for a dozen
  benchmarks at 1 s, bound 142 min for 18 blocks of three arms; the default
  `30m` would bound 54 observations at about 28 hours and the plan refuses it).
- **Not here.** `-race`, `memlock` other than `default`, `-short`, `-cpu`,
  `-shuffle` and every other test flag are refused for a bench; one dispatch is
  one package (a PR that touches two packages' benchmarks is two dispatches).

```sh
# A and C = the commit the candidate branched from, WITH the benchmark file if
# the base lacks it (a commit on a goceleris/celeris branch: the plan refuses a
# commit no branch or tag contains); B = the pull request's branch or head sha.
# Dispatch from a stress/ branch of probatorium, as every cluster run.
gh workflow run celeris-stress.yml --repo goceleris/probatorium --ref stress/runs \
  -f target=cluster -f mode=bench \
  -f celeris_ref='A=9f4d89b171db7838dbcc3ece2107191bc15b25f8,B=sse-broker-replay,C=9f4d89b171db7838dbcc3ece2107191bc15b25f8' \
  -f packages=./middleware/sse \
  -f run='^(BenchmarkBrokerPublishNoStore|BenchmarkSSEBrokerPublishTo(100|1000)Subs|BenchmarkSendBurstQueued732|BenchmarkSendDropFullQueue|BenchmarkSendEvent|BenchmarkEventFormat)$' \
  -f count=1 -f shards=18 -f arches=both -f timeout=1m -f extra=-benchtime=1s -f timing=cpus=4
```

## Examples

A dispatch needs the workflow on the default branch, and runs from the branch
named by `--ref`. Every command names the repository explicitly. Every
`gh workflow run` below is checked against the plan's validation by
`TestDocsExamplesAreValidDispatches`.

### 1. Base vs branch: does celeris#696 take TestDriverHTTPZeroOverhead's failure off the runners?

What is known. `TestDriverHTTPZeroOverhead` (`./engine/iouring`) fails
because of celeris#691, a defect on `main`: `UnregisterConn` only queues a
cancel keyed by the descriptor number, the drivers close the descriptor right
after, and a RECV already armed stays armed on a socket the process no longer
has, so `onClose` never fires. celeris#691 gives the measurements: a
deterministic reproduction (R1, R3) fails 5 of 5 on `main` (`9f4d89b`) and on
the #674 branch alike, and passes 10 of 10 with the fix. celeris#696 is the
proposed fix, with R3 as its regression test.

The open question. How often the natural test fails on the CI runners, per
process, on `main` and with #696. The deterministic test answers whether the
fix works; this pair answers what the runners see.

The arms:

- **base**: the commit #696 branches from, as a full sha; **branch**: #696's
  head, as a full sha. A branch name could move between the two dispatches.
- **Everything else identical**, down to the probatorium commit: both
  dispatched from the same `stress/runs`, back to back, with no refresh of
  `stress/runs` in between. `compare` refuses a pair that differs in any
  input but the celeris commit, or in the probatorium commit the two runs
  came from (`github.sha`, which `report.json` records as
  `plan.probatorium_sha`); the per-process rate grows with `count`, so even
  that must match.
- **One test**, by `-run`, that exists on both commits (the defect needs no
  other test). A test only one arm has shows as "not in this arm".
- **CI's shape** for this package: `-race` at the runner's 8 MiB memlock, as
  celeris CI's unit job runs `./internal/engine/iouring`.
- **20 shards per arch**, the most there is: 20 processes per arch per arm.

```sh
branch=$(gh api repos/goceleris/celeris/pulls/696 --jq .head.sha)
base=$(gh api "repos/goceleris/celeris/compare/main...$branch" --jq .merge_base_commit.sha)
for ref in "$base" "$branch"; do
  gh workflow run celeris-stress.yml --repo goceleris/probatorium --ref stress/runs \
    -f celeris_ref="$ref" -f packages=./internal/engine/iouring -f run='^TestDriverHTTPZeroOverhead$' \
    -f count=20 -f shards=20 -f arches=both -f memlock=8m -f race=true -f timeout=10m
done
```

Both runs must PASS or FAIL for the right reason before they are compared:
every shard `complete`, no `arch-gap`. Then, with the two `stress-summary`
artifacts downloaded:

```sh
gh run download <base-run-id> --repo goceleris/probatorium -n stress-summary -D base
gh run download <branch-run-id> --repo goceleris/probatorium -n stress-summary -D branch
go run ./tools/stresstally compare base branch
```

`compare` prints, per test and arch, the base's and the branch's failed / ran
processes and Fisher's exact test (two-sided) on those counts, and a `NOTE`
for anything that qualifies the pair: a shard that did not complete, or a
kernel or image that differs between the arms.

What the pair can and cannot say, at 20 processes per arch per arm:

- **The fix takes the failure off the runners** only if, on an arch, the
  base fails in at least 6 of 20 processes and the branch in none: 6 of 20
  against 0 of 20 is p = 0.0202. The rule is tried on two arches, so each
  arch is held to 0.05 / 2 = 0.025 (Bonferroni), and the chance that
  either arch says "fixed" when neither arm differs is at most
  2 x 0.0202 = 0.040. At 0.05 per arch it would be up to 2 x 0.047 = 0.094
  (0.092 if the arches are independent): 5 of 20 against 0 of 20 is
  p = 0.047 and does not suffice, nor does 4 of 20 (p = 0.106). `compare`
  marks p < 0.05 with `*`, uncorrected, and prints the corrected threshold
  for the rows it compared.
- If the base fails in fewer, the pair cannot tell the arms apart at this
  size, whatever the branch does. 0 failing processes of 20 bounds the
  per-process rate at 16.8% (exact, 95%). The evidence that the fix works is
  then #696's deterministic test, not this pair.
- An A/A pair (the base dispatched twice) shows how far two runs of the same
  commit drift; `compare` labels it.

### 2. The rate of one flaky test under -race

```sh
gh workflow run celeris-stress.yml --repo goceleris/probatorium --ref stress/runs \
  -f celeris_ref=main -f packages=./internal/wakefd -f run='^TestConcurrentSetAndSignal$' \
  -f count=100 -f shards=20 -f arches=both -f memlock=8m -f race=true -f timeout=20m
```

20 processes per arch, 100 iterations each. No failing process in 20 bounds
the per-process rate at 16.8% (exact, 95%). The 2000 iterations would bound a
per-iteration rate at about 0.18% (the exact 95% upper bound for 0 in 2000 is
0.184%) only if the 100 iterations inside one process were independent
trials, which the summary does not assume: it reports them as counts.

### 3. Skipping forbidden, memlock raised

The celeris#656 init-failure tests need two io_uring workers; at 8 MiB they
skip. Raise memlock and forbid the skip:

```sh
gh workflow run celeris-stress.yml --repo goceleris/probatorium --ref stress/runs \
  -f celeris_ref=main -f packages=./internal/engine/iouring \
  -f run='^TestListenCloses(ListenSocketsWhenEveryWorkerRingSetupFails|ListenSocketWhenOneWorkerRingSetupFails|ListenSocketRingAndEventfdWhenInitialSubmitFails)$' \
  -f count=50 -f shards=4 -f arches=both -f memlock=unlimited -f race=true -f timeout=20m \
  -f extra='CELERIS_REQUIRE_IOURING_WORKERS=1'
```

### 4. A test CI never runs

`TestWriteBufBackpressureClosesSlowConsumer` skips unless
`GOTEST_BACKPRESSURE=1` ("loopback TCP auto-tuning makes this
non-deterministic on CI"), so no CI job runs it. Its rate on the runners:

```sh
gh workflow run celeris-stress.yml --repo goceleris/probatorium --ref stress/runs \
  -f celeris_ref=main -f packages=./internal/engine/epoll -f run='^TestWriteBufBackpressureClosesSlowConsumer$' \
  -f count=5 -f shards=20 -f arches=both -f memlock=8m -f race=false -f timeout=10m \
  -f extra='GOTEST_BACKPRESSURE=1'
```

### Finding the result

```sh
gh run list --repo goceleris/probatorium --workflow celeris-stress.yml --limit 5
gh run view <run-id> --repo goceleris/probatorium            # jobs; the summary job's page has the tables
gh run download <run-id> --repo goceleris/probatorium -n stress-summary -D stress-<run-id>
gh run download <run-id> --repo goceleris/probatorium -p 'stress-log-*' -D logs-<run-id>
```

`tools/stresstally tally <dir>` judges a directory of downloaded shard logs
locally (`go run ./tools/stresstally tally logs-<run-id>`).

## The self-test

A pull request that changes the workflow or `tools/stresstally/` runs the
workflow's self-test instead of a dispatch: five fixed cases, each with a fixed
expected outcome, on both arches, against a pinned celeris commit
(`selfTests` in `tools/stresstally/plan.go`). Each case is written as the
dispatch inputs a person would type (`IN_*`, exactly as the workflow passes
them) and planned by the dispatch code (`inputsFrom`, `planDispatch`,
`Entries`), after the same default-branch refusal a dispatch meets:

| case | what runs | expected |
|---|---|---|
| `good` | pure tests with subtests, `-race`, 3 runs x 2 shards per arch, one test skipping under `-short` | PASS; each test PASS exactly 6 times in 2 processes per arch, 0 failing; the skipping test SKIP 6, PASS 0, in no process |
| `fail` | the three celeris#656 tests at 8 MiB with `CELERIS_REQUIRE_IOURING_WORKERS=1`, 2 runs in one process | FAIL (`test-failures` only); each test FAIL twice per arch, in 1 failing process of 1 |
| `skip` | the same tests at 8 MiB without it | FAIL (`nothing-ran` only); each test SKIP once per arch |
| `timeout` | a test that needs 1.3 s under a 1 s go test timeout | FAIL; every shard `UNPARSED` (`timeout`); the test has one run without a verdict |
| `none` | a `-run` that matches nothing (go test exits 0) | FAIL; every shard `UNPARSED` (`no-verdicts`) |

The run is green only when every case comes out exactly as expected, so a
change that let a failure, a skip, a timeout or an empty run pass as a PASS
turns it red.

## First dispatch after a change to the workflow

The self-test runs the dispatch path's planning, but not a `workflow_dispatch`
event itself, which only exists once the workflow is on `main`. After a merge
that changes the workflow, refresh `stress/runs` and run these two:

```sh
# 1. The default-branch refusal, on the runner. Nothing of celeris runs.
gh workflow run celeris-stress.yml --repo goceleris/probatorium --ref main \
  -f celeris_ref=9f4d89b171db7838dbcc3ece2107191bc15b25f8 -f packages=./engine/iouring \
  -f run='^(TestSockaddrString|TestParseSendZCResult|TestUseSendZC|TestAbandonedResponseCountsAsSendPeerGone)$' \
  -f count=3 -f shards=2 -f arches=both -f memlock=8m -f race=true -f timeout=5m -f extra=-short
# 2. The self-test's good case as a real dispatch.
gh workflow run celeris-stress.yml --repo goceleris/probatorium --ref stress/runs \
  -f celeris_ref=9f4d89b171db7838dbcc3ece2107191bc15b25f8 -f packages=./engine/iouring \
  -f run='^(TestSockaddrString|TestParseSendZCResult|TestUseSendZC|TestAbandonedResponseCountsAsSendPeerGone)$' \
  -f count=3 -f shards=2 -f arches=both -f memlock=8m -f race=true -f timeout=5m -f extra=-short
```

Expected:

1. The run on `main` is red at `plan`, which prints
   `dispatch this workflow from a branch other than main`; no shard job
   starts and `summary` is skipped.
2. The run on `stress/runs` is green. `plan` prints `event workflow_dispatch`,
   `stress/runs`'s commit as the probatorium commit, 1 case and 4 shard jobs
   with a 25-minute job limit; all four shards are
   `complete` on `ubuntu-24.04` and `ubuntu-24.04-arm`; the summary says
   `1 of 1 case(s) as expected` and case `stress` PASS; per arch,
   `TestSockaddrString`, `TestSockaddrString/ipv4`,
   `TestSockaddrString/ipv6-loopback`, `TestParseSendZCResult`,
   `TestUseSendZC` and `TestUseSendZC/large-linked` PASS 6 times with
   `0 / 2` processes failed, and `TestAbandonedResponseCountsAsSendPeerGone`
   SKIP 6, PASS 0, `0 / 0`; no arch gap; every job's "Set up job" shows
   `Cache mode: none`. A kernel warning, if the two arches got different
   kernels that day, is information, not a failure.
