# Chaos run: relayguard

- Date: 2026-11-30 11:28
- Commit: `3629984`
- Command: `chaos -target relayguard -dup 0.2 -reorder 10 -supervise bin/worker.exe -supervise-relay bin/relay.exe -outbox -seeds 1-5 -crash-rate 0.1 -kill-interval 2s -relay-crash-rate 0.05 -relay-kill-interval 5s -lease 1s -sink-lost-ack-rate 0.1 -sink-fail-rate 0.1 -undo-all random -v -out C:/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/e21e1d31-e52d-41b4-b8c3-1e4f7ad1dae3/scratchpad/ucf/undo-comp-u2.md`
- Worker lease: 1s, poison events per seed: 0
- Change log check: on (changelog_* violation kinds)
- Undo-all: random (after forward checks; asserts empty tables, all undone, changelog 0, probes refused, outbox changed only by cancels and undo_notice retractions (compensation rules; sink side only with -outbox); undo_refusals and Refusals count refusals in the undo loop only, not the probes' expected refusals)
- Outbox check: on (outbox_* and effect_* kinds; SYNTHETIC in-process sink that honours Idempotency-Key, sink-fail-rate 0.1, sink-lost-ack-rate 0.1). effect_duplicate counts duplicate EFFECTS; raw duplicate deliveries are measured (duplicates_absorbed), not judged. Expected subscription notices come from inbox status (weaker, circular), cross-checked against the model for each subscription's last event only
- Relay: lease 1s, send timeout 500ms, crash-rate 0.05, kill-interval 5s, process restarts 145 (of which hard kills: 32)
- Worker binary: vcs.revision=36299849cc7b8ca14ec5d36c485867a461e413b2 vcs.modified=false
- Relay binary: vcs.revision=36299849cc7b8ca14ec5d36c485867a461e413b2 vcs.modified=false
- Data: synthetic seeded histories on a local machine (not production traffic)

**Seeds: 5, failing seeds: 0, violations: 0, process restarts: 126 (of which hard kills: 78)**

| Seed | Events | Deliveries | Provider retries | Gave up | Inbox | Undone | Refusals | Passes | Retractions | Cancellations | Unmatched | Outbox rows | Raw deliveries | Effects | Absorbed | Violations | Kinds |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 1 | 84 | 99 | 0 | 0 | done=81 stale=3 | 81 | 28 | 3 | 81 | 0 | 0 | 81 | 102 | 81 | 21 | 0 | - |
| 2 | 83 | 97 | 0 | 0 | done=78 stale=5 | 78 | 47 | 4 | 78 | 0 | 0 | 78 | 102 | 78 | 24 | 0 | - |
| 3 | 80 | 95 | 0 | 0 | done=79 stale=1 | 79 | 44 | 3 | 79 | 0 | 0 | 79 | 90 | 79 | 11 | 0 | - |
| 4 | 78 | 93 | 0 | 0 | done=73 stale=5 | 73 | 38 | 3 | 73 | 0 | 0 | 73 | 84 | 73 | 11 | 0 | - |
| 5 | 78 | 92 | 0 | 0 | done=74 stale=4 | 74 | 45 | 3 | 74 | 0 | 0 | 74 | 83 | 74 | 9 | 0 | - |
