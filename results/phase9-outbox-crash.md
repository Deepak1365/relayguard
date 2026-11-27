# Chaos run: relayguard

- Date: 2026-11-26 17:52
- Commit: `d3a1406`
- Command: `chaos -target relayguard -dup 0.2 -reorder 10 -supervise bin/worker.exe -supervise-relay bin/relay.exe -outbox -seeds 1-20 -crash-rate 0.1 -kill-interval 2s -relay-crash-rate 0.05 -relay-kill-interval 5s -lease 1s -sink-lost-ack-rate 0.1 -sink-fail-rate 0.1 -out C:/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/088d93f0-b3c7-49d0-b947-ca9fbbe63860/scratchpad/9f/phase9-outbox-crash.md`
- Worker lease: 1s, poison events per seed: 0
- Change log check: on (changelog_* violation kinds)
- Outbox check: on (outbox_* and effect_* kinds; SYNTHETIC in-process sink that honours Idempotency-Key, sink-fail-rate 0.1, sink-lost-ack-rate 0.1). effect_duplicate counts duplicate EFFECTS; raw duplicate deliveries are measured (duplicates_absorbed), not judged. Expected subscription notices come from inbox status (weaker, circular), cross-checked against the model for each subscription's last event only
- Relay: lease 1s, send timeout 500ms, crash-rate 0.05, kill-interval 5s, process restarts 248 (of which hard kills: 47)
- Worker binary: vcs.revision=d3a1406de8d8a221b1c0ba51ebd64708486d9899 vcs.modified=false
- Relay binary: vcs.revision=d3a1406de8d8a221b1c0ba51ebd64708486d9899 vcs.modified=false
- Data: synthetic seeded histories on a local machine (not production traffic)

**Seeds: 20, failing seeds: 0, violations: 0, process restarts: 343 (of which hard kills: 121)**

| Seed | Events | Deliveries | Provider retries | Gave up | Inbox | Outbox rows | Raw deliveries | Effects | Absorbed | Violations | Kinds |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 1 | 84 | 99 | 0 | 0 | done=82 stale=2 | 82 | 105 | 82 | 23 | 0 | - |
| 2 | 83 | 97 | 0 | 0 | done=80 stale=3 | 80 | 98 | 80 | 18 | 0 | - |
| 3 | 80 | 95 | 0 | 0 | done=76 stale=4 | 76 | 92 | 76 | 16 | 0 | - |
| 4 | 78 | 93 | 0 | 0 | done=75 stale=3 | 75 | 84 | 75 | 9 | 0 | - |
| 5 | 78 | 92 | 0 | 0 | done=72 stale=6 | 72 | 80 | 72 | 8 | 0 | - |
| 6 | 79 | 91 | 0 | 0 | done=75 stale=4 | 75 | 81 | 75 | 6 | 0 | - |
| 7 | 70 | 89 | 0 | 0 | done=69 stale=1 | 69 | 79 | 69 | 10 | 0 | - |
| 8 | 71 | 88 | 0 | 0 | done=63 stale=8 | 63 | 75 | 63 | 12 | 0 | - |
| 9 | 81 | 97 | 0 | 0 | done=75 stale=6 | 75 | 90 | 75 | 15 | 0 | - |
| 10 | 89 | 109 | 0 | 0 | done=85 stale=4 | 85 | 103 | 85 | 18 | 0 | - |
| 11 | 80 | 96 | 0 | 0 | done=76 stale=4 | 76 | 87 | 76 | 11 | 0 | - |
| 12 | 85 | 105 | 0 | 0 | done=81 stale=4 | 81 | 88 | 81 | 7 | 0 | - |
| 13 | 80 | 95 | 0 | 0 | done=78 stale=2 | 78 | 91 | 78 | 13 | 0 | - |
| 14 | 83 | 94 | 0 | 0 | done=82 stale=1 | 82 | 97 | 82 | 15 | 0 | - |
| 15 | 89 | 104 | 0 | 0 | done=88 stale=1 | 88 | 104 | 88 | 16 | 0 | - |
| 16 | 63 | 73 | 0 | 0 | done=62 stale=1 | 62 | 74 | 62 | 12 | 0 | - |
| 17 | 70 | 88 | 0 | 0 | done=68 stale=2 | 68 | 83 | 68 | 15 | 0 | - |
| 18 | 91 | 106 | 0 | 0 | done=87 stale=4 | 87 | 101 | 87 | 14 | 0 | - |
| 19 | 68 | 86 | 0 | 0 | done=65 stale=3 | 65 | 82 | 65 | 17 | 0 | - |
| 20 | 90 | 108 | 0 | 0 | done=87 stale=3 | 87 | 98 | 87 | 11 | 0 | - |
