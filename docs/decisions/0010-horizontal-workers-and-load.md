# 0010: Scale by several worker and relay processes on one database, and measure load open-loop

Status: Accepted (Phase 10, steps 10a, 10c-10e; results in docs/phase10-results.md)
Date: 2026-11-28 (plan approved by the user 2026-11-27, all defaults Q1-Q9, docs/phase10-plan.md)
Numbering: docs/phase10-plan.md calls this record `0009-horizontal-workers`; 0009 is already the lock-order decision
(docs/decisions/0009-concurrent-workers-lock-order.md), so this is 0010.

## Context
Through Phase 9 every proof ran with one worker and one relay. One worker is a throughput ceiling and a single point of
delay, and the correctness argument for several of them was untested (docs/phase10-plan.md, "Goal"). Two questions: is
every effect still applied exactly once with several workers under crashes, and how many events per second does the
system handle at what latency? The second needs a method that does not flatter the system.

## Options considered
Points marked "plan" come from docs/phase10-plan.md; the rest is the author's reasoning, not tested here.
1. **Goroutines in one worker process (`WORKER_CONCURRENCY`).** Rejected in the plan: one crash takes down every
   goroutine, which hides the per-process fencing the harness wants to test, and processes are what a real deployment
   scales.
2. **Per-customer partitioned queues or a serial queue per customer; advisory locks per customer.** Rejected in the
   plan (slower, and row locks already give the guarantee). The lock-order argument and the alternatives are in
   docs/decisions/0009-concurrent-workers-lock-order.md.
3. **LISTEN/NOTIFY, or a shorter idle poll, to cut pickup latency.** Not done (plan Q2): the 500 ms idle sleep stays
   and is documented as a latency floor. Author's reasoning: NOTIFY is not durable (the same point as in 0008), so
   polling would remain as the backstop, and changing the poll would change what the load numbers describe.
4. **k6 as the load generator.** Rejected in the plan: its constant-arrival-rate executor is a real advantage, but an
   open-loop Go scheduler is small and reuses `internal/sim` histories and `internal/stripesig` signing instead of a JS
   copy of the signing code.
5. **N supervised worker processes and M relays that share the database, no code change to either (chosen).** Both
   already claim with `FOR NO KEY UPDATE SKIP LOCKED` and fence their writes, so the new work is the harness and the
   measurements.

## Decision
- **Scale = processes.** `cmd/chaos -workers N -relays M` (default 1, at most 8 each; `cmd/chaos/main.go`) supervises N
  copies of the worker and M of the relay. The RESULT line gains `workers=`/`relays=` only above 1, so single-process
  gates and docs stay valid (plan 10a). No per-customer serialization: correctness rests on commuting credits, the
  newest-subscription guard and row locks taken in a fixed order (0009).
- **Fault seeds are disjoint per process.** Worker i uses offset i x 5000 and relay j uses 50000 + j x 5000; index 0 keeps
  the old offsets. The plan said 1000; the lead changed it to 5000 before implementation because one supervisor lives for
  the whole run and Phase 9 O1 already had 343 worker restarts in 20 seeds (plan 10a note). A supervisor stops at 4999
  starts and chaos then fails the run (exit 2), so no fault-seed stream reaches the next offset.
- **Kill and crash rates apply per process (plan Q3).** With `-workers 4` the total fault rate is about four times a
  single worker's. Results rows must be compared with that in mind, and the results doc states it.
- **CI step R4** runs three workers on a hot-customer history (2 customers, up to 20 invoices) over seeds 1-8
  (`.github/workflows/ci.yml`; plan 10d note: the plan said seeds 1-2, changed after review because the race was caught
  in only some local smoke runs). A red proof on branch `ci-red/10d-lostupdate` applies the 10b mutation (a) (addCredits
  reads the balance unlocked and writes before+credits). In CI run 46205004870, R4 failed (`failing_seeds=4
  violations=15`) while R1-R3 passed, and the test job failed `TestDBConcurrentWorkersHotCustomer` and
  `TestDBChainIdOrderMatchesCommitOrder` (docs/phase10-results.md, "CI (10d)"). That is 1 of 1 attempts, not a
  detection rate. The local smokes behind the seed count used a weaker, lock-only mutation. The deterministic proof is
  the barrier DB test `TestDBConcurrentWorkersHotCustomer` (docs/phase10-plan.md 10b note).
- **Load method.** `cmd/loadgen` has two modes (`internal/loadgen`):
  - `drain` (L1): preload K events through the receiver with no worker running, start N workers, wait until nothing is
    pending, report K divided by (max(`processed_at`) minus a DB-clock start). It measures the workers, not the receiver.
  - `rate` (L2): an open-loop scheduler sends at a fixed rate, and latency counts from the INTENDED send time. A closed
    loop would wait for each reply and thereby slow its own sending when the server slows down, hiding queueing delay
    (coordinated omission); the open loop keeps sending, so a growing backlog shows up. Warm-up is sent but not measured;
    the backlog is sampled every second.
  - Latency inside the system is `processed_at - received_at` on the DB clock. Both are set by `now()`, the
    transaction start time (Q7: not changed, a behaviour change). So the interval is the wait until the worker's
    processing transaction starts and excludes the apply time inside it.
  - Loadgen starts its workers with fault injection off and refuses a non-empty inbox. L2 rates come from the measured L1
    results (50% and 80% of the N=4 median), not chosen in advance. Naive is not in the load numbers (Q5).
  - Hardware, Docker resources, Postgres settings and `go version -m` were recorded once for the 10e session
    (`scripts/hw-info.ps1`; docs/phase10-results.md); each loadgen RESULT line carries `deadlocks_before`/`deadlocks_after`
    and `conn_peak`.

## Consequences
All numbers below are from docs/phase10-results.md: synthetic seeded history, one laptop on AC with Postgres in Docker
Desktop, a few samples each. They say nothing about other hardware.
- **Correctness under several workers held in the runs made.** C1 (crash, 4 workers, seeds 1-20):
  `RESULT target=relayguard seeds=20 failing_seeds=0 violations=0 restarts=370 hard_kills=127 workers=4`; C2 (hot customer,
  4 workers, seeds 1-10): `... violations=0 restarts=104 hard_kills=57 workers=4`; C4 (2 relays, outbox, seeds 1-5):
  `... violations=0 ... relays=2`. Each is one sample of a wall-clock-timed fault schedule, not proof of absence of bugs.
  relayguard runs carry extra `changelog_*` checks.
- **Throughput rose with workers, sub-linearly.** L1 drain medians (computed from three runs each, K=2000):
  196.47 events/s at N=1, 384.85 at N=2, 508.42 at N=4, 633.26 at N=8, i.e. speedups of 1.959, 2.588 and 3.223 against
  N=1. The cause of the sub-linear speedup was not measured: the results doc lists Postgres, the Docker VM and the
  per-event transaction as untested candidates, and the loadgen and receiver share the same CPUs. L1 uses 200 customers
  with up to 3 invoices, so it does not describe a hot-customer load. The runs also record `deadlocks_after=0`, but the
  value is read after a fixed 2 s wait, so a late deadlock could be missed.
- **L2 at 80% of the N=4 median was not reliably sustainable.** At rate 254 all three runs kept a small backlog
  (backlog_end 72, 41, 1). At rate 407 the backlog grew in 2 of 3 runs (backlog_end 2981 and 4083) and stayed small in
  the third (backlog_end 5). The cause was not investigated. Client ack latency stayed at 1.293 to 1.822 ms p50 across
  all six runs.
- **The idle-poll floor is real but unseparated.** The worker sleeps 500 ms after an empty claim and Q2 left it
  unchanged. The `db_*` percentiles at 254/s may include part of that sleep, and the runs do not separate it.
- **Connections.** The loadgen's `conn_estimate` is an upper bound that exceeds `max_connections=100` for N=4 and N=8; the
  measured `conn_peak` was 6 and 10 in L1 and 17 to 18 in L2, so the limit was not approached.
- **Per-process kill rates make chaos totals incomparable across worker counts.** In C3 the 4-worker poison seeds took
  9.416 to 9.661 s and the 1-worker seeds 10.921 to 12.686 s (one sample each, different total kill rates); the doc
  reports this as observed, not as a claim that more workers unblock poison events.
- **Operational cost.** More processes means more connections and more lease and fence interactions to reason about; the
  lock-order argument in 0009 must be rechecked whenever a statement is added to the apply path.
- **Not done.** Undo or admin actions under concurrent load (plan Q8), naive under load (Q5), LISTEN/NOTIFY or a shorter
  poll (Q2), and any isolation of what limits scaling.
