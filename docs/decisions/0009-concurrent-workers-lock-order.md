# 0009: Several workers rely on row locks in a fixed order, not on per-customer serialization

Status: Accepted (Phase 10, step 10b; tests in cmd/worker/concurrency_db_test.go)
Date: 2026-11-27 (plan approved by the user 2026-11-27, all defaults Q1-Q9, docs/phase10-plan.md)

## Context
Phase 10 runs several workers at once (docs/phase10-plan.md, "Goal"). Two workers can then apply events for the
same customer or the same subscription at the same moment. The questions are whether every effect is still applied
exactly once (no lost balance update, the newest subscription event wins, one outbox row per event and kind, an
unbroken change_log chain) and whether the workers can deadlock each other. Until step 10b only sequential DB tests
and single-worker chaos runs covered this (docs/phase10-plan.md, "Roadmap corrections" 2 and 3).

## Options considered
Options 1, 2 and 4 come from the plan ("Design", "Rejected for ordering"); option 3 and the notes marked "Author's
reasoning" are the author's, not tested.
1. **Per-entity partitioned queues** (all events of one customer go to one worker). Rejected in the plan: slower,
   and the row locks already give the guarantee. Author's reasoning: it also needs a partition assignment that
   survives worker crashes, which the lease-based claim does not have today.
2. **An advisory lock per customer** around each apply. Rejected in the plan for the same reason. Author's
   reasoning: it would add a second lock namespace whose order relative to the row locks would itself need an
   argument like the one below.
3. **SERIALIZABLE isolation with retry on 40001.** Author's reasoning only: it would detect the lost update, but by
   aborting, so hot customers would turn into retry storms; the current READ COMMITTED plus explicit row locks
   makes the second writer wait instead.
4. **Keep READ COMMITTED, row locks taken in a fixed order (chosen).** No code change; this step adds the proof
   tests and writes the argument down.

## Decision
No production behaviour changes. The worker keeps applying any event for any customer; correctness comes from
three existing mechanisms (docs/phase10-plan.md "Roadmap corrections" 2):
- credits commute, and the balance update is serialized by `addCredits`'s `FOR NO KEY UPDATE` row lock
  (internal/app/apply.go:180-196, the lock at :183);
- subscriptions keep only the newest event via `WHERE subscriptions.last_event_created <= EXCLUDED.last_event_created`
  (internal/app/apply.go:242), behind the pre-read lock (:213);
- a subscription inserted by another worker between the pre-read and the upsert fails the apply with
  `ErrConcurrentInsert` (internal/app/apply.go:298) and is retried.

### Lock-order argument (reasoning; the tests below support it, they do not prove it)
The comment at `app.Apply` (internal/app/apply.go:59-79) is the short form. A worker's processing transaction
(cmd/worker/main.go `process`) can wait at only two points:
1. **The fence** on its own inbox row, `FOR NO KEY UPDATE` (cmd/worker/main.go:237), taken before any app row
   (comment at :230). At that point it holds nothing. The claim never waits: `FOR NO KEY UPDATE SKIP LOCKED`
   (cmd/worker/main.go:200).
2. **One entity row**, depending on the event type:
   - invoice.paid: the grant insert (internal/app/apply.go:124) takes `FOR KEY SHARE` on the customer through the
     foreign key (migrations/00001_create_app_tables.sql:18); then `addCredits` waits for `FOR NO KEY UPDATE` on
     that customer (internal/app/apply.go:183). `stripe_invoice_id` is not unique (00001:13), so the grant insert
     itself never waits on another insert;
   - subscription events: the pre-read waits for `FOR NO KEY UPDATE` on the subscription
     (internal/app/apply.go:213), or, if the row does not exist yet, the upsert (:234) waits on a concurrent
     inserter of the same `stripe_subscription_id` (unique, 00001:26). The upsert's foreign key takes `FOR KEY SHARE`
     on the customer (00001:27);
   - customer.created: the insert (internal/app/apply.go:99) waits only if another transaction is inserting the
     same `stripe_customer_id` (unique, 00001:7), i.e. two different events creating one customer.

While a transaction waits at point 2 it holds (a) its own inbox row, which only a fence for the same row can wait
on, and such a fence holds nothing; and (b) `FOR KEY SHARE` locks from foreign keys, which conflict only with
`FOR UPDATE` and key-changing updates or deletes. No worker statement takes those on customers: the balance
`UPDATE` changes no key column, so it takes `FOR NO KEY UPDATE`. After it holds the entity row, a transaction only
records change_log rows (internal/app/apply.go:194, :259) and outbox rows (:146, :262), whose unique keys
(migrations/00004_change_log.sql:55, migrations/00007_outbox.sql:21 and :30) are per event, so no other worker
inserts the same key while the fence is held; then `finish` updates its own inbox row (cmd/worker/main.go:319).
It never waits again. So every chain of waits ends at a worker that is running: a worker waiting at point 1 holds
nothing, so no one waits on it; a worker waiting at point 2 waits for the holder of the entity row, which is past its
last wait. There is no wait-for cycle among workers.

What breaks it: `FOR UPDATE` in `addCredits` conflicts with the other worker's `FOR KEY SHARE` from its grant insert.
Two workers paying invoices for the same customer then each hold `KEY SHARE` and wait for the other's: a deadlock
(this was the reason for `FOR NO KEY UPDATE` in the first place, internal/app/apply.go:172-179).

Scope of the argument: worker transactions among themselves, for the four handled event types, as the code stands.
Admin transactions (undo, replay, preview) take other locks (for example undo's `FOR UPDATE` on a customer) and are
covered by their own tests (cmd/worker/undo_db_test.go:35, internal/admin/undo_lockorder_db_test.go and
internal/admin/preview_db_test.go), not by this argument.
A future statement that waits after the entity lock, or a second entity lock in one apply, would invalidate it.

### Tests (cmd/worker/concurrency_db_test.go)
- `TestDBConcurrentWorkersHotCustomer` (:358): 8 real workers (`processOne`, the worker's claim and process) start
  together on 2 customers, 40 invoices, and 5 out-of-order subscription events per customer. An `AfterGrant` hook
  pairs two applies of the same customer after their grant inserts, so both hold `KEY SHARE` and neither holds the
  row lock when they go on (the precondition of both the deadlock and the lost update). Contention is checked, not
  assumed: at least 10 rendezvous (:488) and at least one worker seen in a `Lock` wait on a customers statement in
  `pg_stat_activity` (:501). Asserts: every event done or stale, balance = sum of grants = expected (:515), the newest
  subscription event wins (:526), one outbox row per (event, kind) for done events and none otherwise (:559), the
  chaos checker's change_log checks clean (chains via `checkChain`, final state, counts, attribution; :574), and the
  `pg_stat_database.deadlocks` delta is 0 (:481), read after the worker backends have exited so their stats are
  flushed. The subscription events are claimed far apart, so they mostly apply one at a time: this checks the
  `last_event_created` guard inside a concurrent run, not subscription lock contention (the insert race has its own
  test below).
- `TestDBConcurrentSubscriptionInsertRace` (:590): stages the insert race with an open transaction and a wait seen
  in `pg_stat_activity`; the real worker's apply fails with `ErrConcurrentInsert` and leaves no change_log or outbox
  rows; the retry logs insert then update, and the chain is clean.
- `TestDBChainIdOrderMatchesCommitOrder` (:675): the transaction that started first (its grant has the lowest
  change_log id) waits for the other's customer lock and ends up with the higher customer change_log id; its before
  image is the other's after image.

This document records no measurements; the step-10b mutation runs belong with the step's implementation note.

## Consequences
- Throughput scales with workers only until hot rows serialize: two invoices for one customer still commit one
  after the other. Author's reasoning, not measured yet: that is the price of correctness without partitioning,
  and Phase 10's load runs (10c, 10e) are where it gets measured.
- "No deadlocks" rests on the argument above plus 0 deadlocks in the hot-customer test; neither is a proof for
  every interleaving or for future code. The test only sees deadlocks that its workload actually produces; the
  pairing hook makes the known breaking shape (`FOR UPDATE` in `addCredits` against another worker's `KEY SHARE`)
  part of that workload on purpose.
- Any new lock in the apply path must be checked against this order. The comment at `app.Apply` is where a change
  would be noticed first.
