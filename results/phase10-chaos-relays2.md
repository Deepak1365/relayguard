# Chaos run: relayguard

- Date: 2026-11-28 19:25
- Commit: `15b5157`
- Command: `chaos -target relayguard -seeds 1-5 -outbox -supervise bin/worker.exe -supervise-relay bin/relay.exe -dup 0.2 -reorder 10 -crash-rate 0.1 -kill-interval 2s -relay-crash-rate 0.05 -relay-kill-interval 5s -lease 1s -sink-lost-ack-rate 0.1 -sink-fail-rate 0.1 -relays 2 -v -out C:/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/79ee671a-6bfa-4c5b-a934-0c5d9579d3ca/scratchpad/phase10-chaos-relays2.md`
- Worker lease: 1s, poison events per seed: 0
- Change log check: on (changelog_* violation kinds)
- Outbox check: on (outbox_* and effect_* kinds; SYNTHETIC in-process sink that honours Idempotency-Key, sink-fail-rate 0.1, sink-lost-ack-rate 0.1). effect_duplicate counts duplicate EFFECTS; raw duplicate deliveries are measured (duplicates_absorbed), not judged. Expected subscription notices come from inbox status (weaker, circular), cross-checked against the model for each subscription's last event only
- Relay: lease 1s, send timeout 500ms, crash-rate 0.05, kill-interval 5s, process restarts 80 (of which hard kills: 18)
- Processes: worker copies: 1, relay copies: 2. Restart and hard-kill counts are sums over all copies. -kill-interval and -relay-kill-interval apply to EACH process, so the total kill rate grows with the number of copies
- Worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
- Relay binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
- Data: synthetic seeded histories on a local machine (not production traffic)

**Seeds: 5, failing seeds: 0, violations: 0, process restarts: 79 (of which hard kills: 25)**

| Seed | Events | Deliveries | Provider retries | Gave up | Inbox | Outbox rows | Raw deliveries | Effects | Absorbed | Violations | Kinds |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 1 | 84 | 99 | 0 | 0 | done=80 stale=4 | 80 | 96 | 80 | 16 | 0 | - |
| 2 | 83 | 97 | 0 | 0 | done=80 stale=3 | 80 | 100 | 80 | 20 | 0 | - |
| 3 | 80 | 95 | 0 | 0 | done=78 stale=2 | 78 | 92 | 78 | 14 | 0 | - |
| 4 | 78 | 93 | 0 | 0 | done=77 stale=1 | 77 | 90 | 77 | 13 | 0 | - |
| 5 | 78 | 92 | 0 | 0 | done=75 stale=3 | 75 | 90 | 75 | 15 | 0 | - |
