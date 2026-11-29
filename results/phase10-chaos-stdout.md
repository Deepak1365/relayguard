# Phase 10 chaos runs: captured stdout and stderr (C1-C4, regression R1/R2)

Raw console output of each chaos run, verbatim (stdout and stderr captured by a wrapper script), with the wrapper's run metadata (`date=`, `cmd=`, `exit=`, `end=`). Each run was preceded by `dev.ps1 reset-data`. Commit 15b51571489b67dfe99f365d012dad12cd8647ca, vcs.modified=false (see docs/phase10-results.md). Data: synthetic seeded histories. The per-seed wall times cited in docs/phase10-results.md come from these lines; the `-out` result files have no time column.

## C1

```text
date=2026-11-29T00:15:15Z
cmd=./bin/chaos.exe -target relayguard -seeds 1-20 -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s -workers 4 -out /c/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/79ee671a-6bfa-4c5b-a934-0c5d9579d3ca/scratchpad/phase10-chaos-workers4-crash.md
target=relayguard seeds=1-20 customers=20 dup=0.20 reorder=10 poison=0 crash-rate=0.10 kill-interval=2s supervise="bin/worker.exe" workers=4
Change log check: on (changelog_* violation kinds)
Outbox check: DB side only (outbox_missing, outbox_unexpected, outbox_bad_generation; no sink, delivery not judged)
seed=1    events=84   deliveries=99   provider_retries=0   gave_up=0   inbox[done=82 stale=2] violations=0 (5.015s)
seed=2    events=83   deliveries=97   provider_retries=0   gave_up=0   inbox[done=82 stale=1] violations=0 (2.367s)
seed=3    events=80   deliveries=95   provider_retries=0   gave_up=0   inbox[done=77 stale=3] violations=0 (2.872s)
seed=4    events=78   deliveries=93   provider_retries=0   gave_up=0   inbox[done=74 stale=4] violations=0 (7.882s)
seed=5    events=78   deliveries=92   provider_retries=0   gave_up=0   inbox[done=72 stale=6] violations=0 (3.871s)
seed=6    events=79   deliveries=91   provider_retries=0   gave_up=0   inbox[done=76 stale=3] violations=0 (2.864s)
seed=7    events=70   deliveries=89   provider_retries=0   gave_up=0   inbox[done=70] violations=0 (3.612s)
seed=8    events=71   deliveries=88   provider_retries=0   gave_up=0   inbox[done=66 stale=5] violations=0 (2.104s)
seed=9    events=81   deliveries=97   provider_retries=0   gave_up=0   inbox[done=76 stale=5] violations=0 (2.634s)
seed=10   events=89   deliveries=109  provider_retries=0   gave_up=0   inbox[done=82 stale=7] violations=0 (2.961s)
seed=11   events=80   deliveries=96   provider_retries=0   gave_up=0   inbox[done=76 stale=4] violations=0 (3.87s)
seed=12   events=85   deliveries=105  provider_retries=0   gave_up=0   inbox[done=84 stale=1] violations=0 (4.634s)
seed=13   events=80   deliveries=95   provider_retries=0   gave_up=0   inbox[done=76 stale=4] violations=0 (3.115s)
seed=14   events=83   deliveries=94   provider_retries=0   gave_up=0   inbox[done=80 stale=3] violations=0 (3.877s)
seed=15   events=89   deliveries=104  provider_retries=0   gave_up=0   inbox[done=86 stale=3] violations=0 (6.494s)
seed=16   events=63   deliveries=73   provider_retries=0   gave_up=0   inbox[done=62 stale=1] violations=0 (2.884s)
seed=17   events=70   deliveries=88   provider_retries=0   gave_up=0   inbox[done=69 stale=1] violations=0 (3.148s)
seed=18   events=91   deliveries=106  provider_retries=0   gave_up=0   inbox[done=89 stale=2] violations=0 (2.875s)
seed=19   events=68   deliveries=86   provider_retries=0   gave_up=0   inbox[done=64 stale=4] violations=0 (2.866s)
seed=20   events=90   deliveries=108  provider_retries=0   gave_up=0   inbox[done=89 stale=1] violations=0 (3.145s)
---
RESULT target=relayguard seeds=20 failing_seeds=0 violations=0 restarts=370 hard_kills=127 workers=4
wrote C:/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/79ee671a-6bfa-4c5b-a934-0c5d9579d3ca/scratchpad/phase10-chaos-workers4-crash.md
exit=0
end=2026-11-29T00:16:29Z
```

## C2

```text
date=2026-11-29T00:17:21Z
cmd=./bin/chaos.exe -target relayguard -seeds 1-10 -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s -workers 4 -customers 2 -max-invoices 20 -out /c/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/79ee671a-6bfa-4c5b-a934-0c5d9579d3ca/scratchpad/phase10-chaos-hot-workers4.md
target=relayguard seeds=1-10 customers=2 dup=0.20 reorder=10 poison=0 crash-rate=0.10 kill-interval=2s supervise="bin/worker.exe" workers=4
Change log check: on (changelog_* violation kinds)
Outbox check: DB side only (outbox_missing, outbox_unexpected, outbox_bad_generation; no sink, delivery not judged)
seed=1    events=29   deliveries=32   provider_retries=0   gave_up=0   inbox[done=28 stale=1] violations=0 (4.599s)
seed=2    events=24   deliveries=27   provider_retries=0   gave_up=0   inbox[done=24] violations=0 (1.813s)
seed=3    events=15   deliveries=17   provider_retries=0   gave_up=0   inbox[done=15] violations=0 (1.562s)
seed=4    events=16   deliveries=19   provider_retries=0   gave_up=0   inbox[done=14 stale=2] violations=0 (2.317s)
seed=5    events=18   deliveries=22   provider_retries=0   gave_up=0   inbox[done=18] violations=0 (3.826s)
seed=6    events=32   deliveries=35   provider_retries=0   gave_up=0   inbox[done=32] violations=0 (3.854s)
seed=7    events=37   deliveries=47   provider_retries=0   gave_up=0   inbox[done=36 stale=1] violations=0 (1.823s)
seed=8    events=37   deliveries=48   provider_retries=0   gave_up=0   inbox[done=35 stale=2] violations=0 (3.833s)
seed=9    events=32   deliveries=41   provider_retries=0   gave_up=0   inbox[done=31 stale=1] violations=0 (3.824s)
seed=10   events=12   deliveries=15   provider_retries=0   gave_up=0   inbox[done=10 stale=2] violations=0 (2.542s)
---
RESULT target=relayguard seeds=10 failing_seeds=0 violations=0 restarts=104 hard_kills=57 workers=4
wrote C:/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/79ee671a-6bfa-4c5b-a934-0c5d9579d3ca/scratchpad/phase10-chaos-hot-workers4.md
exit=0
end=2026-11-29T00:17:51Z
```

## C3a

```text
date=2026-11-29T00:17:52Z
cmd=./bin/chaos.exe -target relayguard -seeds 1-5 -poison 2 -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s -workers 4 -out /c/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/79ee671a-6bfa-4c5b-a934-0c5d9579d3ca/scratchpad/phase10-chaos-poison-workers4.md
target=relayguard seeds=1-5 customers=20 dup=0.20 reorder=10 poison=2 crash-rate=0.10 kill-interval=2s supervise="bin/worker.exe" workers=4
Change log check: on (changelog_* violation kinds)
Outbox check: DB side only (outbox_missing, outbox_unexpected, outbox_bad_generation; no sink, delivery not judged)
seed=1    events=84   deliveries=101  provider_retries=0   gave_up=0   inbox[dead=2 done=81 stale=3] violations=0 (9.425s)
seed=2    events=83   deliveries=99   provider_retries=0   gave_up=0   inbox[dead=2 done=81 stale=2] violations=0 (9.642s)
seed=3    events=80   deliveries=97   provider_retries=0   gave_up=0   inbox[dead=2 done=73 stale=7] violations=0 (9.416s)
seed=4    events=78   deliveries=95   provider_retries=0   gave_up=0   inbox[dead=2 done=74 stale=4] violations=0 (9.661s)
seed=5    events=78   deliveries=94   provider_retries=0   gave_up=0   inbox[dead=2 done=73 stale=5] violations=0 (9.648s)
---
RESULT target=relayguard seeds=5 failing_seeds=0 violations=0 restarts=228 hard_kills=83 workers=4
wrote C:/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/79ee671a-6bfa-4c5b-a934-0c5d9579d3ca/scratchpad/phase10-chaos-poison-workers4.md
exit=0
end=2026-11-29T00:18:40Z
```

## C3b

```text
date=2026-11-29T00:18:41Z
cmd=./bin/chaos.exe -target relayguard -seeds 1-5 -poison 2 -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s -workers 1 -out /c/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/79ee671a-6bfa-4c5b-a934-0c5d9579d3ca/scratchpad/phase10-chaos-poison-workers1.md
target=relayguard seeds=1-5 customers=20 dup=0.20 reorder=10 poison=2 crash-rate=0.10 kill-interval=2s supervise="bin/worker.exe"
Change log check: on (changelog_* violation kinds)
Outbox check: DB side only (outbox_missing, outbox_unexpected, outbox_bad_generation; no sink, delivery not judged)
seed=1    events=84   deliveries=101  provider_retries=0   gave_up=0   inbox[dead=2 done=80 stale=4] violations=0 (10.937s)
seed=2    events=83   deliveries=99   provider_retries=0   gave_up=0   inbox[dead=2 done=80 stale=3] violations=0 (12.686s)
seed=3    events=80   deliveries=97   provider_retries=0   gave_up=0   inbox[dead=2 done=79 stale=1] violations=0 (10.921s)
seed=4    events=78   deliveries=95   provider_retries=0   gave_up=0   inbox[dead=2 done=77 stale=1] violations=0 (11.928s)
seed=5    events=78   deliveries=94   provider_retries=0   gave_up=0   inbox[dead=2 done=75 stale=3] violations=0 (11.45s)
---
RESULT target=relayguard seeds=5 failing_seeds=0 violations=0 restarts=146 hard_kills=19
wrote C:/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/79ee671a-6bfa-4c5b-a934-0c5d9579d3ca/scratchpad/phase10-chaos-poison-workers1.md
exit=0
end=2026-11-29T00:19:39Z
```

## C4

```text
date=2026-11-29T00:24:04Z
cmd=./bin/chaos.exe -target relayguard -seeds 1-5 -outbox -supervise bin/worker.exe -supervise-relay bin/relay.exe -dup 0.2 -reorder 10 -crash-rate 0.1 -kill-interval 2s -relay-crash-rate 0.05 -relay-kill-interval 5s -lease 1s -sink-lost-ack-rate 0.1 -sink-fail-rate 0.1 -relays 2 -v -out /c/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/79ee671a-6bfa-4c5b-a934-0c5d9579d3ca/scratchpad/phase10-chaos-relays2.md
target=relayguard seeds=1-5 customers=20 dup=0.20 reorder=10 poison=0 crash-rate=0.10 kill-interval=2s supervise="bin/worker.exe" relay-crash-rate=0.05 relay-kill-interval=5s relays=2
Change log check: on (changelog_* violation kinds)
Outbox check: on (outbox_* and effect_* kinds; SYNTHETIC in-process sink that honours Idempotency-Key, sink-fail-rate 0.1, sink-lost-ack-rate 0.1). effect_duplicate counts duplicate EFFECTS; raw duplicate deliveries are measured (duplicates_absorbed), not judged. Expected subscription notices come from inbox status (weaker, circular), cross-checked against the model for each subscription's last event only
seed=1    events=84   deliveries=99   provider_retries=0   gave_up=0   inbox[done=80 stale=4] violations=0 (11.164s)
    outbox: rows=80 raw_deliveries=96 effects=80 duplicates_absorbed=16 sink_503=9 sink_lost_acks=15
seed=2    events=83   deliveries=97   provider_retries=0   gave_up=0   inbox[done=80 stale=3] violations=0 (29.004s)
    outbox: rows=80 raw_deliveries=100 effects=80 duplicates_absorbed=20 sink_503=10 sink_lost_acks=15
seed=3    events=80   deliveries=95   provider_retries=0   gave_up=0   inbox[done=78 stale=2] violations=0 (7.14s)
    outbox: rows=78 raw_deliveries=92 effects=78 duplicates_absorbed=14 sink_503=11 sink_lost_acks=11
seed=4    events=78   deliveries=93   provider_retries=0   gave_up=0   inbox[done=77 stale=1] violations=0 (8.142s)
    outbox: rows=77 raw_deliveries=90 effects=77 duplicates_absorbed=13 sink_503=12 sink_lost_acks=8
seed=5    events=78   deliveries=92   provider_retries=0   gave_up=0   inbox[done=75 stale=3] violations=0 (6.627s)
    outbox: rows=75 raw_deliveries=90 effects=75 duplicates_absorbed=15 sink_503=7 sink_lost_acks=6
---
RESULT target=relayguard seeds=5 failing_seeds=0 violations=0 restarts=79 hard_kills=25 outbox_rows=390 raw_deliveries=468 effects=390 duplicates_absorbed=78 relay_restarts=80 relay_kills=18 relays=2
wrote C:/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/79ee671a-6bfa-4c5b-a934-0c5d9579d3ca/scratchpad/phase10-chaos-relays2.md
exit=0
end=2026-11-29T00:25:06Z
```

## R1

```text
date=2026-11-29T00:25:07Z
cmd=./bin/chaos.exe -target relayguard -seeds 1-3 -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s -out /c/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/79ee671a-6bfa-4c5b-a934-0c5d9579d3ca/scratchpad/phase10-regression-r1.md
target=relayguard seeds=1-3 customers=20 dup=0.20 reorder=10 poison=0 crash-rate=0.10 kill-interval=2s supervise="bin/worker.exe"
Change log check: on (changelog_* violation kinds)
Outbox check: DB side only (outbox_missing, outbox_unexpected, outbox_bad_generation; no sink, delivery not judged)
seed=1    events=84   deliveries=99   provider_retries=0   gave_up=0   inbox[done=80 stale=4] violations=0 (3.376s)
seed=2    events=83   deliveries=97   provider_retries=0   gave_up=0   inbox[done=80 stale=3] violations=0 (5.123s)
seed=3    events=80   deliveries=95   provider_retries=0   gave_up=0   inbox[done=77 stale=3] violations=0 (3.112s)
---
RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=32 hard_kills=3
wrote C:/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/79ee671a-6bfa-4c5b-a934-0c5d9579d3ca/scratchpad/phase10-regression-r1.md
exit=0
end=2026-11-29T00:25:19Z
```

## R2

```text
date=2026-11-29T00:25:20Z
cmd=./bin/chaos.exe -target relayguard -seeds 1 -poison 2 -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s -out /c/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/79ee671a-6bfa-4c5b-a934-0c5d9579d3ca/scratchpad/phase10-regression-r2.md
target=relayguard seeds=1-1 customers=20 dup=0.20 reorder=10 poison=2 crash-rate=0.10 kill-interval=2s supervise="bin/worker.exe"
Change log check: on (changelog_* violation kinds)
Outbox check: DB side only (outbox_missing, outbox_unexpected, outbox_bad_generation; no sink, delivery not judged)
seed=1    events=84   deliveries=101  provider_retries=0   gave_up=0   inbox[dead=2 done=80 stale=4] violations=0 (10.912s)
---
RESULT target=relayguard seeds=1 failing_seeds=0 violations=0 restarts=29 hard_kills=3
wrote C:/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/79ee671a-6bfa-4c5b-a934-0c5d9579d3ca/scratchpad/phase10-regression-r2.md
exit=0
end=2026-11-29T00:25:31Z
```
