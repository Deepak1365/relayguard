# Phase 10 L2: open-loop latency, 4 workers (loadgen rate)

Date, command, commit and raw output of each run, verbatim from the loadgen output (stdout and stderr). Each run was preceded by `dev.ps1 reset-data`. Commit 15b51571489b67dfe99f365d012dad12cd8647ca, vcs.modified=false (see docs/phase10-results.md). Data: synthetic seeded histories (customers=200, max-invoices=3).

## L2_r254_r1

```text
date=2026-11-29T00:29:08Z
cmd=./bin/loadgen.exe rate -rate 254 -warmup 10s -measure 60s -workers 4
exit=0
end=2026-11-29T00:30:21Z
---
loadgen rate
command: C:\dev\relayguard\bin\loadgen.exe rate -rate 254 -warmup 10s -measure 60s -workers 4
date: 2026-11-29T00:29:08Z
loadgen binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
go: go1.27.4, logical CPUs: 20, workers started by loadgen: 4, worker lease: default, fault injection: off for workers started by loadgen
rate=254/s warmup=10s measure=1m0s scheduled=17780 customers=200 max-invoices=3 base-seed=1000
open loop: request i is intended at start + i/rate and is never delayed by a slow answer; ack latency = ack time - intended time; only 2xx acks enter the percentiles, failures are counted
caveat: received_at and processed_at both default to now(), the transaction START time. processed_at - received_at is the wait from the receiver's insert to the start of the worker's processing transaction; it excludes the apply time inside that transaction (docs/phase10-plan.md Q7, no schema change).; db_* percentiles cover the measured events that were acked 2xx; deadlocks_after is read after a fixed 2 s wait following the worker stop (backends flush pg_stat_database counters on exit or when idle), so a deadlock in the last moments could be missed; with -workers 0 loadgen stops no worker and the wait is only a delay
connections: max_connections=100, pool size per program=20 (max(4, NumCPU)), estimate=(workers 4 + receiver + loadgen) x pool=120
WARNING: the connection estimate exceeds max_connections; connection errors or queueing may limit this run (check the worker logs)
---
backlog t=1.004s phase=warmup pending=16
backlog t=2.002s phase=warmup pending=9
backlog t=3.002s phase=warmup pending=22
backlog t=4.001s phase=warmup pending=7
backlog t=5.001s phase=warmup pending=27
backlog t=6.001s phase=warmup pending=18
backlog t=7.001s phase=warmup pending=7
backlog t=8.001s phase=warmup pending=29
backlog t=9.002s phase=warmup pending=10
backlog t=10.002s phase=measure pending=24
backlog t=11.002s phase=measure pending=7
backlog t=12.001s phase=measure pending=30
backlog t=13.002s phase=measure pending=16
backlog t=14.002s phase=measure pending=10
backlog t=15.002s phase=measure pending=31
backlog t=16.002s phase=measure pending=28
backlog t=17.003s phase=measure pending=13
backlog t=18.004s phase=measure pending=28
backlog t=19.003s phase=measure pending=17
backlog t=20.003s phase=measure pending=14
backlog t=21.002s phase=measure pending=39
backlog t=22.001s phase=measure pending=11
backlog t=23.002s phase=measure pending=18
backlog t=24.001s phase=measure pending=27
backlog t=25.001s phase=measure pending=18
backlog t=26.002s phase=measure pending=4
backlog t=27.002s phase=measure pending=123
backlog t=28.001s phase=measure pending=27
backlog t=29.002s phase=measure pending=5
backlog t=30.002s phase=measure pending=18
backlog t=31.002s phase=measure pending=27
backlog t=32.002s phase=measure pending=19
backlog t=33.001s phase=measure pending=7
backlog t=34.001s phase=measure pending=23
backlog t=35.002s phase=measure pending=22
backlog t=36.001s phase=measure pending=7
backlog t=37.001s phase=measure pending=5
backlog t=38.001s phase=measure pending=29
backlog t=39.002s phase=measure pending=16
backlog t=40.001s phase=measure pending=9
backlog t=41.001s phase=measure pending=11
backlog t=42.002s phase=measure pending=16
backlog t=43.001s phase=measure pending=29
backlog t=44.002s phase=measure pending=20
backlog t=45.001s phase=measure pending=6
backlog t=46.001s phase=measure pending=23
backlog t=47.001s phase=measure pending=23
backlog t=48.001s phase=measure pending=22
backlog t=49.002s phase=measure pending=2
backlog t=50.001s phase=measure pending=37
backlog t=51.002s phase=measure pending=16
backlog t=52.002s phase=measure pending=36
backlog t=53.001s phase=measure pending=17
backlog t=54.002s phase=measure pending=10
backlog t=55.002s phase=measure pending=2
backlog t=56.002s phase=measure pending=20
backlog t=57.001s phase=measure pending=15
backlog t=58.001s phase=measure pending=11
backlog t=59.002s phase=measure pending=3
backlog t=60.001s phase=measure pending=15
backlog t=61.002s phase=measure pending=7
backlog t=62.001s phase=measure pending=26
backlog t=63.001s phase=measure pending=27
backlog t=64.001s phase=measure pending=28
backlog t=65.001s phase=measure pending=12
backlog t=66.001s phase=measure pending=4
backlog t=67.002s phase=measure pending=17
backlog t=68.001s phase=measure pending=25
backlog t=69.002s phase=measure pending=72
backlog t=70.001s phase=drain pending=35
backlog_max and backlog_end use the samples with 10s <= t < 1m10s (the measured window)
inbox status counts: map[done:17772 stale:8]
RESULT mode=rate rate=254 warmup=10s measure=1m0s workers=4 sent=17780 measured=15239 ack_ok=15239 ack_failed=0 ack_p50_ms=1.339 ack_p99_ms=3.445 db_n=15239 db_p50_ms=61.683 db_p99_ms=411.768 db_missing=0 backlog_max=123 backlog_end=72 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=120 conn_peak=18
```

## L2_r407_r1

```text
date=2026-11-29T00:30:22Z
cmd=./bin/loadgen.exe rate -rate 407 -warmup 10s -measure 60s -workers 4
exit=0
end=2026-11-29T00:31:45Z
---
loadgen rate
command: C:\dev\relayguard\bin\loadgen.exe rate -rate 407 -warmup 10s -measure 60s -workers 4
date: 2026-11-29T00:30:22Z
loadgen binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
go: go1.27.4, logical CPUs: 20, workers started by loadgen: 4, worker lease: default, fault injection: off for workers started by loadgen
rate=407/s warmup=10s measure=1m0s scheduled=28490 customers=200 max-invoices=3 base-seed=1000
open loop: request i is intended at start + i/rate and is never delayed by a slow answer; ack latency = ack time - intended time; only 2xx acks enter the percentiles, failures are counted
caveat: received_at and processed_at both default to now(), the transaction START time. processed_at - received_at is the wait from the receiver's insert to the start of the worker's processing transaction; it excludes the apply time inside that transaction (docs/phase10-plan.md Q7, no schema change).; db_* percentiles cover the measured events that were acked 2xx; deadlocks_after is read after a fixed 2 s wait following the worker stop (backends flush pg_stat_database counters on exit or when idle), so a deadlock in the last moments could be missed; with -workers 0 loadgen stops no worker and the wait is only a delay
connections: max_connections=100, pool size per program=20 (max(4, NumCPU)), estimate=(workers 4 + receiver + loadgen) x pool=120
WARNING: the connection estimate exceeds max_connections; connection errors or queueing may limit this run (check the worker logs)
---
backlog t=1.004s phase=warmup pending=9
backlog t=2.002s phase=warmup pending=13
backlog t=3.002s phase=warmup pending=36
backlog t=4.004s phase=warmup pending=64
backlog t=5.002s phase=warmup pending=5
backlog t=6.002s phase=warmup pending=19
backlog t=7.002s phase=warmup pending=91
backlog t=8.001s phase=warmup pending=59
backlog t=9.002s phase=warmup pending=5
backlog t=10.001s phase=measure pending=32
backlog t=11.002s phase=measure pending=9
backlog t=12.003s phase=measure pending=49
backlog t=13.001s phase=measure pending=46
backlog t=14.002s phase=measure pending=22
backlog t=15.002s phase=measure pending=50
backlog t=16.002s phase=measure pending=8
backlog t=17.002s phase=measure pending=80
backlog t=18.002s phase=measure pending=43
backlog t=19.002s phase=measure pending=8
backlog t=20.001s phase=measure pending=21
backlog t=21.002s phase=measure pending=16
backlog t=22.002s phase=measure pending=8
backlog t=23.002s phase=measure pending=60
backlog t=24.002s phase=measure pending=18
backlog t=25.001s phase=measure pending=65
backlog t=26.001s phase=measure pending=11
backlog t=27.002s phase=measure pending=59
backlog t=28.001s phase=measure pending=42
backlog t=29.002s phase=measure pending=23
backlog t=30.003s phase=measure pending=35
backlog t=31.001s phase=measure pending=4
backlog t=32.002s phase=measure pending=23
backlog t=33.002s phase=measure pending=32
backlog t=34.001s phase=measure pending=63
backlog t=35.002s phase=measure pending=71
backlog t=36.001s phase=measure pending=22
backlog t=37.002s phase=measure pending=51
backlog t=38.002s phase=measure pending=111
backlog t=39.002s phase=measure pending=146
backlog t=40.002s phase=measure pending=208
backlog t=41.002s phase=measure pending=277
backlog t=42.002s phase=measure pending=340
backlog t=43.002s phase=measure pending=395
backlog t=44.002s phase=measure pending=493
backlog t=45.002s phase=measure pending=546
backlog t=46.002s phase=measure pending=619
backlog t=47.002s phase=measure pending=672
backlog t=48.003s phase=measure pending=792
backlog t=49.002s phase=measure pending=886
backlog t=50.002s phase=measure pending=997
backlog t=51.002s phase=measure pending=1074
backlog t=52.002s phase=measure pending=1157
backlog t=53.003s phase=measure pending=1263
backlog t=54.003s phase=measure pending=1387
backlog t=55.003s phase=measure pending=1538
backlog t=56.002s phase=measure pending=1644
backlog t=57.002s phase=measure pending=1744
backlog t=58.002s phase=measure pending=1872
backlog t=59.003s phase=measure pending=1965
backlog t=60.003s phase=measure pending=2106
backlog t=61.002s phase=measure pending=2197
backlog t=62.003s phase=measure pending=2315
backlog t=63.002s phase=measure pending=2421
backlog t=64.003s phase=measure pending=2498
backlog t=65.002s phase=measure pending=2589
backlog t=66.003s phase=measure pending=2681
backlog t=67.002s phase=measure pending=2770
backlog t=68.003s phase=measure pending=2881
backlog t=69.003s phase=measure pending=2981
backlog t=70.021s phase=drain pending=3079
backlog t=71.003s phase=drain pending=2783
backlog t=72.002s phase=drain pending=2467
backlog t=73.003s phase=drain pending=2161
backlog t=74.002s phase=drain pending=1854
backlog t=75.002s phase=drain pending=1549
backlog t=76.002s phase=drain pending=1262
backlog t=77.002s phase=drain pending=955
backlog t=78.002s phase=drain pending=668
backlog t=79.002s phase=drain pending=380
backlog t=80.002s phase=drain pending=90
backlog t=81.003s phase=drain pending=1
backlog_max and backlog_end use the samples with 10s <= t < 1m10s (the measured window)
inbox status counts: map[done:28461 stale:29]
RESULT mode=rate rate=407 warmup=10s measure=1m0s workers=4 sent=28490 measured=24419 ack_ok=24419 ack_failed=0 ack_p50_ms=1.565 ack_p99_ms=4.158 db_n=24419 db_p50_ms=621.862 db_p99_ms=10044.637 db_missing=0 backlog_max=2981 backlog_end=2981 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=120 conn_peak=18
```

## L2_r254_r2

```text
date=2026-11-29T00:31:46Z
cmd=./bin/loadgen.exe rate -rate 254 -warmup 10s -measure 60s -workers 4
exit=0
end=2026-11-29T00:32:59Z
---
loadgen rate
command: C:\dev\relayguard\bin\loadgen.exe rate -rate 254 -warmup 10s -measure 60s -workers 4
date: 2026-11-29T00:31:46Z
loadgen binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
go: go1.27.4, logical CPUs: 20, workers started by loadgen: 4, worker lease: default, fault injection: off for workers started by loadgen
rate=254/s warmup=10s measure=1m0s scheduled=17780 customers=200 max-invoices=3 base-seed=1000
open loop: request i is intended at start + i/rate and is never delayed by a slow answer; ack latency = ack time - intended time; only 2xx acks enter the percentiles, failures are counted
caveat: received_at and processed_at both default to now(), the transaction START time. processed_at - received_at is the wait from the receiver's insert to the start of the worker's processing transaction; it excludes the apply time inside that transaction (docs/phase10-plan.md Q7, no schema change).; db_* percentiles cover the measured events that were acked 2xx; deadlocks_after is read after a fixed 2 s wait following the worker stop (backends flush pg_stat_database counters on exit or when idle), so a deadlock in the last moments could be missed; with -workers 0 loadgen stops no worker and the wait is only a delay
connections: max_connections=100, pool size per program=20 (max(4, NumCPU)), estimate=(workers 4 + receiver + loadgen) x pool=120
WARNING: the connection estimate exceeds max_connections; connection errors or queueing may limit this run (check the worker logs)
---
backlog t=1.004s phase=warmup pending=18
backlog t=2.001s phase=warmup pending=19
backlog t=3.002s phase=warmup pending=13
backlog t=4.001s phase=warmup pending=5
backlog t=5.001s phase=warmup pending=17
backlog t=6.002s phase=warmup pending=26
backlog t=7.001s phase=warmup pending=15
backlog t=8.001s phase=warmup pending=13
backlog t=9.001s phase=warmup pending=2
backlog t=10.002s phase=measure pending=14
backlog t=11.001s phase=measure pending=10
backlog t=12.001s phase=measure pending=7
backlog t=13.002s phase=measure pending=17
backlog t=14.002s phase=measure pending=17
backlog t=15.002s phase=measure pending=34
backlog t=16.002s phase=measure pending=21
backlog t=17.001s phase=measure pending=7
backlog t=18.001s phase=measure pending=6
backlog t=19.001s phase=measure pending=37
backlog t=20.001s phase=measure pending=13
backlog t=21.002s phase=measure pending=12
backlog t=22.002s phase=measure pending=9
backlog t=23.001s phase=measure pending=7
backlog t=24.001s phase=measure pending=11
backlog t=25.001s phase=measure pending=13
backlog t=26.001s phase=measure pending=1
backlog t=27.001s phase=measure pending=19
backlog t=28.001s phase=measure pending=22
backlog t=29.001s phase=measure pending=15
backlog t=30.001s phase=measure pending=10
backlog t=31.002s phase=measure pending=21
backlog t=32.001s phase=measure pending=21
backlog t=33.002s phase=measure pending=4
backlog t=34.002s phase=measure pending=8
backlog t=35.001s phase=measure pending=17
backlog t=36.002s phase=measure pending=13
backlog t=37.002s phase=measure pending=23
backlog t=38.001s phase=measure pending=9
backlog t=39.002s phase=measure pending=30
backlog t=40.001s phase=measure pending=22
backlog t=41.001s phase=measure pending=12
backlog t=42.001s phase=measure pending=3
backlog t=43.001s phase=measure pending=19
backlog t=44.002s phase=measure pending=22
backlog t=45.002s phase=measure pending=13
backlog t=46.001s phase=measure pending=5
backlog t=47.002s phase=measure pending=22
backlog t=48.001s phase=measure pending=23
backlog t=49.001s phase=measure pending=11
backlog t=50.002s phase=measure pending=2
backlog t=51.001s phase=measure pending=24
backlog t=52.001s phase=measure pending=17
backlog t=53.001s phase=measure pending=17
backlog t=54.001s phase=measure pending=2
backlog t=55.006s phase=measure pending=43
backlog t=56.002s phase=measure pending=3
backlog t=57.001s phase=measure pending=23
backlog t=58.002s phase=measure pending=6
backlog t=59.002s phase=measure pending=29
backlog t=60.001s phase=measure pending=22
backlog t=61.002s phase=measure pending=22
backlog t=62.001s phase=measure pending=4
backlog t=63.002s phase=measure pending=13
backlog t=64.001s phase=measure pending=33
backlog t=65.001s phase=measure pending=12
backlog t=66.002s phase=measure pending=5
backlog t=67.002s phase=measure pending=25
backlog t=68.001s phase=measure pending=30
backlog t=69.001s phase=measure pending=41
backlog t=70.001s phase=drain pending=23
backlog_max and backlog_end use the samples with 10s <= t < 1m10s (the measured window)
inbox status counts: map[done:17770 stale:10]
RESULT mode=rate rate=254 warmup=10s measure=1m0s workers=4 sent=17780 measured=15239 ack_ok=15239 ack_failed=0 ack_p50_ms=1.293 ack_p99_ms=3.025 db_n=15239 db_p50_ms=56.895 db_p99_ms=409.023 db_missing=0 backlog_max=43 backlog_end=41 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=120 conn_peak=17
```

## L2_r407_r2

```text
date=2026-11-29T00:33:00Z
cmd=./bin/loadgen.exe rate -rate 407 -warmup 10s -measure 60s -workers 4
exit=0
end=2026-11-29T00:34:14Z
---
loadgen rate
command: C:\dev\relayguard\bin\loadgen.exe rate -rate 407 -warmup 10s -measure 60s -workers 4
date: 2026-11-29T00:33:00Z
loadgen binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
go: go1.27.4, logical CPUs: 20, workers started by loadgen: 4, worker lease: default, fault injection: off for workers started by loadgen
rate=407/s warmup=10s measure=1m0s scheduled=28490 customers=200 max-invoices=3 base-seed=1000
open loop: request i is intended at start + i/rate and is never delayed by a slow answer; ack latency = ack time - intended time; only 2xx acks enter the percentiles, failures are counted
caveat: received_at and processed_at both default to now(), the transaction START time. processed_at - received_at is the wait from the receiver's insert to the start of the worker's processing transaction; it excludes the apply time inside that transaction (docs/phase10-plan.md Q7, no schema change).; db_* percentiles cover the measured events that were acked 2xx; deadlocks_after is read after a fixed 2 s wait following the worker stop (backends flush pg_stat_database counters on exit or when idle), so a deadlock in the last moments could be missed; with -workers 0 loadgen stops no worker and the wait is only a delay
connections: max_connections=100, pool size per program=20 (max(4, NumCPU)), estimate=(workers 4 + receiver + loadgen) x pool=120
WARNING: the connection estimate exceeds max_connections; connection errors or queueing may limit this run (check the worker logs)
---
backlog t=1.005s phase=warmup pending=9
backlog t=2.002s phase=warmup pending=32
backlog t=3.002s phase=warmup pending=27
backlog t=4.002s phase=warmup pending=7
backlog t=5.002s phase=warmup pending=14
backlog t=6.002s phase=warmup pending=32
backlog t=7.002s phase=warmup pending=8
backlog t=8.001s phase=warmup pending=10
backlog t=9.001s phase=warmup pending=5
backlog t=10.002s phase=measure pending=6
backlog t=11.002s phase=measure pending=10
backlog t=12.002s phase=measure pending=4
backlog t=13.001s phase=measure pending=41
backlog t=14.002s phase=measure pending=3
backlog t=15.002s phase=measure pending=9
backlog t=16.002s phase=measure pending=25
backlog t=17.002s phase=measure pending=80
backlog t=18.002s phase=measure pending=145
backlog t=19.002s phase=measure pending=101
backlog t=20.003s phase=measure pending=70
backlog t=21.002s phase=measure pending=16
backlog t=22.002s phase=measure pending=39
backlog t=23.002s phase=measure pending=48
backlog t=24.002s phase=measure pending=45
backlog t=25.002s phase=measure pending=101
backlog t=26.002s phase=measure pending=4
backlog t=27.001s phase=measure pending=14
backlog t=28.002s phase=measure pending=80
backlog t=29.002s phase=measure pending=83
backlog t=30.002s phase=measure pending=10
backlog t=31.001s phase=measure pending=76
backlog t=32.002s phase=measure pending=23
backlog t=33.002s phase=measure pending=46
backlog t=34.001s phase=measure pending=6
backlog t=35.002s phase=measure pending=11
backlog t=36.002s phase=measure pending=22
backlog t=37.001s phase=measure pending=2
backlog t=38.001s phase=measure pending=14
backlog t=39.002s phase=measure pending=10
backlog t=40.002s phase=measure pending=5
backlog t=41.002s phase=measure pending=47
backlog t=42.002s phase=measure pending=8
backlog t=43.002s phase=measure pending=37
backlog t=44.002s phase=measure pending=84
backlog t=45.002s phase=measure pending=36
backlog t=46.002s phase=measure pending=11
backlog t=47.002s phase=measure pending=16
backlog t=48.001s phase=measure pending=16
backlog t=49.002s phase=measure pending=18
backlog t=50.002s phase=measure pending=47
backlog t=51.002s phase=measure pending=11
backlog t=52.001s phase=measure pending=97
backlog t=53.002s phase=measure pending=16
backlog t=54.002s phase=measure pending=6
backlog t=55.002s phase=measure pending=22
backlog t=56.001s phase=measure pending=7
backlog t=57.001s phase=measure pending=15
backlog t=58.002s phase=measure pending=12
backlog t=59.003s phase=measure pending=40
backlog t=60.003s phase=measure pending=96
backlog t=61.003s phase=measure pending=8
backlog t=62.002s phase=measure pending=39
backlog t=63.002s phase=measure pending=14
backlog t=64.002s phase=measure pending=26
backlog t=65.002s phase=measure pending=8
backlog t=66.002s phase=measure pending=56
backlog t=67.002s phase=measure pending=11
backlog t=68.002s phase=measure pending=57
backlog t=69.002s phase=measure pending=5
backlog t=70.019s phase=drain pending=17
backlog t=71.002s phase=drain pending=1
backlog_max and backlog_end use the samples with 10s <= t < 1m10s (the measured window)
inbox status counts: map[done:28467 stale:23]
RESULT mode=rate rate=407 warmup=10s measure=1m0s workers=4 sent=28490 measured=24419 ack_ok=24419 ack_failed=0 ack_p50_ms=1.442 ack_p99_ms=4.048 db_n=24419 db_p50_ms=46.199 db_p99_ms=352.183 db_missing=0 backlog_max=145 backlog_end=5 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=120 conn_peak=18
```

## L2_r254_r3

```text
date=2026-11-29T00:34:15Z
cmd=./bin/loadgen.exe rate -rate 254 -warmup 10s -measure 60s -workers 4
exit=0
end=2026-11-29T00:35:27Z
---
loadgen rate
command: C:\dev\relayguard\bin\loadgen.exe rate -rate 254 -warmup 10s -measure 60s -workers 4
date: 2026-11-29T00:34:15Z
loadgen binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
go: go1.27.4, logical CPUs: 20, workers started by loadgen: 4, worker lease: default, fault injection: off for workers started by loadgen
rate=254/s warmup=10s measure=1m0s scheduled=17780 customers=200 max-invoices=3 base-seed=1000
open loop: request i is intended at start + i/rate and is never delayed by a slow answer; ack latency = ack time - intended time; only 2xx acks enter the percentiles, failures are counted
caveat: received_at and processed_at both default to now(), the transaction START time. processed_at - received_at is the wait from the receiver's insert to the start of the worker's processing transaction; it excludes the apply time inside that transaction (docs/phase10-plan.md Q7, no schema change).; db_* percentiles cover the measured events that were acked 2xx; deadlocks_after is read after a fixed 2 s wait following the worker stop (backends flush pg_stat_database counters on exit or when idle), so a deadlock in the last moments could be missed; with -workers 0 loadgen stops no worker and the wait is only a delay
connections: max_connections=100, pool size per program=20 (max(4, NumCPU)), estimate=(workers 4 + receiver + loadgen) x pool=120
WARNING: the connection estimate exceeds max_connections; connection errors or queueing may limit this run (check the worker logs)
---
backlog t=1.003s phase=warmup pending=16
backlog t=2.001s phase=warmup pending=16
backlog t=3.001s phase=warmup pending=7
backlog t=4.001s phase=warmup pending=9
backlog t=5.001s phase=warmup pending=27
backlog t=6.001s phase=warmup pending=13
backlog t=7.001s phase=warmup pending=13
backlog t=8.001s phase=warmup pending=38
backlog t=9.002s phase=warmup pending=15
backlog t=10.002s phase=measure pending=24
backlog t=11.001s phase=measure pending=16
backlog t=12.001s phase=measure pending=12
backlog t=13.002s phase=measure pending=5
backlog t=14.002s phase=measure pending=28
backlog t=15.001s phase=measure pending=24
backlog t=16.001s phase=measure pending=10
backlog t=17.002s phase=measure pending=2
backlog t=18.001s phase=measure pending=29
backlog t=19.001s phase=measure pending=20
backlog t=20.001s phase=measure pending=12
backlog t=21.001s phase=measure pending=3
backlog t=22.002s phase=measure pending=22
backlog t=23.001s phase=measure pending=14
backlog t=24.001s phase=measure pending=10
backlog t=25.002s phase=measure pending=20
backlog t=26.001s phase=measure pending=20
backlog t=27.001s phase=measure pending=15
backlog t=28.001s phase=measure pending=12
backlog t=29.001s phase=measure pending=10
backlog t=30.001s phase=measure pending=24
backlog t=31.001s phase=measure pending=22
backlog t=32.002s phase=measure pending=14
backlog t=33.002s phase=measure pending=5
backlog t=34.002s phase=measure pending=44
backlog t=35.001s phase=measure pending=24
backlog t=36.002s phase=measure pending=6
backlog t=37.001s phase=measure pending=4
backlog t=38.001s phase=measure pending=22
backlog t=39.002s phase=measure pending=17
backlog t=40.001s phase=measure pending=8
backlog t=41.001s phase=measure pending=20
backlog t=42.002s phase=measure pending=28
backlog t=43.001s phase=measure pending=15
backlog t=44.002s phase=measure pending=10
backlog t=45.002s phase=measure pending=36
backlog t=46.001s phase=measure pending=11
backlog t=47.002s phase=measure pending=14
backlog t=48.001s phase=measure pending=2
backlog t=49.002s phase=measure pending=32
backlog t=50.001s phase=measure pending=25
backlog t=51.001s phase=measure pending=10
backlog t=52.001s phase=measure pending=39
backlog t=53.001s phase=measure pending=20
backlog t=54.001s phase=measure pending=12
backlog t=55.002s phase=measure pending=26
backlog t=56.001s phase=measure pending=21
backlog t=57.001s phase=measure pending=14
backlog t=58.002s phase=measure pending=21
backlog t=59.001s phase=measure pending=14
backlog t=60.001s phase=measure pending=16
backlog t=61.002s phase=measure pending=6
backlog t=62.002s phase=measure pending=33
backlog t=63.002s phase=measure pending=18
backlog t=64.001s phase=measure pending=11
backlog t=65.002s phase=measure pending=2
backlog t=66.001s phase=measure pending=28
backlog t=67.001s phase=measure pending=17
backlog t=68.002s phase=measure pending=11
backlog t=69.001s phase=measure pending=1
backlog t=70.001s phase=drain pending=21
backlog_max and backlog_end use the samples with 10s <= t < 1m10s (the measured window)
inbox status counts: map[done:17775 stale:5]
RESULT mode=rate rate=254 warmup=10s measure=1m0s workers=4 sent=17780 measured=15239 ack_ok=15239 ack_failed=0 ack_p50_ms=1.323 ack_p99_ms=2.560 db_n=15239 db_p50_ms=58.825 db_p99_ms=150.329 db_missing=0 backlog_max=44 backlog_end=1 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=120 conn_peak=17
```

## L2_r407_r3

```text
date=2026-11-29T00:35:28Z
cmd=./bin/loadgen.exe rate -rate 407 -warmup 10s -measure 60s -workers 4
exit=0
end=2026-11-29T00:36:56Z
---
loadgen rate
command: C:\dev\relayguard\bin\loadgen.exe rate -rate 407 -warmup 10s -measure 60s -workers 4
date: 2026-11-29T00:35:28Z
loadgen binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
go: go1.27.4, logical CPUs: 20, workers started by loadgen: 4, worker lease: default, fault injection: off for workers started by loadgen
rate=407/s warmup=10s measure=1m0s scheduled=28490 customers=200 max-invoices=3 base-seed=1000
open loop: request i is intended at start + i/rate and is never delayed by a slow answer; ack latency = ack time - intended time; only 2xx acks enter the percentiles, failures are counted
caveat: received_at and processed_at both default to now(), the transaction START time. processed_at - received_at is the wait from the receiver's insert to the start of the worker's processing transaction; it excludes the apply time inside that transaction (docs/phase10-plan.md Q7, no schema change).; db_* percentiles cover the measured events that were acked 2xx; deadlocks_after is read after a fixed 2 s wait following the worker stop (backends flush pg_stat_database counters on exit or when idle), so a deadlock in the last moments could be missed; with -workers 0 loadgen stops no worker and the wait is only a delay
connections: max_connections=100, pool size per program=20 (max(4, NumCPU)), estimate=(workers 4 + receiver + loadgen) x pool=120
WARNING: the connection estimate exceeds max_connections; connection errors or queueing may limit this run (check the worker logs)
---
backlog t=1.004s phase=warmup pending=7
backlog t=2.002s phase=warmup pending=33
backlog t=3.003s phase=warmup pending=65
backlog t=4.001s phase=warmup pending=14
backlog t=5.002s phase=warmup pending=5
backlog t=6.001s phase=warmup pending=20
backlog t=7.002s phase=warmup pending=3
backlog t=8.002s phase=warmup pending=58
backlog t=9.002s phase=warmup pending=35
backlog t=10.002s phase=measure pending=12
backlog t=11.001s phase=measure pending=19
backlog t=12.002s phase=measure pending=83
backlog t=13.002s phase=measure pending=29
backlog t=14.002s phase=measure pending=20
backlog t=15.004s phase=measure pending=175
backlog t=16.002s phase=measure pending=246
backlog t=17.005s phase=measure pending=228
backlog t=18.002s phase=measure pending=234
backlog t=19.003s phase=measure pending=286
backlog t=20.003s phase=measure pending=301
backlog t=21.002s phase=measure pending=209
backlog t=22.002s phase=measure pending=23
backlog t=23.002s phase=measure pending=76
backlog t=24.002s phase=measure pending=42
backlog t=25.003s phase=measure pending=57
backlog t=26.002s phase=measure pending=36
backlog t=27.002s phase=measure pending=11
backlog t=28.003s phase=measure pending=54
backlog t=29.003s phase=measure pending=61
backlog t=30.003s phase=measure pending=36
backlog t=31.002s phase=measure pending=31
backlog t=32.003s phase=measure pending=115
backlog t=33.003s phase=measure pending=235
backlog t=34.002s phase=measure pending=364
backlog t=35.003s phase=measure pending=443
backlog t=36.003s phase=measure pending=442
backlog t=37.002s phase=measure pending=456
backlog t=38.003s phase=measure pending=458
backlog t=39.002s phase=measure pending=459
backlog t=40.002s phase=measure pending=484
backlog t=41.003s phase=measure pending=576
backlog t=42.003s phase=measure pending=669
backlog t=43.003s phase=measure pending=781
backlog t=44.004s phase=measure pending=930
backlog t=45.005s phase=measure pending=1133
backlog t=46.003s phase=measure pending=1241
backlog t=47.003s phase=measure pending=1328
backlog t=48.005s phase=measure pending=1483
backlog t=49.002s phase=measure pending=1593
backlog t=50.003s phase=measure pending=1727
backlog t=51.003s phase=measure pending=1863
backlog t=52.003s phase=measure pending=2006
backlog t=53.002s phase=measure pending=2062
backlog t=54.003s phase=measure pending=2134
backlog t=55.002s phase=measure pending=2227
backlog t=56.002s phase=measure pending=2288
backlog t=57.003s phase=measure pending=2360
backlog t=58.004s phase=measure pending=2504
backlog t=59.003s phase=measure pending=2598
backlog t=60.002s phase=measure pending=2697
backlog t=61.002s phase=measure pending=2772
backlog t=62.003s phase=measure pending=2887
backlog t=63.004s phase=measure pending=3044
backlog t=64.003s phase=measure pending=3144
backlog t=65.004s phase=measure pending=3279
backlog t=66.004s phase=measure pending=3460
backlog t=67.003s phase=measure pending=3656
backlog t=68.002s phase=measure pending=3870
backlog t=69.006s phase=measure pending=4083
backlog t=70.006s phase=drain pending=4272
backlog t=71.004s phase=drain pending=4015
backlog t=72.002s phase=drain pending=3716
backlog t=73.003s phase=drain pending=3409
backlog t=74.003s phase=drain pending=3107
backlog t=75.002s phase=drain pending=2803
backlog t=76.002s phase=drain pending=2504
backlog t=77.003s phase=drain pending=2205
backlog t=78.002s phase=drain pending=1908
backlog t=79.002s phase=drain pending=1614
backlog t=80.002s phase=drain pending=1323
backlog t=81.005s phase=drain pending=1075
backlog t=82.002s phase=drain pending=799
backlog t=83.002s phase=drain pending=515
backlog t=84.002s phase=drain pending=225
backlog t=85.003s phase=drain pending=2
backlog_max and backlog_end use the samples with 10s <= t < 1m10s (the measured window)
inbox status counts: map[done:28459 stale:31]
RESULT mode=rate rate=407 warmup=10s measure=1m0s workers=4 sent=28490 measured=24419 ack_ok=24419 ack_failed=0 ack_p50_ms=1.822 ack_p99_ms=5.311 db_n=24419 db_p50_ms=1560.247 db_p99_ms=14520.874 db_missing=0 backlog_max=4083 backlog_end=4083 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=120 conn_peak=18
```

