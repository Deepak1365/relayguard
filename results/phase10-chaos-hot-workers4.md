# Chaos run: relayguard

- Date: 2026-11-28 19:17
- Commit: `15b5157`
- Command: `chaos -target relayguard -seeds 1-10 -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s -workers 4 -customers 2 -max-invoices 20 -out C:/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/79ee671a-6bfa-4c5b-a934-0c5d9579d3ca/scratchpad/phase10-chaos-hot-workers4.md`
- Worker lease: 1s, poison events per seed: 0
- Change log check: on (changelog_* violation kinds)
- Processes: worker copies: 4, relay copies: n/a. Restart and hard-kill counts are sums over all copies. -kill-interval and -relay-kill-interval apply to EACH process, so the total kill rate grows with the number of copies
- Worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
- Data: synthetic seeded histories on a local machine (not production traffic)

**Seeds: 10, failing seeds: 0, violations: 0, process restarts: 104 (of which hard kills: 57)**

| Seed | Events | Deliveries | Provider retries | Gave up | Inbox | Violations | Kinds |
|---|---|---|---|---|---|---|---|
| 1 | 29 | 32 | 0 | 0 | done=28 stale=1 | 0 | - |
| 2 | 24 | 27 | 0 | 0 | done=24 | 0 | - |
| 3 | 15 | 17 | 0 | 0 | done=15 | 0 | - |
| 4 | 16 | 19 | 0 | 0 | done=14 stale=2 | 0 | - |
| 5 | 18 | 22 | 0 | 0 | done=18 | 0 | - |
| 6 | 32 | 35 | 0 | 0 | done=32 | 0 | - |
| 7 | 37 | 47 | 0 | 0 | done=36 stale=1 | 0 | - |
| 8 | 37 | 48 | 0 | 0 | done=35 stale=2 | 0 | - |
| 9 | 32 | 41 | 0 | 0 | done=31 stale=1 | 0 | - |
| 10 | 12 | 15 | 0 | 0 | done=10 stale=2 | 0 | - |
