# Chaos run: relayguard

- Date: 2026-11-26 17:55
- Commit: `d3a1406`
- Command: `chaos -target relayguard -dup 0.2 -reorder 10 -supervise bin/worker.exe -supervise-relay bin/relay.exe -outbox -seeds 1-5 -lease 1s -sink-lost-ack-rate 0.1 -out C:/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/088d93f0-b3c7-49d0-b947-ca9fbbe63860/scratchpad/9f/phase9-outbox-lostack.md`
- Worker lease: 1s, poison events per seed: 0
- Change log check: on (changelog_* violation kinds)
- Outbox check: on (outbox_* and effect_* kinds; SYNTHETIC in-process sink that honours Idempotency-Key, sink-fail-rate 0, sink-lost-ack-rate 0.1). effect_duplicate counts duplicate EFFECTS; raw duplicate deliveries are measured (duplicates_absorbed), not judged. Expected subscription notices come from inbox status (weaker, circular), cross-checked against the model for each subscription's last event only
- Relay: lease 1s, send timeout 500ms, crash-rate 0.00, kill-interval 0s, process restarts 0 (of which hard kills: 0)
- Worker binary: vcs.revision=d3a1406de8d8a221b1c0ba51ebd64708486d9899 vcs.modified=false
- Relay binary: vcs.revision=d3a1406de8d8a221b1c0ba51ebd64708486d9899 vcs.modified=false
- Data: synthetic seeded histories on a local machine (not production traffic)

**Seeds: 5, failing seeds: 0, violations: 0, process restarts: 0 (of which hard kills: 0)**

| Seed | Events | Deliveries | Provider retries | Gave up | Inbox | Outbox rows | Raw deliveries | Effects | Absorbed | Violations | Kinds |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 1 | 84 | 99 | 0 | 0 | done=82 stale=2 | 82 | 91 | 82 | 9 | 0 | - |
| 2 | 83 | 97 | 0 | 0 | done=82 stale=1 | 82 | 93 | 82 | 11 | 0 | - |
| 3 | 80 | 95 | 0 | 0 | done=79 stale=1 | 79 | 88 | 79 | 9 | 0 | - |
| 4 | 78 | 93 | 0 | 0 | done=77 stale=1 | 77 | 86 | 77 | 9 | 0 | - |
| 5 | 78 | 92 | 0 | 0 | done=75 stale=3 | 75 | 80 | 75 | 5 | 0 | - |
