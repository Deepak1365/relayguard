# Chaos run: relayguard

- Date: 2026-11-30 11:19
- Commit: `3629984`
- Command: `chaos -target relayguard -dup 0.2 -reorder 10 -supervise bin/worker.exe -supervise-relay bin/relay.exe -outbox -seeds 1-20 -crash-rate 0.1 -kill-interval 2s -relay-crash-rate 0.05 -relay-kill-interval 5s -lease 1s -sink-lost-ack-rate 0.1 -sink-fail-rate 0.1 -undo-all newest -v -out C:/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/e21e1d31-e52d-41b4-b8c3-1e4f7ad1dae3/scratchpad/ucf/undo-comp-u1.md`
- Worker lease: 1s, poison events per seed: 0
- Change log check: on (changelog_* violation kinds)
- Undo-all: newest (after forward checks; asserts empty tables, all undone, changelog 0, probes refused, outbox changed only by cancels and undo_notice retractions (compensation rules; sink side only with -outbox); undo_refusals and Refusals count refusals in the undo loop only, not the probes' expected refusals)
- Outbox check: on (outbox_* and effect_* kinds; SYNTHETIC in-process sink that honours Idempotency-Key, sink-fail-rate 0.1, sink-lost-ack-rate 0.1). effect_duplicate counts duplicate EFFECTS; raw duplicate deliveries are measured (duplicates_absorbed), not judged. Expected subscription notices come from inbox status (weaker, circular), cross-checked against the model for each subscription's last event only
- Relay: lease 1s, send timeout 500ms, crash-rate 0.05, kill-interval 5s, process restarts 499 (of which hard kills: 84)
- Worker binary: vcs.revision=36299849cc7b8ca14ec5d36c485867a461e413b2 vcs.modified=false
- Relay binary: vcs.revision=36299849cc7b8ca14ec5d36c485867a461e413b2 vcs.modified=false
- Data: synthetic seeded histories on a local machine (not production traffic)

**Seeds: 20, failing seeds: 0, violations: 0, process restarts: 468 (of which hard kills: 243)**

| Seed | Events | Deliveries | Provider retries | Gave up | Inbox | Undone | Refusals | Passes | Retractions | Cancellations | Unmatched | Outbox rows | Raw deliveries | Effects | Absorbed | Violations | Kinds |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 1 | 84 | 99 | 0 | 0 | done=81 stale=3 | 81 | 0 | 1 | 81 | 0 | 0 | 81 | 102 | 81 | 21 | 0 | - |
| 2 | 83 | 97 | 0 | 0 | done=80 stale=3 | 80 | 0 | 1 | 80 | 0 | 0 | 80 | 101 | 80 | 21 | 0 | - |
| 3 | 80 | 95 | 0 | 0 | done=76 stale=4 | 76 | 0 | 1 | 76 | 0 | 0 | 76 | 88 | 76 | 12 | 0 | - |
| 4 | 78 | 93 | 0 | 0 | done=74 stale=4 | 74 | 0 | 1 | 74 | 0 | 0 | 74 | 83 | 74 | 9 | 0 | - |
| 5 | 78 | 92 | 0 | 0 | done=74 stale=4 | 74 | 0 | 1 | 74 | 0 | 0 | 74 | 87 | 74 | 13 | 0 | - |
| 6 | 79 | 91 | 0 | 0 | done=75 stale=4 | 75 | 0 | 1 | 75 | 0 | 0 | 75 | 81 | 75 | 6 | 0 | - |
| 7 | 70 | 89 | 0 | 0 | done=67 stale=3 | 67 | 0 | 1 | 67 | 0 | 0 | 67 | 79 | 67 | 12 | 0 | - |
| 8 | 71 | 88 | 0 | 0 | done=65 stale=6 | 65 | 0 | 1 | 65 | 0 | 0 | 65 | 78 | 65 | 13 | 0 | - |
| 9 | 81 | 97 | 0 | 0 | done=76 stale=5 | 76 | 0 | 1 | 76 | 0 | 0 | 76 | 89 | 76 | 13 | 0 | - |
| 10 | 89 | 109 | 0 | 0 | done=82 stale=7 | 82 | 0 | 1 | 82 | 0 | 0 | 82 | 96 | 82 | 14 | 0 | - |
| 11 | 80 | 96 | 0 | 0 | done=76 stale=4 | 76 | 0 | 1 | 76 | 0 | 0 | 76 | 88 | 76 | 12 | 0 | - |
| 12 | 85 | 105 | 0 | 0 | done=82 stale=3 | 82 | 0 | 1 | 82 | 0 | 0 | 82 | 90 | 82 | 8 | 0 | - |
| 13 | 80 | 95 | 0 | 0 | done=78 stale=2 | 78 | 0 | 1 | 78 | 0 | 0 | 78 | 90 | 78 | 12 | 0 | - |
| 14 | 83 | 94 | 0 | 0 | done=81 stale=2 | 81 | 0 | 1 | 81 | 0 | 0 | 81 | 95 | 81 | 14 | 0 | - |
| 15 | 89 | 104 | 0 | 0 | done=87 stale=2 | 87 | 0 | 1 | 87 | 0 | 0 | 87 | 106 | 87 | 19 | 0 | - |
| 16 | 63 | 73 | 0 | 0 | done=62 stale=1 | 62 | 0 | 1 | 62 | 0 | 0 | 62 | 74 | 62 | 12 | 0 | - |
| 17 | 70 | 88 | 0 | 0 | done=69 stale=1 | 69 | 0 | 1 | 69 | 0 | 0 | 69 | 85 | 69 | 16 | 0 | - |
| 18 | 91 | 106 | 0 | 0 | done=85 stale=6 | 85 | 0 | 1 | 85 | 0 | 0 | 85 | 103 | 85 | 18 | 0 | - |
| 19 | 68 | 86 | 0 | 0 | done=63 stale=5 | 63 | 0 | 1 | 63 | 0 | 0 | 63 | 79 | 63 | 16 | 0 | - |
| 20 | 90 | 108 | 0 | 0 | done=88 stale=2 | 88 | 0 | 1 | 88 | 0 | 0 | 88 | 100 | 88 | 12 | 0 | - |
