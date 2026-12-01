# Chaos run: relayguard

- Date: 2026-11-30 11:28
- Commit: `3629984`
- Command: `chaos -target relayguard -dup 0.2 -reorder 10 -supervise bin/worker.exe -seeds 1-5 -crash-rate 0.1 -kill-interval 2s -lease 1s -undo-all newest -v -out C:/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/e21e1d31-e52d-41b4-b8c3-1e4f7ad1dae3/scratchpad/ucf/undo-comp-u3.md`
- Worker lease: 1s, poison events per seed: 0
- Change log check: on (changelog_* violation kinds)
- Undo-all: newest (after forward checks; asserts empty tables, all undone, changelog 0, probes refused, outbox changed only by cancels and undo_notice retractions (compensation rules; sink side only with -outbox); undo_refusals and Refusals count refusals in the undo loop only, not the probes' expected refusals)
- Worker binary: vcs.revision=36299849cc7b8ca14ec5d36c485867a461e413b2 vcs.modified=false
- Data: synthetic seeded histories on a local machine (not production traffic)

**Seeds: 5, failing seeds: 0, violations: 0, process restarts: 57 (of which hard kills: 11)**

| Seed | Events | Deliveries | Provider retries | Gave up | Inbox | Undone | Refusals | Passes | Retractions | Cancellations | Unmatched | Violations | Kinds |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 1 | 84 | 99 | 0 | 0 | done=80 stale=4 | 80 | 0 | 1 | 0 | 80 | 0 | 0 | - |
| 2 | 83 | 97 | 0 | 0 | done=81 stale=2 | 81 | 0 | 1 | 0 | 81 | 0 | 0 | - |
| 3 | 80 | 95 | 0 | 0 | done=77 stale=3 | 77 | 0 | 1 | 0 | 77 | 0 | 0 | - |
| 4 | 78 | 93 | 0 | 0 | done=75 stale=3 | 75 | 0 | 1 | 0 | 75 | 0 | 0 | - |
| 5 | 78 | 92 | 0 | 0 | done=74 stale=4 | 74 | 0 | 1 | 0 | 74 | 0 | 0 | - |
