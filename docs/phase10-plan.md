# Phase 10 plan: several workers, correctness under concurrency, and measured load

Status: APPROVED by the user 2026-11-27 (all defaults Q1-Q9). Planner: Opus (read-only); saved verbatim by the lead.
Steps 10a-10e, one commit each; checkpoint B before each commit and push.

**Goal.** Running several workers and relays raises two questions: is every effect still applied exactly once, and
how many events per second does it handle at what latency? Phase 10 answers both with measured, reproducible numbers.
In real deployments one worker is a throughput ceiling and a single point of delay, and our proofs so far only cover
one worker.

## Roadmap corrections
1. "Multiple workers (SKIP LOCKED)": the claim has used `FOR NO KEY UPDATE SKIP LOCKED` since Phase 5
   (`cmd/worker/main.go:189-207`), and the relay does the same. What is missing is running more than one of them.
   No claim change is needed.
2. "Per-entity ordering under concurrency": the design does not serialize events per entity, and Phase 10 should not
   add that. Correctness comes from three existing mechanisms:
   - Credits add up the same in any order.
   - Subscriptions keep only the newest event:
     `WHERE subscriptions.last_event_created <= EXCLUDED.last_event_created` (`internal/app/apply.go:220`).
   - Row locks serialize writes to the same row: `addCredits` FOR NO KEY UPDATE (`apply.go:158-174`), and the
     subscription pre-read lock (`apply.go:189-191`).
   - Two workers inserting the same new subscription are already handled (`ErrConcurrentInsert`, `apply.go:272-276`).
   So the item becomes "prove per-entity correctness without per-entity serialization".
3. Fencing is already covered by sequential DB tests (`main_db_test.go:51` TestDBLeaseExpiryAndFencing;
   `fence_db_test.go`). The open item from Phase 5 is fencing with real concurrent workers under crashes.

## Starting point (verified in code)
- **Lock order per apply transaction:**
  - Fence: lock our own inbox row.
  - Invoice: insert the grant (foreign-key KEY SHARE on the customer), then lock the customer FOR NO KEY UPDATE.
  - Subscription: lock the subscription row, then upsert (KEY SHARE on the customer).
  - These modes don't conflict with each other, and no transaction takes exclusive locks on two entities. So we
    expect no deadlocks, but nothing has measured it yet.
- **change_log chains** are ordered by `cl.id` (`internal/sim/changelog_check.go:419`). A row's log entry is inserted
  only after its row lock is taken, so for one row, id order should match commit order. 10b must test this.
- **Latency columns:** `received_at` and `processed_at` both use `now()` (`migrations/00002:15-16`, `main.go:319`),
  which is the transaction start time. `processed_at - received_at` is measured on one clock, but it leaves out the
  apply time inside the processing transaction.
- **Idle polling:** an idle worker sleeps `pollInterval = 500ms` (`main.go:45,106-112`). At low rates this sets the
  latency floor.
- **Fault seeds:** the Supervisor runs one process. FAULT_SEED = `Seed*100000 + offset + starts`, and the relay offset
  is 50000 (`internal/sim/supervise.go:104-115`). Nothing stops `starts` from running into the next offset.
- **Generator:** `Created` strictly increases (`internal/sim/generate.go:16`), so the harness never produces
  equal-timestamp ties.

## Design
- **N workers = N supervised `bin/worker.exe` processes**, with no change to the worker.
  - Rejected: a `WORKER_CONCURRENCY` setting with goroutines in one process. One crash would take down every
    goroutine, which hides the per-process fencing we want to test. Processes are also what a real deployment scales.
- **Seed offsets:** worker i uses offset i*1000 and relay j uses 50000 + j*1000. Worker 0 and relay 0 keep their
  current offsets, so `-workers 1` runs are unchanged. The supervisor refuses `starts >= 1000`.
- **Hard kills** stay per process: N workers means N times the kill rate in total (Q3).
- **Rejected for ordering:** per-entity partitioned queues and advisory locks per customer. They are slower, and the
  row locks already give the guarantee.
- **Load generator in Go (`cmd/loadgen`), not k6.**
  - It reuses `internal/sim` histories and `internal/stripesig` signing, and it loads the secret the same way chaos
    does (inside the program).
  - k6's clear advantage is a built-in constant-arrival-rate executor. An open-loop Go scheduler is about 30 lines
    and avoids a JS reimplementation of the signing code.
  - It avoids coordinated omission: latency is measured from the intended send time.
- **Methodology (all numbers verbatim, Rule 3):**
  - **L1, drain throughput:** with no worker running, preload K events through the receiver. Start N workers and
    record `now()` from the DB. Wait until nothing is pending, then report K / (max(processed_at) - start) using the
    DB clock. N = 1, 2, 4, 8, 3 repeats each. This measures workers only, not the receiver.
  - **L2, open-loop latency:** fixed rate, 10 s warm-up excluded, 60 s measured, 3 repeats. Report client ack
    p50/p99 and DB `processed_at - received_at` p50/p99, plus a backlog sample every 1 s ("sustainable" = backlog
    does not grow).
  - L2 rates are derived from the measured L1 results (for example 50% and 80% of N=4 drain capacity), never chosen
    in advance.
  - Hardware, Docker resources, Postgres settings, `pg_stat_database.deadlocks` before and after, and `go version -m`
    are recorded with every run.
- **Naive comparison:** scoped out of the load numbers (Q5). Naive applies inline, does far less work and is
  incorrect, so a throughput comparison would mislead. Its correctness comparison already exists.

## Steps (one commit each; checkpoint B before each commit and push)

### 10a: harness for N workers and M relays (implementer sonnet; reviewer Opus)
- Add `cmd/chaos -workers N -relays M` (default 1).
- Sum restarts and kills across supervisors. Add `workers=`/`relays=` to the RESULT line only when greater than 1,
  so existing gates and docs stay valid.
- Add an offset guard and per-supervisor logs (`bin/supervised-<i>.log`).
- Tests: `TestFaultSeedOffsetsDisjoint`; `-workers 1` env identical to before (FAULT_SEED list); the `starts` guard.
- Smoke: crash seeds 1-3 with `-workers 4`, then `-workers 1` regression.
- Acceptance: 0 violations.
- Lead deviation (2026-11-27, before implementation): offsets are spaced 5000 apart, not 1000 (worker i -> i*5000,
  relay j -> 50000 + j*5000; N, M <= 8). One Supervisor lives for the whole run and Phase 9 O1 already had 343 worker
  restarts in 20 seeds, so a 1000-start guard could abort a long run. With 5000 the streams stay disjoint while
  starts < 5000, and every relay offset stays below 100000 (the next seed's range). Index 0 keeps today's offsets
  and log paths, so `-workers 1 -relays 1` runs and CI are unchanged.

### 10b: concurrency proofs (implementer OPUS: real locking and ordering design; reviewer Opus)
- `TestDBConcurrentWorkersHotCustomer`: 8 goroutine workers with a start barrier, 2 customers, 40 invoices, and
  out-of-order subscription events. Assert:
  - every event is done or stale exactly once;
  - balance = sum of grants;
  - one outbox row per (event, kind);
  - the change_log chain passes `checkChain`;
  - 0 deadlocks (`pg_stat_database.deadlocks` delta).
- `TestDBConcurrentSubscriptionInsertRace`: forces `ErrConcurrentInsert`, then a successful retry; log ops are insert
  then update.
- `TestDBChainIdOrderMatchesCommitOrder`: same row, two transactions, the blocked one ends up with the higher id.
- Write the lock-order argument down as a comment and in decision 0009.
- Mutations (each must fail a named test):
  - addCredits without the row lock (read the balance, then write `before+credits`) -> lost update;
  - `FOR UPDATE` in addCredits -> 40P01;
  - remove the `last_event_created` guard -> wrong final status;
  - treat `!inserted && !found` as an update -> chain or CHECK failure.
- Smoke with a hot config: `-workers 4 -customers 2 -max-invoices <cap>` (check the generator's limit), with dup and
  reorder.
- 10b implementation note (2026-11-27; implementer Opus, review r1 Opus):
  - Tests are in cmd/worker/concurrency_db_test.go and use the real `processOne` path. Contention is enforced and
    asserted: an `AfterGrant` rendezvous pairs two same-customer applies (>= 10 pairs, :488), and a
    `pg_stat_activity` sampler must see a `Lock` wait on a customers statement (:501).
  - Mutations (each run with -count=20 by the implementer, 20/20; the reviewer re-ran (a) 10/10 and (b) 5/5; restored,
    cmp-identical):
    - (a) addCredits reads the balance unlocked, then writes before+credits: fails the hot test at :515 (lost update)
      and :574 (chain break), and ChainIdOrder at :723.
    - (b) `FOR UPDATE` in addCredits (implementer: -count=20 per test, hot test 20/20 and ChainIdOrder 20/20 in
      separate runs, after the deadlines were added; a first package-wide -count=20 run hung, which led to the
      deadlines): fails the hot test at :481 (deadlock delta 44-68 per run; each run stops at the
      30 s worker deadline) and ChainIdOrder at :698 (the held apply's 5 s lock deadline). Also fails the existing
      TestDBCustomerLockAllowsConcurrentGrant.
    - (c) without the `last_event_created` guard: fails the hot test at :526 (an old event wins), plus 4 sequential
      stale/outbox/replay tests.
    - (d) `!inserted && !found` treated as an update: fails InsertRace at :612. It is caught by the change_log
      Recorder's Go check ("update ... needs both images"), not the DB CHECK. The retry heals the data, so the test
      catches the wrong error classification. Also fails internal/app apply_test.go:32 and :37.
  - Beyond the plan: an exported `sim.CheckChangeLogPrefixes`. The DB tests must name their events evt_dbtest_ (the
    Truncate guard), so the per-seed CheckChangeLog cannot be used. Empty prefixes are refused.
  - Deadlines so a broken build fails instead of hanging: 30 s for the hot test's workers, 5 s for ChainIdOrder's held
    apply. Under mutation (b) the first versions hung, because a Go-channel wait is invisible to Postgres' deadlock
    detector.
  - The hot test claims its subscription events far apart (newest first, oldest last) so mutation (c) fails
    deterministically. It therefore checks the guard inside a concurrent run, not subscription lock contention, and
    the insert race occurs only in its dedicated test.
  - The decision record is docs/decisions/0009-concurrent-workers-lock-order.md. 10e's planned
    `0009-horizontal-workers.md` becomes "10e extends 0009 (or adds 0010)".
  - Hot smoke by the lead (scratchpad, not evidence): crash seeds 1-3 `-workers 4 -customers 2 -max-invoices 20 -dup
    0.2 -reorder 10` gave `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=20 hard_kills=6
    workers=4`, with no deadlock lines in the worker logs; rerun after the r1 fixes: `RESULT target=relayguard
    seeds=3 failing_seeds=0 violations=0 restarts=24 hard_kills=9 workers=4`.

### 10c: load generator (implementer sonnet; reviewer Opus)
- `cmd/loadgen drain|rate`, `scripts/hw-info.ps1` (hardware capture), and `dev.ps1 loadgen`.
- Unit tests:
  - the scheduler is open-loop (a fake slow server does not lower the send count, and latency counts from the
    intended send time);
  - nearest-rank percentiles on fixed inputs;
  - warm-up exclusion.
- No fault injection in load runs.
- The SQL percentiles use `percentile_disc`, and their caveat (transaction-start timestamps) is printed next to the
  output.

### 10d: CI (implementer sonnet; reviewer Opus)
- Add step R4: `-workers 3` crash seeds 1-2, gate `clean 2`. R1-R3 and N1 stay unchanged.
- Gate self-test: a canned SYNTHETIC log with `workers=3`.
- **Red proof** on branch `ci-red/10d-lostupdate`: addCredits without the lock. Expectation: R1 green, R4 red. That
  would show a bug that only appears with concurrency, which no single-worker run can catch.
- Push and later delete of the branch need the user's OK.
- Risk: R4 may not hit the race with spread-out customers. If so, R4 uses the hot-customer config (Q6).
- From the 10a review: CI uploads only bin/supervised.log and bin/relay-supervised.log; R4 must also upload
  bin/supervised-*.log.

**10d implementation note (2026-11-28).** R4 uses the hot-customer config (Q6): `-target relayguard -seeds 1-8 -dup 0.2
-reorder 10 -supervise bin/worker -crash-rate 0.1 -kill-interval 2s -lease 1s -workers 3 -customers 2 -max-invoices 20`,
gate `clean 8`. Deviation from the plan (seeds 1-2), from the review: the smokes below suggest roughly 0.3 catches per
seed (3 of 10 hot seed-runs; a small sample, and the CI runner has fewer cores), i.e. about 51% for 2 seeds and about
94% for 8, for about 25 s more locally. Local smoke for the Q6 choice, NOT evidence (dev machine, scratchpad 10d/): mutation = remove `FOR NO KEY UPDATE` from the
before-image read in addCredits (internal/app/apply.go), then rebuild bin/worker.exe. Note the UPDATE itself is still
atomic (`credit_balance + $1`), so the race shows as a stale before image in change_log, caught by the changelog_*
checks. Plain config (same flags without -customers/-max-invoices), 3 runs: `violations=2 failing_seeds=1`, then two
runs with `violations=0` (caught 1 of 3). Hot config, 5 runs: `violations=2 failing_seeds=1` three times,
`violations=0` twice (caught 3 of 5). Single worker R1 flags, seeds 1-3, same mutation: `RESULT target=relayguard
seeds=3 failing_seeds=0 violations=0 restarts=33 hard_kills=3` (green, as expected). Neither config catches it every
time; hot was chosen as the better of the two. The file was restored (cmp identical) and the binaries rebuilt. The
gate self-test has a SYNTHETIC `workers=3` case (scripts/testdata/ci-gate/workers-clean.txt), a format guard only (the
gate reads fields by name, so it takes the same path as the outbox-clean case).
Red proof (decided before pushing, from the review): ci-red/10d-lostupdate uses 10b mutation (a) (addCredits reads the
balance unlocked, then writes before+credits: a real lost update), not the lock-only mutation above, because (a) has a
recorded 20/20 failure of TestDBConcurrentWorkersHotCustomer, the deterministic proof; the lock-only mutation keeps
the UPDATE atomic, so only the change_log chain check could catch it there, untested. Chaos is supporting evidence:
up to 3 attempts of the same run via `gh run rerun`, every attempt recorded with its R4 RESULT line, reported as "R4
caught it in X of Y attempts" (no extra commits to fish for a red run).

### 10e: evidence and docs (experiment-runner sonnet, reviewer Opus, interview-coach sonnet)
All from a clean tree, with the receiver running and no DB tests during runs.
- C1: crash `-workers 4` seeds 1-20.
- C2: hot-customer `-workers 4` seeds 1-10.
- C3: poison `-workers 4` seeds 1-5, plus the same with `-workers 1`. Compare seed wall time, which addresses Phase 5's
  "a poison event blocks later events" question. Report it as observed, not as a claim.
- C4 (Q4): outbox with `-relays 2` seeds 1-5.
- L1 and L2 as above.
- Regression: R1/R2 with one worker.
- Outputs: `results/phase10-*.md`, `docs/phase10-results.md` (hardware section, every run verbatim, computed medians
  labelled as computed), `docs/decisions/0009-horizontal-workers.md`, README, interview notes.
- Cost estimate: L1 ~12 runs, L2 ~6 x 70 s.

## Questions (all APPROVED as the defaults below, 2026-11-27)
- **Q1:** N workers as processes, not goroutines. Default: processes.
- **Q2:** Lower the 500 ms idle poll (a `WORKER_POLL` setting) or LISTEN/NOTIFY? Default: no change. Measure it and
  document it as the latency floor; LISTEN/NOTIFY is later work.
- **Q3:** Kill rate per process (total rate grows with N) or total? Default: per process, stated in the results.
- **Q4:** Several relays: include C4? Default: yes, harness only (the relay already uses SKIP LOCKED and fencing,
  and the sink deduplicates by key).
- **Q5:** Naive in the load numbers? Default: no. One sentence explains why.
- **Q6:** R4 config: plain or hot-customer? Default: hot-customer, if the 10b smoke shows the plain config misses
  the race.
- **Q7:** Store `processed_at` as `clock_timestamp()` for exact latency? Default: no (it would be a behaviour change);
  report the caveat instead.
- **Q8:** Undo or admin actions under concurrent load? Default: out of scope. Undo-all runs after the system is idle,
  as in Phase 6, and the worker-vs-undo lock tests already exist (`undo_db_test.go:35`).
- **Q9:** Worker counts {1,2,4,8} with 3 repeats? Default: yes. 8 only if the CPU count allows it, recorded with the
  hardware info.

## Risks
- **Laptop noise:** thermal throttling, Docker Desktop VM limits and background apps. Mitigations: plugged in,
  repeats, all raw runs shown, and no claim stronger than "on this machine".
- **Receiver bottleneck in L2:** it is a single process, so L2 may measure the receiver rather than the workers.
  That is why L1 bypasses it.
- **Connection count:** N pools x `max(4, NumCPU)` connections (`internal/db/db.go:42`). Check against
  `max_connections` and record both.
- **The race may not trigger in chaos:** the 10b DB test with a barrier is the deterministic proof; the chaos red
  proof is supporting evidence only.
- **done/stale split:** it varies more with N workers. This is known and not a bug (`docs/phase5-results.md:739`).

## Likely interview questions
- Why not serialize per customer? What guarantees order without it?
- Walk through the lock order. Why can't it deadlock, and how did you check?
- What is coordinated omission, and why open-loop?
- Why measure latency on the DB clock? What does `now()` leave out?
- Where does throughput stop scaling with N, and why (hot rows, receiver, pool, Docker VM)?
- Why is the lost-update red proof red only with several workers?
- Why do several relays need no new code?
