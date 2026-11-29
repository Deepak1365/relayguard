# Chaos run: relayguard

- Date: 2026-11-28 19:16
- Commit: `15b5157`
- Command: `chaos -target relayguard -seeds 1-20 -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s -workers 4 -out C:/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/79ee671a-6bfa-4c5b-a934-0c5d9579d3ca/scratchpad/phase10-chaos-workers4-crash.md`
- Worker lease: 1s, poison events per seed: 0
- Change log check: on (changelog_* violation kinds)
- Processes: worker copies: 4, relay copies: n/a. Restart and hard-kill counts are sums over all copies. -kill-interval and -relay-kill-interval apply to EACH process, so the total kill rate grows with the number of copies
- Worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
- Data: synthetic seeded histories on a local machine (not production traffic)

**Seeds: 20, failing seeds: 0, violations: 0, process restarts: 370 (of which hard kills: 127)**

| Seed | Events | Deliveries | Provider retries | Gave up | Inbox | Violations | Kinds |
|---|---|---|---|---|---|---|---|
| 1 | 84 | 99 | 0 | 0 | done=82 stale=2 | 0 | - |
| 2 | 83 | 97 | 0 | 0 | done=82 stale=1 | 0 | - |
| 3 | 80 | 95 | 0 | 0 | done=77 stale=3 | 0 | - |
| 4 | 78 | 93 | 0 | 0 | done=74 stale=4 | 0 | - |
| 5 | 78 | 92 | 0 | 0 | done=72 stale=6 | 0 | - |
| 6 | 79 | 91 | 0 | 0 | done=76 stale=3 | 0 | - |
| 7 | 70 | 89 | 0 | 0 | done=70 | 0 | - |
| 8 | 71 | 88 | 0 | 0 | done=66 stale=5 | 0 | - |
| 9 | 81 | 97 | 0 | 0 | done=76 stale=5 | 0 | - |
| 10 | 89 | 109 | 0 | 0 | done=82 stale=7 | 0 | - |
| 11 | 80 | 96 | 0 | 0 | done=76 stale=4 | 0 | - |
| 12 | 85 | 105 | 0 | 0 | done=84 stale=1 | 0 | - |
| 13 | 80 | 95 | 0 | 0 | done=76 stale=4 | 0 | - |
| 14 | 83 | 94 | 0 | 0 | done=80 stale=3 | 0 | - |
| 15 | 89 | 104 | 0 | 0 | done=86 stale=3 | 0 | - |
| 16 | 63 | 73 | 0 | 0 | done=62 stale=1 | 0 | - |
| 17 | 70 | 88 | 0 | 0 | done=69 stale=1 | 0 | - |
| 18 | 91 | 106 | 0 | 0 | done=89 stale=2 | 0 | - |
| 19 | 68 | 86 | 0 | 0 | done=64 stale=4 | 0 | - |
| 20 | 90 | 108 | 0 | 0 | done=89 stale=1 | 0 | - |
