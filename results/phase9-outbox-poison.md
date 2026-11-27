# Chaos run: relayguard

- Date: 2026-11-26 17:54
- Commit: `d3a1406`
- Command: `chaos -target relayguard -dup 0.2 -reorder 10 -supervise bin/worker.exe -supervise-relay bin/relay.exe -outbox -seeds 1-5 -poison 2 -crash-rate 0.1 -kill-interval 2s -relay-crash-rate 0.05 -relay-kill-interval 5s -lease 1s -sink-lost-ack-rate 0.1 -sink-fail-rate 0.1 -out C:/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/088d93f0-b3c7-49d0-b947-ca9fbbe63860/scratchpad/9f/phase9-outbox-poison.md`
- Worker lease: 1s, poison events per seed: 2
- Change log check: on (changelog_* violation kinds)
- Outbox check: on (outbox_* and effect_* kinds; SYNTHETIC in-process sink that honours Idempotency-Key, sink-fail-rate 0.1, sink-lost-ack-rate 0.1). effect_duplicate counts duplicate EFFECTS; raw duplicate deliveries are measured (duplicates_absorbed), not judged. Expected subscription notices come from inbox status (weaker, circular), cross-checked against the model for each subscription's last event only
- Relay: lease 1s, send timeout 500ms, crash-rate 0.05, kill-interval 5s, process restarts 82 (of which hard kills: 17)
- Worker binary: vcs.revision=d3a1406de8d8a221b1c0ba51ebd64708486d9899 vcs.modified=false
- Relay binary: vcs.revision=d3a1406de8d8a221b1c0ba51ebd64708486d9899 vcs.modified=false
- Data: synthetic seeded histories on a local machine (not production traffic)

**Seeds: 5, failing seeds: 0, violations: 0, process restarts: 166 (of which hard kills: 35)**

| Seed | Events | Deliveries | Provider retries | Gave up | Inbox | Outbox rows | Raw deliveries | Effects | Absorbed | Violations | Kinds |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 1 | 84 | 101 | 0 | 0 | dead=2 done=80 stale=4 | 80 | 102 | 80 | 22 | 0 | - |
| 2 | 83 | 99 | 0 | 0 | dead=2 done=81 stale=2 | 81 | 101 | 81 | 20 | 0 | - |
| 3 | 80 | 97 | 0 | 0 | dead=2 done=77 stale=3 | 77 | 95 | 77 | 18 | 0 | - |
| 4 | 78 | 95 | 0 | 0 | dead=2 done=76 stale=2 | 76 | 88 | 76 | 12 | 0 | - |
| 5 | 78 | 94 | 0 | 0 | dead=2 done=74 stale=4 | 74 | 82 | 74 | 8 | 0 | - |
