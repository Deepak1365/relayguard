# Phase 10 L1: drain throughput, N workers (loadgen drain)

Date, command, commit and raw output of each run, verbatim from the loadgen output (stdout and stderr). Each run was preceded by `dev.ps1 reset-data`. Commit 15b51571489b67dfe99f365d012dad12cd8647ca, vcs.modified=false (see docs/phase10-results.md). Data: synthetic seeded histories (customers=200, max-invoices=3).

## L1_n1_r1

```text
date=2026-11-29T00:26:03Z
cmd=./bin/loadgen.exe drain -workers 1 -k 2000
exit=0
end=2026-11-29T00:26:17Z
---
loadgen drain
command: C:\dev\relayguard\bin\loadgen.exe drain -workers 1 -k 2000
date: 2026-11-29T00:26:03Z
loadgen binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
go: go1.27.4, logical CPUs: 20, workers started by loadgen: 1, worker lease: default, fault injection: off for workers started by loadgen
k=2000 customers=200 max-invoices=3 base-seed=1000
caveat: start is the database clock (clock_timestamp) read just before the workers are launched, so it includes process start-up and connecting (workers poll as soon as they start); the end is max(processed_at), a transaction start time, so it excludes the last transaction's own apply time. deadlocks_after is read after a fixed 2 s wait following the worker stop, because Postgres backends flush pg_stat_database counters on exit or when idle (about 1 s); a deadlock in the last moments could still be missed.
connections: max_connections=100, pool size per program=20 (max(4, NumCPU)), estimate=(workers 1 + receiver + loadgen) x pool=60
preload: 2000 events through the receiver in 1.649s (client wall clock, not part of the drain number)
inbox status counts: map[done:2000]
---
RESULT mode=drain workers=1 k=2000 processed=2000 dead=0 drain_seconds=9.270314 events_per_sec=215.74 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=60 conn_peak=3
```

## L1_n2_r1

```text
date=2026-11-29T00:26:42Z
cmd=./bin/loadgen.exe drain -workers 2 -k 2000
exit=0
end=2026-11-29T00:26:51Z
---
loadgen drain
command: C:\dev\relayguard\bin\loadgen.exe drain -workers 2 -k 2000
date: 2026-11-29T00:26:42Z
loadgen binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
go: go1.27.4, logical CPUs: 20, workers started by loadgen: 2, worker lease: default, fault injection: off for workers started by loadgen
k=2000 customers=200 max-invoices=3 base-seed=1000
caveat: start is the database clock (clock_timestamp) read just before the workers are launched, so it includes process start-up and connecting (workers poll as soon as they start); the end is max(processed_at), a transaction start time, so it excludes the last transaction's own apply time. deadlocks_after is read after a fixed 2 s wait following the worker stop, because Postgres backends flush pg_stat_database counters on exit or when idle (about 1 s); a deadlock in the last moments could still be missed.
connections: max_connections=100, pool size per program=20 (max(4, NumCPU)), estimate=(workers 2 + receiver + loadgen) x pool=80
preload: 2000 events through the receiver in 1.914s (client wall clock, not part of the drain number)
inbox status counts: map[done:1999 stale:1]
---
RESULT mode=drain workers=2 k=2000 processed=2000 dead=0 drain_seconds=5.196839 events_per_sec=384.85 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=80 conn_peak=4
```

## L1_n4_r1

```text
date=2026-11-29T00:26:52Z
cmd=./bin/loadgen.exe drain -workers 4 -k 2000
exit=0
end=2026-11-29T00:27:00Z
---
loadgen drain
command: C:\dev\relayguard\bin\loadgen.exe drain -workers 4 -k 2000
date: 2026-11-29T00:26:52Z
loadgen binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
go: go1.27.4, logical CPUs: 20, workers started by loadgen: 4, worker lease: default, fault injection: off for workers started by loadgen
k=2000 customers=200 max-invoices=3 base-seed=1000
caveat: start is the database clock (clock_timestamp) read just before the workers are launched, so it includes process start-up and connecting (workers poll as soon as they start); the end is max(processed_at), a transaction start time, so it excludes the last transaction's own apply time. deadlocks_after is read after a fixed 2 s wait following the worker stop, because Postgres backends flush pg_stat_database counters on exit or when idle (about 1 s); a deadlock in the last moments could still be missed.
connections: max_connections=100, pool size per program=20 (max(4, NumCPU)), estimate=(workers 4 + receiver + loadgen) x pool=120
WARNING: the connection estimate exceeds max_connections; connection errors or queueing may limit this run (check the worker logs)
preload: 2000 events through the receiver in 1.896s (client wall clock, not part of the drain number)
inbox status counts: map[done:1999 stale:1]
---
RESULT mode=drain workers=4 k=2000 processed=2000 dead=0 drain_seconds=4.048775 events_per_sec=493.98 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=120 conn_peak=6
```

## L1_n8_r1

```text
date=2026-11-29T00:27:01Z
cmd=./bin/loadgen.exe drain -workers 8 -k 2000
exit=0
end=2026-11-29T00:27:08Z
---
loadgen drain
command: C:\dev\relayguard\bin\loadgen.exe drain -workers 8 -k 2000
date: 2026-11-29T00:27:01Z
loadgen binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
go: go1.27.4, logical CPUs: 20, workers started by loadgen: 8, worker lease: default, fault injection: off for workers started by loadgen
k=2000 customers=200 max-invoices=3 base-seed=1000
caveat: start is the database clock (clock_timestamp) read just before the workers are launched, so it includes process start-up and connecting (workers poll as soon as they start); the end is max(processed_at), a transaction start time, so it excludes the last transaction's own apply time. deadlocks_after is read after a fixed 2 s wait following the worker stop, because Postgres backends flush pg_stat_database counters on exit or when idle (about 1 s); a deadlock in the last moments could still be missed.
connections: max_connections=100, pool size per program=20 (max(4, NumCPU)), estimate=(workers 8 + receiver + loadgen) x pool=200
WARNING: the connection estimate exceeds max_connections; connection errors or queueing may limit this run (check the worker logs)
preload: 2000 events through the receiver in 1.902s (client wall clock, not part of the drain number)
inbox status counts: map[done:1992 stale:8]
---
RESULT mode=drain workers=8 k=2000 processed=2000 dead=0 drain_seconds=3.113215 events_per_sec=642.42 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=200 conn_peak=10
```

## L1_n1_r2

```text
date=2026-11-29T00:27:09Z
cmd=./bin/loadgen.exe drain -workers 1 -k 2000
exit=0
end=2026-11-29T00:27:23Z
---
loadgen drain
command: C:\dev\relayguard\bin\loadgen.exe drain -workers 1 -k 2000
date: 2026-11-29T00:27:09Z
loadgen binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
go: go1.27.4, logical CPUs: 20, workers started by loadgen: 1, worker lease: default, fault injection: off for workers started by loadgen
k=2000 customers=200 max-invoices=3 base-seed=1000
caveat: start is the database clock (clock_timestamp) read just before the workers are launched, so it includes process start-up and connecting (workers poll as soon as they start); the end is max(processed_at), a transaction start time, so it excludes the last transaction's own apply time. deadlocks_after is read after a fixed 2 s wait following the worker stop, because Postgres backends flush pg_stat_database counters on exit or when idle (about 1 s); a deadlock in the last moments could still be missed.
connections: max_connections=100, pool size per program=20 (max(4, NumCPU)), estimate=(workers 1 + receiver + loadgen) x pool=60
preload: 2000 events through the receiver in 1.876s (client wall clock, not part of the drain number)
inbox status counts: map[done:2000]
---
RESULT mode=drain workers=1 k=2000 processed=2000 dead=0 drain_seconds=10.179920 events_per_sec=196.47 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=60 conn_peak=3
```

## L1_n2_r2

```text
date=2026-11-29T00:27:24Z
cmd=./bin/loadgen.exe drain -workers 2 -k 2000
exit=0
end=2026-11-29T00:27:34Z
---
loadgen drain
command: C:\dev\relayguard\bin\loadgen.exe drain -workers 2 -k 2000
date: 2026-11-29T00:27:24Z
loadgen binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
go: go1.27.4, logical CPUs: 20, workers started by loadgen: 2, worker lease: default, fault injection: off for workers started by loadgen
k=2000 customers=200 max-invoices=3 base-seed=1000
caveat: start is the database clock (clock_timestamp) read just before the workers are launched, so it includes process start-up and connecting (workers poll as soon as they start); the end is max(processed_at), a transaction start time, so it excludes the last transaction's own apply time. deadlocks_after is read after a fixed 2 s wait following the worker stop, because Postgres backends flush pg_stat_database counters on exit or when idle (about 1 s); a deadlock in the last moments could still be missed.
connections: max_connections=100, pool size per program=20 (max(4, NumCPU)), estimate=(workers 2 + receiver + loadgen) x pool=80
preload: 2000 events through the receiver in 1.902s (client wall clock, not part of the drain number)
inbox status counts: map[done:1999 stale:1]
---
RESULT mode=drain workers=2 k=2000 processed=2000 dead=0 drain_seconds=5.159426 events_per_sec=387.64 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=80 conn_peak=4
```

## L1_n4_r2

```text
date=2026-11-29T00:27:34Z
cmd=./bin/loadgen.exe drain -workers 4 -k 2000
exit=0
end=2026-11-29T00:27:42Z
---
loadgen drain
command: C:\dev\relayguard\bin\loadgen.exe drain -workers 4 -k 2000
date: 2026-11-29T00:27:34Z
loadgen binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
go: go1.27.4, logical CPUs: 20, workers started by loadgen: 4, worker lease: default, fault injection: off for workers started by loadgen
k=2000 customers=200 max-invoices=3 base-seed=1000
caveat: start is the database clock (clock_timestamp) read just before the workers are launched, so it includes process start-up and connecting (workers poll as soon as they start); the end is max(processed_at), a transaction start time, so it excludes the last transaction's own apply time. deadlocks_after is read after a fixed 2 s wait following the worker stop, because Postgres backends flush pg_stat_database counters on exit or when idle (about 1 s); a deadlock in the last moments could still be missed.
connections: max_connections=100, pool size per program=20 (max(4, NumCPU)), estimate=(workers 4 + receiver + loadgen) x pool=120
WARNING: the connection estimate exceeds max_connections; connection errors or queueing may limit this run (check the worker logs)
preload: 2000 events through the receiver in 1.887s (client wall clock, not part of the drain number)
inbox status counts: map[done:1997 stale:3]
---
RESULT mode=drain workers=4 k=2000 processed=2000 dead=0 drain_seconds=3.933749 events_per_sec=508.42 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=120 conn_peak=6
```

## L1_n8_r2

```text
date=2026-11-29T00:27:43Z
cmd=./bin/loadgen.exe drain -workers 8 -k 2000
exit=0
end=2026-11-29T00:27:50Z
---
loadgen drain
command: C:\dev\relayguard\bin\loadgen.exe drain -workers 8 -k 2000
date: 2026-11-29T00:27:43Z
loadgen binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
go: go1.27.4, logical CPUs: 20, workers started by loadgen: 8, worker lease: default, fault injection: off for workers started by loadgen
k=2000 customers=200 max-invoices=3 base-seed=1000
caveat: start is the database clock (clock_timestamp) read just before the workers are launched, so it includes process start-up and connecting (workers poll as soon as they start); the end is max(processed_at), a transaction start time, so it excludes the last transaction's own apply time. deadlocks_after is read after a fixed 2 s wait following the worker stop, because Postgres backends flush pg_stat_database counters on exit or when idle (about 1 s); a deadlock in the last moments could still be missed.
connections: max_connections=100, pool size per program=20 (max(4, NumCPU)), estimate=(workers 8 + receiver + loadgen) x pool=200
WARNING: the connection estimate exceeds max_connections; connection errors or queueing may limit this run (check the worker logs)
preload: 2000 events through the receiver in 1.786s (client wall clock, not part of the drain number)
inbox status counts: map[done:1992 stale:8]
---
RESULT mode=drain workers=8 k=2000 processed=2000 dead=0 drain_seconds=3.158273 events_per_sec=633.26 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=200 conn_peak=10
```

## L1_n1_r3

```text
date=2026-11-29T00:27:51Z
cmd=./bin/loadgen.exe drain -workers 1 -k 2000
exit=0
end=2026-11-29T00:28:07Z
---
loadgen drain
command: C:\dev\relayguard\bin\loadgen.exe drain -workers 1 -k 2000
date: 2026-11-29T00:27:51Z
loadgen binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
go: go1.27.4, logical CPUs: 20, workers started by loadgen: 1, worker lease: default, fault injection: off for workers started by loadgen
k=2000 customers=200 max-invoices=3 base-seed=1000
caveat: start is the database clock (clock_timestamp) read just before the workers are launched, so it includes process start-up and connecting (workers poll as soon as they start); the end is max(processed_at), a transaction start time, so it excludes the last transaction's own apply time. deadlocks_after is read after a fixed 2 s wait following the worker stop, because Postgres backends flush pg_stat_database counters on exit or when idle (about 1 s); a deadlock in the last moments could still be missed.
connections: max_connections=100, pool size per program=20 (max(4, NumCPU)), estimate=(workers 1 + receiver + loadgen) x pool=60
preload: 2000 events through the receiver in 1.853s (client wall clock, not part of the drain number)
inbox status counts: map[done:2000]
---
RESULT mode=drain workers=1 k=2000 processed=2000 dead=0 drain_seconds=11.892033 events_per_sec=168.18 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=60 conn_peak=3
```

## L1_n2_r3

```text
date=2026-11-29T00:28:08Z
cmd=./bin/loadgen.exe drain -workers 2 -k 2000
exit=0
end=2026-11-29T00:28:18Z
---
loadgen drain
command: C:\dev\relayguard\bin\loadgen.exe drain -workers 2 -k 2000
date: 2026-11-29T00:28:08Z
loadgen binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
go: go1.27.4, logical CPUs: 20, workers started by loadgen: 2, worker lease: default, fault injection: off for workers started by loadgen
k=2000 customers=200 max-invoices=3 base-seed=1000
caveat: start is the database clock (clock_timestamp) read just before the workers are launched, so it includes process start-up and connecting (workers poll as soon as they start); the end is max(processed_at), a transaction start time, so it excludes the last transaction's own apply time. deadlocks_after is read after a fixed 2 s wait following the worker stop, because Postgres backends flush pg_stat_database counters on exit or when idle (about 1 s); a deadlock in the last moments could still be missed.
connections: max_connections=100, pool size per program=20 (max(4, NumCPU)), estimate=(workers 2 + receiver + loadgen) x pool=80
preload: 2000 events through the receiver in 1.88s (client wall clock, not part of the drain number)
inbox status counts: map[done:2000]
---
RESULT mode=drain workers=2 k=2000 processed=2000 dead=0 drain_seconds=5.971565 events_per_sec=334.92 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=80 conn_peak=4
```

## L1_n4_r3

```text
date=2026-11-29T00:28:19Z
cmd=./bin/loadgen.exe drain -workers 4 -k 2000
exit=0
end=2026-11-29T00:28:26Z
---
loadgen drain
command: C:\dev\relayguard\bin\loadgen.exe drain -workers 4 -k 2000
date: 2026-11-29T00:28:19Z
loadgen binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
go: go1.27.4, logical CPUs: 20, workers started by loadgen: 4, worker lease: default, fault injection: off for workers started by loadgen
k=2000 customers=200 max-invoices=3 base-seed=1000
caveat: start is the database clock (clock_timestamp) read just before the workers are launched, so it includes process start-up and connecting (workers poll as soon as they start); the end is max(processed_at), a transaction start time, so it excludes the last transaction's own apply time. deadlocks_after is read after a fixed 2 s wait following the worker stop, because Postgres backends flush pg_stat_database counters on exit or when idle (about 1 s); a deadlock in the last moments could still be missed.
connections: max_connections=100, pool size per program=20 (max(4, NumCPU)), estimate=(workers 4 + receiver + loadgen) x pool=120
WARNING: the connection estimate exceeds max_connections; connection errors or queueing may limit this run (check the worker logs)
preload: 2000 events through the receiver in 1.85s (client wall clock, not part of the drain number)
inbox status counts: map[done:1998 stale:2]
---
RESULT mode=drain workers=4 k=2000 processed=2000 dead=0 drain_seconds=3.022685 events_per_sec=661.66 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=120 conn_peak=6
```

## L1_n8_r3

```text
date=2026-11-29T00:28:27Z
cmd=./bin/loadgen.exe drain -workers 8 -k 2000
exit=0
end=2026-11-29T00:28:35Z
---
loadgen drain
command: C:\dev\relayguard\bin\loadgen.exe drain -workers 8 -k 2000
date: 2026-11-29T00:28:27Z
loadgen binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
go: go1.27.4, logical CPUs: 20, workers started by loadgen: 8, worker lease: default, fault injection: off for workers started by loadgen
k=2000 customers=200 max-invoices=3 base-seed=1000
caveat: start is the database clock (clock_timestamp) read just before the workers are launched, so it includes process start-up and connecting (workers poll as soon as they start); the end is max(processed_at), a transaction start time, so it excludes the last transaction's own apply time. deadlocks_after is read after a fixed 2 s wait following the worker stop, because Postgres backends flush pg_stat_database counters on exit or when idle (about 1 s); a deadlock in the last moments could still be missed.
connections: max_connections=100, pool size per program=20 (max(4, NumCPU)), estimate=(workers 8 + receiver + loadgen) x pool=200
WARNING: the connection estimate exceeds max_connections; connection errors or queueing may limit this run (check the worker logs)
preload: 2000 events through the receiver in 2.108s (client wall clock, not part of the drain number)
inbox status counts: map[done:1991 stale:9]
---
RESULT mode=drain workers=8 k=2000 processed=2000 dead=0 drain_seconds=3.523430 events_per_sec=567.63 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=200 conn_peak=10
```

