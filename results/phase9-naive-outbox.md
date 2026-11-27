# Chaos run: naive

- Date: 2026-11-26 18:13
- Commit: `d3a1406`
- Command: `chaos -target naive -seeds 1-20 -dup 0.2 -reorder 10 -supervise bin/naive.exe -outbox -crash-rate 0.1 -kill-interval 2s -sink-lost-ack-rate 0.1 -sink-fail-rate 0.1 -out C:/Users/adabs/AppData/Local/Temp/claude/bae3b7b563753f5f/088d93f0-b3c7-49d0-b947-ca9fbbe63860/scratchpad/9f/phase9-naive-outbox.md`
- Worker lease: n/a (worker not supervised by the harness), poison events per seed: 0
- Change log check: n/a (the naive receiver writes no change_log)
- Outbox check: naive, sink side only (SYNTHETIC in-process sink, sink-fail-rate 0.1, sink-lost-ack-rate 0.1). The naive receiver writes no outbox and sends each message inline WITHOUT an Idempotency-Key, so no outbox_* rule runs and effect_conflict cannot occur. The naive sender does not retry: a sink 503 shows as effect_missing and a lost ack causes no resend (no duplicate). welcome/receipt: effect_missing, effect_duplicate, effect_unexpected (event not in history, or wrong kind). subscription notices: effect_duplicate and effect_unexpected, never missing (no stale concept). The gap to RelayGuard combines inbox dedupe, outbox and keys; it does not isolate the key
- Relay: n/a (the naive receiver sends inline; there is no relay)
- Worker binary: vcs.revision=d3a1406de8d8a221b1c0ba51ebd64708486d9899 vcs.modified=false
- Data: synthetic seeded histories on a local machine (not production traffic)

**Seeds: 20, failing seeds: 20, violations: 780, process restarts: 276 (of which hard kills: 15)**

| Seed | Events | Deliveries | Provider retries | Gave up | Inbox | Outbox rows | Raw deliveries | Effects | Absorbed | Violations | Kinds |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 1 | 84 | 99 | 17 | 3 | - | 0 | 91 | 91 | 0 | 44 | effect_duplicate=14 effect_missing=6 ledger_mismatch=3 wrong_balance=10 wrong_grant_count=10 wrong_subscription_status=1 |
| 2 | 83 | 97 | 28 | 5 | - | 0 | 91 | 91 | 0 | 45 | effect_duplicate=15 effect_missing=7 ledger_mismatch=5 wrong_balance=7 wrong_grant_count=9 wrong_subscription_status=2 |
| 3 | 80 | 95 | 21 | 4 | - | 0 | 85 | 85 | 0 | 37 | effect_duplicate=11 effect_missing=5 ledger_mismatch=4 wrong_balance=8 wrong_grant_count=9 |
| 4 | 78 | 93 | 24 | 5 | - | 0 | 84 | 84 | 0 | 32 | effect_duplicate=12 effect_missing=4 ledger_mismatch=2 wrong_balance=6 wrong_grant_count=6 wrong_subscription_status=2 |
| 5 | 78 | 92 | 31 | 7 | - | 0 | 82 | 82 | 0 | 31 | effect_duplicate=11 effect_missing=5 ledger_mismatch=2 missing_subscription=1 wrong_balance=5 wrong_grant_count=5 wrong_subscription_status=2 |
| 6 | 79 | 91 | 14 | 2 | - | 0 | 86 | 86 | 0 | 36 | effect_duplicate=11 effect_missing=4 ledger_mismatch=3 wrong_balance=9 wrong_grant_count=9 |
| 7 | 70 | 89 | 44 | 10 | - | 0 | 77 | 77 | 0 | 50 | effect_duplicate=13 effect_missing=7 ledger_mismatch=6 wrong_balance=11 wrong_grant_count=13 |
| 8 | 71 | 88 | 25 | 5 | - | 0 | 77 | 77 | 0 | 31 | effect_duplicate=12 ledger_mismatch=4 wrong_balance=6 wrong_grant_count=7 wrong_subscription_status=2 |
| 9 | 81 | 97 | 41 | 8 | - | 0 | 91 | 91 | 0 | 46 | effect_duplicate=14 effect_missing=7 ledger_mismatch=4 wrong_balance=8 wrong_grant_count=10 wrong_subscription_status=3 |
| 10 | 89 | 109 | 45 | 11 | - | 0 | 93 | 93 | 0 | 37 | effect_duplicate=11 effect_missing=2 ledger_mismatch=5 wrong_balance=8 wrong_grant_count=11 |
| 11 | 80 | 96 | 26 | 4 | - | 0 | 90 | 90 | 0 | 40 | effect_duplicate=17 effect_missing=6 ledger_mismatch=3 wrong_balance=6 wrong_grant_count=6 wrong_subscription_status=2 |
| 12 | 85 | 105 | 28 | 6 | - | 0 | 95 | 95 | 0 | 48 | effect_duplicate=18 effect_missing=7 ledger_mismatch=1 wrong_balance=11 wrong_grant_count=11 |
| 13 | 80 | 95 | 33 | 7 | - | 0 | 86 | 86 | 0 | 36 | effect_duplicate=13 effect_missing=5 ledger_mismatch=2 wrong_balance=6 wrong_grant_count=6 wrong_subscription_status=4 |
| 14 | 83 | 94 | 21 | 4 | - | 0 | 86 | 86 | 0 | 26 | effect_duplicate=10 effect_missing=2 ledger_mismatch=2 wrong_balance=5 wrong_grant_count=7 |
| 15 | 89 | 104 | 11 | 2 | - | 0 | 92 | 92 | 0 | 42 | effect_duplicate=14 effect_missing=7 ledger_mismatch=1 wrong_balance=10 wrong_grant_count=9 wrong_subscription_status=1 |
| 16 | 63 | 73 | 27 | 6 | - | 0 | 61 | 61 | 0 | 29 | effect_duplicate=7 effect_missing=7 ledger_mismatch=2 wrong_balance=6 wrong_grant_count=7 |
| 17 | 70 | 88 | 31 | 8 | - | 0 | 82 | 82 | 0 | 35 | effect_duplicate=14 effect_missing=4 ledger_mismatch=2 wrong_balance=7 wrong_grant_count=7 wrong_subscription_status=1 |
| 18 | 91 | 106 | 45 | 10 | - | 0 | 94 | 94 | 0 | 44 | effect_duplicate=12 effect_missing=8 ledger_mismatch=4 wrong_balance=8 wrong_grant_count=9 wrong_subscription_status=3 |
| 19 | 68 | 86 | 24 | 5 | - | 0 | 77 | 77 | 0 | 39 | effect_duplicate=11 effect_missing=3 ledger_mismatch=5 wrong_balance=8 wrong_grant_count=9 wrong_subscription_status=3 |
| 20 | 90 | 108 | 38 | 7 | - | 0 | 96 | 96 | 0 | 52 | effect_duplicate=15 effect_missing=8 ledger_mismatch=4 wrong_balance=11 wrong_grant_count=12 wrong_subscription_status=2 |
