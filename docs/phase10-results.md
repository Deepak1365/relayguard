# Phase 10 results: horizontal workers, concurrency chaos, load (step 10e evidence)

Date: 2026-11-28 local (UTC times below are 2026-11-29 00:14Z to 00:37Z). Commit: 15b51571489b67dfe99f365d012dad12cd8647ca.
`git status --porcelain` was empty before `dev.ps1 build`.
All data is synthetic seeded history. All statements are "on this machine" (a laptop on AC power, Postgres in Docker Desktop); none is a claim about other
hardware. Raw outputs, run metadata (`date=`, `cmd=`, `exit=`, `end=`) and the receiver log are in the session scratchpad
`C:\Users\adabs\AppData\Local\Temp\claude\bae3b7b563753f5f\79ee671a-6bfa-4c5b-a934-0c5d9579d3ca\scratchpad\` (not committed). Chaos `-out` files were written
to the scratchpad first and copied unchanged into `results/`; loadgen was not given `-out`: `results/phase10-l1-drain.md` and `results/phase10-l2-rate.md`
embed each run's captured stdout and stderr unchanged, preceded by the wrapper's `date=`/`cmd=` lines and followed by `exit=`/`end=`.

## Hardware and software (scripts/hw-info.ps1, run 2026-11-29T00:14:33Z)

Same text in `results/phase10-hardware.md` (that file has no commit stamp of its own: it is a machine snapshot,
not a run; it was taken during this evidence session at commit 15b5157, see the header above; note added
2026-11-29, audit):

```text
hw-info date: 2026-11-29T00:14:33Z
cpu: 12th Gen Intel(R) Core(TM) i7-12700H, cores=14, logical=20, max_clock_mhz=2700
ram: 15.7 GiB physical
os: Microsoft Windows 11 Home version=10.0.26300 build=26300
power plan: Power Scheme GUID: 3003eeb1-126c-449f-a72f-e4f7bc470de8  (Acer)
battery: status=2 (2 = on AC, 1 = on battery), charge=80%
go: go version go1.27.4 windows/amd64
docker: server=29.8.2 cpus=20 memory_bytes=8171728896 os=Docker Desktop kernel=6.6.87.2-microsoft-standard-WSL2
postgres: PostgreSQL 17.11 (Debian 17.11-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
postgres setting: max_connections = 100
postgres setting: shared_buffers = 128MB
postgres setting: effective_cache_size = 4GB
postgres setting: work_mem = 4MB
postgres setting: synchronous_commit = on
postgres setting: fsync = on
postgres setting: wal_level = replica
postgres setting: max_wal_size = 1GB
postgres setting: checkpoint_timeout = 5min
postgres setting: random_page_cost = 4
postgres setting: default_transaction_isolation = read committed
postgres setting: track_io_timing = off
```

Postgres runs in Docker Desktop (20 CPUs visible, about 8.2 GB memory). The laptop was on AC (battery status=2, charge 80%), as the user confirmed.
No thermal or clock data was captured.

## Binaries and receiver

`dev.ps1 build` output: `built bin\worker.exe, bin\relay.exe, bin\naive.exe, bin\chaos.exe, bin\admin.exe, bin\loadgen.exe`. Output of
`go version -m bin\loadgen.exe bin\worker.exe bin\relay.exe bin\chaos.exe`, filtered to the `bin` and vcs lines (taken before the runs; the files were not
rebuilt afterwards; scratchpad `vcs.txt`):

```text
bin/loadgen.exe: go1.27.4
	build	vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca
	build	vcs.modified=false
bin/worker.exe: go1.27.4
	build	vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca
	build	vcs.modified=false
bin/relay.exe: go1.27.4
	build	vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca
	build	vcs.modified=false
bin/chaos.exe: go1.27.4
	build	vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca
	build	vcs.modified=false
```

- The receiver was started in the background with `powershell.exe -NoProfile -ExecutionPolicy Bypass -File dev.ps1 receiver` (that is `go run ./cmd/receiver`,
  so there is no receiver binary and no receiver vcs line; deviation). Startup line: `RelayGuard receiver listening on 127.0.0.1:8080`. The listening
  process was receiver.exe PID 11600 (parents go.exe 20396, powershell.exe 13780); all three were stopped by PID after the last run. Afterwards `/healthz`
  gave no answer, nothing listened on 8080 or 8091, and `dev.ps1 reset-data` ran. The same receiver served all runs (it was not restarted between runs).
  Its log (166860 lines, scratchpad `receiver.log`) has no line matching `error` (case-insensitive).
- Before every run `tasklist` showed no worker.exe, relay.exe, loadgen.exe or chaos.exe (checked by a wrapper script that aborts otherwise) and
  `dev.ps1 reset-data` ran. No DB test was run. No run exited non-zero, so there were no reruns.
- Chaos flags are copied from CI steps R1 to R4 (`.github/workflows/ci.yml`) with `-workers`/`-relays` added, and `bin/worker.exe`/`bin/relay.exe` (Windows
  names) instead of the CI paths. Seeds follow the plan (10e).

## What these runs are, and are not

- relayguard runs carry extra `changelog_*` checks (the outbox run also `outbox_*`/`effect_*` checks). No naive comparison is made in this document.
- Naive is excluded from every load number (plan Q5): it applies inline and does far less work and is incorrect under faults, so a throughput comparison
  would mislead. Its correctness comparison is in the earlier phases.
- Q3: `-crash-rate` and `-kill-interval` (and `-relay-*`) apply to EACH supervised process, so with `-workers 4` the total crash and kill rate is about four
  times that of one worker (the result files say this too). Compare `hard_kills` across rows accordingly.
- The done/stale split varies from run to run under crashes and more so with several workers (known, not a bug: `docs/phase5-results.md:739`).
- Each chaos run is one sample of a wall-clock-timed fault schedule. A pass is not proof of the absence of bugs.
- Q2: the worker sleeps 500 ms after every claim that finds nothing (`cmd/worker/main.go:106-112`, no change made). That is a floor on pickup latency
  when the queue is empty. It was not measured separately (deviation from plan Q2). The L2 backlog samples at 254/s often fall to single digits, so
  workers probably did hit empty claims during L2, and the `db_*` percentiles may include part of that sleep; the runs do not separate it.
- Q7: `received_at` and `processed_at` both default to `now()`, which is the transaction START time. `processed_at - received_at` (the `db_*` columns) is the
  wait from the receiver's insert to the start of the worker's processing transaction. It excludes the apply time inside that transaction.
  The L1 end time is `max(processed_at)`, so it excludes the last transaction's own apply time. The L1 start is the DB clock just before the workers launch,
  so it includes process start-up and connecting.
- `deadlocks_after` is read after a fixed 2 s wait following the worker stop (stats flush on backend exit or when idle), so a deadlock in the last moments
  could be missed.

## Summary: chaos runs

| Run | Command (short) | Seeds | Wall (UTC) | failing_seeds | violations | restarts / hard_kills |
|---|---|---|---|---|---|---|
| C1 crash, 4 workers | R1 flags `-workers 4` | 1-20 | 00:15:15 to 00:16:29 | 0 | 0 | 370 / 127 |
| C2 hot customer, 4 workers | R1 flags `-workers 4 -customers 2 -max-invoices 20` | 1-10 | 00:17:21 to 00:17:51 | 0 | 0 | 104 / 57 |
| C3a poison 2, 4 workers | R2 flags `-workers 4`, seeds 1-5 | 1-5 | 00:17:52 to 00:18:40 | 0 | 0 | 228 / 83 |
| C3b poison 2, 1 worker | same, `-workers 1` | 1-5 | 00:18:41 to 00:19:39 | 0 | 0 | 146 / 19 |
| C4 outbox, 2 relays | R3 flags `-relays 2`, seeds 1-5 | 1-5 | 00:24:04 to 00:25:06 | 0 | 0 | 79 / 25 (relay 80 / 18) |
| R1 regression, 1 worker | CI R1 | 1-3 | 00:25:07 to 00:25:19 | 0 | 0 | 32 / 3 |
| R2 regression, 1 worker | CI R2 | 1 | 00:25:20 to 00:25:31 | 0 | 0 | 29 / 3 |

Wall times are from `date` before and after the command (reset-data excluded). Every run exited 0.

## C1: crash, 4 workers, seeds 1-20

```text
./bin/chaos.exe -target relayguard -seeds 1-20 -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s -workers 4 -out <scratchpad>/phase10-chaos-workers4-crash.md
RESULT target=relayguard seeds=20 failing_seeds=0 violations=0 restarts=370 hard_kills=127 workers=4
```

Result file: `results/phase10-chaos-workers4-crash.md`. Slowest seed 7.882 s (seed 4; per-seed times from the console output in
`results/phase10-chaos-stdout.md`, the `-out` files have no time column).

## C2: hot customer, 4 workers, seeds 1-10

```text
./bin/chaos.exe -target relayguard -seeds 1-10 -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s -workers 4 -customers 2 -max-invoices 20 -out <scratchpad>/phase10-chaos-hot-workers4.md
RESULT target=relayguard seeds=10 failing_seeds=0 violations=0 restarts=104 hard_kills=57 workers=4
```

Result file: `results/phase10-chaos-hot-workers4.md`. With 2 customers and up to 20 invoices each the histories are short (12 to 37 events per seed),
so each seed finished in 1.5 to 4.6 s (slowest 4.599 s; console output in `results/phase10-chaos-stdout.md`).

## C3: poison, 4 workers vs 1 worker, seeds 1-5

```text
./bin/chaos.exe -target relayguard -seeds 1-5 -poison 2 -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s -workers 4 -out <scratchpad>/phase10-chaos-poison-workers4.md
RESULT target=relayguard seeds=5 failing_seeds=0 violations=0 restarts=228 hard_kills=83 workers=4

./bin/chaos.exe -target relayguard -seeds 1-5 -poison 2 -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s -workers 1 -out <scratchpad>/phase10-chaos-poison-workers1.md
RESULT target=relayguard seeds=5 failing_seeds=0 violations=0 restarts=146 hard_kills=19
```

Per-seed wall times as printed by chaos (console output in `results/phase10-chaos-stdout.md`; every seed ended with `dead=2`; events and deliveries per seed are identical in both runs):

| Seed | events | 4 workers (s) | 1 worker (s) |
|---|---|---|---|
| 1 | 84 | 9.425 | 10.937 |
| 2 | 83 | 9.642 | 12.686 |
| 3 | 80 | 9.416 | 10.921 |
| 4 | 78 | 9.661 | 11.928 |
| 5 | 78 | 9.648 | 11.45 |

Observed, not a claim: on these 5 seeds the 4-worker seeds took 9.416 to 9.661 s and the 1-worker seeds 10.921 to 12.686 s, one sample each. The two
poison events are dead-lettered in both configurations and the checker reports 0 violations. Nothing here isolates what the wall time is made of (it
includes lease and backoff waits and crash restarts), and the total kill rate differs between the two runs (Q3).
Result files: `results/phase10-chaos-poison-workers4.md`, `results/phase10-chaos-poison-workers1.md`.

## C4: outbox with 2 relays, seeds 1-5

```text
./bin/chaos.exe -target relayguard -seeds 1-5 -outbox -supervise bin/worker.exe -supervise-relay bin/relay.exe -dup 0.2 -reorder 10 -crash-rate 0.1 -kill-interval 2s -relay-crash-rate 0.05 -relay-kill-interval 5s -lease 1s -sink-lost-ack-rate 0.1 -sink-fail-rate 0.1 -relays 2 -v -out <scratchpad>/phase10-chaos-relays2.md
RESULT target=relayguard seeds=5 failing_seeds=0 violations=0 restarts=79 hard_kills=25 outbox_rows=390 raw_deliveries=468 effects=390 duplicates_absorbed=78 relay_restarts=80 relay_kills=18 relays=2
```

Result file: `results/phase10-chaos-relays2.md`. `effects` equals `outbox_rows`; `duplicates_absorbed` are raw duplicate deliveries that the SYNTHETIC sink
absorbed by `Idempotency-Key`. Seed 2 took 29.004 s, the other four 6.627 to 11.164 s (not investigated; console output in
`results/phase10-chaos-stdout.md`).

## Regression, 1 worker (CI R1 and R2 flags)

```text
./bin/chaos.exe -target relayguard -seeds 1-3 -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s -out <scratchpad>/phase10-regression-r1.md
RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=32 hard_kills=3

./bin/chaos.exe -target relayguard -seeds 1 -poison 2 -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s -out <scratchpad>/phase10-regression-r2.md
RESULT target=relayguard seeds=1 failing_seeds=0 violations=0 restarts=29 hard_kills=3
```

Result files: `results/phase10-regression-r1.md`, `results/phase10-regression-r2.md`. No `workers=` field appears with one worker, as designed.

## L1: drain throughput, N workers

Command per run: `./bin/loadgen.exe drain -workers N -k 2000` (preload 2000 events through the receiver with no worker running, start N plain workers with
no fault injection, wait until nothing is pending). Order of runs: for repeat 1, 2, 3: N = 1, 2, 4, 8. All 12 runs: processed=2000, dead=0,
deadlocks_before=0, deadlocks_after=0, exit 0. Raw output: `results/phase10-l1-drain.md`.

Workload (from the loadgen header): synthetic, customers=200, max-invoices=3, base-seed=1000, so per-customer contention is low; these numbers do not
describe a hot-customer load. `processed` counts done plus stale (stale per run, from the "inbox status counts" lines: N=1 0, N=2 0-1, N=4 1-3, N=8 8-9).
N=8 was run because the machine has 20 logical CPUs (hw-info, plan Q9).

RESULT lines, verbatim, in run order:

```text
# repeat 1, N=1
RESULT mode=drain workers=1 k=2000 processed=2000 dead=0 drain_seconds=9.270314 events_per_sec=215.74 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=60 conn_peak=3
# repeat 1, N=2
RESULT mode=drain workers=2 k=2000 processed=2000 dead=0 drain_seconds=5.196839 events_per_sec=384.85 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=80 conn_peak=4
# repeat 1, N=4
RESULT mode=drain workers=4 k=2000 processed=2000 dead=0 drain_seconds=4.048775 events_per_sec=493.98 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=120 conn_peak=6
# repeat 1, N=8
RESULT mode=drain workers=8 k=2000 processed=2000 dead=0 drain_seconds=3.113215 events_per_sec=642.42 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=200 conn_peak=10
# repeat 2, N=1
RESULT mode=drain workers=1 k=2000 processed=2000 dead=0 drain_seconds=10.179920 events_per_sec=196.47 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=60 conn_peak=3
# repeat 2, N=2
RESULT mode=drain workers=2 k=2000 processed=2000 dead=0 drain_seconds=5.159426 events_per_sec=387.64 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=80 conn_peak=4
# repeat 2, N=4
RESULT mode=drain workers=4 k=2000 processed=2000 dead=0 drain_seconds=3.933749 events_per_sec=508.42 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=120 conn_peak=6
# repeat 2, N=8
RESULT mode=drain workers=8 k=2000 processed=2000 dead=0 drain_seconds=3.158273 events_per_sec=633.26 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=200 conn_peak=10
# repeat 3, N=1
RESULT mode=drain workers=1 k=2000 processed=2000 dead=0 drain_seconds=11.892033 events_per_sec=168.18 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=60 conn_peak=3
# repeat 3, N=2
RESULT mode=drain workers=2 k=2000 processed=2000 dead=0 drain_seconds=5.971565 events_per_sec=334.92 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=80 conn_peak=4
# repeat 3, N=4
RESULT mode=drain workers=4 k=2000 processed=2000 dead=0 drain_seconds=3.022685 events_per_sec=661.66 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=120 conn_peak=6
# repeat 3, N=8
RESULT mode=drain workers=8 k=2000 processed=2000 dead=0 drain_seconds=3.523430 events_per_sec=567.63 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=200 conn_peak=10
```

Computed table (median = the middle of the three `events_per_sec` values; speedup = median(N) / median(N=1)):

| N | events_per_sec run 1, 2, 3 | median (computed) | speedup vs N=1 (computed) | conn_peak | conn_estimate |
|---|---|---|---|---|---|
| 1 | 215.74, 196.47, 168.18 | 196.47 | 1.000 | 3 | 60 |
| 2 | 384.85, 387.64, 334.92 | 384.85 | 1.959 | 4 | 80 |
| 4 | 493.98, 508.42, 661.66 | 508.42 | 2.588 | 6 | 120 |
| 8 | 642.42, 633.26, 567.63 | 633.26 | 3.223 | 10 | 200 |

`max_connections=100`. The loadgen's `conn_estimate` is an upper bound ((N workers + receiver + loadgen) x pool of 20 (max(4, NumCPU))) and exceeds 100 for N=4 and N=8, but the measured `conn_peak`
was 3, 4, 6 and 10, so the limit was not approached in these runs. The values are noisy, three samples each (N=4 spans 493.98 to 661.66, N=1 168.18 to
215.74), and the cause of the spread was not investigated. The speedup is sub-linear on this machine; the runs do not say what limits it (Postgres, the
Docker VM, or the per-event transaction), and the loadgen and receiver compete for the same CPUs.

## L2: open-loop latency, 4 workers, via the receiver

Rates derived from the L1 N=4 median (computed): 50% = 0.5 x 508.42 = 254.21, used as `-rate 254`; 80% = 0.8 x 508.42 = 406.736, used as `-rate 407`
(rounded to whole events per second only to form the flag). Command per run: `./bin/loadgen.exe rate -rate R -warmup 10s -measure 60s -workers 4`; order:
for repeat 1, 2, 3: 254 then 407. Raw output including the 1-second backlog samples: `results/phase10-l2-rate.md`. All 6 runs exited 0 with ack_failed=0,
db_missing=0 and deadlocks 0 before and after. The receiver is a single process and could itself have limited these runs (plan risk); see the ack latency
remark below.

RESULT lines, verbatim, in run order:

```text
# repeat 1, rate 254
RESULT mode=rate rate=254 warmup=10s measure=1m0s workers=4 sent=17780 measured=15239 ack_ok=15239 ack_failed=0 ack_p50_ms=1.339 ack_p99_ms=3.445 db_n=15239 db_p50_ms=61.683 db_p99_ms=411.768 db_missing=0 backlog_max=123 backlog_end=72 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=120 conn_peak=18
# repeat 1, rate 407
RESULT mode=rate rate=407 warmup=10s measure=1m0s workers=4 sent=28490 measured=24419 ack_ok=24419 ack_failed=0 ack_p50_ms=1.565 ack_p99_ms=4.158 db_n=24419 db_p50_ms=621.862 db_p99_ms=10044.637 db_missing=0 backlog_max=2981 backlog_end=2981 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=120 conn_peak=18
# repeat 2, rate 254
RESULT mode=rate rate=254 warmup=10s measure=1m0s workers=4 sent=17780 measured=15239 ack_ok=15239 ack_failed=0 ack_p50_ms=1.293 ack_p99_ms=3.025 db_n=15239 db_p50_ms=56.895 db_p99_ms=409.023 db_missing=0 backlog_max=43 backlog_end=41 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=120 conn_peak=17
# repeat 2, rate 407
RESULT mode=rate rate=407 warmup=10s measure=1m0s workers=4 sent=28490 measured=24419 ack_ok=24419 ack_failed=0 ack_p50_ms=1.442 ack_p99_ms=4.048 db_n=24419 db_p50_ms=46.199 db_p99_ms=352.183 db_missing=0 backlog_max=145 backlog_end=5 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=120 conn_peak=18
# repeat 3, rate 254
RESULT mode=rate rate=254 warmup=10s measure=1m0s workers=4 sent=17780 measured=15239 ack_ok=15239 ack_failed=0 ack_p50_ms=1.323 ack_p99_ms=2.560 db_n=15239 db_p50_ms=58.825 db_p99_ms=150.329 db_missing=0 backlog_max=44 backlog_end=1 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=120 conn_peak=17
# repeat 3, rate 407
RESULT mode=rate rate=407 warmup=10s measure=1m0s workers=4 sent=28490 measured=24419 ack_ok=24419 ack_failed=0 ack_p50_ms=1.822 ack_p99_ms=5.311 db_n=24419 db_p50_ms=1560.247 db_p99_ms=14520.874 db_missing=0 backlog_max=4083 backlog_end=4083 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=120 conn_peak=18
```

Summary (copied from the lines above):

| Rate | Repeat | ack p50 / p99 (ms) | db p50 / p99 (ms) | backlog_max / backlog_end | sustainable? |
|---|---|---|---|---|---|
| 254 | 1 | 1.339 / 3.445 | 61.683 / 411.768 | 123 / 72 | yes |
| 254 | 2 | 1.293 / 3.025 | 56.895 / 409.023 | 43 / 41 | yes |
| 254 | 3 | 1.323 / 2.560 | 58.825 / 150.329 | 44 / 1 | yes |
| 407 | 1 | 1.565 / 4.158 | 621.862 / 10044.637 | 2981 / 2981 | no, backlog grew |
| 407 | 2 | 1.442 / 4.048 | 46.199 / 352.183 | 145 / 5 | yes |
| 407 | 3 | 1.822 / 5.311 | 1560.247 / 14520.874 | 4083 / 4083 | no, backlog grew |

"sustainable?" is my reading of backlog_max, backlog_end and the 1-second samples in the raw file (backlog_end is the last sample inside the measured
window), not a loadgen output. At 254/s the backlog samples stayed small and bounced; at 407/s in repeats 1 and 3 it ended at its maximum.

Unexpected, reported as observed: 407/s is 80% of the L1 N=4 median, but the backlog grew in 2 of 3 runs. In repeat 1 the sampled backlog stayed below
about 150 until t=39 s, then rose by about 100 per second to 2981 at the end of the measured window. In repeat 2 the same rate stayed sustainable. The L1 N=4 values themselves span 493.98 to 661.66, and L2 runs the receiver's inserts at the same time as
processing, while L1 preloads all events before the workers start, so on this machine "80% of the median" was above the sustainable rate in some runs and not in others. The cause of the mid-run slowdown was
not investigated (not tested: receiver or loadgen CPU competition, Docker VM, Postgres checkpointing).
Observed: after the last send (no receiver inserts) the backlog drained at about 300/s in repeats 1 and 3 (raw samples t=70 s onward: 3079 to 1 by
t=81 s, and 4272 to 2 by t=85 s), below every L1 N=4 value, so receiver competition alone does not explain it. Also not tested: inbox size (about 28.5k
rows at the end of an L2 run, computed as 407/s x 70 s, vs 2k in L1) and its effect on the claim query.
The client ack latency (from the intended send time) stayed at 1.293 to 1.822 ms p50 and 2.560 to 5.311 ms p99 in all six runs, including the runs
where the backlog grew, so the receiver's acknowledgement path was not what slowed down at 407/s; the queue shows up in the processing wait (`db_*`). At 254/s
the db p99 ranged from 150.329 to 411.768 ms (Q7: the interval excludes apply time; it may include up to 500 ms of idle-poll sleep, Q2, not separated).

## CI (10d): step R4 and its red proof

Source: the GitHub Actions logs of the two runs below, saved with `gh run view --log` to the lead's scratchpad (not committed,
not evidence by the clean-tree rule; quoted here verbatim). Times are the first and last timestamped log line of each job,
UTC, not the API's job start/end fields.

R4 command, as the CI log prints it:

```
./bin/chaos -target relayguard -seeds 1-8 -dup 0.2 -reorder 10 -supervise bin/worker -crash-rate 0.1 -kill-interval 2s -lease 1s -workers 3 -customers 2 -max-invoices 20 -out ci-out/relayguard-workers.md 2>&1 | tee ci-out/relayguard-workers.log
```

Green run on main, commit a535f24, run 46204268639 (test job 00:00:28 to 00:01:23, chaos job 00:00:26 to 00:02:43,
2026-11-29), all five gate checks pass:

```
RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=32 hard_kills=2
RESULT target=relayguard seeds=1 failing_seeds=0 violations=0 restarts=27 hard_kills=2
RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=41 hard_kills=22 outbox_rows=163 raw_deliveries=205 effects=163 duplicates_absorbed=42 relay_restarts=39 relay_kills=9
RESULT target=relayguard seeds=8 failing_seeds=0 violations=0 restarts=71 hard_kills=30 workers=3
RESULT target=naive seeds=3 failing_seeds=3 violations=61 restarts=37 hard_kills=2
```

(R1, R2, R3, R4, N1 in order; the naive line passes its `violations` gate.)

Red proof: branch `ci-red/10d-lostupdate`, commit f8e2868 on top of a535f24, run 46205004870 (test job 00:09:20 to
00:10:19, chaos job 00:09:19 to 00:11:14, 2026-11-29). The mutation is 10b mutation (a), an unlocked read and then a write of
the value read plus the credits (a lost update), from `git show f8e2868`:

```diff
...
-		`SELECT to_jsonb(c.*) FROM customers c WHERE c.id = $1 FOR NO KEY UPDATE`,
-		customerID).Scan(&before); err != nil {
+		`SELECT to_jsonb(c.*), c.credit_balance FROM customers c WHERE c.id = $1`,
+		customerID).Scan(&before, &balance); err != nil {
...
-		UPDATE customers AS c SET credit_balance = c.credit_balance + $1
+		UPDATE customers AS c SET credit_balance = $1
...
-		credits, customerID).Scan(&after); err != nil {
+		balance+credits, customerID).Scan(&after); err != nil {
```

Chaos job: R1, R2 and R3 passed their gates (R3 `... violations=0 ... duplicates_absorbed=40 ...`); R4 failed:

```
seed=3    events=15   deliveries=17   provider_retries=0   gave_up=0   inbox[done=15] violations=3 (1.525s)
seed=5    events=18   deliveries=22   provider_retries=0   gave_up=0   inbox[done=18] violations=3 (2.53s)
seed=6    events=32   deliveries=35   provider_retries=0   gave_up=0   inbox[done=32] violations=6 (2.793s)
seed=7    events=37   deliveries=47   provider_retries=0   gave_up=0   inbox[done=36 stale=1] violations=3 (1.544s)
RESULT target=relayguard seeds=8 failing_seeds=4 violations=15 restarts=53 hard_kills=15 workers=3
GATE FAIL (clean): chaos exit code was 1, expected 0
```

R4 caught the mutation in 1 of 1 attempts (no rerun was needed). That is one run, not a detection rate. R4 runs without
`-v`, so the log does not show violation kinds. N1 did not run, because the job stops at the first failed step. Test job:
only `cmd/worker` failed, with `--- FAIL: TestDBConcurrentWorkersHotCustomer` and `--- FAIL: TestDBChainIdOrderMatchesCommitOrder`.
The branch was deleted afterwards (local and origin); the run stays in the Actions history.

## Deviations and notes

- Receiver via `go run` (no vcs line), see above.
- loadgen was run without `-out`; the results files embed stdout and stderr captured by a wrapper script (`date=`/`cmd=` lines before, `exit=`/`end=` after).
- L2 rates are rounded to integers for the flag (computation shown).
- Q2 idle-poll floor not measured separately.
- Chaos per-seed wall times come from the console output, committed as `results/phase10-chaos-stdout.md` (added after review).
- Chaos `-out` files were written to the scratchpad and copied; where the result file's `Command:` line shows `-out`, the path is the scratchpad's.
- Not run here: undo-all under workers (Q8, out of scope), naive under load (Q5). The CI red proof (10d) ran in CI, not here: see "CI (10d)" above.
