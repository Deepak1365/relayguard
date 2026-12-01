# Phase 9 results: transactional outbox, relay and idempotent sink (step 9f evidence)

Date: 2026-11-26. Commit: d3a1406de8d8a221b1c0ba51ebd64708486d9899 (`git status --short` was empty before the build and before the first run;
that check was not saved, its evidence is `vcs.modified=false` on every binary below).
Machine: local Windows, Postgres 17 in Docker (port 5433). All data is synthetic seeded history (not production traffic).
Raw console output, timings, and copies of the supervised logs are in the session scratchpad `.../scratchpad/9f/` (not committed). The supervised-log
copies are cumulative (append-only logs; each run's part is the tail since the previous copy). The five `-out` files were written to the scratchpad first
and copied unchanged into `results/`; their `Command:` line therefore shows the scratchpad path in `-out`, not `results/...`. The results files' `Date:` is
local time (UTC-5, e.g. 17:52 = 22:52Z); times in this doc are UTC.

## Preconditions and binaries

- Before the runs: no worker/relay/naive/receiver/chaos process, nothing listening on 8080 or 8091, Postgres container running (checked, not saved).
- Built with `powershell.exe -NoProfile -ExecutionPolicy Bypass -File dev.ps1 build` (17:44:48-17:44:51 local; checked, not saved). Output of
  `go version -m bin/worker.exe bin/relay.exe bin/naive.exe bin/chaos.exe | grep -E "^bin|vcs\.(revision|modified)"`, captured AFTER the runs from the
  same binaries (file times unchanged since the build, checked, not saved; scratchpad `9f/vcs.txt`):

```text
bin/worker.exe: go1.27.4
	build	vcs.revision=d3a1406de8d8a221b1c0ba51ebd64708486d9899
	build	vcs.modified=false
bin/relay.exe: go1.27.4
	build	vcs.revision=d3a1406de8d8a221b1c0ba51ebd64708486d9899
	build	vcs.modified=false
bin/naive.exe: go1.27.4
	build	vcs.revision=d3a1406de8d8a221b1c0ba51ebd64708486d9899
	build	vcs.modified=false
bin/chaos.exe: go1.27.4
	build	vcs.revision=d3a1406de8d8a221b1c0ba51ebd64708486d9899
	build	vcs.modified=false
```

- `bin/receiver.exe` does not exist: `dev.ps1 receiver` runs `go run ./cmd/receiver`, so there is no receiver binary vcs line to report (deviation). The
  receiver's startup line "RelayGuard receiver listening on 127.0.0.1:8080" is in scratchpad `9f/receiver.txt`; its `/healthz` ok and the stop by PID
  (23156) before N9 were checked, not saved.
- `dev.ps1 reset-data` ran before every run. No db-test was run. Times are UTC from `date` before/after the chaos command (reset-data excluded).

## What these runs are, and are not

- The sink is a SYNTHETIC in-process HTTP sink that honours `Idempotency-Key`. "0 duplicates" means 0 duplicate EFFECTS (`effect_duplicate`); raw duplicate
  deliveries are measured separately (`raw_deliveries`, `duplicates_absorbed`) and are not judged.
- relayguard runs carry extra `changelog_*` and `outbox_*` checks, and stricter `effect_*` rules (`effect_conflict`, and `effect_missing` for
  subscription notices), that the naive run does not have. Totals are not like-for-like.
- Each run is one sample of a wall-clock-timed fault schedule, not proof of absence of bugs.

## Summary

| Run | Target | Seeds | Wall (UTC) | failing_seeds | violations | restarts / hard_kills | relay restarts / kills | outbox_rows | raw_deliveries | effects | duplicates_absorbed |
|---|---|---|---|---|---|---|---|---|---|---|---|
| O1 crash+outbox | relayguard | 1-20 | 22:47:33 to 22:52:22 | 0 | 0 | 343 / 121 | 248 / 47 | 1526 | 1792 | 1526 | 266 |
| O2 poison+outbox | relayguard | 1-5 | 22:52:39 to 22:54:13 | 0 | 0 | 166 / 35 | 82 / 17 | 388 | 468 | 388 | 80 |
| O3 undo-all newest+outbox | relayguard | 1-5 | 22:54:13 to 22:55:30 | 0 | 0 | 79 / 30 | 70 / 13 | 382 | 459 | 382 | 77 |
| O4 lost-ack only | relayguard | 1-5 | 22:55:31 to 22:55:48 | 0 | 0 | 0 / 0 | 0 / 0 | 395 | 438 | 395 | 43 |
| N9 naive+outbox flags | naive | 1-20 | 23:12:19 to 23:13:24 | 20 | 780 | 276 / 15 | n/a (0 / 0) | 0 | 1716 | 1716 | 0 |

No timeout and no `outbox_dead` in any relayguard run: a worker timeout is reported as `unprocessed_event`, a relay timeout as `outbox_not_sent`, and
`outbox_dead` is a violation kind; all four runs have violations=0 and every Kinds cell is `-`. The slowest seed took 34.312 s (O1 seed 20), against
the 3-minute default `-timeout`.

## O1: crash + outbox, seeds 1-20

Command, as recorded in the result file's `Command:` line (only the `-out` path shortened):

```text
chaos -target relayguard -dup 0.2 -reorder 10 -supervise bin/worker.exe -supervise-relay bin/relay.exe -outbox -seeds 1-20 -crash-rate 0.1 -kill-interval 2s -relay-crash-rate 0.05 -relay-kill-interval 5s -lease 1s -sink-lost-ack-rate 0.1 -sink-fail-rate 0.1 -out <scratchpad>/phase9-outbox-crash.md
```

Exit code 0. Result file: `results/phase9-outbox-crash.md` (per-seed table, every seed `Violations 0`, Kinds `-`).

```text
RESULT target=relayguard seeds=20 failing_seeds=0 violations=0 restarts=343 hard_kills=121 outbox_rows=1526 raw_deliveries=1792 effects=1526 duplicates_absorbed=266 relay_restarts=248 relay_kills=47
```

Hypothesis (0 violations, duplicates_absorbed > 0): met. Effects equal outbox_rows (1526); raw_deliveries minus effects = 266 = duplicates_absorbed.

## O2: poison + outbox, seeds 1-5

Command: as O1 with `-seeds 1-5 -poison 2` and `-out <scratchpad>/phase9-outbox-poison.md`. Exit code 0. Result file: `results/phase9-outbox-poison.md`.

```text
RESULT target=relayguard seeds=5 failing_seeds=0 violations=0 restarts=166 hard_kills=35 outbox_rows=388 raw_deliveries=468 effects=388 duplicates_absorbed=80 relay_restarts=82 relay_kills=17
```

Per-seed console lines (verbatim):

```text
seed=1    events=84   deliveries=101  provider_retries=0   gave_up=0   inbox[dead=2 done=80 stale=4] violations=0 (33.272s)
seed=2    events=83   deliveries=99   provider_retries=0   gave_up=0   inbox[dead=2 done=81 stale=2] violations=0 (18.186s)
seed=3    events=80   deliveries=97   provider_retries=0   gave_up=0   inbox[dead=2 done=77 stale=3] violations=0 (13.657s)
seed=4    events=78   deliveries=95   provider_retries=0   gave_up=0   inbox[dead=2 done=76 stale=2] violations=0 (11.898s)
seed=5    events=78   deliveries=94   provider_retries=0   gave_up=0   inbox[dead=2 done=74 stale=4] violations=0 (16.68s)
```

Hypothesis met: dead=2 on every seed, 0 violations. The "no effects for the poison events" part is enforced by the checker (outbox_unexpected /
effect_unexpected would fire); I did not separately query the sink. In the result file, outbox rows per seed (80, 81, 77, 76, 74) equal the `done` counts.
The hypothesis is weak by construction: `test.poison` maps to no message kind (internal/sim/outbox_check.go:71-79), so a poison event could not produce a
message even if it were applied. O2 shows the dead-letter path emits nothing; it does not test that dead-lettering stops a message that would otherwise be sent.

## O3: undo-all newest + outbox, seeds 1-5

Command: as O1 with `-seeds 1-5 -undo-all newest` and `-out <scratchpad>/phase9-outbox-undo.md`. Exit code 0. Result file: `results/phase9-outbox-undo.md`.

```text
RESULT target=relayguard seeds=5 failing_seeds=0 violations=0 restarts=79 hard_kills=30 undone=382 undo_refusals=0 undo_skipped=0 outbox_rows=382 raw_deliveries=459 effects=382 duplicates_absorbed=77 relay_restarts=70 relay_kills=13
```

The RESULT line has no field named `undo_outbox_changed`. The undo-vs-outbox check is a violation kind of that name (kind `undo_outbox_changed`,
internal/sim/outbox_check.go:58; snapshot comparison in cmd/chaos/main.go:465-467: undo must never touch the outbox or the consumer); with `violations=0` and every Kinds cell `-`, it fired 0 times. Hypothesis (0 violations, 0 refusals) met: `undo_refusals=0`.

- 2026-11-30: the rule O3 checked (undo never touches the outbox or the sink) was narrowed afterwards, because undo now cancels or retracts outbox messages, see docs/undo-compensation-results.md and docs/decisions/0011-undo-compensation.md.

## O4: lost-ack only, no crashes, seeds 1-5

Command, as recorded in the result file's `Command:` line (only the `-out` path shortened):

```text
chaos -target relayguard -dup 0.2 -reorder 10 -supervise bin/worker.exe -supervise-relay bin/relay.exe -outbox -seeds 1-5 -lease 1s -sink-lost-ack-rate 0.1 -out <scratchpad>/phase9-outbox-lostack.md
```

Exit code 0. Result file: `results/phase9-outbox-lostack.md`.

```text
RESULT target=relayguard seeds=5 failing_seeds=0 violations=0 restarts=0 hard_kills=0 outbox_rows=395 raw_deliveries=438 effects=395 duplicates_absorbed=43 relay_restarts=0 relay_kills=0
```

Hypothesis met: 0 violations, no process restarts or kills (console header: crash-rate, kill-interval and both relay fault values 0), duplicates_absorbed=43.
O4.txt per-seed `sink_503=0` and `sink_lost_acks` 9, 11, 9, 9, 5 (sum 43) = duplicates_absorbed 43: the number of absorbed resends equals the number of lost acks.

## N9: naive + outbox flags, seeds 1-20

Command, as recorded in the result file's `Command:` line (only the `-out` path shortened):

```text
chaos -target naive -seeds 1-20 -dup 0.2 -reorder 10 -supervise bin/naive.exe -outbox -crash-rate 0.1 -kill-interval 2s -sink-lost-ack-rate 0.1 -sink-fail-rate 0.1 -out <scratchpad>/phase9-naive-outbox.md
```

Exit code 1 (expected for naive: violations). Result file: `results/phase9-naive-outbox.md` (20 per-seed rows).

```text
RESULT target=naive seeds=20 failing_seeds=20 violations=780 restarts=276 hard_kills=15 outbox_rows=0 raw_deliveries=1716 effects=1716 duplicates_absorbed=0 relay_restarts=0 relay_kills=0
```

Per-kind totals, each the sum of the 20 per-seed values listed in the result file (my sums; seeds where a kind is absent count as 0):

| Kind | Sum over seeds 1-20 |
|---|---|
| effect_duplicate | 255 |
| effect_missing | 104 |
| ledger_mismatch | 64 |
| missing_subscription | 1 |
| wrong_balance | 156 |
| wrong_grant_count | 172 |
| wrong_subscription_status | 28 |
| total | 780 (equals `violations=`) |

Hypothesis (violations > 0 with effect_duplicate > 0) met: effect_duplicate=255 across all 20 seeds (7 to 18 per seed). The 9d review expected most of
it to come from `-dup` redeliveries rather than crashes; this run does not separate the two.

## Comparison O1 vs N9, with caveats

| | O1 relayguard | N9 naive |
|---|---|---|
| seeds | 20 | 20 |
| violations | 0 | 780 |
| effect_duplicate (duplicate effects) | 0 | 255 |
| effect_missing | 0 | 104 |
| raw_deliveries / effects | 1792 / 1526 | 1716 / 1716 |
| duplicates_absorbed | 266 | 0 |

Read this with the following caveats:

- The sink is synthetic and honours `Idempotency-Key`. Real providers differ.
- "0 duplicates" means 0 duplicate effects. The sink recorded 1792 deliveries for 1526 effects (266 absorbed by the key). Attempts answered with an
  injected 503 are not recorded in raw_deliveries (console `sink_503` sum: O1 217, N9 202). O1 lost acks sum to 200, so the other 66 absorbed resends are
  attributed, by elimination and not measured, to relay crashes, kills or lease expiry.
- Relayguard runs carry extra `changelog_*` and `outbox_*` checks that naive does not, so violation totals are not like-for-like.
- Naive sends inline WITHOUT a key and never retries: a sink 503 can show as `effect_missing` and a lost ack causes no resend. The gap therefore combines inbox dedupe,
  the outbox with retries, and the key; it does NOT isolate the effect of the key. No run here has a "relay without key" arm on its own (the 9e red proof, below, is a CI mutation, not a comparison arm).
- N9 kept O1's sink fault rates by the user's choice (naive has no retry, so the fail rate hits it as lost effects).
- Naive `effect_missing` overlaps its state violations (a lost event counts under both), so compare kinds, not totals.
- The expected subscription notices come from inbox status (weaker, circular), cross-checked against the model only for each subscription's last event.
- Real providers expire idempotency keys (TTL); this synthetic sink never does, so a resend after a long outage is not tested.

## CI regression signal for 9e (not evidence)

From the CI logs (`gh run view <id> --log`, saved as scratchpad `run_45903007860.log` and `run_45903656357.log`, not committed; the
runs stay public in the repository's Actions history). GitHub-hosted runners, different Go version, wall-clock fault timing: not comparable to the local runs above.

```text
main 77e86a9 run 45903007860 success (test 22:10:13Z->22:11:08Z, 164 top-level TestDB* PASS, 0 FAIL, 0 SKIP; chaos 22:10:14Z->22:11:57Z;
job times = first/last log timestamp):
R3 RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=36 hard_kills=15 outbox_rows=162 raw_deliveries=204 effects=162 duplicates_absorbed=42 relay_restarts=39 relay_kills=7

Red proof ci-red/9e-key e821ec3 (relay header key = stored key + ":" + UnixNano, cmd/relay/main.go:332) run 45903656357 failure:
R3 RESULT target=relayguard seeds=2 failing_seeds=2 violations=192 restarts=39 hard_kills=21 outbox_rows=163 raw_deliveries=205 effects=205 duplicates_absorbed=0 relay_restarts=39 relay_kills=9
kinds seed 1 effect_duplicate=14 effect_missing=81, seed 2 effect_duplicate=15 effect_missing=82; GATE FAIL (clean): chaos exit code was 1, expected 0
test job: FAIL cmd/relay only (TestDBRelaySendsAndMarksSent, TestDBRelayPermanent4xxDead, TestDBRelayCrashAfterSendResendsSameKey,
TestDBRelayStaleSuccessStillMarksSent, TestDBRelayDeadButDelivered); every other package with tests ok. N1 did not run (the chaos job stops at the failed R3).
```

## R1/R2 regression (scratchpad only, not evidence)

Flags as reported by the runner (no `-out`, so no saved Command line; `-lease` is not shown in the console header): `-seeds 1-3 -dup 0.2 -reorder 10
-supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s`, R2 adds `-poison 2`.

```text
RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=37 hard_kills=4
RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=96 hard_kills=11
```

## Limitations

- One run per configuration; fault timing is wall-clock, so counts vary run to run (see the 9c/9e notes). No repeat was done.
- Synthetic in-process sink; no real network, TLS or provider behaviour; no key TTL.
- O1 used lighter relay faults (0.05 / 5s) than the worker's (0.1 / 2s) after a 9c smoke with equal rates produced one `outbox_dead` (plan 9c note). A violation-free O1 is
  consistent with `outbox_dead` being rare under this load, not proof that it cannot happen.
- A key/body mismatch at the sink is attributed by the body's event_id/kind and is not flagged separately (user decision, plan 9c note).
- The poison "no effects" expectation in O2 rests on the checker, not on a separate sink query, and is weak by construction (poison maps to no kind).
- N9 does not separate duplicates caused by `-dup` from those caused by crashes.

## Unexpected results

None: no violation in any relayguard run, no timeout, no `outbox_dead`; N9 failed as hypothesised. Deviation: `bin/receiver.exe` does not exist, so no receiver vcs line.
