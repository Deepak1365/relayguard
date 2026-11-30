# Undo compensation plan: a retraction message for every sent side effect of an undone event

Status: APPROVED 2026-11-29 by the user, all defaults Q1-Q13. Planner: Opus (read-only). Steps UC-a to UC-f, one commit each.
Checkpoint B comes before each commit and each push. UC-b and UC-c need an Opus implementer (reasons are in those steps).

Goal: today an operator can undo an event whose receipt or notice email has already gone out, and nothing tells the
receiver that it was reversed (`docs/decisions/0008-transactional-outbox.md:83-86`, `TestDBUndoLeavesOutboxUntouched`
at `internal/admin/undo_db_test.go:284`). This phase closes that gap in the smallest honest way:
- If the original message was never claimed, the undo cancels it.
- If it was already sent or dead-lettered, the undo enqueues one retraction message in the same transaction.
- If it is in flight, the undo refuses, and the refusal is audited.
- The chaos harness checks all three cases.

## Roadmap corrections and pushback

1. **"Undo, then replay, then a second undo" cannot happen today, so the keys need no generation.** Replay accepts
   only dead or stale events and refuses undone ones. Undone is terminal (`0008:47-49`;
   `migrations/00007_outbox.sql:6-9`). `admin_actions_undo_once` (migration 00006) allows at most one done undo per
   inbox row. So an event has at most one committed apply and at most one undo. If that reasoning were ever wrong,
   the unique constraints (`outbox_once` at `00007:30`, `idempotency_key UNIQUE` at `00007:21`) would make the second
   enqueue fail loudly with 23505. It would never collide silently. Final-polish B3 assumed "keys per generation"
   (`docs/final-polish-plan.md:28`). This plan argues they are not needed (Q3).
2. **Phase 6 evidence is not invalidated.** It was run at 6c5a66c, before the outbox existed (9a = b341991). Rerunning
   those commands now would behave differently, so the new results doc says so. The Phase 6 files stay as they are.
3. **Phase 9 O3 is superseded, not wrong.** `results/phase9-outbox-undo.md` checked "undo changes nothing in the
   outbox or sink" (`undo_outbox_changed`, `internal/sim/outbox_check.go:60-63`). That was true at d3a1406. This phase
   narrows that rule. O3 stays as it is; dated pointer lines go in `docs/phase9-results.md` and `0008`.
4. **0003 is not reopened.** 0003 weighed compensating rows for the DB ledger (`0003:22-27`). Undo keeps restoring DB
   state from before-images (rule B). Retraction messages exist only because external effects cannot be restored from
   an image. The reasons are different, so the decisions are independent.
5. **ROADMAP has no item for this.** Add a section "Undo compensation (post-polish)" with steps UC-a to UC-f.

## Starting point (cited)

- Undo is one READ COMMITTED transaction. It takes locks in this order:
  1. the inbox row `FOR NO KEY UPDATE`;
  2. the app rows, in reverse seq order;
  3. it checks conflicts, writes the audit row, reverts, sets status `undone`, and commits
     (`internal/admin/undo.go:180-300`).
  It reports the outcome only after commit (`:298`, 0004). It never reads the outbox (no match for `outbox` in
  `internal/admin`).
- Each event type enqueues at most one message (`internal/app/apply.go:108,146,262`). The key is
  `rg:stripe:<event_id>:<kind>` (`internal/outbox/outbox.go:50-52`). `Enqueue` stamps `event_id` and `kind`
  (`:99-128`). `ParseIdempotencyKey` accepts only the 3 kinds (`:69-73`).
- Every relay transition requires `status = 'pending'` (`cmd/relay/main.go:240,278,397,423`), so `sent` and `dead`
  are terminal. A pending row's `attempts` only ever goes up (claim +1 at `:246`), so `attempts = 0` means it was
  never claimed.
- Checker:
  - the expected set comes from the model plus inbox status (`outbox_check.go:160-201`);
  - effects are attributed by the body and cross-checked against the key (`:309-378`);
  - `GuardedUndo` requires the outbox and sink to be unchanged across the undo phase (`:537-581`);
  - chaos runs it after `WaitOutboxIdle`, with the relay supervisors still running (`cmd/chaos/main.go:375-381,476-495`);
  - in the undo loop, `ErrNotUndoable` for a done event counts as `undo_error` (`internal/sim/undoall.go:41`).
- The sink is generic. It records any body that has `event_id`/`kind` (`internal/sink/sink.go:184,229-242`).
- CI has no `-undo-all` step. R3 is the outbox run (`.github/workflows/ci.yml:163-166`).
- The naive receiver has no undo; `-undo-all` refuses it (`cmd/chaos/main.go:512-513`).

## Design

### D1. What undo does with each original outbox row of the event (Q1)

After the conflict checks pass, undo locks the event's original rows with `SELECT ... FROM outbox WHERE inbox_id=$1
AND kind <> 'undo_notice' ORDER BY id FOR NO KEY UPDATE` and decides per row:

| Original row | Action | Why |
|---|---|---|
| `pending`, `attempts = 0` | set `status='cancelled'`, no retraction | Never claimed, so nothing was sent. The relay's claim uses `SKIP LOCKED`, so while undo holds the lock no relay can claim the row. After commit, no relay can claim it because it is not pending. |
| `pending`, `attempts > 0` | refuse: `ErrNotUndoable`, audited (0004), reason "outbox message #N (kind) is being delivered (attempt k); undo after it is sent or dead" | The relay holds no lock during HTTP (`TestDBRelayHoldsNoLockDuringSend`). The send may already have reached the consumer, so the row can be neither cancelled nor safely retracted yet (the retraction could arrive first). |
| `sent` | enqueue one `undo_notice` | Terminal, cannot change. |
| `dead` | enqueue one `undo_notice` (Q4) | A dead row may still have been delivered (lost ack on the final attempt, `TestDBRelayDeadButDelivered`). A spurious "ignore that" costs less than leaving a stale email standing. |

All four actions happen in the undo transaction, after the reverts and before `status='undone'`, and commit
atomically with the audit row. A refusal writes nothing to the outbox. The `done` audit detail gets an `outbox` array
(`{outbox_id, kind, action: cancelled|compensated, undo_notice_id}`). `UndoResult` gets `Outbox []OutboxAction`, set
only after commit, like `Outcome`.

Alternatives rejected:
- **D2, always retract and let the relay order it** (claim an `undo_notice` only when its original is not pending).
  It changes the relay's hot claim query. It sends a "retraction" for mail that was never sent. In a run without a
  relay, both rows stay pending.
- **D3, always retract with no ordering.** The retraction can reach the consumer before the original. Wrong.
- **D4, refuse while anything is pending.** This is simplest, but with no relay every original stays pending. Phase 6
  style `-undo-all` runs without `-outbox`, and every existing undo DB test (rows pending at `attempts=0`), would
  then refuse everything.
- **Delete the pending row.** It destroys the history; outbox rows are append-only facts (`outbox.go:8-9`).

### D2. Message kind and payload (Q2, Q5)

- One new kind, `undo_notice`, used for all three original kinds, at most one per inbox row. `outbox_once (inbox_id,
  kind)` enforces this unchanged.
- Payload, built in the undo tx from the original row:
  `{to: <original payload.to>, retracts_key: <original idempotency_key>, retracts_kind: <original kind>}`.
  `event_id` (the original event) and `kind: "undo_notice"` are stamped by `Enqueue` as today.
- The operator's free-text reason is not included, because it would leak to the customer. The restored state is not
  included either: this is a retraction, not a correction (Q5).
- Rejected alternatives:
  - per-kind retraction kinds (3 more CHECK values and mappings, same information);
  - receipt-only retraction (an inconsistent rule, and the checker would need per-kind exceptions);
  - a `purpose` column with a changed unique constraint (more schema churn).

### D3. Idempotency key (Q3)

`IdempotencyKey(eventID, "undo_notice")` = `rg:stripe:<event_id>:undo_notice`. This needs no new key function, and
`ParseIdempotencyKey` only adds the kind, so FP-b's `effect_key_mismatch` rule keeps working. The row's `generation`
column carries the apply generation it retracts, the same rule as undo `change_log` rows (`undo.go:279`).
- A key with a generation (`...:<kind>:g<gen>`) is rejected for now: see correction 1. It would also change the
  Phase 9 key format for originals, or make the two formats asymmetric. If undone events ever become replayable, both
  keys need a generation. That is the same revisit trigger 0008 already states.
- A key from `admin_actions.id` is rejected: ids restart after `reset-data` (the same objection as `outbox.id`,
  `0008:35-40`).

### D4. Schema: migration 00008 (new file; 00007 untouched) (Q6)

- Kind CHECK gets `'undo_notice'`. Status CHECK gets `'cancelled'`.
- New column `retracts_id BIGINT UNIQUE REFERENCES outbox(id)`, plus
  `CHECK ((kind = 'undo_notice') = (retracts_id IS NOT NULL))`.
- `CHECK (status <> 'cancelled' OR (attempts = 0 AND kind <> 'undo_notice'))`. The database itself refuses to cancel
  a claimed row.
- The implementer reads the real constraint names with `\d outbox` first (expected `outbox_kind_check`,
  `outbox_status_check`).
- Down: a `DO` block that raises if any `undo_notice` or `cancelled` rows exist. It never deletes data.
- No new table, so the 3 TRUNCATE sites and `reset-data` stay unchanged.

### D5. Lock order (extends 0009 and the comment at `undo.go:153-169`)

The new lock is the original outbox row, taken last. Why it adds no wait cycle:
- **Who holds outbox row locks:** the relay, inside single autocommit statements. The claim CTE never waits
  (`SKIP LOCKED`). Mark-sent, `recordFailure` and dead-letter are one-row updates that may wait for the undo but
  hold nothing else. Workers only insert new outbox rows (per-event unique keys, `0009:60-62`).
- **Undo's own inserts:** the `undo_notice` insert takes `KEY SHARE` through its foreign keys. Those land on its own
  inbox row and on the original outbox row, both already locked by the same transaction. Its unique key can only be
  contended by a second undo of the same event, and that one is serialised on the inbox row.

So every wait ends.
- **Cost:** a relay update on a pending, claimed row can wait for the rest of an undo transaction, which is bounded by
  undo's `lock_timeout`/`statement_timeout`.
- **Why the lock is needed, not just a conditional update:** a plain read-then-update could see `attempts=0` while a
  relay's claim is uncommitted. The lock (or, as a fallback, the DB CHECK) closes that gap. A conditional
  `UPDATE ... WHERE status='pending' AND attempts=0` with an EvalPlanQual re-check is an equivalent alternative. The
  lock version is preferred because it matches undo's existing read-decide-act style and handles several rows.

### D6. Checker and harness

- **Expected set.** An `undo_notice` row and effect is expected for every in-scope event that is `undone` and whose
  original row is `sent` or `dead`. Cancelled originals expect no retraction and no effect. This is derived from DB
  status, so it is circular like the notice expectation. It is labelled "weaker", and the `changelog_*` undo rules
  already check that each undone status has paired undo rows independently.
- **Reused rules:**
  - an `undo_notice` row for an event that is not undone, or that has no messageable type, is `outbox_unexpected`;
  - `outbox_bad_generation` (generation must match the apply generation);
  - `outbox_not_sent` / `outbox_dead` (they apply to retractions too);
  - `effect_missing` (expected retraction absent, or a sent retraction row's key absent);
  - `effect_duplicate`, `effect_unexpected`, `effect_key_mismatch`.
- **New kinds.** Each has its own negative control, because rules that report the same kind mask each other.
  - `outbox_bad_cancel`: a cancelled row whose event is not undone, or which has a retraction.
  - `outbox_not_compensated` (added in the UC-c review): an original row of an undone event that is still `pending`.
    Undo must cancel it (attempts 0) or refuse (attempts > 0), so the state is never valid after an undo. Without
    this rule, a run with no relay where undo skipped the cancel reported 0 violations.
  - `outbox_bad_retraction`: `retracts_id` does not point at the same event's original, or the payload's
    `retracts_key` differs from that row's key.
  - `effect_after_cancel`: the sink holds an effect under a cancelled row's key, meaning the cancel lost a race. This
    is the one claim D1 makes.
  - `effect_compensation_order`: the retraction's first effect `Seq` is lower than the original's first effect `Seq`.
    A retraction for an original the sink never saw (dead without delivery) is not a violation. It is counted as
    `retractions_unmatched`.
- **Model rule.** The model-derived welcome/receipt expectation is unchanged; a cancelled original exempts its effect
  only when the event is undone.
- **`GuardedUndo`** is narrowed, and `undo_outbox_changed` stays its kind:
  - an original row may change only `pending, attempts 0 -> cancelled`, and only for an event that is undone after
    the phase;
  - new rows must be `undo_notice`;
  - the effects before the phase must be a prefix of the effects after it, and every new effect must be an
    `undo_notice`; the same holds for sink conflicts (a new conflict must be on an `undo_notice` key).
- **Chaos.** After the undo step with `-outbox`: `WaitOutboxIdle` again, snapshot the sink, then run a new
  `CheckCompensation` that applies only the retraction and cancel rules, so forward violations are not counted twice.
  Without `-outbox`, only the DB rules run. (As built: the wait is inside the guarded step, `CheckCompensation` gets
  the guard's own after-snapshot, and the phase is skipped with `undo_skipped` when the forward outbox wait timed
  out; see the UC-c implementation note.)
- **RESULT undo suffix** gains ` compensations=N cancellations=M retractions_unmatched=K`.
- **Predictions:**
  - with `-outbox` and an idle relay, every done event has a sent or dead original, so `compensations == undone` and
    `cancellations == 0`;
  - with no relay, `cancellations == undone` and `compensations == 0`;
  - an in-flight refusal in the loop shows as `undo_error`, expected 0 because the phase starts after
    `WaitOutboxIdle`.
- **Sink:** no code change. One unit test shows an `undo_notice` body is attributed as `(event, undo_notice)`.
- **Naive:** no change (Rule 4). It has no undo, `-undo-all` refuses it, and an `undo_notice` from it would already be
  `effect_unexpected`.

### D7. Surface (CLI, HTTP, UI)

- `FormatUndo`: one line per outbox action, e.g. "receipt_email #12 was sent: retraction #40 queued
  (rg:stripe:evt_x:undo_notice)" or "welcome_email #7 was not yet sent: cancelled".
- `undoDTO`: an `outbox` array with snake_case keys. The UI's undo notice shows it.
- The in-flight refusal reuses `ErrNotUndoable`, which maps to 409 `not_undoable`, with the reason text (Q13).
- No new route, and no undo preview (none exists today; out of scope).
- Phase 7 screenshots and the FP-f GIF become dated illustrations and are not regenerated (Q12).

## Steps (one commit each)

### UC-a: schema and outbox package (implementer sonnet; reviewer Opus, light)
- `migrations/00008_undo_compensation.sql` (D4).
- `internal/outbox`:
  - `KindUndoNotice` and a `StatusCancelled` constant;
  - `ParseIdempotencyKey` accepts `undo_notice`;
  - `(*Writer).EnqueueRetraction(ctx, tx, eventID string, original Row)` builds the D2 payload and sets
    `retracts_id`;
  - update the package comment at `outbox.go:8-9`.
- `internal/dbtest/outbox.go` reads `retracts_id`.
- Tests:
  - `TestParseIdempotencyKey` gets an `undo_notice` case;
  - `TestDBOutboxCancelRequiresUnclaimed` (CHECK rejects cancelling `attempts=1`);
  - `TestDBOutboxRetractionShape` (kind and retracts_id CHECKs);
  - `TestDBRelayNeverClaimsCancelled`;
  - `TestDBRelaySendsUndoNotice` (header key, body as stored).
- Mutations, each must fail a named test:
  - drop the attempts guard from the CHECK (test copy of the SQL, or temporarily in the dev DB, then
    `reset-data`, never `reset`);
  - remove `undo_notice` from `ParseIdempotencyKey`;
  - relay claim `status IN ('pending','cancelled')`.
- Acceptance: `dev.ps1 migrate` applies 00008; vet, gofmt, test; `reset-data` then `db-test` (count reported, was
  170); `undo_db_test.go:284` still passes, because undo is unchanged in this step.
- Regression: R3-flag outbox seeds 1-3 and R1 crash 1-3, 0 violations (scratchpad).

### UC-b: undo cancels, refuses or retracts (implementer OPUS: a new lock in an admin transaction against a concurrent relay, a cancel-vs-claim race, and audit honesty)
- `internal/admin/undo.go`:
  - lock step 3 and the D1 decision table, placed after `findConflicts` and before the audit insert, so a refusal
    writes nothing;
  - actions after the reverts;
  - `outbox` added to the audit detail;
  - `UndoResult.Outbox` set after commit;
  - lock comment extended (D5).
- Replace `TestDBUndoLeavesOutboxUntouched` with these tests (`internal/admin/undo_outbox_db_test.go`):
  1. `TestDBUndoCancelsUnclaimedOutbox`: pending/0 -> cancelled; no retraction; audit detail and result list it.
  2. `TestDBUndoRetractsSent` and `TestDBUndoRetractsDead`: one `undo_notice`, pending. Exact key, payload,
     generation, and `retracts_id`. The original row is byte-identical (`to_jsonb`).
  3. `TestDBUndoRefusesInFlightOutbox`: pending/attempts 1 -> `ErrNotUndoable`, exactly one refused audit row naming
     the outbox id. App rows, outbox and inbox are unchanged.
  4. `TestDBUndoConflictWritesNoOutbox`: an `ErrConflict` refusal leaves the outbox byte-identical.
  5. `TestDBUndoOutboxRollsBackWithUndo`: a test trigger fails `UPDATE inbox SET status='undone'`. Result: no cancel,
     no retraction, `Outcome == ""`.
  6. `TestDBUndoWaitsForRelayClaim`:
     - a second transaction runs the relay's claim statement on the row and keeps it open;
     - undo starts in a goroutine;
     - assert it is waiting on a lock (`pg_stat_activity.wait_event_type = 'Lock'`);
     - commit the claim;
     - undo refuses in flight. Run with `-count=20`.
  7. `TestDBUndoTwiceNoSecondRetraction`: the second undo is `not_undoable`; still exactly one `undo_notice`.
- Mutations, each must fail a named test:
  - (a) enqueue before the conflict check -> test 4;
  - (b) cancel regardless of attempts -> test 3, failing on the CHECK error;
  - (c) no `FOR NO KEY UPDATE` on the outbox read -> test 6;
  - (d) skip the retraction for dead -> `TestDBUndoRetractsDead`;
  - (e) set `res.Outbox` before commit -> test 5.
- Also rerun:
  - `internal/admin/undo_lockorder_db_test.go`;
  - `cmd/worker/undo_db_test.go`;
  - `TestDBApplyWritesExistingRowLast`;
  - the sim undo-all DB tests. These may need expectation updates: the outbox rows they never inspected now change.
    List every changed assertion in the commit.
- Known red window: after UC-b, `-undo-all` reports `undo_outbox_changed` until UC-c lands. CI has no `-undo-all`
  step, so CI stays green. UC-b is committed but pushed together with UC-c (Q9).
- Regression: R1 crash 1-3 and R3-flag outbox 1-3 (no undo), 0 violations.
- UC-b implementation note (2026-11-30):
  - Choices beyond the plan, each accepted in the Opus review:
    - The done audit row is inserted with `outbox: []` and filled in by `jsonb_set` in the same transaction. The row
      must exist before the reverts (undo change_log rows reference it), but retraction ids exist only after the enqueue.
    - `OutboxAction.from_status` field added.
    - Retraction id read back by `retracts_id` (UNIQUE), so `EnqueueRetraction`'s signature is unchanged.
    - A `cancelled` original is a plain, non-audited error. It is unreachable: only Undo cancels, and the event is then undone.
    - The cancel UPDATE has no attempts guard in its WHERE. The `outbox_cancel_unclaimed` CHECK refuses a claimed row loudly.
    - The test copies the relay's claim SQL, with a comment to keep the two in step.
  - Tests:
    - 8 DB tests (sent and dead are separate tests), plus a `TestPlanOutbox` unit test (lead). Its mutation "cancel
      every pending" fails `undo_test.go:74`.
    - `TestDBUndoLeavesOutboxUntouched` removed.
    - Changed assertion: `TestDBOutboxSnapshotAroundUndo` expects `undo_outbox_changed` after a real undo (the red
      window above; UC-c restores clean). Its controls now take a fresh baseline before each change.
    - 181 TestDB* pass.
  - Mutations (a)-(e) fail the named tests (`undo_outbox_db_test.go` :227, :190, :360/:364, :157, :265). The
    reviewer re-ran (c).

### UC-c: checker and harness (implementer OPUS: changes the independent judge's expected set and the undo-phase snapshot semantics, the same kind of work 9c was)
- `internal/sim/outbox_check.go`:
  - D6 rules and the 4 new kinds;
  - `CheckCompensation`;
  - narrowed `GuardedUndo` / `CompareOutboxSnapshots`;
  - `readOutboxFacts` reads `attempts`, `retracts_id` and the payload's `retracts_key`.
- `cmd/chaos`: the post-undo wait and check, the RESULT suffix fields, and `-v` per-kind lines.
- Unit tests on synthetic facts, each an exact violation list:
  - retraction expected for sent and for dead, missing -> `outbox_missing` / `effect_missing`;
  - none expected for cancelled;
  - retraction for a non-undone event -> `outbox_unexpected`;
  - each `outbox_bad_cancel` sub-case;
  - wrong `retracts_id`/key -> `outbox_bad_retraction`;
  - effect under a cancelled key -> `effect_after_cancel`;
  - retraction `Seq` before original -> `effect_compensation_order`;
  - retraction for an original the sink never saw -> clean, `retractions_unmatched=1`;
  - duplicate retraction effect -> `effect_duplicate`;
  - a fully compensated undone event -> clean.
- DB tests:
  - `TestDBGuardedUndo` updated: an allowed cancel is clean; any other change to an original is
    `undo_outbox_changed outbox`; a new non-retraction effect is `undo_outbox_changed sink`;
  - `TestDBCheckCompensationRealUndo` uses real `admin.Undo` on one sent row, one dead row and one pending/0 row ->
    clean, counts 2/1/0.
- Mutations, each must fail a named test:
  - expected set ignores `undo_notice`;
  - `GuardedUndo` allows any status change;
  - order rule always passes;
  - drop `effect_after_cancel`.
- Smokes (scratchpad, not evidence):
  - O3 flags (`results/phase9-outbox-undo.md:5`) with seeds 1-3. Expect 0 violations, `compensations == undone`,
    `cancellations=0`.
  - the same flags without `-outbox` / `-supervise-relay`, seeds 1-2. Expect 0 violations,
    `cancellations == undone`, `compensations=0`.
  - `-undo-all random -outbox`, seeds 1-2. Expect 0 violations, `undo_refusals > 0`, and compensations equal to the
    number of events actually undone.
  - local proof: with UC-b mutation "no retraction enqueued", the O3-flag seeds 1-2 must report retraction
    `outbox_missing` > 0. Restore, then `cmp`.
- Regression: R1 1-3, R3 1-3, N1 naive 1-3 (still violations, unchanged rules). `reset-data` before `db-test`.
  `db-test` is mandatory because DB tests call the changed checker (lesson from the FP-b CI failure).
- UC-c implementation note (2026-11-30):
  - Choices beyond the plan:
    - The second `WaitOutboxIdle` runs inside the `GuardedUndo` step, so the guard's after-snapshot is taken when the
      relay is idle again. `GuardedUndo` returns that sink snapshot, and `cmd/chaos` passes it to `CheckCompensation`,
      so both judge the same sink state (review r1 S2).
    - The phase is skipped with `undo_skipped` (subject `outbox`) when the forward `WaitOutboxIdle` timed out, like
      the existing inbox skip. A moving relay would otherwise show as `undo_outbox_changed`, and since that kind
      reports only the first difference, it could hide a real undo fault (review r1 S3). Pinned by
      `TestUndoAllSkipOutboxPending` (no DB needed).
    - New kind `outbox_not_compensated` (review r1 B1): an original of an undone event still `pending`. It is a
      separate kind, not an `outbox_bad_cancel` sub-case: bad_cancel judges a cancel that happened, while this judges
      a cancel or refusal that did not happen, on a different row state. Keeping them apart gives each its own
      control. The rule ignores `delivery`.
    - An `effect_unexpected` with the reason "no sent or dead original of this event to retract" covers a retraction
      effect for an undone event whose original was cancelled; `unexpectedReason` alone allows it.
    - `retractions_unmatched` counts only retractions whose original is `sent` or `dead` (review r1 N4).
    - The guard also compares sink conflicts. Before must be a prefix of after, and a new conflict must be on an
      `undo_notice` key. Without this, a forward key that first conflicted during the phase would be judged by
      nobody (review r1 N2).
    - `-out` tables of `-undo-all` runs get per-seed Retractions / Cancellations / Unmatched columns (review r1 Q1).
      The `-undo-all` header line names the compensation rules. The console prints a per-seed `compensation:` line.
  - Proof for B1 (scratchpad, not evidence): `undo.go` was mutated to skip the cancel (`WHERE id = $1 AND false`)
    and chaos ran with the no-outbox flags, seed 1, `-undo-all newest`. Before the rule: `failing_seeds=0
    violations=0 ... undone=80 ... cancellations=0`. With the rule: `failing_seeds=1 violations=81 ... undone=81`,
    all of kind `outbox_not_compensated`. `undo.go` was restored (`git diff --quiet`).
  - Mutations, each failing a named test: drop not_compensated (`outbox_check_test.go:570`, 2 subtests); drop the
    no-original branch (:570); drop the no-message reason (:593); unmatched for any original (:572); conflicts not
    compared (:380); guard returns the before sink snapshot (`outbox_check_db_test.go:368`); outbox pending ignored in
    `undoAllSkip` (`cmd/chaos/main_test.go:142`); re-run of the four plan mutations: want never filled (:570 and
    `outbox_check_db_test.go:462`), allowedCancel only Rest (:380 and db :387), order rule off (:570), no
    effect_after_cancel (:570).

### UC-d: CLI, HTTP and UI surface (implementer sonnet; reviewer Opus, light)
- `FormatUndo`, `undoDTO.outbox`, the UI notice text in `internal/adminhttp/static/app.js`.
- Tests:
  - `TestFormatUndo` cases for cancelled, retracted, and in-flight refusal;
  - `TestDBWireKeysOnRealResponses` extended with the `outbox` keys;
  - `TestDBUndoInFlight409` (code `not_undoable`, reason text present, no raw pg text).
- Mutation: DTO drops `outbox` -> the wire-keys test fails.
- No click-through (Q12).
- Implementation note (UC-d, 2026-11-30). Beyond the plan:
  - Refusal wording is now "outbox message #N (kind) has a delivery attempt in progress or scheduled (attempt k); undo
    after it is sent or dead", from the exported constant `admin.OutboxInFlightPhrase` (UC-b r1 nit: the old "is being
    delivered" was false during retry backoff). The two DB tests that matched the old text use the constant.
  - `FormatUndo` prints the outbox lines through a new unexported `outboxActionLine` (exported at first; made unexported after the light review); the in-flight refusal needed no
    new code (it already prints `Reason`). No `mapError`/`fail` change: ErrNotUndoable was already 409 `not_undoable`
    with the wrapped reason text, which holds only ids, kind and attempts.
  - `undoDTO.outbox` reuses `admin.OutboxAction` (it already has snake_case tags, like `Conflict`); `undo_notice_id` is
    omitted for a cancelled message (omitempty), the UI/CLI only read it for `compensated`.
  - `TestDBWireKeysOnRealResponses` now does a second (refused, audited) undo to get a real `outbox: []`, so its
    action-count assertion went from 1 to 2. `TestDTOWireShape` gained the `outbox` key (unit-level nil -> `[]`).
  - Mutations (restored, cmp ok): DTO drops `outbox` -> errors_test.go:164 and handlers_db_test.go:589; `outboxActions`
    returns nil -> errors_test.go:164 and handlers_db_test.go:608.

### UC-e: CI step R5 and red proof (lead or implementer sonnet; push and branch delete need the user's OK at the time)
- `ci.yml` R5 runs after R3 and before the receiver stop: the R3 command plus `-undo-all newest`, seeds 1-2. Gate
  call: `clean 2 "$code" log undone compensations cancellations=0`. Upload its `.md`.
- Gate self-test: one SYNTHETIC canned log with the undo fields (PASS), and one missing `compensations` (BAD).
- Acceptance: main CI green, R5 `GATE PASS`.
- Red proof: branch `ci-red/uc-nocomp` with UC-b mutation "no retraction enqueued". Expected:
  - test job red (`TestDBUndoRetractsSent`/`Dead`);
  - R5 red with retraction `outbox_missing`/`effect_missing`;
  - R1-R4 green; N1 not run, because the job stops at R5.
  Record every attempt ("caught in X of Y"), then delete the branch locally and on origin.

### UC-f: evidence, decision, docs (experiment-runner sonnet from a clean tree; reviewer Opus; interview-coach sonnet)
- Build from a clean tree (`vcs.modified=false` for chaos/worker/relay). Runs:
  - **U1:** O3 command, seeds 1-20 (Q11). Expect 0 violations, `compensations == undone`, `cancellations=0`.
  - **U2:** `-undo-all random` with the same flags, seeds 1-5. Expect 0 violations, refusals > 0.
  - **U3:** no relay or `-outbox`, `-undo-all newest`, seeds 1-5. Expect 0 violations, `cancellations == undone`.
  - **Regression:** R1 crash 1-3 and R3 outbox 1-3.
  - No naive run, because naive has no undo. The "before" is O3 plus the UC-e red proof, labelled as such.
- Files:
  - `results/undo-comp-{u1,u2,u3}.md` (verbatim);
  - `docs/undo-compensation-results.md` (command, date, commit, RESULT lines, caveats: synthetic sink; a retraction
    is a follow-up message, not an unsend, and a real customer may already have read the email; expected
    retractions are derived from DB status (weaker); `effect_compensation_order` only checks sink arrival order; one
    sample of a timed fault schedule; Phase 6/9 numbers predate this phase);
  - `docs/decisions/0011-undo-compensation.md`;
  - dated pointer lines appended to `0008` Consequences, `docs/phase9-results.md` (O3 section) and
    `docs/interview-notes.md:843,:1296-1301` (existing text unchanged);
  - README limitations `:211`, `:256` rewritten;
  - a new interview-notes section;
  - ROADMAP ticks.

## Tests and regression summary
- UC-a: 5 tests, 3 mutations.
- UC-b: 8 DB tests (one at `-count=20`), 5 mutations, existing undo and lock-order suites rerun.
- UC-c: about 12 unit cases plus 2 DB tests, 4 mutations, 3 smokes plus the local proof.
- UC-d: 3 tests, 1 mutation.
- UC-e: CI green plus a red proof.
- UC-f: clean-tree evidence.
- `/verify` before every commit. Chaos smoke for UC-a/b/c (Go changes). `db-test` after `reset-data` for UC-a to UC-d.

## Risks
- The UC-b to UC-c red window for `-undo-all` (handled by Q9).
- With relay faults left on during the undo phase, a retraction can go dead (`outbox_dead`). O1 showed this is rare;
  if it happens, report it and do not retune.
- `TestDBUndoWaitsForRelayClaim` is timing-sensitive. Assert the lock wait through `pg_stat_activity`, not sleeps.
- Existing sim undo-all DB tests may assert outbox snapshots. Expectation edits must be listed, not hidden.
- A relay `UPDATE` can wait behind an undo transaction (bounded by undo's timeouts). Not measured.
- The retraction checks are only as strong as the synthetic sink's ordering (`Seq`). A real provider's ordering is
  not tested.

## Questions for the user (defaults in brackets)
- Q1 Undo behaviour per original state: D1 cancel-unclaimed / refuse-in-flight / retract-sent-or-dead, vs D2 always
  retract with relay ordering, vs D4 refuse any pending. [D1]
- Q2 One `undo_notice` kind for all three kinds, vs per-kind kinds, vs receipts only. [one kind, all three]
- Q3 Key `rg:stripe:<event_id>:undo_notice` with no generation (collisions are impossible today, and would fail
  loudly via the unique constraints) vs generation in both key formats. [no generation]
- Q4 Retract dead originals too. [yes]
- Q5 Payload is a retraction only (`to`, `retracts_key`, `retracts_kind`); no operator reason, no restored state.
  [yes]
- Q6 Migration 00008 with `retracts_id` and the cancel CHECK. [yes]
- Q7 CI: new step R5 (seeds 1-2) vs adding `-undo-all newest` to R3. [new R5]
- Q8 Red proof `ci-red/uc-nocomp` (push and delete still need OK at the time). [yes]
- Q9 Commit UC-b, push only together with UC-c. [yes]
- Q10 Opus implementers for UC-b and UC-c, sonnet elsewhere. [yes]
- Q11 Evidence: U1 seeds 1-20, U2 1-5, U3 1-5, regression R1/R3 1-3, no naive run. [yes]
- Q12 No new screenshots/GIF; the existing ones stay as dated illustrations. [yes]
- Q13 In-flight refusal reuses `ErrNotUndoable` / 409 `not_undoable` (audited), vs a new retry-later error code.
  [reuse]

## Likely interview questions
- "You can't unsend an email. What does undo actually do now?"
- Why cancel only at `attempts = 0`? Walk through the race with a relay claim.
- Why refuse instead of retracting while a message is in flight?
- Why no generation in the key? What would make you add one?
- Why is the retraction in the same transaction as the undo? What if the commit fails?
- Why does undo lock the outbox row last? Show that there is no deadlock with the relay and the workers.
- Why retract dead messages?
- How does the checker know a retraction is expected? Isn't that circular?
- What would a real consumer do with a retraction for a key it never saw, or a retraction that arrives first?
- Why not compensate the ledger too (0003)?
- How do you know the checker catches a missing retraction? (red proof, mutations)
