# 0011: Undo compensates the outbox: cancel what was never claimed, refuse what is in flight, retract what was sent or dead

Status: Accepted (undo compensation, steps UC-a to UC-f; results in docs/undo-compensation-results.md)
Date: 2026-11-30 (plan approved by the user 2026-11-29, all defaults Q1-Q13, docs/undo-compensation-plan.md)

## Context
Phase 6 undo reverts database state from `change_log` before-images. Phase 9 added side effects (welcome, receipt and
subscription-notice messages) through the outbox, and left undo alone: an undone event could have a message already
sent, and nothing told the receiver it was reversed. That limitation was written down in
docs/decisions/0008-transactional-outbox.md (Consequences, "Undo cannot unsend"), and Phase 9 run O3 checked the
opposite rule, that undo never touches the outbox or the sink (docs/phase9-results.md, "O3"; kind
`undo_outbox_changed`). This decision narrows that rule (docs/undo-compensation-plan.md, "Roadmap corrections" 3).

What cannot be done: a delivered email cannot be unsent. The honest goal is smaller: do not leave an unsent message
to go out for an event that was reversed, and tell the consumer when a message already went out (plan, "Goal").

## Options considered
The reasons below come from docs/undo-compensation-plan.md (D1-D3 and its "Alternatives rejected" lists). Anything
marked "author's reasoning" is not in the plan and was not tested.
1. **D1: act per original message state (chosen).** Under a row lock, decide per original row:
   - pending with `attempts = 0` (never claimed): set `cancelled`, no retraction;
   - pending with `attempts > 0`: refuse the undo;
   - `sent`: enqueue one `undo_notice`;
   - `dead`: enqueue one `undo_notice` (a dead row may still have been delivered, `TestDBRelayDeadButDelivered`).
   (plan D1 table)
2. **D2: always retract, and let the relay order it** (claim an `undo_notice` only when its original is not pending).
   Rejected in the plan: it changes the relay's hot claim query, sends a "retraction" for mail never sent, and with no
   relay both rows stay pending.
3. **D3: always retract, no ordering.** Rejected in the plan: the retraction could reach the consumer before the
   original.
4. **D4: refuse while any original is pending.** Rejected in the plan: with no relay every original stays pending, so
   `-undo-all` runs without `-outbox` and the existing undo DB tests (rows pending at `attempts=0`) would refuse
   everything.
5. **Delete the pending row.** Rejected in the plan: outbox rows are append-only facts.
6. **One `undo_notice` kind for all three original kinds (chosen, Q2)** versus per-kind retraction kinds (3 more CHECK
   values and mappings for the same information), receipt-only retraction (an inconsistent rule, per-kind checker
   exceptions), or a `purpose` column with a changed unique constraint (more schema churn). (plan D2)
7. **Key `rg:stripe:<event_id>:undo_notice`, no generation (chosen, Q3)** versus a generation in both key formats, or a
   key from `admin_actions.id`. Plan reasons: replay accepts only dead or stale events and refuses undone ones, undone
   is terminal, and `admin_actions_undo_once` allows one done undo per inbox row, so an event has at most one apply
   and one undo. If that reasoning were wrong, the unique constraints (`outbox_once`, `idempotency_key UNIQUE`) make
   the second enqueue fail with 23505 instead of colliding silently. `admin_actions.id` was rejected because ids
   restart after `reset-data` (plan D3). Revisit trigger: if undone events ever become replayable, both key formats
   need a generation (the same trigger 0008 states).
8. **Refusal reuses `ErrNotUndoable` / HTTP 409 `not_undoable`, audited (Q13)** versus a new retry-later error code.
   Author's reasoning: the operator-facing meaning is "not now, try after it is sent or dead", which the reason text
   carries, and no new route or code was needed.

## Decision
- Undo takes a new lock last: it selects the event's original outbox rows (kind other than `undo_notice`) `FOR NO KEY
  UPDATE`, after the inbox row and the app rows, then decides per row with `planOutbox`
  (internal/admin/undo.go:381, :422-433). The decision table is the one in option 1.
- A refusal for an in-flight message uses the wording "has a delivery attempt in progress or scheduled"
  (`OutboxInFlightPhrase`, internal/admin/undo.go:101), written as an audited refusal that writes nothing to the
  outbox (plan D1, UC-b and UC-d notes; internal/admin/undo.go:315-328; asserted by TestDBUndoRefusesInFlightOutbox, internal/admin/undo_outbox_db_test.go:192-207). The wording covers retry backoff as well as a send in progress.
- Cancel and retraction commit in the same transaction as the undo and its audit row. The result lists them
  (`UndoResult.Outbox`) only after commit (plan D1; internal/admin/undo.go:85, :91-92, :110, :362-366).
- The retraction is one new outbox row of kind `undo_notice`, payload `{to, retracts_key, retracts_kind}` plus the
  `event_id` and `kind` stamped by the writer (internal/outbox/outbox.go:127-160). The operator's free-text reason and
  the restored state are not included, because a retraction is not a correction and the reason would reach the
  customer (plan D2, Q5).
- Migration 00008 (a new file; 00007 is untouched): kind CHECK gains `undo_notice`, status CHECK gains `cancelled`, a
  column `retracts_id BIGINT UNIQUE REFERENCES outbox(id)` with a CHECK that it is set exactly when the kind is
  `undo_notice` (`outbox_retraction_shape`), and a CHECK that a cancelled row has `attempts = 0` and is not an
  `undo_notice` (`outbox_cancel_unclaimed`) (migrations/00008_undo_compensation.sql:19-34). So the database itself
  refuses to cancel a claimed row.
- Lock order: the original outbox row is locked last. Plan D5 argues no wait cycle: the relay holds outbox row locks
  only inside single autocommit statements and its claim never waits (`SKIP LOCKED`); workers only insert new rows.
  The cost is that a relay update on a pending row can wait for the rest of an undo transaction, bounded by undo's
  timeouts; this wait was not measured (plan "Risks"). Why a lock and not a read-then-update: a plain read could see
  `attempts = 0` while a relay's claim is uncommitted (plan D5).
- The checker was extended in step UC-c: an expected `undo_notice` for every undone event whose original is `sent` or
  `dead`, and new violation kinds `outbox_bad_cancel`, `outbox_not_compensated`, `outbox_bad_retraction`,
  `effect_after_cancel`, `effect_compensation_order`; `GuardedUndo` now allows only a cancel of an unclaimed original
  and new `undo_notice` rows and effects (plan D6 and the UC-c implementation note; kinds at internal/sim/outbox_check.go:75-94, GuardedUndo at :964, CheckCompensation at :720). CI step R5 runs seeds 1-2 with
  `-undo-all newest` and gates on `compensations`, with a red proof (docs/undo-compensation-results.md, "Before").
- Evidence: docs/undo-compensation-results.md. U1 (outbox, undo-all newest, seeds 1-20): `undone=1521`,
  `compensations=1521`, `cancellations=0`, `violations=0`. U2 (random order, seeds 1-5): `undone=385`,
  `undo_refusals=202`, `compensations=385`, `violations=0`. U3 (no outbox, no relay, seeds 1-5): `undone=387`,
  `cancellations=387`, `compensations=0`, `violations=0`. Result files: results/undo-comp-u1.md, undo-comp-u2.md,
  undo-comp-u3.md.

## Consequences
- A retraction is a follow-up message, not an unsend: a real customer may already have read the original email
  (docs/undo-compensation-results.md, "What these runs are, and are not").
- The ledger is still not compensated. Undo deletes the `credit_grants` row from before-images
  (docs/decisions/0003-undo-rule-b-chain-check.md); this decision covers only the outbox. The reasons differ
  (an external effect cannot be restored from an image), so 0003 is not reopened (plan, "Roadmap corrections" 4).
- The sink is SYNTHETIC. "0 violations" means the checker found nothing under its own rules, not that a real provider
  would treat a retraction as intended. A real consumer's handling of a retraction for a key it never saw, or one that
  arrives first, is not tested (plan "Likely interview questions"; author's reasoning that this is a consumer
  contract, not a RelayGuard property).
- The checker's expectation that a retraction is owed is derived from the DB status of the original, so it is partly
  circular and weaker than an independent model (results, "What these runs are"; plan D6). The `changelog_*` undo
  rules independently check that each undone status has paired undo rows (internal/sim/changelog_undo_check.go:153;
  plan D6); they do not check the outbox.
- `effect_compensation_order` compares the order in which the SYNTHETIC sink saw the effects (its `Seq`). It says
  nothing about the order a real provider would deliver or display (results, same section; plan "Risks").
- `retractions_unmatched` (a retraction whose sent or dead original has no effect at the sink) is covered only by unit
  and DB tests: no run had an `outbox_dead` original, so 0 in U1-U3 says nothing about that path (results, same
  section).
- The undo-outcome branch of the UI (internal/adminhttp/static/app.js) is untested (plan Q12); the dashboard
  screenshots and demo GIF predate this change and are dated illustrations.
- U1 had `cancellations=0` by construction: the harness waits until no outbox row is pending before the undo phase
  (results, "Reading the result"). Cancel is measured only in U3, where no relay runs, so cancel-versus-claim races
  are covered by DB tests (`TestDBUndoWaitsForRelayClaim`, internal/admin/undo_outbox_db_test.go:301), not by the chaos runs.
- Evidence of ability to fail: the UC-e red proof (branch `ci-red/uc-nocomp`, 1 of 1 attempts) removed the retraction
  enqueue and R5 reported `violations=326` with `effect_missing` and `outbox_missing` (results, "Before"). Each
  results run is one sample of a wall-clock-timed fault schedule, not proof of absence of bugs.
- Phase 6 and Phase 9 numbers predate this change and were not re-run; they stay as they were
  (plan, "Roadmap corrections" 2-3).
