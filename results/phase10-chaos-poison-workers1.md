# Chaos run: relayguard

- Date: 2026-11-28 19:19
- Commit: `15b5157`
- Command: `chaos -target relayguard -seeds 1-5 -poison 2 -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s -workers 1 -out C:/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/79ee671a-6bfa-4c5b-a934-0c5d9579d3ca/scratchpad/phase10-chaos-poison-workers1.md`
- Worker lease: 1s, poison events per seed: 2
- Change log check: on (changelog_* violation kinds)
- Worker binary: vcs.revision=15b51571489b67dfe99f365d012dad12cd8647ca vcs.modified=false
- Data: synthetic seeded histories on a local machine (not production traffic)

**Seeds: 5, failing seeds: 0, violations: 0, process restarts: 146 (of which hard kills: 19)**

| Seed | Events | Deliveries | Provider retries | Gave up | Inbox | Violations | Kinds |
|---|---|---|---|---|---|---|---|
| 1 | 84 | 101 | 0 | 0 | dead=2 done=80 stale=4 | 0 | - |
| 2 | 83 | 99 | 0 | 0 | dead=2 done=80 stale=3 | 0 | - |
| 3 | 80 | 97 | 0 | 0 | dead=2 done=79 stale=1 | 0 | - |
| 4 | 78 | 95 | 0 | 0 | dead=2 done=77 stale=1 | 0 | - |
| 5 | 78 | 94 | 0 | 0 | dead=2 done=75 stale=3 | 0 | - |
