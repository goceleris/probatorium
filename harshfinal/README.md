# harshfinal: the frozen harsh matrix on the bench cluster

This directory runs the frozen harsh matrix (239 runs against real Postgres, Redis, Valkey and memcached servers) on a cluster host instead
of a laptop. It adds a workflow, a layer of host scripts around the frozen runner, and tests. It does not change the matrix: the
test sources, the lane lists, the sizes and the verdict rules are the frozen files, byte for byte.

## What is here

| path | what |
|---|---|
| `F/` | the frozen files: the Go test sources of the matrix (`harsh-matrix/hmx`), the runner and assembler scripts, the lane lists, the controls' patches, the definition. **Never edited.** |
| `F/MANIFEST.sha256` | the manifest the laptop froze (79 lines), as given |
| `F-SUBSTITUTED.txt`, `F-NOT-SHIPPED.txt` | the only two differences between `F/` and that manifest (see below) |
| `MANIFEST-CLUSTER.sha256` | sha256 of every shipped file (`F/` and the new files) and of the two workflow files |
| `bin/uptime`, `bin/shasum` | Linux shims, first on `PATH` inside `run.sh` and `build.sh` only |
| `paths.sh verify.sh docker-ready.sh images.sh fixtures.sh build.sh run.sh probe.sh lib.sh` | the host layer, one step each |
| `final-rerun-loop.sh`, `merge-rerun.py` | the re-run rounds of hang rows that load excused |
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
| `mode` | `probe`, `smoke`, `final` or `rerun` (below) |
| `manifest_sha256` | the sha256 of `harshfinal/MANIFEST-CLUSTER.sha256` at the dispatched ref; the dispatch is refused on any other value |
| `reason` | one line, recorded in the step summary |

```
gh workflow run harsh-matrix-final.yml --repo goceleris/probatorium --ref main \
  -f mode=probe -f host=msa2-server -f celeris_sha=<40 hex> \
  -f manifest_sha256=$(sha256sum harshfinal/MANIFEST-CLUSTER.sha256 | cut -d' ' -f1) -f reason="host facts"
```

`final` and `rerun` are accepted from `main` only; `probe` and `smoke` also from a branch, so the machinery can be tried before a merge.

| mode | what runs | job limit |
|---|---|---|
| `probe` | facts only: kernel, CPUs, memory, boot id, runner user and sudo, whether `/tmp` and the home directory are tmpfs, disks, Docker (installed? usable? what a repair would take), one small image pulled, a Docker network created and removed, a tmpfs mount. No fixtures, no build. | 90 min |
| `smoke` | the whole path on the smoke lists (31 real cells, about one hour on two workers): verify, Docker, images, databases, build, the four phases, one re-run round, the master table. Records the binary hashes. | 240 min |
| `final` | the same on the frozen lane lists: phases 1 to 4 of `run_final.sh` (phase 2, the hang-class runs, on ONE worker), then up to 8 re-run rounds. Needs `expected/BINARIES-<arch>.sha256`. About 20 hours. | 1500 min |
| `rerun` | only the re-run rounds, on the results of the newest `final` run of that commit that is still on the host, with fresh databases and the binaries checked against the recorded hashes | 600 min |

The run step of every mode has its own limit, shorter than the job's, so the upload that follows always has time.

## What a host job does

1. `paths.sh` decides where everything lives and exports it (`HM_S`, `HM_OUT`, `HM_R`, ...). The directory is `$HOME/harsh-matrix-final/<mode>-<sha12>-<run id>-<attempt>` on the runner user's disk: **never under `/tmp`** (the cluster's `/tmp`, and the runner directory inside it, are tmpfs and are wiped), and never inside the runner directory.
2. `verify.sh` checks the shipped files against both manifests, records the host, and refuses a results path on tmpfs or with less than 60 GiB free.
3. `docker-ready.sh` checks that the runner user can use Docker. If not, and only outside a probe, it repairs the host the way the repository's `dbservices` role does (`docker-ready.yml` runs the role locally), which needs passwordless sudo; otherwise it stops with a message. That repair is not manifest-tracked, so the teardown's cleanup does not purge what it installed: Docker stays on the host. Run `mode=probe` first; it says whether a repair would be needed and possible.
4. `images.sh` pulls `golang:1.27.4`, `postgres:16`, `redis:7.4`, `valkey/valkey:8`, `memcached:1.6.41`. If a plain pull fails, it pins the Cloudflare R2 host in `/etc/hosts` exactly as the `dbservices` role does, and removes the pin on exit.
5. `fixtures.sh` creates the network `hm-net`, the volumes `hm-gomod` and `hm-gocache`, and starts `hm-pg`, `hm-mc`, `hm-mc2`, `hm-redis`, `hm-valkey`, `hm-rcl` one at a time with the health checks of the freeze procedure. Every flag is that of `F/harsh-matrix/servers.sh`, with two declared differences: the Postgres data directory sits on a 16 GiB tmpfs (the cluster's own history says a durable Postgres on a docker volume wears the NVMe), and `hm-mc2` (`memcached -m 768`), which `servers.sh` never creates, is created here.
6. `build.sh` clones celeris, adds the worktrees the frozen build scripts expect, and runs `build_final.sh` and `build_controls.sh` for the host's own architecture in `golang:1.27.4`. It writes `BINARIES.sha256`. In `final` mode the result must equal `expected/BINARIES-<arch>.sha256` (the smoke's file, committed in a small change before the final); any difference fails the job.
7. `run.sh` runs the matrix, prints a status line and the head of the master table to the job log every 20 minutes, and ends with the re-run loop. The loop starts a round only if its estimated length (the boxes of the runs to repeat) plus 15 minutes fits before the run step's limit; otherwise it stops and names the open cells in `RERUN-STILL-OPEN.txt`. They stay INCONCLUSIVE; a later `mode=rerun` can take them up.
8. The results area (`out/`: results, re-run directories, master table, facts, binary hashes) is uploaded with `if: always()`, kept 30 days.

The teardown removes every container and volume (the cluster's cleanup does), so the databases do not survive a run. The cleanup, the runner teardown and the runner-down composite sweep `/tmp/celeris-*`, the runner directory and Docker state, not the runner user's home, so the results area survives the teardown: `mode=rerun` re-uploads the newest final run's `out/` of that commit, which is also the fallback if the final's own upload did not complete. A host reboot or a lost runner in the middle loses the run; it is repeated. There are no interim uploads.

## What the manifests verify

`MANIFEST-CLUSTER.sha256` lists every shipped file and the two workflow files. Its own sha256 is the `manifest_sha256` input; it is written in the pull request, never inside a file the manifest lists. `check-manifest.sh` (run by the plan job, by `verify.sh` and by a Go test) checks:

- every line of `MANIFEST-CLUSTER.sha256` matches its file, and no shipped file is missing from it;
- the copy of `F/` against the laptop's own manifest: 44 files are byte-identical, 8 carry one declared mechanical substitution (the laptop's home and scratchpad path prefix replaced by `/laptop-path-removed/`; the hashes before and after are in `F-SUBSTITUTED.txt`), and 27 lines name files that are not shipped (the freeze-check records of 28 and 29 November and `BINARIES-FREEZECHECK.sha256`; `F-NOT-SHIPPED.txt`). The manifest file itself is the 53rd file of `F/`.

The eight substituted files all default `HM_S` (the scratch directory) to that path. `HM_S` is exported by `paths.sh` to every later step and by `run.sh` to the frozen scripts; every shipped script that starts a frozen one refuses to run without it, and a test greps every output of the dry runs for `/laptop-path-removed`.

## The load rule, in two sentences

A hang is excused only by a load reading above the host's CPU count (`nproc`, read at run time; the frozen thresholds are command-line arguments: `prefinal_results.py --load-limit`, `prefinal_watch.py --high/--low/--alert`), so on an idle host a hang is a FAIL at once; above it the cell is INCONCLUSIVE and is re-run alone by the loop. ONE-WORKER engages when the load stays above the CPU count for ten consecutive minutes while the Postgres lane runs, and ends below 0.8 times the CPU count. A wrong value, a panic, a false success, a next-call failure and a race are a FAIL at any load; SLOW is recorded only.

`prefinal_watch.py` rebuilds the master table by calling the assembler without `--load-limit`, which would judge at the frozen default of 7. `run.sh` therefore starts the watcher with `--no-master` (it still samples the load, applies ONE-WORKER and writes `ALERTS.log`) and builds the master table itself with the host's limit, naming every new FAIL row in the job log.

## What the smoke can and cannot show

The smoke runs a few of the shortest cells of every lane, including a hang-class `-pb-` run, a Redis Cluster run, a memcached run on `hm-mc2`, a `ctl-ca` and a `ctl-d` control, through the same frozen runner, the same four phases and the same assembler, on its own lane lists (`smoke/lists`, the frozen lines unedited; `smoke/select.py --check` proves it).

It can show that the machinery works on the host: the manifest check, Docker and the image pulls, every fixture and its health check, the builds and their hashes, the load readings and the `uptime` shim, the watcher, the master table, the re-run round, the upload, and the teardown. It records the load readings of the matrix's own two workers on that host.

It cannot show the matrix's verdict. The cells are the shortest ones, at their frozen sizes, so most rows are far short of the failure counts the size rule needs and read INCONCLUSIVE by name. A smoke without a FAIL is not evidence that the final has none. It cannot show how the 20-hour run behaves (disk growth, a reboot, fixture memory over time), and its Postgres is fresh.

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
| `hmx/k_outq_linux_test.go`, `k_outq_other_test.go` | build-tagged by OS | the Linux file builds in `golang:1.27.4` (the frozen builds were made in the laptop's Linux VM) |
| `tools/laptop-lock.sh` | BSD `stat -f %m` | **not used on the cluster**: the concurrency group is the lock; not started |
| freeze page, night procedure | `pmset`, `caffeinate`, the 10-minute idle gate | not part of any frozen script; replaced by the void rules (host reboot, boot id change, fixture restart or OOM, binary hash mismatch, disk below 40 GiB), which `run.sh` records |

No frozen file needed an edit.

## Declared elsewhere

The dated declaration of the final on the cluster (host, binaries and hashes, fixtures, the `uptime` shim, the load rule, void rules, the new manifest hash) is a separate document. Not changed: assertions, cells, lane lists, sizes, boxes, verdict rules, the one percent close-after bound, the known-race exception.

## Tests

```
docker run --rm -v "$PWD":/repo:ro golang:1.27.4 bash /repo/harshfinal/tests/run-all.sh
```

Read-only on purpose: any write into `F/` fails. About three minutes. `go test` of the root package also runs the workflow tests
(`workflow_harsh_matrix_final_test.go`) and the manifest check. After any change to a shipped file, regenerate the manifest with
`bash harshfinal/make-manifest.sh` and use the new hash as `manifest_sha256`.
