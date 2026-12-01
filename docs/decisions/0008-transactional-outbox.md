# 0008: Side effects go through a transactional outbox and a relay with a stable idempotency key

Status: Accepted (Phase 9, steps 9a-9e; results in docs/phase9-results.md)
Date: 2026-11-26 (plan approved by the user 2026-11-20, Q2-Q10 defaults and Q1 = yes, docs/phase9-plan.md)

## Context
Up to Phase 8 the worker commits each webhook's effect to Postgres exactly once, but it has no external side
effects (docs/phase9-plan.md, "Goal"). A real system also sends a welcome email, a receipt, or calls an API. That
call is not part of the database transaction: a crash between the send and the commit either loses the effect
(sent nothing, state committed) or duplicates it (sent, state not committed, event retried). The question for
Phase 9 was how to keep "applied exactly once" meaningful once a side effect exists.

The honest framing, written into every Phase 9 doc: "0 duplicates" means 0 duplicate EFFECTS at a consumer that
honours the idempotency key. Raw duplicate deliveries (crash after send, lost ack) are expected and are measured,
not judged (docs/phase9-plan.md "Roadmap corrections" 1; docs/phase9-results.md "What these runs are, and are not").

## Options considered
Only the points marked "plan" come from docs/phase9-plan.md; the rest is the author's reasoning, not tested here.
1. **Send inside the transaction (HTTP call between the writes and COMMIT).** Rejected (plan: "tx + row lock held
   across HTTP"). The connection and row lock are held during network I/O, and a crash after the send still rolls
   the transaction back, so the duplicate remains. Author's reasoning: a slow sink would also stall the worker's
   fenced transaction.
2. **Send after commit (best effort, in the worker).** Author's reasoning, not tested: a crash between COMMIT and
   the send loses the effect permanently, with nothing recorded that says it is owed. Fixing that means recording
   the intent durably, which is the outbox.
3. **Two-phase commit / XA across Postgres and the sink.** Author's reasoning, not in the plan and not tried: an
   arbitrary HTTP provider (the Stripe-style target) does not take part in a prepare/commit protocol, so it is not
   available for this kind of consumer.
4. **CDC (logical decoding, Debezium) to publish outbox rows.** Mentioned and not chosen in the plan ("more parts").
   Author's reasoning: it removes polling but adds a broker or connector to run, for a project whose point is a
   measurable, reproducible harness.
5. **LISTEN/NOTIFY to wake the relay.** Mentioned and not chosen in the plan. Author's reasoning: NOTIFY is not
   durable, so polling would still be needed as the backstop; polling alone is simpler.
6. **Outbox row in the same transaction, a separate relay (chosen).**
7. **Idempotency key from `outbox.id` or a UUID.** `outbox.id` rejected (plan, "Idempotency key"): ids restart after
   `RESTART IDENTITY`, and a real provider would then answer a new message with an old key's response. Author's
   reasoning, not tested: a UUID stored at enqueue would be stable across retries and would work; the business key
   was preferred because it is deterministic, readable in logs, and the same whenever the same (event, kind) is
   enqueued again. A key generated per attempt would defeat the point (the consumer could not recognise a resend);
   the 9e CI red proof shows this.

## Decision
- `app.Apply` writes an `outbox` row (migration 00007) inside the caller's savepoint, after the last state write of
  each branch. The row therefore shares the effect's fate: a stale, skipped, failed, or fence-lost apply leaves no
  row (docs/phase9-plan.md "Starting point", "Enqueue"). The payload is built at enqueue time, so every retry sends
  identical bytes; it carries event_id and kind, stamped once by the writer (9b note).
- Idempotency key `rg:stripe:<event_id>:<kind>`, stable across attempts and unique per row. There is no
  generation in the key because at most one apply per inbox row is ever committed (replay accepts only dead/stale
  rows; undone is terminal). If done-replay were ever allowed this must be revisited (plan, "Idempotency key").
- A separate process, `cmd/relay`, claims rows in its own committed statement (attempts+1, lease through
  `next_attempt_at`, `FOR NO KEY UPDATE SKIP LOCKED`), then sends with the `Idempotency-Key` header. Delivery is
  at least once. No transaction or row lock is open during the HTTP call (`TestDBRelayHoldsNoLockDuringSend`).
- Mark-sent on 2xx is deliberately NOT fenced by the claim token (only `status='pending'`): a confirmed delivery
  is a fact, and a second send under the same key is harmless (`TestDBRelayStaleSuccessStillMarksSent`). Failure
  updates (retry or dead) ARE fenced on `attempts=<token> AND status='pending'`, so a stale relay cannot
  reschedule or kill a row somebody else owns (`TestDBRelayStaleFailureFenced`,
  `TestDBRelayStaleFailureAfterDeadIgnored`, `TestDBRelayStaleFailureAfterSentIgnored`).
- Retry with backoff on no response, timeout, 5xx, 408, 409, 429; any other non-2xx, including 3xx (redirects are not
  followed), is permanent and goes dead (408 and 3xx are 9b implementation choices beyond Q7; 9b note); dead after 8
  attempts. The relay refuses to start unless the lease exceeds
  the send timeout (9b note, plan "Relay").
- Evidence: five chaos runs on a clean tree, in docs/phase9-results.md. O1 (relayguard, crash + outbox, seeds 1-20):
  `RESULT target=relayguard seeds=20 failing_seeds=0 violations=0 restarts=343 hard_kills=121 outbox_rows=1526
  raw_deliveries=1792 effects=1526 duplicates_absorbed=266 relay_restarts=248 relay_kills=47`. O2 (poison), O3
  (undo-all newest) and O4 (lost-ack only, no crashes) also report `violations=0`. The naive control N9, whose
  sender has no key and never retries: `RESULT target=naive seeds=20 failing_seeds=20 violations=780 restarts=276
  hard_kills=15 outbox_rows=0 raw_deliveries=1716 effects=1716 duplicates_absorbed=0 relay_restarts=0
  relay_kills=0`, with effect_duplicate summing to 255 and effect_missing to 104 over the seeds. Result files:
  results/phase9-outbox-crash.md, phase9-outbox-poison.md, phase9-outbox-undo.md, phase9-outbox-lostack.md,
  phase9-naive-outbox.md. The key mutation (a random key per attempt) is covered by DB tests:
  `TestDBRelayCrashAfterSendResendsSameKey` (it failed under that mutation in the 9e CI red proof's test job, with
  four other cmd/relay DB tests) and `TestDBCheckOutboxSinkSide` (the checker reports a fresh-key resend as
  `effect_duplicate`), and by the red proof's R3 run, recorded in docs/phase9-results.md, section "CI regression
  signal for 9e" (a regression signal, not evidence).

## Consequences
- "Exactly once" holds for EFFECTS at a consumer that honours the key, never for raw deliveries. O1 made 1792 raw
  deliveries for 1526 effects; the 266 extra were absorbed by the sink, which is SYNTHETIC and always honours the
  key (docs/phase9-results.md caveats). A provider that ignores keys would show duplicates; this was not measured.
- The N9 vs O1 gap does not isolate the key. The naive sender has no key and never retries, and it carries no
  `changelog_*`/`outbox_*` checks and stricter `effect_*` rules, so the gap combines inbox dedupe, the outbox with retries, and the key; violation
  totals are not like-for-like (docs/phase9-results.md, "Comparison O1 vs N9, with caveats").
- Undo cannot unsend. Undo reverts `change_log` images only and leaves the outbox and the consumer alone;
  compensation (a "sorry, ignore that email" message) is out of scope (plan Q3). `TestDBUndoLeavesOutboxUntouched`
  pins this for the DB, and O3 ran with `undone=382` and 0 violations. After an undo, the customer may hold an email
  about a state that no longer exists.
- Key TTL: real providers expire idempotency keys. The synthetic sink never does, so a resend after a retry window
  longer than the provider's TTL is not tested. Author's reasoning: while the relay runs, eight attempts with 1s-60s
  backoff (cmd/relay/main.go:441-452) keep the retry window to minutes, but a relay outage stretches it without limit,
  and no bound was compared to any real provider's TTL.
- A row can be dead although the sink holds the effect (a lost ack on the final attempt). The checker reports
  `outbox_dead`, never "not delivered" (plan "Relay"; `TestDBRelayDeadButDelivered`). None occurred in the runs
  above, with lighter relay faults than the worker (0.05 / 5s vs 0.1 / 2s) after a smoke with equal rates produced
  one (docs/phase9-results.md "Limitations"). A violation-free run is consistent with dead being rare under this load, not proof that it cannot happen.
- Key/body mismatch at the sink is attributed by the body's event_id/kind and not flagged separately; a flag under
  `effect_conflict` is a candidate for later (user decision, plan 9c note; docs/phase9-results.md "Limitations").
- Sent rows are kept; there is no retention (plan Q10). The table grows with processed events.
- Operational cost: one more process to run and supervise, and a second lease (`RELAY_LEASE`) to tune against
  `RELAY_SEND_TIMEOUT`. The outbox is in the same Postgres as the state, so polling load lands there too (author's
  reasoning, not measured).
- Not every layer is tested end to end: the checker's subscription-notice expectation comes from the system's own
  inbox status (circular) and is cross-checked against the model only for each subscription's last event
  (docs/phase9-results.md caveats). The poison "no effects" expectation in O2 rests on the checker, not on a separate
  sink query.
- Each results run is one sample of a wall-clock-timed fault schedule, not proof of absence of bugs.
- 2026-11-30: undo no longer leaves the outbox alone (the "Undo cannot unsend" item above): it cancels unclaimed messages, refuses while one is in flight and enqueues a retraction for sent or dead ones; it still cannot unsend a delivered message. See docs/undo-compensation-results.md and docs/decisions/0011-undo-compensation.md.
