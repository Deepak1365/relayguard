# Undo compensation results (step UC-f evidence)

Date: 2026-11-30. Commit: 36299849cc7b8ca14ec5d36c485867a461e413b2 (`git status --porcelain` was empty before the build; that output was not saved, the
evidence is `vcs.modified=false` on every binary below).
Machine: local Windows, Postgres 17 in Docker (port 5433); hardware: see `results/phase10-hardware.md` (a snapshot from an earlier commit, not re-taken here).
All data is synthetic seeded history (not production traffic).
Raw console output, `.meta` files (exact command, start, end, wall seconds, exit code), reset-data output and tasklist checks are in the session scratchpad
`.../scratchpad/ucf/` (not committed). The three `-out` files were written to the scratchpad first and copied unchanged into `results/` (`cmp` identical);
their `Command:` line therefore shows the scratchpad path in `-out`, and their `Date:` is local time (UTC-5, e.g. 11:28 = 16:28Z). Times below are UTC
from `date` before/after each chaos command (reset-data excluded).

## Preconditions and binaries

- Built with `powershell.exe -NoProfile -ExecutionPolicy Bypass -File dev.ps1 build` from a clean tree, before any file was created in the repo. Output of
  `go version -m bin/chaos.exe bin/worker.exe bin/relay.exe | grep -E "^bin|vcs\.(revision|modified)"` (scratchpad `ucf/vcs.txt`), taken after the build and
  before the first run:

```text
bin/chaos.exe: go1.27.4
	build	vcs.revision=36299849cc7b8ca14ec5d36c485867a461e413b2
	build	vcs.modified=false
bin/worker.exe: go1.27.4
	build	vcs.revision=36299849cc7b8ca14ec5d36c485867a461e413b2
	build	vcs.modified=false
bin/relay.exe: go1.27.4
	build	vcs.revision=36299849cc7b8ca14ec5d36c485867a461e413b2
	build	vcs.modified=false
```

- The receiver was started in the background with `powershell.exe -NoProfile -ExecutionPolicy Bypass -File dev.ps1 receiver` (that task runs
  `go run ./cmd/receiver`, so there is no receiver binary vcs line). Startup line in scratchpad `ucf/receiver.log`:
  `RelayGuard receiver listening on 127.0.0.1:8080`; `/healthz` returned `ok` (checked, output not saved). After the runs it was stopped by PID (the receiver.exe PID and its `go run`
  parent PID); afterwards nothing listened on 8080 or 8091 and `tasklist` showed no receiver, chaos, worker, relay or go process (checked, output not saved).
- Before every run: `dev.ps1 reset-data` (exit 0, saved) and a `tasklist | grep -iE "worker.exe|relay.exe"` check (saved). The check matched only unrelated
  Windows processes (`wslrelay.exe`, `MoUsoCoreWorker.exe`), never `bin/worker.exe` or `bin/relay.exe`.
- Port 8080 was free before the receiver started (curl refused; checked, output not saved). Nothing else of the project was running. No db-test was run.
- Between the end of U3 (16:28:34Z) and the start of R1 (22:47:58Z) about 6 h 19 min passed between two consecutive commands; file modification times
  agree with `date`, so this is a real gap, not a clock jump (cause not investigated; possibly a laptop sleep). The receiver kept running across it. No run
  spans the gap: each run's wall seconds come from `date +%s` around its single chaos command.

## What these runs are, and are not

- The sink is a SYNTHETIC in-process HTTP sink that honours `Idempotency-Key`. "0 violations" means the checker found nothing under its own rules; it does
  not mean a real email provider behaves like the sink.
- A retraction is a follow-up message (`undo_notice`), not an unsend: a real customer may already have read the original email.
- Expected retractions are derived from the DB status of the original message (an undone event whose original is `sent` or `dead` must have exactly one
  retraction). That expectation is weaker and partly circular: it trusts the system's own verdict about the original's status, like the notice
  expectation (internal/sim/outbox_check.go:131, :471, :495).
- `effect_compensation_order` only checks the order in which the SYNTHETIC sink saw the effects (its `Seq`), i.e. original before retraction
  (internal/sim/outbox_check.go:92-94, :689-691). It says nothing about the order a real provider would deliver or display.
- Each run is one sample of a wall-clock-timed fault schedule, not proof of absence of bugs.
- relayguard runs carry extra `changelog_*`, `outbox_*` and `effect_*` checks. There is no naive run here: naive has no undo, so there is nothing to compare.
- Phase 6 and Phase 9 numbers (E4a/E4b/E4c, O3) predate this phase and were taken on earlier commits; these runs are not like-for-like with them.
- The `-undo-all` `-out` tables gained the columns Retractions, Cancellations and Unmatched in UC-c; older `results/phase6-undo-all-*.md` and
  `results/phase9-outbox-undo.md` do not have them.
- `retractions_unmatched` (retraction rows whose sent or dead original has no effect at the sink, so the retraction is a harmless "disregard that"; not a
  violation; always 0 without a sink; internal/sim/outbox_check.go:458-462) is covered only by unit and DB tests. By the code comment it arises for a dead
  original that never got through, i.e. only on a seed with an `outbox_dead` original. No run here had `outbox_dead` (grep over all run outputs: 0), so the
  field being 0 here says nothing about the unmatched path.
- The ledger is not compensated: undo deletes the `credit_grants` row (docs/decisions/0003-undo-rule-b-chain-check.md, Phase 6 plan Q3). This phase compensates only the outbox.
- The undo-outcome branch of the UI (internal/adminhttp/static/app.js) is untested (UC-d, plan Q12); the runs below drive the CLI/library path via the
  chaos harness, not the browser.

## Summary

| Run | Flags (differences) | Seeds | Wall (UTC) | Wall s | Exit | failing_seeds | violations | undone | undo_refusals | compensations | cancellations | retractions_unmatched |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| U1 | outbox, `-undo-all newest` | 1-20 | 16:10:28 to 16:19:26 | 538 | 0 | 0 | 0 | 1521 | 0 | 1521 | 0 | 0 |
| U2 | outbox, `-undo-all random` | 1-5 | 16:25:11 to 16:28:09 | 178 | 0 | 0 | 0 | 385 | 202 | 385 | 0 | 0 |
| U3 | no outbox, no relay, `-undo-all newest` | 1-5 | 16:28:10 to 16:28:34 | 24 | 0 | 0 | 0 | 387 | 0 | 0 | 387 | 0 |

| Run | restarts / hard_kills | relay restarts / kills | outbox_rows | raw_deliveries | effects | duplicates_absorbed |
|---|---|---|---|---|---|---|
| U1 | 468 / 243 | 499 / 84 | 1521 | 1794 | 1521 | 273 |
| U2 | 126 / 78 | 145 / 32 | 385 | 461 | 385 | 76 |
| U3 | 57 / 11 | not run | not run | not run | not run | not run |

No timeout and no `outbox_dead` in any run. Every per-seed `violations=` is 0. Slowest seed in U1: seed 9 at 1m0.529s (others 12.177 s to 47.997 s); in U2:
seed 2 at 50.202 s. U3 seeds took 4.19 s to 5.634 s. Seed times are observed, not investigated.

## U1: crash + outbox + undo-all newest, seeds 1-20

Command (from the repo root; `-out` pointed into the scratchpad): `bin/chaos.exe -target relayguard -dup 0.2 -reorder 10 -supervise bin/worker.exe
-supervise-relay bin/relay.exe -outbox -seeds 1-20 -crash-rate 0.1 -kill-interval 2s -relay-crash-rate 0.05 -relay-kill-interval 5s -lease 1s
-sink-lost-ack-rate 0.1 -sink-fail-rate 0.1 -undo-all newest -v -out <scratchpad>/ucf/undo-comp-u1.md`. Start 16:10:28Z, end 16:19:26Z, 538 s, exit code 0.
Result file: `results/undo-comp-u1.md`. Console copy: scratchpad `ucf/u1.txt`.

```text
RESULT target=relayguard seeds=20 failing_seeds=0 violations=0 restarts=468 hard_kills=243 undone=1521 undo_refusals=0 undo_skipped=0 compensations=1521 cancellations=0 retractions_unmatched=0 outbox_rows=1521 raw_deliveries=1794 effects=1521 duplicates_absorbed=273 relay_restarts=499 relay_kills=84
```

Expectation (0 violations, `compensations == undone`, `cancellations=0`): met, 1521 == 1521. `outbox_rows=1521` counts the original messages, measured before the undo phase, so every undone event had one original, and
the compensation check counted one `undo_notice` retraction for each.

## U2: crash + outbox + undo-all random, seeds 1-5

Command: as U1 with `-seeds 1-5 -undo-all random` and `-out <scratchpad>/ucf/undo-comp-u2.md`. Start 16:25:11Z, end 16:28:09Z, 178 s, exit code 0.
Result file: `results/undo-comp-u2.md`. Console copy: scratchpad `ucf/u2.txt`.

```text
RESULT target=relayguard seeds=5 failing_seeds=0 violations=0 restarts=126 hard_kills=78 undone=385 undo_refusals=202 undo_skipped=0 compensations=385 cancellations=0 retractions_unmatched=0 outbox_rows=385 raw_deliveries=461 effects=385 duplicates_absorbed=76 relay_restarts=145 relay_kills=32
```

Expectation (0 violations, `undo_refusals > 0`): met, `undo_refusals=202`. Random order means many undo attempts are refused (a later event or a reference
exists); the loop retries in passes until everything is undone, so `compensations == undone` (385) as well.

## U3: crash, no outbox, undo-all newest, seeds 1-5

Command: `bin/chaos.exe -target relayguard -dup 0.2 -reorder 10 -supervise bin/worker.exe -seeds 1-5 -crash-rate 0.1 -kill-interval 2s -lease 1s -undo-all newest
-v -out <scratchpad>/ucf/undo-comp-u3.md` (no `-outbox`, no relay, no sink flags). Start 16:28:10Z, end 16:28:34Z, 24 s, exit code 0.
Result file: `results/undo-comp-u3.md`. Console copy: scratchpad `ucf/u3.txt`.

```text
RESULT target=relayguard seeds=5 failing_seeds=0 violations=0 restarts=57 hard_kills=11 undone=387 undo_refusals=0 undo_skipped=0 compensations=0 cancellations=387 retractions_unmatched=0
```

Expectation (0 violations, `cancellations == undone`): met, 387 == 387. With no relay running, every message is still unclaimed when the undo happens, so each
is cancelled, never retracted (internal/admin/undo.go:427-428). The console header says "Outbox check: DB side only".

## Regression (scratchpad smoke, not evidence)

Each run once, from the repo root, stdout and stderr in scratchpad `ucf/r1.txt` and `ucf/r3.txt`, exit code 0 for both. Not copied to `results/`.

R1: `bin/chaos.exe -target relayguard -seeds 1-3 -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s`
(22:47:58Z to 22:48:11Z, 13 s):

```text
RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=34 hard_kills=4
```

R3: `bin/chaos.exe -target relayguard -seeds 1-3 -outbox -supervise bin/worker.exe -supervise-relay bin/relay.exe -dup 0.2 -reorder 10 -crash-rate 0.1
-kill-interval 2s -relay-crash-rate 0.05 -relay-kill-interval 5s -lease 1s -sink-lost-ack-rate 0.1 -sink-fail-rate 0.1 -v` (22:48:12Z to 22:48:58Z, 46 s):

```text
RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=50 hard_kills=19 outbox_rows=236 raw_deliveries=288 effects=236 duplicates_absorbed=52 relay_restarts=50 relay_kills=7
```

## Before: what O3 checked and what the UC-e red proof showed

- Phase 9 O3 (docs/phase9-results.md, section "O3: undo-all newest + outbox, seeds 1-5") ran the same kind of undo-all newest run when undo never touched
  the outbox: it checked that undo changed nothing in the outbox or at the sink (`undo_outbox_changed`, 0 times), and nothing about compensation. Its RESULT line has no
  compensation fields. That phase's behaviour (undo leaves a sent notification standing) is what this phase changed.
- The checker's ability to fail was shown in CI (UC-e). These are CI facts. The logs (`run_46450149540.log`, `run_46450217901.log`) are in the
  scratchpad of session 0962acd3-..., not in the repo; for this document the RESULT lines, kinds, gate line and failing test names below were re-checked
  against them by grep (reviewer, 2026-11-30).
  - Green, main, run 46450149540, R5:

```text
RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=40 hard_kills=21 undone=163 undo_refusals=0 undo_skipped=0 compensations=163 cancellations=0 retractions_unmatched=0 outbox_rows=163 raw_deliveries=206 effects=163 duplicates_absorbed=43 relay_restarts=63 relay_kills=8
```

  - Red proof, branch `ci-red/uc-nocomp`, commit ccb0d05 (the `case OutboxCompensated:` arm in internal/admin/undo.go replaced by
    `_, _, _ = w, eventID, originals`, so no retraction is enqueued), run 46450217901, caught in 1 of 1 attempts, R5:

```text
RESULT target=relayguard seeds=2 failing_seeds=2 violations=326 restarts=41 hard_kills=22 undone=163 undo_refusals=0 undo_skipped=0 compensations=0 cancellations=0 retractions_unmatched=0 outbox_rows=163 raw_deliveries=205 effects=163 duplicates_absorbed=42 relay_restarts=39 relay_kills=9
```

    Kinds: seed 1 effect_missing=81 outbox_missing=81; seed 2 effect_missing=82 outbox_missing=82. Gate: `GATE FAIL (clean)`. The test job failed 5 top-level
    TestDB* (internal/admin TestDBUndoRetractsSent, TestDBUndoRetractsDead, TestDBUndoTwiceNoSecondRetraction; internal/sim TestDBGuardedUndo,
    TestDBCheckCompensationRealUndo). The branch was deleted afterwards.

## Reading the result

U1 and U2 (retractions) and U3 (cancellations) each show 0 violations with the compensation count equal to `undone` on commit 3629984, under crashes, kills,
duplicate and reordered delivery, lost acks and sink 503s, for one sample of each seed set. The two cases split by message state: unclaimed messages are
cancelled (U3; in U1/U2 `cancellations=0` follows from the code, not from a separate measurement: before the undo phase the harness waits until no outbox
row is pending (cmd/chaos/main.go:384) and skips the phase if that wait timed out (main.go:486, `undo_skipped=0` here), and undo cancels only a pending,
never-claimed row (internal/admin/undo.go:427-428)), sent messages
get one retraction. Together with the UC-e red proof, the checker is shown able to fail when the retraction is removed. See "What these runs are, and are
not" for what this does not show.

## Unexpected results

None: every run exited 0 with violations=0 and met its expectation. Observations only: U1 seed 9 took 1m0.529s against 12.177 s to 47.997 s for the other seeds
(not investigated); about 6 h 19 min passed between U3 and R1 (see Preconditions).
