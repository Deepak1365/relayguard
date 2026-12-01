# RelayGuard interview notes

Notes for explaining each phase in a SWE interview. Every number here is quoted from a results
file in this repo, with the file named next to it. If a number is not in a results file, it is
not in these notes.

---

## Phase 5: claim with lease, fencing, poison dead-lettering

Sources: `docs/phase5-results.md` (evidence, limitations, tradeoffs), `cmd/worker/main.go`
(`claim`, `process`, `deadLetterCrashed`), `cmd/worker/main_db_test.go`, `docs/ROADMAP.md`.
Code change: commit `975ef44`. Results: commit `fe6b30a`. The evidence binaries were built at
HEAD `2c708e6` (per `docs/phase5-results.md`, "Tree and binary state for all evidence runs").

### 30-second version

"In Phase 4 the worker incremented an event's attempt counter inside the same transaction that
applied the event. If an event crashed the worker every time (a poison event), the crash rolled
back the counter too, so the event never reached the dead-letter limit and the worker kept
picking it up forever. Everything queued behind it was blocked. I reproduced that: 99 crash
cycles, and the invoice was still `pending` with `attempts` 0, and the event behind it never ran.

The fix splits the worker into two steps. CLAIM is its own statement that commits immediately: it
does `attempts + 1` and sets a lease by pushing `next_attempt_at` forward. PROCESS is one
transaction. It first re-checks that its claim is still current (a fencing check on `attempts`),
then applies the effect. Because the attempt is committed before any risky work, a crashing event
still uses up its attempts. Once a claim sees more than 8 attempts, the worker marks the row
`dead` with a reason instead of running it again. After the fix, the same scenario ends with the
invoice `dead` after 8 attempts and the next event `done`. The chaos regression and the poison runs
both report 0 violations."

### The problem (E1, before)

- Phase 4 worker built from `7b7e855` in a worktree, `WORKER_CRASH_AFTER_GRANT=1`. Three events
  were sent: a customer, an invoice that crashes the worker, and a subscription update behind it.
- Result, from `docs/phase5-results.md` section "E1": "99 cycles, all exit code 1". Inbox after the
  loop: customer `done` / 1, invoice `pending` / 0, subscription `pending` / 0. Customer `cus_fx_1`
  has balance 0, 0 grants, ledger 0, and there are no subscription rows.
- The doc labels the cause as interpretation, not a separate measurement: the attempt counter is
  rolled back with each crashed transaction.

### The fix (code, `cmd/worker/main.go`)

- `claim` is one autocommitted statement:
  `WITH next AS (SELECT id FROM inbox WHERE status = 'pending' AND next_attempt_at <= now() ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED) UPDATE inbox ... SET attempts = attempts + 1, next_attempt_at = now() + lease ... RETURNING id, attempts`.
- `processOne`: if the claimed `attempts > maxAttempts` (8), it calls `deadLetterCrashed` and does
  not run the event again.
- `deadLetterCrashed`: `UPDATE ... SET status = 'dead', attempts = 8, last_error = 'gave up after 8 attempts; last error: ...'`
  `WHERE id = $1 AND status = 'pending' AND attempts = $3`. The guard on `attempts` is a fence, so a
  worker that stalled and lost its claim cannot dead-letter a row someone else re-claimed. It
  records `maxAttempts`, not `claimedAttempts - 1`, because a claim past 8 never runs the event,
  and one such claim can be lost (a kill before the UPDATE). `claimedAttempts - 1` could then
  overstate the count.
- `process` fencing: `SELECT payload FROM inbox WHERE id = $1 AND status = 'pending' AND attempts = $2 FOR UPDATE`.
  If no row comes back, the claim is stale and the worker logs "lost claim" and does nothing. The
  `FOR UPDATE` row lock is held until commit, so `claim`'s `SKIP LOCKED` cannot re-claim the row
  mid-apply, even if the lease runs out.
- Lease: `defaultLease = 10s`, can be overridden with `WORKER_LEASE` (the harness uses `1s`).
- Ordinary apply errors still go through the Phase 2 path: savepoint rollback, backoff
  (1s, 2s, 4s ... capped at 1 minute), and `dead` on attempt 8 with the real error.

### Evidence (quoted from `docs/phase5-results.md`; verbatim stdout is in that doc)

| Run | What | Result as recorded |
|---|---|---|
| E1 (before) | Phase 4 worker, crashing invoice | 99 cycles, all exit code 1. Invoice `pending`, `attempts` 0. Subscription `pending` |
| E2 (after) | Phase 5 worker, same scenario, `WORKER_LEASE=1s` | 9 cycles. Cycles 1-8 ended with `FAULT: crashing at after_grant` and exit code 1. In cycle 9 the worker logged `DEAD inbox row 2 after 8 attempts (possible poison event)`, then `applied evt_fx_sub_active`. Final inbox: customer `done`/1, invoice `dead`/8, subscription `done`/1 |
| E3 (regression) | `-dup 0.2 -reorder 10 -crash-rate 0.1 -kill-interval 2s -lease 1s`, seeds 1-20 | `RESULT target=relayguard seeds=20 failing_seeds=0 violations=0 restarts=272 hard_kills=30`. No dead or pending rows |
| E4 (poison) | same flags + `-poison 2`, seeds 1-5 | `RESULT target=relayguard seeds=5 failing_seeds=0 violations=0 restarts=155 hard_kills=21`. `dead=2` in every seed |

Also from the doc:
- E2's full `last_error` for the invoice: "gave up after 8 attempts; last error: none recorded
  (the worker crashed or was killed while processing)".
- E4 log: 80 `POISON` lines = 5 seeds x 2 poison events x 8 attempts.
- E3 vs Phase 4 (`results/relayguard-crash.md`): Events and Deliveries match for all 20 seeds.
- Results files: `results/relayguard-crash-lease.md` (E3), `results/relayguard-poison.md` (E4).
  A superseded E3 run (`results/relayguard-crash-lease-unattended.md`, 273 restarts, 32 hard
  kills, 0 violations) is kept but is not the evidence.
- E3b (crash-only regression) and E5 (Phase 4 worker with poison under the harness) were **not
  run**. Do not claim them.
- DB tests covering lease, fencing and dead-lettering exist in `cmd/worker/main_db_test.go`, for
  example `TestDBLeaseExpiryAndFencing`, `TestDBHeldFenceLockBlocksReclaim` and
  `TestDBDeadLetterRespectsReclaim`. The Phase 5 results doc says `db-test` was not run in its
  recorded test run. Only `dev.ps1 test` was recorded, with exit status 0.

### Likely interview questions

1. **Why did a poison event never get dead-lettered before?**
   The attempt counter was updated in the same transaction as the work. The crash killed the
   process before commit, so Postgres rolled the counter back along with everything else. From
   the database's view the event had never been tried. E1 shows it: 99 crash cycles, `attempts` 0.

2. **Why not just catch the error and increment the counter?**
   Because a crash is not an error you get to catch. `os.Exit`, an OOM kill or a power loss runs
   no handler. The only safe approach is to commit "I am about to try this" *before* the risky
   work. That is the CLAIM statement. It is the same idea as write-ahead logging: record the
   intent durably first.

3. **What is the lease for, and what is fencing?**
   The lease (`next_attempt_at = now() + lease`) hides a claimed row from other claims until it
   expires, so a crashed worker's row becomes claimable again without anyone having to clean up.
   Fencing deals with a worker that is slow, not dead. Each claim bumps `attempts`, and `process`
   only continues `WHERE attempts = <my claim>`. A worker holding an older claim finds no row and
   backs off. `attempts` doubles as the fencing token, so no extra column is needed.

4. **What if the lease expires while a worker is still applying the event?**
   Then the `SELECT ... FOR UPDATE` in the fencing check has already locked the row, and `claim`
   uses `FOR UPDATE SKIP LOCKED`, so nobody can re-claim it until the transaction ends.
   `TestDBHeldFenceLockBlocksReclaim` checks this with a held lock and a 5 s timeout. If a re-claim
   wins the race *before* the first worker takes the lock, the fence rejects the old worker
   (`TestDBLeaseExpiryAndFencing`: the stale worker writes 0 customers, the new one writes 1). Be
   honest that these tests run two worker objects one after the other in one process. They are not
   concurrent processes.

5. **Why does `deadLetterCrashed` write 8, not `claimedAttempts - 1`?**
   Only claims 1-8 ever run the event. Claim 9 and later only lead to dead-lettering. If a worker
   is killed between claim 9 and the UPDATE, claim 10 does the dead-lettering, and
   `claimedAttempts - 1` would report 9 runs that never happened. Writing `maxAttempts` keeps the
   count true. `TestDBDeadLetterRespectsReclaim` covers this case.

6. **How do you know it works?**
   Before and after on the same scenario: E1 is stuck after 99 cycles, and in E2 the invoice is
   `dead` after 8 attempts and the event behind it is `done`. Then the chaos harness: the 20-seed
   regression with crashes, duplicates and reordering has 0 violations, and the 5-seed poison run
   has 0 violations with `dead=2` in every seed. The harness's invariant checker compares the final
   database state against a seeded reference model (`internal/sim`). (Before an interview, read the
   checker so you can list exactly which invariants it covers.)

7. **Does a poison event still block other events?**
   Yes, until it is dead. In E2 the subscription was applied only in cycle 9, after `DEAD inbox row 2`.
   The doc's explanation is marked "not measured": the claim orders by `id`, and the restart
   interval (cycle starts 1.26-1.34 s apart) was longer than the 1 s lease. So each restarted
   worker found the invoice's lease already expired and claimed it again before the subscription.
   With a lease longer than the restart time, I expect later events to overtake it, but I have not
   run that.

8. **Your logs show 9 DEAD lines but the harness found 10 dead rows. Explain.**
   In E4 seed 4, only one `DEAD inbox row` line was logged, but the harness reported `dead=2`.
   `deadLetterCrashed` commits the UPDATE first and logs afterwards. The doc's unverified
   explanation is that a random hard kill landed between the commit and the log write. The
   workers started at relative lines 823 and 826 ended with no output, which fits. The lesson:
   the inbox table is the source of truth, and logs can undercount.

### Tradeoffs to state openly

- **One extra database round trip per event** (claim, then process).
- **Lease wait after a crash.** A crashed event is retried only when its lease expires: 10 s by
  default, and the harness uses 1 s to keep runs short. The lease is a fixed delay, not an
  exponential backoff, so a crash-looping event is retried at the same pace every time.
- **The lease length is a guess about processing time.** If it is too short, rows get re-claimed
  while still in progress (fencing makes that safe, but it wastes attempts). If it is too long,
  recovery after a crash is slower.
- **An attempt is used even when the crash was not the event's fault.** A random kill
  during an innocent event also uses up one of its 8 attempts. A healthy event that is unlucky
  enough could in principle be dead-lettered. That was not observed: E3 has 0 dead rows.

### Weak spots an interviewer may probe (admit them, do not defend them)

- **A poison event still blocks later events until it is dead.** It is not isolated, only
  bounded. The likely cause is `ORDER BY id` plus a restart interval longer than the lease. This
  is unmeasured (see Q7).
- **Fencing was not tested with concurrent workers.** Only one worker process ran at a time, both
  in the restart loop and under `-supervise`. The code comment above the fencing query says "Not
  directly tested". Concurrency is planned for Phase 10.
- **The poison sample is small:** 5 seeds, 10 poison events in total.
- **The poison is simulated.** With `FAULT_POISON=1`, `test.poison` events call `os.Exit(1)`.
  Real poison, such as panics, hangs, OOM or handler bugs, was not tested. A *hang* is
  especially relevant: nothing here kills a worker that hangs while holding the row lock.
- **The DEAD log line can undercount** (E4 seed 4). Use the inbox, not the log.
- **Stale rose compared with Phase 4, and the cause is not explained.** E3 totals: Phase 4
  done=1558 stale=34, Phase 5 done=1534 stale=58. Stale was higher in 16 seeds, equal in 4 and
  lower in none. The superseded run also had more stale rows (done=1531 stale=61). The checker
  found 0 violations, so the final state was still correct. But the split varies from run to run
  under crashes and has not been explained. If asked: "My hypothesis, which I have not tested, is
  that the lease delays a crashed event's retry, so a newer event for the same subscription
  commits first and the older one is then correctly judged stale. I'd test it by varying
  `-lease` with fixed seeds."
- **Worker-start lines are fewer than restarts + 1** in all three chaos runs, for example 268 vs
  273 in E3. This was not investigated. The likely reason is kills during startup.

### Alternatives worth naming

- **Separate attempts table** (append-only `inbox_attempts` rows written in their own
  transaction). It gives a full attempt history with timestamps for debugging, but needs an extra
  write and a join or count to decide on dead-lettering. The single counter is simpler and enough
  for a limit.
- **Postgres advisory locks** (`pg_try_advisory_lock(id)`) instead of a lease. A session lock is
  released automatically when the connection dies, so there is no lease to wait out after a crash.
  The cost: it is tied to the connection (awkward with poolers like PgBouncer in transaction mode),
  it is not durable, and on its own it does not count attempts. It would still need the committed
  counter.
- **Per-entity queues / partitioned ordering** (claim the oldest ready event *per customer or
  subscription*, not globally by `id`). A poison event would block only its own entity, not
  everything. More complex, and it ties into Phase 10's per-entity ordering under concurrency.
- **Exponential lease / crash backoff** (`lease * 2^(attempts-1)`, capped). A crash-looping event
  would back off and give other events room, at the cost of slower recovery for an event that
  crashed once by bad luck.
- **Heartbeat lease renewal** for long-running handlers instead of one fixed lease.
- **Off-the-shelf queues** (SQS visibility timeout + redrive to a DLQ, or Kafka with a
  dead-letter topic) do the same claim/lease/DLQ pattern as a managed service. Building it on
  Postgres keeps the inbox, the effects and the status update in one transaction.

### "Tell me about a bug you found"

"My Phase 4 worker passed every chaos run, but I suspected it had a blind spot. Its retry limit
was enforced by a counter updated *inside* the processing transaction. So I built an event that
crashes the worker every time and ran the old binary, built from the old commit, in a restart
loop. After 99 crashes the event still showed `attempts` 0 and was `pending`. The subscription
event behind it never ran, and the dead-letter limit was never reached. The rollback that made
the worker crash-safe also erased the evidence that it had tried. The fix was to move the attempt
into a separate CLAIM statement that commits first, with a lease and a fencing check so a slow
worker can't act on an outdated claim. Same scenario afterwards: dead after 8 attempts with a
reason, and the next event processed. The full 20-seed chaos regression still had 0 violations.
What I'd still flag: the poison event blocks the queue until it dies, and I haven't tested
fencing with truly concurrent workers yet."

---

## Phase 6: change log, preview, replay, undo, and clean-tree evidence

Sources: `docs/decisions/0001` to `0005` (decisions and tradeoffs), `docs/phase6-results.md`
(evidence), `docs/phase6-plan.md` (review findings, mutations), `CLAUDE.md` Status (lessons).
Commits: change log `fe27b99` and `d2e3cf3`; preview `052c0f5`; replay fence `425f62d`; replay
`dcde809`; undo `14ae77f`; undo checker `b4c9405`; harness `6c5a66c`; evidence `7068ef2`;
decision records `f955677`. Evidence binaries were built from clean `6c5a66c`
(`docs/phase6-results.md:8-12`).

### 30-second version

"Phase 5 made event processing crash-safe. Phase 6 gives an operator safe tools on top of it:
preview what an event would do, replay a dead event, and undo an applied one. All three rest on a
`change_log` table. The worker writes it in the same transaction as the effect, with before and
after row images taken from the database. So the log can never disagree with the data.

Preview runs the real apply code inside a transaction that is always rolled back. Replay resets a
dead or stale event, and I changed the worker's fence token to (replay_count, attempts) so a stalled
old worker can't sneak past after a reset. Undo restores before-images, but only if every later
change to those rows is logged and itself undone. Every refusal is audited. I checked it with the
chaos harness: crash runs, poison runs, and an 'undo everything' property run, all with 0
violations, against a naive baseline that fails all 20 seeds (RelayGuard runs also carry extra changelog_* checks the
naive run does not). The limits: undo was never crash-injected or
run against live concurrent workers, and E4 never replays events."

### Evidence (quoted from `docs/phase6-results.md`; each experiment ran once)

| Run | RESULT line (verbatim) | Line |
|---|---|---|
| R1 crash, seeds 1-20 | `failing_seeds=0 violations=0 restarts=257 hard_kills=36` | :99 |
| R2 poison, seeds 1-5 | `failing_seeds=0 violations=0 restarts=161 hard_kills=20` | :114 |
| E4a undo-all newest, 1-20 | `violations=0 ... undone=1534 undo_refusals=0 undo_skipped=0` | :177 |
| E4b undo-all random, 1-20 | `violations=0 ... undone=1530 undo_refusals=814 undo_skipped=0` | :229 |
| E4c poison + newest, 1-5 | `violations=0 ... undone=383 undo_refusals=0 undo_skipped=0` | :254 |
| E5 naive crash, 1-20 | `failing_seeds=20 violations=402 restarts=276 hard_kills=12` | :294 |

Comparison caveat (`docs/phase6-results.md:309-315`): RelayGuard runs carry extra `changelog_*`
checks and use `-lease 1s`. The naive run has neither, so the checks are not identical. RelayGuard
is held to more checks and still has 0 violations. Restart and hard-kill counts are of different
processes and are not a measure; violations are.

### Likely interview questions

1. **Why write the change log in the same transaction as the effect?** (decision 0001)
   If it were a separate step, a crash between "applied" and "logged" would leave a change undo
   can't see. In one transaction the log commits or rolls back with the effect. The tradeoff is
   that every write path must call the recorder, and a forgotten path is an unlogged write.
   Today that is caught by the checker and tests (`TestDBChangeLogCheckDetectsUnloggedWrite`), not
   by construction. Alternative: database triggers for capture, listed in 0001 as a revisit. Cost
   of the extra insert: not measured.

2. **Why take images from the database instead of building them in Go?** (0001)
   `to_jsonb(row)` in the writing statement includes defaults and trigger-set values such as
   `row_version`. Tradeoff: JSON timestamps depend on the session time zone, so the connection pins
   UTC. Image comparison relies on that.

3. **Why does preview run the real handler and roll back instead of simulating?** (0005)
   A simulation is a second copy of the business rules that can drift, and it can't show
   trigger-set values. Real code plus rollback can't disagree with the real apply. Costs: it takes
   real locks, consumes sequence values (printed ids of inserts are provisional), and can lose a
   race with the worker (`ErrBusy`, `ErrChanged`). The file never calls Commit, and
   `TestPreviewSourceHasNoCommit` enforces that. `TestDBPreviewWritesNothing` snapshots tables.

4. **Why did replay change the fence token? What is the ABA problem?** (0002, commit `425f62d`)
   Replay resets `attempts` to 0. A worker that claimed with `attempts = 1` and stalled could wake
   after a replay and a second claim had brought `attempts` back to 1, and pass the newer claim's
   fence. A counter that resets can repeat a value. Fix: a monotonic `replay_count`, fenced as
   `(replay_count, attempts)`. It doubles as `change_log.generation`. Proof is targeted tests
   (`TestDBReplayFencesOldClaim`; the mutation that drops replay_count from the fence fails it),
   not a chaos run, because chaos runs never replay. Tradeoff: one more column and predicate in
   the claim, fence and dead-letter statements.

5. **You changed FOR UPDATE to FOR NO KEY UPDATE. Why?** (0001, 0002; plan :96)
   Foreign keys take FOR KEY SHARE on the parent row. `change_log` and `admin_actions` point at
   `inbox`, so an admin transaction holds KEY SHARE on the inbox row, and a FOR UPDATE fence would
   queue behind it. FOR NO KEY UPDATE still excludes other claims, fences and replays. The
   customer-row version of the deadlock was argued by a reviewer, and 0001 says no test reproduces
   it. `TestDBKeyShareDoesNotBlockClaimOrFence` pins the inbox side; the plan's mutation
   (claim/fence back to FOR UPDATE) fails it (plan :173).

6. **A weaker lock changes who overlaps whom. What did you re-check?** (0005, plan :200-212)
   With NO KEY UPDATE, preview (KEY SHARE) no longer queues behind the worker, so it can overlap an
   apply in progress. I re-checked each "can't happen" race. Preview is bounded by a 2s
   `lock_timeout` and by `stateMoved`, which re-reads status and replay_count and returns
   `ErrChanged`. Be honest: freedom from deadlock between preview and a live worker rests on
   lock-order reasoning, not a test. Preview takes the inbox row first, and the inbox-first order
   is kept as a guard.

7. **Why rule B for undo and not strict row-version equality?** (0003)
   The user's first choice was strict row-version. The planner found it makes newest-first undo
   impossible: the undo is an UPDATE, so the trigger bumps the version, and the next older undo sees
   a version it doesn't expect (customer v1, invoice v2, undo makes v3, undo of customer expects v1,
   refused forever). Rule B: an event is undoable only if every later change to its rows is logged
   and itself undone. Same strictness about unknown writes, but undo's own bump is explained by its
   log row. Alternative: compensating events. A new forward event would collide with the
   subscription ordering rule, so I chose delete-and-restore from before-images.

8. **Why audit refusals, and why report an outcome only after commit?** (0004)
   Refusals are where an operator probes state, and hiding them hides confusion or misuse. The
   refusal row is written inside the same locked transaction and committed, so it describes the
   state the decision was based on. A review found that setting `Outcome = refused` before the audit
   insert committed would let the CLI claim an audit that failed. The CLI now prints nothing if the
   audit insert or commit fails, and points to `admin log <id>`. Tests:
   `TestDBReplayRefusalAuditFailureReportsNoOutcome` forces the insert to fail with a trigger.
   Known edge: dying after commit but before printing leaves the operator with no report.

9. **What does the E4b result of 814 refusals mean? Is that a failure?**
   No. In E4b, undo is attempted in random order with retries. Each refusal is a legitimate
   "undo the later event first" or "referenced" answer, and every done event was eventually
   undone (undone=1530; per-seed undone equals done, `docs/phase6-results.md:189-228`). The refusal
   count varies run to run because the done/stale split varies under crashes
   (`docs/phase6-results.md:232-235`, `:334-337`). Compare E4a, newest first: 0 refusals.

10. **Why only claim evidence from a clean tree?**
    A binary built from a dirty tree records `vcs.modified=true`, so the result can't be tied to
    a commit. All four binaries for these runs record `vcs.modified=false`, built from `6c5a66c`
    (`docs/phase6-results.md:19`, `:26-48`, `:338-342`). I also keep the tree clean, since untracked files
    set the flag too.

### More engineering lessons (short answers)

- **One control per rule.** If two checker rules report the same violation kind, one masks the
  other, and a test can pass for the wrong rule. Each rule has its own failing control, and a mutation
  check showed the row_version +1 rule would otherwise mask the image comparison (plan :122).
- **Check attribution, not just counts.** The checker compares chain, final state and which event
  wrote each row, not only row counts (0001 consequences).
- **A test must be able to fail for the claim it makes.** A 40P01 (deadlock) assertion under a 200ms
  `lock_timeout` could not fail, because the timeout fires before `deadlock_timeout` (1s). The plan
  states that test does not prove freedom from deadlock (plan :208-209). It proves `ErrBusy` and that
  the worker still commits.
- **Re-read state after a failed statement.** After a failed apply the transaction is aborted, so
  preview rolls back to the savepoint and then re-reads status and replay_count (plan :219-224). A
  mutation that re-reads without the rollback fails, because the re-read hits the aborted transaction.
- **Shared constants between a free-text writer and its parser.** The worker writes `last_error`
  text and the admin reader recognises it, so both use constants in `internal/app/deadletter.go`
  (`GaveUpPrefix`, `NoResultRecorded`, `DecodePayloadPrefix`) and can't drift (plan :262, :298).
- **A heuristic warning must not claim more than its signal supports.** A `last_error` starting with
  "decode payload" gets only a mild "will most likely fail the same way" warning (plan :262).
- **Repeat tests whose outcome depends on random ordering.** Concurrency-sensitive DB tests were
  run with `-count=20` (for example `TestDBPreviewWorkerCommitsDuringPreview`, and
  `TestDBUndoCustomerWaitsForWorkerFK` with no 40P01/23503, plan :353, :381). I could not find a
  written example of a specific Go map-order bug in the docs, so don't claim one in an interview.
- **Checker must not panic on corrupt state, and reads one snapshot.** `checkUndoRows` reads events
  and undo rows in one REPEATABLE READ READ ONLY transaction. Two READ COMMITTED reads let an inbox
  row commit between them, which gave a nil map entry and a panic (plan :470-471). It also returns
  an error instead of panicking if an undo row is malformed.
- **Audit row versus data consistency.** The checker flags a done undo audit row with nothing
  reverted (`changelog_missing`/`unexpected`), so an audit row that claims an action the data doesn't show is caught.

### Hard follow-up questions

1. **"Did you test concurrent workers?"** No. Fencing tests simulate a stalled claim with a second
   connection (0002). The chaos harness crashes and restarts a supervised worker, but does not run
   several at once. The preview-versus-worker overlap and the undo lock order are argued from lock
   ordering. `TestDBUndoCustomerWaitsForWorkerFK` (-count=20) is the closest test, and
   `TestDBApplyWritesExistingRowLast` pins the assumption the undo lock-order argument rests on.

2. **"Does the undo evidence cover replays and crashes?"** No. E4 never replays events, so
   the generation filter in undo-all ordering is covered only by `TestDBUndoAllReplayedGeneration1`.
   Undo was not crash-injected and not run against live processing
   (`docs/phase6-results.md:343-349`). The undo-all run is a property check on synthetic seeds,
   not an operator workflow. Each experiment ran once.

3. **"Is 0 versus 402 a fair comparison?"** Mostly, with caveats. Same seeds and flags, but
   RelayGuard runs `-lease 1s` and carries extra `changelog_*` checks. The naive run says
   "Change log check: n/a". Restart and hard-kill counts (257 vs 276, 36 vs 12) are different
   processes and not a measure. RelayGuard shows 0 provider retries by construction: only its worker
   was crash-injected, not its receiver. Naive's 592 provider retries and 123 gave up (sum over 20 seeds)
   include already-applied events whose resends were rejected (`docs/phase6-results.md:323-331`).

### Tradeoffs and limitations to admit openly

- `change_log` has no retention, and undo needs the history. A future column needs a backfill or
  a checker update (0001).
- After a chain break the older event can never be undone (by design, 0003). Undo rule 5 scans
  `credit_grants` and `subscriptions` unindexed while the customer row is locked (plan :421-422).
  The customer-delete safety check covers only the references in the fixed `referencedBy` map.
- One mutation is not caught: removing the `break` in the delete-entry loop, because the app never
  deletes (plan :420).
- Actor and reason are free text. There is no authentication, so the audit is only as honest as
  the operator's flags (0004).
- `bin/worker-phase4.exe` ignores replay_count and must not be used once replays exist (0002).
- Not measured: change-log write cost, preview latency, audit volume, multi-worker behaviour.

### "Tell me about a bug you found"

"I built undo, and a review found a hole I'd missed. My conflict rules compared the row only with
the last logged change. Take this sequence: customer created, invoice I1, then someone edits the
email directly with an outside UPDATE, then invoice I2. I undo I2, which restores an image that
already contains the outside edit. Then I undo I1, and every check passes, and it silently wipes
the outside edit. Each later before and after image carries the outside write forward, so a
comparison at the end can't see it. The fix is a chain check: every link from the event's own entry
onward must have `before_image == previous after_image`, including row_version, otherwise the
conflict is `chain_break` and undo refuses. The regression test
(`TestDBUndoConflictUnloggedWrite`) failed before the fix on the content case
(`docs/decisions/0003`, plan :399-405). A similar thing happened in review of the evidence: a
sentence in the results doc said this run was the 'first' with `vcs.modified=false`, which was
false, because Phase 5 had it for `worker-phase4.exe`. It was corrected to what the Phase 5 doc shows
(`docs/phase6-results.md:338-341`)."

---

## Phase 7: local admin dashboard (read API, HTTP admin API, embedded UI)

Sources: `docs/phase7-plan.md` (decisions Q1-Q7 at :141-149, safety at :49-63),
`docs/decisions/0006-dashboard-localhost-security.md`, `docs/phase7-results.md` and
`results/phase7-dashboard-smoke.md` (evidence), and the code cited inline. Commits: read API
`3c525e5`; HTTP API and `admin serve` `9cb1405`; UI `0b42f07`. The evidence run used binaries
from clean `0b42f07` (`docs/phase7-results.md:3`, `:9-10`). The decision record 0006 and the
evidence docs are committed with this section (Phase 7 step 7d).

### 30-second version

"Phase 6 gave operators replay and undo as a CLI. Phase 7 puts a small dashboard on top: lists of
failed and dead events, a customer timeline, an event log, and buttons for preview, replay and
undo. It is a Go HTTP API (`admin serve`) plus a vanilla-JS page embedded in the binary. It calls
the same audited admin functions as the CLI, so there is no second implementation of replay or undo.

The interesting part is security. There is no login, so the threat is not the network, it is the
operator's own browser: any web page can make it send requests to localhost, and DNS rebinding can
make a hostile page look same-origin. So the server binds only 127.0.0.1, checks the Host header,
uses Go's cross-origin protection, accepts only JSON POSTs, caps bodies, and sets CSP and nosniff.
The bind, Host, cross-origin, content-type and body-limit layers each have a handler-level test that
pairs refused requests with an allowed control; the detached-context behaviour has no test. The evidence is one scripted run
on five synthetic fixture events, not a load or security test, and `actor` is self-declared."

### Evidence (from `docs/phase7-results.md`; one run, synthetic fixtures)

- Binaries from clean `0b42f07`, `vcs.modified=false` (`phase7-results.md:9-10`).
- Preview of the dead event: HTTP 200, outcome "skip", zero change_log and admin_actions rows (`:32`).
- Replay of a done event: HTTP 409 `not_replayable`, audited as action #1 (`:33`).
- Undo of #5 worked; a second undo was 409 `not_undoable`, audited (`:34-35`). Undo of #1 was 409
  `conflict` with 3 conflicts, audited, state unchanged (`:36`).
- Poison event reached dead in 11.7971117 s with `WORKER_LEASE=1s`, one run. With the default 10 s
  lease it would be much longer and that was not measured (`:21-25`).
- Limitations stated there: one run, 5 inbox rows, one operator; the worker was stopped before
  `admin serve`; "not a load, concurrency or security test" (`:47-50`). Screenshots show fixture data (`:41`).

### Likely interview questions

1. **It only listens on localhost, so why all the web security?** (0006:6-12)
   Localhost stops other machines, not other tabs. Any site can make the browser send a request to
   `127.0.0.1` (CSRF), and a hostile name that resolves to 127.0.0.1 makes the attacker's page
   same-origin (DNS rebinding). So the layers are: literal `127.0.0.1:<port>` bind, Host allow-list,
   `CrossOriginProtection`, JSON-only POST, 16 KiB body cap with strict decoding, CSP and nosniff
   (0006:33-59). Tests are handler-level with a control request each, not a browser experiment (0006:72-75, :78-80).

2. **Why check Host if you already check Origin?** (plan :52-53; 0006:29-30, :40-42)
   After a rebind the attacker's page is same-origin, so Origin or Sec-Fetch-Site looks fine. The
   Host header still carries the attacker's hostname, so an allow-list of `127.0.0.1:<port>` and
   `localhost:<port>` refuses it, for GETs too. `TestDBWrongHost403` covers a wrong name, wrong port,
   no port, empty and a suffix trick, with allowed controls (`handlers_db_test.go:260`).

3. **Why is preview a POST if it changes nothing?** (Q6, plan :57, :148)
   It takes row locks (it runs the real apply and rolls back), and browsers can prefetch GETs. A
   prefetch must not take locks on production rows. Being a POST also puts it behind the same
   cross-origin and content-type layers. It is not audited (plan :57).

4. **Why keyset paging and not OFFSET?** (`internal/admin/list.go:4-6`, `:91-94`, `:174`)
   The worker moves rows between statuses while someone pages. With OFFSET the pages shift under the
   reader. Keyset uses `id < $1` with the last id as cursor, so a page boundary is stable. Each list
   is one statement, so one page is one snapshot. Cost: ordering is by id only, and no expression
   index was added for the timeline (Q3, plan :145); it is only to be added if measured slow.

5. **What is the "one snapshot" fix in `admin.Log`?** (`internal/admin/log.go:50-54`, plan Q5 :147)
   `Log` makes three reads: inbox row, change log, audit actions. Between them a replay or worker
   commit could show a status that disagrees with the rows beside it. They now run in one
   REPEATABLE READ READ ONLY transaction. `TestDBLogIsOneSnapshot` commits a real replay between the
   reads and expects the old snapshot (`list_db_test.go:359-383`).

6. **What do errors look like to the client, and why DTOs?** (`dto.go:3-8`; plan :110-114)
   Stable codes such as `not_replayable`, `not_undoable`, `conflict`, `no_route`. 409 changed and 503
   busy send fixed texts; the wrapped Postgres or apply error is only logged, like 500 (plan :110-111;
   `TestFailHidesWrappedDetail`, `errors_test.go:51`). The admin result structs have no JSON tags, so
   encoding them directly would give Go field names, base64 images and double-encoded text. DTOs fix
   snake_case keys in one place; `TestDBWireKeysOnRealResponses` checks keys on real responses
   (`handlers_db_test.go:511`), so the wire format is a tested contract.

7. **What happens if the browser disconnects mid-undo?** (`handlers.go:15-20`; plan :58-60)
   The admin call runs on `context.WithoutCancel(r.Context())` plus a 30 s timeout, so a closed tab
   cannot cancel a replay or undo half way. The UI re-reads the event log after an error (plan :59-60).
   Admit it: 0006 says no test exercises a client disconnect (0006:67-69).

8. **How does the UI avoid XSS from payloads?** (0006:64-66; `static_test.go:94`, `:107`)
   Payloads, actor, reason and errors are rendered with `textContent` through one `el()` helper that
   has an attribute allow-list and throws on anything else. `TestUISourceHasNoMarkupOrCodeSinks`
   scans the source for banned sinks and `TestElAttributeAllowList` pins the helper. CSP is the
   second line of defence.

9. **Why no auth, and why no SPA framework?** (0006:15-17, :23-26, :76-77)
   For one operator on one machine a token adds secret handling without stopping a local process
   that can already read it (author's reasoning in 0006, not in the plan). Authentication is out of
   scope in the plan (:63-64). A framework adds a build step for six views (also author's reasoning);
   the plan chose embedded plain HTML/JS (plan :25). Before exposing it beyond localhost: per-user
   authentication, TLS, a configured Host list, a CSRF/CORS re-review, a rate limit, and an
   append-only audit table (author's reasoning, 0006:84-87).

10. **How do you avoid showing an audit id that was never committed?** (`internal/admin/replay.go:115-119`, `:178-192`; `reportable.go:5-18`)
   The audit insert's `RETURNING id` fills `ActionID` before the commit, so the id exists in memory
   even if the commit then fails. `Outcome` is set only after the commit succeeds (replay.go:178-179,
   :192). Only success and the audited refusals (`ErrNotReplayable`; `ErrNotUndoable` and `ErrConflict`
   for undo) count as reportable. `ReplayReportable` and `UndoReportable` are shared by the CLI and the
   HTTP API (`cmd/admin/main.go:167`, `:178`; `internal/adminhttp/handlers.go:206`, `:226`). For any
   other error the handler drops the result body (`errors.go:117-119`), so the UI never sees an
   `action_id`. Tests: `TestDBBusy503` and `TestDBInternalErrorNotLeaked` assert that the error response
   carries no result (`handlers_db_test.go:430`, `:474`). After a commit error the commit may still
   have succeeded, so the operator checks `admin log <id>` (replay.go:118-119).

### Tradeoffs and limitations to admit openly

- No authentication: anyone with a shell or browser on this machine can read everything and replay
  or undo. `actor` is self-declared, so the audit is only as honest as what was typed (0006:76-77).
- No penetration test and no browser-based rebinding experiment; the security tests are
  handler-level (0006:78-80). The evidence is one run on 5 synthetic events, no read or action ran
  during worker activity (`phase7-results.md:49-50`).
- The detached-context behaviour has no test (0006:67-69).
- Bind is stricter than planned: `::1` and other 127.x addresses are refused, which may surprise an
  IPv6-only setup (0006:81-83, plan :107-109).
- A source scan for banned sinks is a heuristic, not a proof (author's reasoning); CSP is the backstop (0006:66).
- The console showed a 404 whose URL was not recorded; a missing favicon is a plausible but
  unverified cause (`phase7-results.md:44-45`).
- Before exposing it beyond localhost (author's reasoning, 0006:84-87): real per-user authentication,
  TLS, a Host list from configuration, a CSRF/CORS re-review, a rate limit, an audit table the writing
  role cannot alter.

### "Tell me about a bug you found"

"I automated a click-through of the UI with headless Edge, driving it over the DevTools protocol.
It found a real bug. After a successful undo the notice said the event status was 'now' the old
value, for example 'now done'. The cause was a semantics mismatch: the API's `UndoResult.Status` is
the inbox status before the undo (`internal/admin/undo.go:73`), and the UI printed it as the current
status. The fix prints 'was <status>, generation N; event status now undone', matching the CLI's
`FormatUndo` (`internal/adminhttp/static/app.js:316-321`, comment at :318). Lesson: a field name
that is true in one layer can mislead in another, and rendering real responses in a real browser
catches that where unit tests did not." Note for honesty: the click-through notes were in a scratch
area and are not evidence; the 7c commit message (`0b42f07`) records "29 checks, not evidence". The committed trace is that commit message,
the code comment and the fixed text.

### What I'd do next

- Real authentication with per-user identities, then an audit table the writing role cannot change
  (0006:84-87).
- A test for client disconnect during undo, and a browser-based rebinding check.
- Measure the timeline query before adding an index (Q3).
- Run the dashboard against live workers, since the evidence run stopped the worker first
  (`phase7-results.md:49-50`).

---

## Phase 8: CI that re-checks the claims

Sources: `docs/phase8-results.md` (8 CI runs; read with `gh` on 2026-11-20, `:3`),
`docs/decisions/0007-ci.md`, `docs/phase8-plan.md`, `.github/workflows/ci.yml`,
`scripts/ci-chaos-gate.sh`, `scripts/ci-chaos-gate-test.sh`, `internal/sim/check_db_test.go`.
Commits: 8a `0ca60ff`, 8b `b20348a`, CheckState test `446218e`. Commit-message claims are labelled as
such. The numbers below are CI numbers: a regression signal, not evidence.

### 30-second version

"Phases 1-7 produced evidence that I ran by hand on my machine. Phase 8 puts a version of those
checks in GitHub Actions so a later commit cannot quietly break them. The `test` job runs every Go
test with the Postgres tests switched on. The `chaos` job runs the crash and poison experiments
against RelayGuard, which must come out clean, and the same experiment against the deliberately
naive receiver, which must still report violations.

The point of the work was making sure green means something. The old workflow was green while,
as far as I can tell, every database test was skipped. So there is a guard for skips, a gate script
that reads the chaos RESULT line instead of trusting the exit code, and a negative control. Each guard
was shown to go red on a throwaway branch. That is how I found that nothing tested the checker itself.
Caveats: CI is a regression signal, not evidence: it runs on different hardware and a different Go
version from my local evidence, a green chaos run is one sample, and the naive run does not carry the `changelog_*` checks that the RelayGuard
runs do, so those two are not like-for-like."

### Evidence (from `docs/phase8-results.md`; CI runs, a regression signal, not evidence)

- Before Phase 8: run 44654164320 on `192baae` was green. `go test` ran without `-v` and without a
  database, so its log shows no skip lines. The skip is inferred from the workflow and from
  `internal/dbtest/dbtest.go:74` (`results:65-71`).
- 8a green, `0ca60ff`: 129 top-level `TestDB*` pass, 0 FAIL, 0 SKIP (`results:103`).
- Red proof 8a-skip: with `RELAYGUARD_DB_TESTS=1` removed, the "Go tests" step stayed green with 121
  top-level tests skipped (149 `--- SKIP` lines counting subtests) and only the "Skip guard" step went
  red (`results:167-172`).
- Red proof 8a-db: with `CrossOriginProtection` removed, `TestDBCrossSitePost403` failed, 128 pass and
  1 FAIL (`results:124-138`).
- 8b green, `b20348a` (`results:202-207`): R1 `RESULT target=relayguard seeds=3 failing_seeds=0
  violations=0 restarts=35 hard_kills=4`; R2 `seeds=1 ... violations=0`; N1 `RESULT target=naive
  seeds=3 failing_seeds=3 violations=60`; all three gates PASS. (N1 vs R1 is not like-for-like: only the
  RelayGuard runs carry `changelog_*` checks, `results:17-18`.)
- Red proof 8b-app (doubled credit): R1 `failing_seeds=3 violations=144`, GATE FAIL; the test job also
  went red with 31 failing top-level `TestDB*` (`results:246`, `:261-262`).
- Red proof 8b-checker (`CheckState` returns `nil, 0, nil`): test job green with 129 pass, R1 and R2
  green, N1 `violations=0` and `GATE FAIL (violations): chaos exit code was 0, expected 1`
  (`results:284`, `:289-294`).
- After the fix, `446218e`: 130 `TestDB*` pass, both jobs green (`results:313`). N1 gave
  `violations=62` there, versus 60 earlier (`results:327`, `:336-337`).
- Largest job was 69 s against a 1200 s timeout cap (`results:342`).
- Stated limits: runner `ubuntu-24.04`, Go 1.26.0 from `go.mod`, local runs used go1.27.4; kill timing is
  wall-clock; counts go in no results table (`results:11-15`). The branches are deleted and the runs
  are only in Actions history (`results:19-20`).

### Likely interview questions

1. **Your CI was green before. What did Phase 8 change?** (`results:65-71`; 0007:10-13)
   The workflow ran `go test ./...` with no database and no `RELAYGUARD_DB_TESTS`, so every `TestDB*`
   skipped itself (`dbtest.go:73-75`). I should be careful: that is inferred, because that run had no
   `-v` and its log has no skip lines. Now the `test` job has a Postgres 17 service, sets the flag, runs
   `-v`, and a guard step fails if the skip message appears or no `--- PASS: TestDB` line does
   (`ci.yml:61-77`).

2. **Why a guard script for skips? Doesn't a skipped test show up?** (`results:168-172`, `:341`)
   It looks green. In red proof 8a-skip the test step concluded success with 121 skipped top-level tests. Also, 8
   top-level `TestDB*` showed PASS in that run: they are table-driven parents whose subtests all
   skipped, and Go reports such a parent as PASS. So the guard greps for the skip message and not only
   for a PASS line. Lesson: count what ran, not what did not fail.

3. **Why not just fail CI on the chaos exit code?** (`ci-chaos-gate.sh:5-8`; 0007:14-16, :20)
   `chaos` exits 1 both for "violations found" and for `log.Fatal` (bad flag, missing secret, DB down).
   For the naive control exit 1 is the expected result, so exit 1 alone cannot tell "the checker saw
   the flaws" from "nothing ran". The gate also requires exactly one `RESULT target=<t>` line, the
   expected `seeds=`, and `failing_seeds=0 violations=0` (or `violations >= 1` for naive)
   (`ci-chaos-gate.sh:10-14`, `:43-46`, `:67-75`). I rejected adding an `-expect` flag to `chaos`
   because it would change the exit-code meaning earlier results docs rely on (0007:21-22).

4. **How do you know the gate itself works?** (`ci-chaos-gate-test.sh:2-4`, `:27`; `ci.yml:120-122`)
   It has a self-test run as the chaos job's first step, on canned logs in `scripts/testdata/ci-gate/`.
   Those logs are SYNTHETIC, and the script checks each starts with a `SYNTHETIC` line. Every failure
   case is asserted too, because a gate that cannot fail proves nothing. One case, a repeated
   `violations=` field where the last value would win, is rejected too: the gate fails on duplicate
   keys (`ci-chaos-gate.sh:49-60`; case at `ci-chaos-gate-test.sh:44`; also stated in the b20348a
   commit message).

5. **Why run the naive receiver in CI at all?** (0007:38-39; `ci.yml:168-170`)
   It is a negative control. If the checker were broken and always reported 0 violations, R1 and R2
   would stay green. N1 must report violations, so a blind checker turns it red. `cmd/naive` is unchanged.

6. **What did the red proofs show?** (0007:40-42; `results:19-20`)
   Each guard was made to fail on a throwaway `ci-red/*` branch: 8a-db and 8a-skip for the test job,
   8b-app and 8b-checker for the chaos job. They were pushed, then deleted with my OK, and never merged.
   Only the red run shows a guard can fail; a green run does not. The mutated lines are quoted in the
   results doc because the commits are unreachable and may be garbage-collected.

7. **Why can't you compare the CI numbers to your local results?** (`results:11-15`, `:336-337`)
   Different OS and Go version (GitHub `ubuntu-24.04` and go1.26.0, versus Windows and go1.27.4 locally),
   and the supervisor's kill timing is wall-clock. Across the three runs where R1 was green, restarts
   were 35, 32, 32 and hard_kills 4, 2, 2. So CI only asks "still clean, and the checker still sees the
   naive flaws". Also, N1 versus R1 is not like-for-like: the RelayGuard runs carry extra `changelog_*`
   checks and the naive run does not (`results:17-18`, `:222-223`).

8. **Is a green chaos run proof that there are no bugs?** (`results:16`; 0007:54-55)
   No. It is one sample of a randomized, timing-dependent run, with 3 crash seeds and 1 poison seed
   (0007:35-37). Failures are investigated and recorded, not retried until green (0007:27-29).

### Tradeoffs and limitations to admit openly

- CI numbers are a regression signal, not evidence, and not comparable to local runs (`results:11-15`).
- No `-race` in CI (plan Q7, `phase8-plan.md:147`), no Dependabot, so the SHA-pinned actions go stale
  until I bump them by hand (plan Q6, `:147`; 0007:58).
- Undo-all property runs (E4 from Phase 6) are not in CI; only crash seeds 1-3, poison seed 1 and
  naive seeds 1-3 are (plan Q4, `:146`; 0007:58-59).
- At the end of Phase 8, `TestDBCheckStateRules` had not been re-run as a CI red proof; it was only
  argued by reading (`results:331-332`). Closed in Final polish FP-d (2026-11-29): branch
  `ci-red/fp-checker` with the same no-op `CheckState` mutation, CI run 46304251715, caught in 1 of 1
  attempts: the test job failed at `TestDBCheckStateRules` only (all 9 subtests, the other 169
  top-level `TestDB*` passed) and the naive control's gate failed (docs/final-polish-results.md,
  "FP-d"). The `446218e` commit message's six local checker mutations are still not recorded in a
  results doc.
- Linux-only CI: a failure there would be a portability finding, not noise (0007:56-57).
- The "before" skip is inferred, not displayed in its log (`results:68-71`).
- The self-test uses synthetic logs, so it shows the gate logic works, not that real chaos output
  always has the shape the gate expects. The gate did parse the real RESULT lines in the 4 runs that
  had a chaos job (`results` sections 5-8), but that is a sample, not a guarantee.

### "Tell me about a bug you found"

"Phase 8 had a gap, found by deliberately breaking things. To check my chaos gate I made a throwaway
branch where `sim.CheckState`, the model check every chaos run ends with, returns `nil, 0, nil`. The
`test` job stayed green with 129 database tests passing, and R1 and R2 stayed green, because a checker
that reports nothing looks exactly like a correct system. Only the naive negative control went red: it
reported `violations=0` and the gate failed with 'chaos exit code was 0, expected 1'
(`results:284`, `:289-294`). The cause was that no Go test called `CheckState`, so the thing I relied on to
check correctness was itself untested (header comment, `check_db_test.go:3-10`). I added
`TestDBCheckStateRules`: each case changes either the stored rows or the expected state, asserts the
exact violations, and sits next to a clean positive control, so both a silent checker and an
everything-is-wrong checker fail (`check_db_test.go:6-10`). Later I pushed a red proof with the same
mutation (Final polish FP-d, CI run 46304251715): this time the test job failed at
`TestDBCheckStateRules`, all 9 subtests including the positive control, in 1 of 1 attempts
(docs/final-polish-results.md, "FP-d").
Lesson: the negative control was worth its cost in that one run, and a check that cannot fail is the
first thing to test."

### What I'd do next

- ~~Push a red proof for `TestDBCheckStateRules`~~ Done in Final polish FP-d (CI run 46304251715,
  docs/final-polish-results.md, "FP-d").
- Add Dependabot or a scheduled bump for the SHA pins (0007:58).
- Consider `-race` and the undo-all property run if job time allows (0007:58-59).
- Keep the CI-versus-local caveat in any future table; do not mix the numbers.

---

## Phase 9: transactional outbox, relay and idempotent sink

Sources: `docs/phase9-results.md` ("results" below; five local runs on a clean tree, commit `d3a1406`,
2026-11-26, plus CI runs), `results/phase9-*.md` (the five `-out` files), `docs/phase9-plan.md` ("plan",
including the 9a-9e implementation notes), `docs/decisions/0008-transactional-outbox.md` ("0008").
Commits: 9a `b341991`, 9b `5d7971b`, 9c `2ca19e1`, 9d `0a09383`, 9e `77e86a9`. Every run number below is
copied from `docs/phase9-results.md`. Statements marked "author's reasoning" are mine and were not tested.

### 30-second version

"Through Phase 8 the worker applied each webhook's effect to Postgres once in every chaos run so far (0
violations), but it sent nothing to the outside world. A real system also sends a welcome email or a receipt, and that call cannot be part of
the database transaction. Phase 9 writes an `outbox` row in the same transaction as the effect, so the
message exists if and only if the effect committed. A separate relay process sends the rows over HTTP with
an `Idempotency-Key` built from the event id and the message kind, retries with backoff, and marks them sent.

I do not claim exactly-once delivery. Delivery is at least once. What I measure is duplicate EFFECTS at a
consumer that honours the key, and raw deliveries are counted separately. In a 20-seed crash run the sink
recorded 1792 deliveries for 1526 effects and 0 violations; the naive receiver, which sends inline with no
key and never retries, got 780 violations and 255 duplicate effects on the same seeds. Caveats: the sink
is a synthetic one that honours keys, the naive sender has no retries so the gap does not isolate the
key, and the RelayGuard runs carry extra `changelog_*`/`outbox_*` checks and stricter `effect_*` rules that naive does not."

### What was built (short walkthrough)

- 9a: `outbox` table (migration 00007) and `outbox.Writer`; `app.Apply` enqueues inside the caller's
  savepoint after the last state write, so a stale, skipped, failed or fence-lost apply leaves no row
  (plan "Enqueue"; 0008 Decision). Key `rg:stripe:<event_id>:<kind>`; `UNIQUE (inbox_id, kind)` named
  `outbox_once`.
- 9b: `cmd/relay`, claim in its own committed statement (attempts+1, lease through `next_attempt_at`,
  `FOR NO KEY UPDATE SKIP LOCKED`), then an HTTP POST with no transaction or lock open. Retryable: no
  response, timeout, 5xx, 409, 429, 408. Other non-2xx, including 3xx, is permanent. Dead after 8 attempts.
  `internal/sink` is the SYNTHETIC consumer.
- 9c: harness flags (`-outbox`, `-supervise-relay`, sink fault rates, relay fault rates) and
  `internal/sim/outbox_check.go`, one violation kind per rule.
- 9d: a gated keyless send in `cmd/naive`, active only when `SINK_URL` is set (a written, approved exception to
  the "never change naive" rule; plan "Naive (Q1 = yes ...)").
- 9e: CI step R3 (outbox run, gated clean) and a red proof.

### Evidence (from `docs/phase9-results.md`; each run once, synthetic sink)

| Run | Seeds | violations | restarts / hard_kills | outbox_rows | raw_deliveries | effects | duplicates_absorbed |
|---|---|---|---|---|---|---|---|
| O1 crash+outbox (relayguard) | 1-20 | 0 | 343 / 121 | 1526 | 1792 | 1526 | 266 |
| O2 poison+outbox | 1-5 | 0 | 166 / 35 | 388 | 468 | 388 | 80 |
| O3 undo-all newest+outbox | 1-5 | 0 | 79 / 30 | 382 | 459 | 382 | 77 |
| O4 lost-ack only, no crashes | 1-5 | 0 | 0 / 0 | 395 | 438 | 395 | 43 |
| N9 naive+outbox flags | 1-20 | 780 (failing_seeds=20) | 276 / 15 | 0 | 1716 | 1716 | 0 |

(results "Summary"). O1 relay restarts / kills: 248 / 47. N9 kinds, my sums in results "N9":
`effect_duplicate` 255, `effect_missing` 104, `ledger_mismatch` 64, `wrong_balance` 156,
`wrong_grant_count` 172, `wrong_subscription_status` 28, `missing_subscription` 1.

Caveats that travel with these numbers (results "What these runs are, and are not" and "Comparison O1 vs N9"):

- The sink is synthetic and honours `Idempotency-Key`. "0 duplicates" means 0 duplicate effects
  (`effect_duplicate`); raw deliveries are measured and not judged.
- RelayGuard runs carry extra `changelog_*` and `outbox_*` checks and stricter `effect_*` rules
  (`effect_conflict`, `effect_missing` for subscription notices), so violation totals are not like-for-like
  with naive.
- Naive sends without a key and never retries, so the gap combines inbox dedupe, the outbox with retries
  and the key. It does not isolate the key.
- N9 kept O1's sink fault rates, a deliberate choice; with no retry, the fail rate hits naive as lost effects.
- Each run is one sample of a wall-clock-timed fault schedule.

CI signal for 9e (results "CI regression signal for 9e", not evidence, different hardware): main `77e86a9`,
R3 `seeds=2 failing_seeds=0 violations=0 ... duplicates_absorbed=42`; red proof branch `ci-red/9e-key`
(commit `e821ec3`), R3 `failing_seeds=2 violations=192 ... duplicates_absorbed=0`.

### Likely interview questions

1. **Why not send the email inside the transaction? Why not right after commit?**
   Inside: the connection and the row lock are held during network I/O, and a crash after the send still
   rolls the transaction back, so you get the duplicate anyway (plan "Relay", "Rejected"; 0008 option 1).
   After commit: author's reasoning, not tested: a crash between COMMIT and the send loses the message with
   nothing recorded that it is owed. Recording the intent durably in the same transaction is the outbox.

2. **Is this exactly-once?**
   No, and the docs say so. Delivery is at least once (crash after send, lost ack, lease expiry). With a
   stable key and a consumer that dedupes on it, the EFFECTS happen once. In O1 the sink saw 1792 raw
   deliveries for 1526 effects, 266 absorbed (results "O1"). The claim is "0 duplicate effects at a
   consumer that honours the key", never "0 duplicate deliveries".

3. **What if the provider has no idempotency keys?**
   Then the key does not help and duplicates reach the user. I did not measure that with a real provider.
   The closest thing I ran is naive: a keyless send, which gave `effect_duplicate` 255 over 20 seeds
   (results "N9"), but naive also never retries, so that is not a "relay without key" arm. No run here is
   that arm. Author's reasoning on mitigations, not built: look up by a business reference before sending,
   or accept at-least-once and make the message harmless to repeat.

4. **Why is the key event_id plus kind, not `outbox.id` or a random UUID?**
   `outbox.id` restarts after `RESTART IDENTITY`, and a real provider would then answer a new message with
   an old key's response (plan "Schema"; 0008 option 7). A UUID stored at enqueue would also be stable
   across retries and would work (author's reasoning, not tested); I preferred the business key because it
   is deterministic, readable in logs, and the same whenever the same (event, kind) is enqueued again. What
   fails is a key generated per attempt: the consumer cannot recognise a resend, which is exactly what the
   CI red proof did. There is no generation in the key because at most one apply per inbox row is ever committed
   (replay takes only dead/stale rows, undone is terminal); if replay of done events were ever allowed, the
   key must be revisited (0008 Decision).

5. **Key TTL versus your retry window?**
   Real providers expire keys. My sink never does, so a resend after a long outage is not tested
   (results "Comparison", last caveat). Author's reasoning: while the relay runs, eight attempts with
   1s-60s backoff (cmd/relay/main.go:443-452) keep the retry window to minutes, but a relay outage
   stretches it without limit, and I never compared any bound to a real provider's TTL (0008 Consequences).

6. **Why is mark-sent not fenced by the claim token but failure updates are?**
   A 2xx is a fact that the message was delivered. If a stale relay saw it, recording it is correct, and a
   second send under the same key is harmless (`TestDBRelayStaleSuccessStillMarksSent`). A failure update
   from a stale relay would reschedule or kill a row somebody else owns, so it is fenced on
   `attempts=<token> AND status='pending'` (`TestDBRelayStaleFailureFenced`). Both updates keep a
   `status='pending'` guard (0008 Decision).

7. **Walk me through a relay crash right after the send.**
   The relay claimed the row (attempts becomes 1, lease set), POSTed with the key, the sink recorded the
   effect, the relay died before mark-sent. When the lease expires another claim sends the same key and the
   same stored payload bytes; the sink answers 200 as a replay and nothing new is recorded; the row is
   marked sent with attempts 2. `TestDBRelayCrashAfterSendResendsSameKey` pins this (sink raw 2, effects 1,
   attempts 2, plan 9b). O4 is the crash-free version: lost acks only, `duplicates_absorbed=43`, and the
   per-seed lost-ack counts 9, 11, 9, 9, 5 sum to 43 (results "O4").

8. **A customer was emailed, then an admin undid the event. What happens?**
   Nothing is unsent. Undo reverts `change_log` images and leaves the outbox and the consumer alone
   (plan Q3, compensation out of scope; `TestDBUndoLeavesOutboxUntouched`). So the customer can hold a
   message about a state that no longer exists. O3 ran `undone=382` with `undo_refusals=0` and 0
   violations, and the checker snapshots outbox rows and sink effects before the undo phase and compares
   after (results "O3"; the kind `undo_outbox_changed` fired 0 times). Compensation is a later item.
   - 2026-11-30: compensation has since been added, so this answer describes the Phase 9 state; see docs/undo-compensation-results.md and docs/decisions/0011-undo-compensation.md.

9. **Is the naive comparison fair?**
   Not fully, and I say so wherever I show it: the sink is synthetic and honours keys, naive is keyless and
   never retries (a sink 503 becomes `effect_missing`, a lost ack causes no resend), and only RelayGuard
   carries the `changelog_*`/`outbox_*` checks and the stricter `effect_*` rules. Naive's `effect_missing` also overlaps its state
   violations, so compare kinds, not totals (results "Comparison O1 vs N9"). What it does show is that the
   checker detects duplicates and lost effects when they exist.

10. **How do you know the checker catches a duplicate?**
    Three ways, all partial. `TestDBCheckOutboxSinkSide` gives the RelayGuard checker a resend under a
    fresh key and expects `effect_duplicate`. The CI red proof, where I mutated the relay to send
    `stored key + ":" + UnixNano`, turned R3 red with `violations=192`, effect_duplicate 14 and 15 and
    effect_missing 81 and 82 on the two seeds (results "CI regression signal"); it is a CI sample, not
    evidence. N9 produced `effect_duplicate` 255, but through the naive checker (`CheckNaiveEffects`), a
    separate function with the same grouping rule, so it shows that checker works, not RelayGuard's.

11. **Several relays? Ordering? Polling vs LISTEN/NOTIFY vs CDC?**
    `SKIP LOCKED` in the claim is what would let several relays run; I only ran one supervised relay and
    did not test several (docs/phase9-plan.md "Likely interview questions" puts it in Phase 10;
    docs/ROADMAP.md Phase 10 lists multiple workers only). Ordering across messages is not provided. Polling
    was chosen; NOTIFY is not durable so polling would remain the backstop, and CDC adds a connector to
    run (0008 options 4-5; the reasons are the author's).

### Lessons and bugs worth telling

- **Stale token matched again (9b review).** `deadLetterCrashed` records `attempts = 8` on a row claimed
  at attempt 9 (cmd/relay/main.go:272-279), so a relay stalled on its claim-8 token matches the dead row
  again; and because mark-sent is unfenced, a newer claim's token still matches a row that a stale relay
  already marked sent. The `status='pending'` guard in the failure update (cmd/relay/main.go:423) was
  untested. Two tests were added (`TestDBRelayStaleFailureAfterDeadIgnored`,
  `TestDBRelayStaleFailureAfterSentIgnored`, cmd/relay/relay_db_test.go:568-638). Dropping that guard fails
  both (plan 9b note): after dead, the dead row's `last_error` is silently overwritten (:597), so the guard
  is the only protection there; after sent, the update is rejected by the `outbox_check` constraint
  `(status = 'sent') = (sent_at IS NOT NULL)` (:633), a second, louder defence. Lesson: a fence token is
  not the only defence, and each guard needs a test that fails without it.
- **No transaction or lock during HTTP.** The claim commits before the send; `TestDBRelayHoldsNoLockDuringSend`
  pins it.
- **`url.Error` leaked `SINK_URL`.** Go's error text includes the URL, so a path or query could land in
  `last_error` and logs. The error is stripped, with a test (plan 9b note). A secret in a URL is a leak path
  even when nothing logs it on purpose.
- **9c smoke 1 produced one `outbox_dead`.** With the relay sharing the worker's fault rates, one violation
  appeared; the implementer reported it as `outbox_dead` on a receipt after 8 attempts ending in a 503, from
  a DB look that was not saved (plan 9c note). I could have weakened the checker. I kept `outbox_dead` a
  violation and lightened the relay's faults instead (`-relay-crash-rate 0.05`, `-relay-kill-interval 5s`).
  The consequence I state openly: a clean O1 is consistent with dead being rare under this load, not proof
  that it cannot happen (results "Limitations").
- **Why `-v` in CI R3.** With more than one seed, chaos prints violation kinds only in verbose mode, so
  without `-v` a red R3 would not show `effect_duplicate` (plan 9e note).
- **O4: the number of absorbed resends equals the number of lost acks** in the crash-free run (43 = 43).
  In O1 lost acks sum to 200, and the other 66 absorbed resends are attributed, by elimination and not
  measured, to relay crashes, kills or lease expiry (results "Comparison").
- **O2's poison check is weak by construction.** `test.poison` maps to no message kind, so a poison event
  could not produce a message even if applied. O2 shows the dead-letter path emits nothing; it does not
  test that dead-lettering stops a message that would otherwise be sent (results "O2").

### Tradeoffs and limitations to admit openly

- One run per configuration; fault timing is wall-clock, so counts vary (results "Limitations").
- Synthetic in-process sink: no real network, TLS, provider behaviour or key TTL.
- O1 used lighter relay faults than the worker (0.05 / 5s versus 0.1 / 2s).
- A key/body mismatch at the sink is attributed by the body's event_id/kind and not flagged separately
  (user decision, plan 9c note; candidate under `effect_conflict`); since Final polish FP-b flagged as
  `effect_key_mismatch`, see "Final polish" below.
- The subscription-notice expectation comes from the system's own inbox status (circular), cross-checked
  against the model only for each subscription's last event; weaker than the welcome/receipt checks.
- A row can be dead although the sink holds the effect (lost ack on the final attempt); the checker
  reports `outbox_dead`, not "not delivered" (0008 Consequences).
- Undo cannot unsend; sent rows are never deleted (plan Q10); one more process and a second lease to tune
  against the send timeout (0008).
- N9 does not separate `-dup` redeliveries from crashes as the source of duplicates (results "Limitations").
- CI R3's gate does not require outbox fields in the RESULT line, so dropping `-outbox` would go unnoticed
  (plan 9e note, open nit); since Final polish FP-a the gate requires them, see "Final polish" below.

### "Tell me about a bug you found"

"In the Phase 9 relay review, the failure path looked protected by the claim token, which carries the
attempt number. The reviewer found two ways an old token matches again: dead-lettering a crashed row writes
the attempt count back down from 9 to 8, and an unfenced mark-sent leaves the newer claim's token matching a
row that is already sent. What stopped a stale relay from rewriting such a row was a `status='pending'`
condition that no test touched. It was a test gap, not a failure seen in a run. I added two tests, one for a
stale failure after dead and one after sent, and dropping that condition fails both: the dead row gets
silently overwritten, and the sent row is saved only by a CHECK constraint that turns the update into an
error. The lesson I took away is that I tested the fence and not the second guard behind it."

### What I'd do next

- Compensation for undo (a follow-up message), which the plan defers (plan Q3).
- ~~Flag a key/body mismatch at the sink under `effect_conflict`~~ Done in Final polish FP-b as its own kind
  `effect_key_mismatch` (docs/final-polish-results.md, "FP-b").
- ~~Make R3's gate require the outbox fields~~ Done in Final polish FP-a (docs/final-polish-results.md, "FP-a").
- A "relay without key" arm, so the key's effect is isolated, and a sink with key expiry to test the TTL
  question (author's reasoning; neither exists today).
- Several relays against `SKIP LOCKED` (plan question list: Phase 10; not yet in docs/ROADMAP.md). Phase 10 ran
  this once, in the harness only (C4, below).

## Phase 10: horizontal workers, concurrency proofs and open-loop load

Sources: `docs/phase10-results.md` ("results" below; local runs on a clean tree, commit `15b5157`, 2026-11-28
local, plus the "CI (10d)" section), `results/phase10-*.md`, `docs/phase10-plan.md` ("plan", including the 10a,
10b and 10d notes and the approved Q1-Q9), `docs/decisions/0009-concurrent-workers-lock-order.md` ("0009"),
`docs/decisions/0010-horizontal-workers-and-load.md` ("0010"), and the code: `internal/sim/supervise.go`,
`cmd/worker/concurrency_db_test.go`, `internal/loadgen/openloop.go`, `.github/workflows/ci.yml`. Every run number
below is copied from the results doc. Statements marked "author's reasoning" are mine and were not tested.
All data is synthetic seeded history, on one laptop (AC power, Postgres in Docker Desktop); nothing here
describes other hardware.

### 30-second version

"Through Phase 9 every proof ran with one worker. Phase 10 asks two questions: is every effect still applied once
with several worker processes under crashes, and how fast does it go. I did not add per-customer queues. The
workers share one database and rely on row locks taken in a fixed order, which I wrote down as a decision
record and pinned with a barrier test that forces two workers into the same customer at the same time. The chaos
harness now runs N worker and M relay processes with disjoint fault seeds. With 4 workers over 20 seeds with
crashes: 0 violations, 370 restarts, 127 hard kills. For load I wrote an open-loop generator in Go, so a slow
server cannot hide queueing delay by slowing the sender. Drain throughput on this laptop went from a median of
196.47 events/s with 1 worker to 633.26 with 8: it rises, but sub-linearly, and I did not measure what limits it.
One result surprised me: at 407 events/s, 80% of the 4-worker drain median, the backlog grew in 2 of 3 runs. I
report it and list what I did not test. Caveats: synthetic data, one laptop, a few samples per row, naive is not
in the load numbers, and the latency I report excludes the time inside the apply transaction."

### What was built (short walkthrough)

- 10a: `cmd/chaos -workers N -relays M` (default 1, at most 8 each; `MaxSupervisors`, `internal/sim/supervise.go`)
  supervises N worker and M relay processes. The RESULT line gains `workers=`/`relays=` only above 1, so the
  single-process gates stay valid (plan 10a; 0010 Decision).
- 10b: no production change. Three DB tests in `cmd/worker/concurrency_db_test.go` and the lock-order argument
  in 0009 (also a comment at `app.Apply`).
- 10c: `cmd/loadgen` with `drain` (L1) and `rate` (L2) modes, `scripts/hw-info.ps1`, open-loop and percentile
  unit tests (`internal/loadgen/loadgen_test.go`).
- 10d: CI step R4, three workers on a hot-customer history, seeds 1-8, gated clean, plus a red proof.
- 10e: the evidence run and docs (results, 0010).

### Evidence (from `docs/phase10-results.md`; synthetic data, one laptop, small samples)

| Run | Seeds | failing_seeds | violations | restarts / hard_kills |
|---|---|---|---|---|
| C1 crash, 4 workers | 1-20 | 0 | 0 | 370 / 127 |
| C2 hot customer (2 customers, up to 20 invoices), 4 workers | 1-10 | 0 | 0 | 104 / 57 |
| C3a poison 2, 4 workers | 1-5 | 0 | 0 | 228 / 83 |
| C3b poison 2, 1 worker | 1-5 | 0 | 0 | 146 / 19 |
| C4 outbox, 2 relays | 1-5 | 0 | 0 | 79 / 25 (relay 80 / 18) |

(results "Summary: chaos runs"). C4 also had `outbox_rows=390 raw_deliveries=468 effects=390
duplicates_absorbed=78`.

L1 drain, K=2000, 3 repeats per N (results "L1"; medians and speedups are computed in the results doc):

| N | events_per_sec runs 1, 2, 3 | median | speedup vs N=1 | conn_peak |
|---|---|---|---|---|
| 1 | 215.74, 196.47, 168.18 | 196.47 | 1.000 | 3 |
| 2 | 384.85, 387.64, 334.92 | 384.85 | 1.959 | 4 |
| 4 | 493.98, 508.42, 661.66 | 508.42 | 2.588 | 6 |
| 8 | 642.42, 633.26, 567.63 | 633.26 | 3.223 | 10 |

All 12 runs: processed=2000, dead=0, `deadlocks_before=0`, `deadlocks_after=0`.

L2 open-loop, 4 workers, 10 s warm-up, 60 s measured (results "L2"). Rates are derived from the L1 N=4 median:
254 (50%) and 407 (80%).

| Rate | backlog_end, repeats 1 / 2 / 3 | db p99 (ms), repeats 1 / 2 / 3 |
|---|---|---|
| 254 | 72 / 41 / 1 | 411.768 / 409.023 / 150.329 |
| 407 | 2981 / 5 / 4083 | 10044.637 / 352.183 / 14520.874 |

Client ack latency stayed at 1.293 to 1.822 ms p50 and 2.560 to 5.311 ms p99 in all six runs.

CI (results "CI (10d)", logs of two Actions runs, not evidence by the clean-tree rule): main `a535f24`, run
46204268639, R4 `RESULT target=relayguard seeds=8 failing_seeds=0 violations=0 restarts=71 hard_kills=30
workers=3`. Red proof branch `ci-red/10d-lostupdate`, commit `f8e2868`, run 46205004870: R4
`failing_seeds=4 violations=15`, R1 to R3 passed, and the test job failed `TestDBConcurrentWorkersHotCustomer`
and `TestDBChainIdOrderMatchesCommitOrder`. R4 caught it in 1 of 1 attempts; that is one run, not a detection rate.

Caveats that travel with these numbers (results "What these runs are, and are not", L1, L2):

- Synthetic seeded history, one laptop, 3 samples per L1/L2 row. "On this machine" only.
- Naive is not in any load number (Q5).
- Kill and crash rates are per process (Q3): `-workers 4` means about four times the total faults of one worker.
- Latency (`db_*`) is `processed_at - received_at`; both default to `now()`, the transaction START time, so it
  excludes the apply time inside the processing transaction (Q7). L1's end time is `max(processed_at)`, so the
  last transaction's apply time is also excluded.
- relayguard runs carry extra `changelog_*` checks (C4 also `outbox_*`/`effect_*`).
- Each chaos run is one sample of a wall-clock-timed fault schedule; a pass is not proof of no bugs.

### Likely interview questions

1. **Why not serialize per customer? What keeps the result correct without it?**
   Per-entity queues and advisory locks were rejected in the plan: slower, and the row locks already give the
   guarantee (plan "Design"; 0009 options 1-2). Three existing mechanisms carry it: credits commute and the
   balance update is serialized by `addCredits`'s `FOR NO KEY UPDATE` row lock, subscriptions keep only the newest
   event through a `last_event_created` guard, and a subscription inserted by another worker between the pre-read
   and the upsert fails the apply with `ErrConcurrentInsert` and is retried (0009 Decision). The price, as the
   author's reasoning in 0009, is that two invoices for one customer still commit one after the other, so
   throughput stops scaling on hot rows. I did not measure that: L1 uses 200 customers, so it says nothing about a
   hot-customer load (results "L1").

2. **Walk me through the lock order. Why can't it deadlock, and how did you check?**
   A worker's transaction can wait at two points: its own inbox row (`FOR NO KEY UPDATE`, taken first, holding
   nothing yet), and then one entity row. After it holds the entity row it only inserts change_log and outbox rows
   whose unique keys are per event, then updates its own inbox row, so it never waits again. Every chain of
   waits therefore ends at a worker that is running, and there is no cycle (0009 "Lock-order argument"). What
   breaks it is `FOR UPDATE` in `addCredits`: it conflicts with the other worker's `KEY SHARE` from the grant
   insert's foreign key, and two workers paying the same customer deadlock; that is why it is
   `FOR NO KEY UPDATE`. I state the limits: it is reasoning, the tests support it and do not prove it, it covers
   worker-versus-worker for the four handled event types as the code stands, and admin transactions (undo, replay,
   preview) have their own tests. A future statement that waits after the entity lock would invalidate it
   (0009 "Scope of the argument", "Consequences").

3. **Why is a DB test the deterministic proof, while the chaos run R4 is only probabilistic?**
   `TestDBConcurrentWorkersHotCustomer` starts 8 real workers on 2 customers and uses an `AfterGrant` hook to pair
   two same-customer applies after their grant inserts, so both hold `KEY SHARE` and neither holds the row lock:
   the precondition of both the deadlock and the lost update. Contention is checked, not assumed: at least 10
   rendezvous, and at least one worker seen in a `Lock` wait in `pg_stat_activity` (0009 Tests). Chaos only hits the
   race when the wall-clock fault schedule and the worker timing happen to line up. In the plan's local smoke
   (not evidence) a lock-only mutation was caught in 1 of 3 plain runs and 3 of 5 hot runs, which is why R4 uses the
   hot config and seeds 1-8 instead of 1-2 (plan 10d note). The CI red proof used a different, stronger mutation, 10b mutation (a), a
   real lost update (plan 10d note). In CI the red proof was caught in 1 of 1 attempts. I would
   not call that a detection rate. The barrier test is what makes the claim; R4 is supporting evidence.

4. **What is coordinated omission, and why open-loop?**
   A closed loop sends the next request after the reply to the last. When the server slows down, the sender slows
   down with it, so the long waits are never recorded. The open-loop scheduler in `internal/loadgen/openloop.go`
   sends request i at its intended time `start + i*interval` regardless of replies, and latency is the ack time
   minus the INTENDED time. Unit tests pin it: `TestOpenLoopSlowServerDoesNotReduceSends` and
   `TestOpenLoopLatencyCountsFromIntendedTime`; warm-up is sent but excluded (`TestOpenLoopWarmupExcluded`). In
   L2 the acks stayed fast (1.293 to 1.822 ms p50), so the backlog growth at 407/s was in processing, not the send
   path; the per-second backlog sample shows it (0010 Decision; results "L2"). I cannot claim the open loop is what
   revealed it.

5. **Why do the load numbers measure on the DB clock, and what does that leave out?**
   `processed_at - received_at` uses one clock, the DB's. But both are set by `now()`, which is the
   transaction start time. So the interval is the wait until the worker's processing transaction starts, and it
   excludes the apply time inside it. Making `processed_at` a `clock_timestamp()` would be a behaviour change, so
   the plan chose to report the caveat instead (Q7). The 500 ms sleep after an empty claim (Q2, unchanged) is also a
   latency floor when the queue is empty; I did not measure it separately and the `db_*` percentiles at 254/s may
   include part of it (results "What these runs are, and are not").

6. **Why disjoint fault seeds, and why spaced 5000 apart?**
   Each worker process draws its crash faults from `FAULT_SEED`. If two processes shared an offset, their Nth
   starts would get the same `FAULT_SEED` and draw the same fault sequence, so the faults would not be independent
   (author's reasoning; the code only guarantees the streams are disjoint, `SeedSpacing` comment in
   `internal/sim/supervise.go`). Worker i uses offset `i*5000`, relay j `50000 + j*5000`, and
   index 0 keeps the old offsets so one-worker runs and CI are unchanged (`WorkerSeedOffset`,
   `RelaySeedOffsetFor` in `internal/sim/supervise.go`). The plan first said 1000, and the lead changed it before
   implementation: one supervisor lives for the whole run and Phase 9 O1 already had 343 worker restarts in 20
   seeds, so a 1000-start guard could abort a long run. A supervisor stops at 4999 starts (`MaxStartsPerSupervisor`) and
   chaos then fails the run, so no stream reaches the next offset (plan 10a; 0010 Decision).

7. **How well does it scale?**
   Sub-linearly on this laptop: L1 medians 196.47, 384.85, 508.42 and 633.26 events/s for N=1, 2, 4, 8, which is
   speedups of 1.959, 2.588 and 3.223 (computed). The three samples per row are noisy: N=4 spans 493.98 to 661.66, and
   I did not investigate the spread. I do not know what limits it. Postgres, the Docker VM and the per-event
   transaction are untested candidates, and the loadgen and the receiver compete for the same CPUs (results
   "L1"). I will not say "hot rows": L1 uses 200 customers with up to 3 invoices, so per-customer contention is low
   (results "L1"; 0010 Consequences).

8. **L2 at 80% of capacity failed to hold. What does that tell you?**
   At 254/s all three runs kept a small backlog. At 407/s the backlog grew in 2 of 3 (`backlog_end` 2981 and 4083,
   db p99 10044.637 ms and 14520.874 ms) and stayed small in the third (`backlog_end` 5). So "80% of the N=4 drain
   median" was above what the system sustained in some runs. L1 preloads the events before the workers start; L2
   inserts through the receiver while processing, and the L1 N=4 values themselves span 493.98 to 661.66. After
   the last send the backlog drained at about 300/s, below every L1 N=4 value, so receiver competition alone
   does not explain it. The cause was not investigated. Not tested: receiver or loadgen CPU competition, the Docker
   VM, Postgres checkpointing, and inbox size (about 28.5k rows at the end of an L2 run, computed as 407/s x 70 s,
   versus 2k in L1) and its effect on the claim query. Client ack latency stayed at 1.293 to 1.822 ms p50 even when
   the backlog grew, so the receiver's acknowledgement path was not what slowed; the queue shows in the processing
   wait. The lesson is to publish the run that contradicts the tidy story and list what was not ruled out.

9. **Does more kill/crash rate with more workers change how to read the chaos results?**
   Yes. The rates apply to each supervised process, so `-workers 4` gives about four times the total faults (Q3),
   and `hard_kills` is not comparable across rows. In C3 the 4-worker poison seeds took 9.416 to 9.661 s against
   10.921 to 12.686 s for 1 worker, one sample each, with different total kill rates. I report that as observed;
   it is not a claim that more workers unblock poison events (results "C3").

10. **Why is naive not in the load numbers?**
    Naive applies inline, does far less work and is incorrect under faults, so a throughput comparison would
    mislead (Q5, plan "Naive comparison"). Its correctness comparison is in the earlier phases.

11. **Did running two relays need new code?**
    No. The relay already claims with `FOR NO KEY UPDATE SKIP LOCKED` and fences its writes, so C4 is a harness
    run only (plan Q4; 0010 option 5). With `-relays 2`, seeds 1-5: 0 violations, `effects=390` equal to
    `outbox_rows=390`, `duplicates_absorbed=78`. Seed 2 took 29.004 s against 6.627 to 11.164 s for the other
    four; not investigated (results "C4"). It is five seeds, one run.

### Lessons and bugs worth telling

- **A DB-level deadlock detector cannot see a Go-channel wait.** In the 10b mutation (b), `FOR UPDATE` in
  `addCredits`, the first versions of the tests hung instead of failing, because part of the wait was a Go-channel
  wait in the test, which Postgres' deadlock detector cannot see (plan 10b note). The fix was deadlines: 30 s for the hot test's workers
  and 5 s for the held apply in `TestDBChainIdOrderMatchesCommitOrder` (plan 10b note).
- **A mutation only counts if it fails a named test.** For 10b the four mutations each fail a
  specific test (plan 10b note). One needed care: the hot test claims its subscription events far apart (newest
  first, oldest last) so that removing the `last_event_created` guard fails deterministically. The side effect: it
  tests the guard inside a concurrent run, not subscription lock contention, and the insert race has its own
  test (0009 Tests).
- **Choosing the CI red proof.** The plan's first idea was a lock-only mutation, but the update stays atomic
  there, so only the change_log chain check could catch it, and that was untested. I used mutation (a), a real lost
  update with a recorded 20/20 failure of the hot test, and recorded each attempt instead of fishing for a red run
  (plan 10d note).
- **R4's seed count came from a catch rate.** The plan said seeds 1-2; local smokes suggested roughly 0.3 catches per
  seed with the weaker lock-only mutation (3 of 10 hot seed-runs, a small sample; the CI runner has fewer cores), about 51% for 2 seeds and 94% for 8, so R4 runs seeds 1-8 (plan 10d
  note).
- **Per-process fault rates.** Easy to miss: the totals scale with N, so I wrote it into every results table (Q3).
- **Connection count.** The loadgen's `conn_estimate` (an upper bound) exceeds `max_connections=100` for N=4 and
  N=8, but the measured `conn_peak` was 3, 4, 6 and 10 in L1 and 17 to 18 in L2 (results "L1", "L2"). I report the
  measured value and keep the estimate as a warning (the loadgen prints a WARNING when the estimate exceeds
  `max_connections`, `cmd/loadgen/main.go:222`).

### Tradeoffs and limitations to admit openly

- Synthetic seeded data on one laptop, 3 samples per load row; no claim about other hardware.
- The L1 speedup is sub-linear and I did not measure what limits it.
- L2 at 407/s grew a backlog in 2 of 3 runs, with the cause not investigated; the sustainable rate is not pinned.
- Latency excludes the apply time inside the transaction (Q7), and may include part of the 500 ms idle poll (Q2)
  that I did not separate.
- `deadlocks_after` is read after a fixed 2 s wait, so a deadlock in the last moments could be missed (results
  "What these runs are, and are not").
- The lock-order argument is reasoning, scoped to worker-versus-worker; the tests support it and do not prove it
  for every interleaving (0009).
- The CI red proof is one run (1 of 1 attempts). R4 runs without `-v`, so its log does not show violation kinds
  (results "CI (10d)").
- Per-process fault rates make chaos totals incomparable across worker counts.
- Not done: undo or admin actions under concurrent load (Q8), naive under load (Q5), LISTEN/NOTIFY or a shorter
  poll (Q2) (0010 Consequences "Not done").

### "Tell me about a bug you found"

"I did not find a production bug in Phase 10, so this is a test bug. To show that `FOR UPDATE` in `addCredits`
would deadlock under several workers, I mutated it and ran my new concurrency tests. They hung instead of
failing. Part of the wait was in the test's Go code, a channel, and Postgres' deadlock detector only sees its own
locks, so nothing was ever reported. A test that hangs on the bug it is meant to catch is a test that
cannot fail cleanly. I added deadlines, 30 s for the hot test's workers and 5 s for the held apply in the
commit-order test, reran the mutation 20 times per test, and each run failed at the same line (hot test :481, the
deadlock-count check; commit-order test :698, the held apply's 5 s lock deadline). The
lesson is to prove a test can fail the way you claim, and that a timeout is part of the test."

### What I'd do next

- Find what limits L1 scaling, and why L2 at 407/s was not sustainable in 2 of 3 runs, by changing one thing at a
  time (author's reasoning; the untested candidates are listed above and in results "L2").
- Measure the 500 ms idle-poll floor separately (Q2 left it unchanged and unmeasured).
- Consider `clock_timestamp()` for `processed_at` so latency includes apply time (Q7 deferred it as a behaviour
  change).
- Run undo or admin actions under concurrent load (Q8 left it out of scope).
- Repeat the CI red proof to get a rate rather than one run (author's reasoning; not planned).

## Resume bullets

Every number below is copied from a committed results doc; the citation after each bullet is `file:line` of the
line that holds it. All runs are seeded, synthetic property runs on one laptop (hardware: `docs/phase10-results.md:17`,
Intel i7-12700H, 15.7 GiB RAM at `:18`, Postgres in Docker Desktop at `:39`), not production traffic. Comparisons between
the baseline and RelayGuard are not like-for-like (the caveat is inside each bullet that makes one).

- Built a crash-safe webhook processor in Go and Postgres (inbox table, leased claims, fenced transactional apply)
  and a chaos harness that kills and restarts workers mid-transaction. In one 20-seed run with crashes,
  duplicates and reordering, the deliberately naive baseline failed 20 of 20 seeds with 402 invariant violations;
  RelayGuard had 0 violations over the same 20 seeds (257 restarts, 36 hard kills). Caveat: RelayGuard runs also
  carry extra `changelog_*` checks the baseline does not, so the 402 versus 0 is not a like-for-like count of the
  same checker. [`docs/phase6-results.md:294` (naive 402), `:99` (RelayGuard 0, 257, 36), `:311-315` (caveat)]
- Added a transactional outbox, a relay and an idempotent sink. In a 20-seed crash run, 1526 outbox rows produced
  1526 effects with 0 violations, while the sink absorbed 266 duplicate deliveries (1792 raw deliveries). The
  keyless naive sender over the same 20 seeds had 780 violations, 255 of them `effect_duplicate`. Caveats: the
  sink is a synthetic in-process one that always honours the idempotency key; RelayGuard is held to extra
  `changelog_*`, `outbox_*` and stricter `effect_*` checks, so 780 versus 0 is not like-for-like; each run is one
  sample of a timed fault schedule. [`docs/phase9-results.md:71` (O1), `:138` (N9 RESULT), `:145` (255
  effect_duplicate, my sums of the per-seed values), `:40` and `:42-44` (caveats)]
- Ran the chaos harness against 4 concurrent worker processes: 20 seeds with crashes, 0 violations, 370 restarts,
  127 hard kills. Caveat: the crash and kill rates apply to each supervised process, so hard-kill counts are not
  comparable across worker counts, and the run is one sample of a timed fault schedule, not proof of no bugs.
  [`docs/phase10-results.md:110` (C1), `:78-79` and `:81` (caveats)]
- Wrote a load generator in Go (open-loop rate mode plus a drain mode) and measured drain throughput on one laptop: median 196.47 events/s with
  1 worker and 633.26 with 8 (3 samples per row, 2000 events each). The speedup is sub-linear (3.223x), and I did
  not determine what limits it. Caveats: the samples are noisy (N=4 ranged from 493.98 to 661.66) and the numbers
  describe this machine only. [`docs/phase10-results.md:217` (N=1), `:220` (N=8 and 3.223), `:219` (N=4 range),
  `:176` (2000 events), `:223-225` (noisy, sub-linear, cause not investigated), `:17` (hardware)]
- Built a GitHub Actions CI that runs the DB tests and short chaos smokes, and showed with deliberate mutations
  that it goes red: an
  app mutation made the RelayGuard crash gate fail with `failing_seeds=3 violations=144`; a lost-update mutation
  made the 3-worker gate fail with `failing_seeds=4 violations=15` and two `cmd/worker` tests fail; a no-op
  checker mutation was caught by `TestDBCheckStateRules` (a test added after an earlier red proof showed that
  no test caught it) and by the naive control's `GATE FAIL`. Each red proof is one run ("1 of 1"), not a
  detection rate. [`docs/phase8-results.md:48` (144), `:49` (no-op, test job green then), `docs/phase10-results.md:327`
  and `:331-333` (lost update, 1 of 1), `docs/final-polish-results.md:199-200` and `:235-236` (no-op caught now)]

## Final polish: closing the deferred items

Sources: `docs/final-polish-plan.md` ("plan"), `docs/final-polish-results.md` ("results"),
`docs/decisions/0007-ci.md`, `docs/decisions/0008-transactional-outbox.md` ("0008"), `docs/phase9-plan.md`, and
the code in `internal/sim/outbox_check.go` and `scripts/ci-chaos-gate.sh`. Statements marked "author's
reasoning" are mine and were not tested. Nothing in this phase is a measured experiment (results `:7`); CI runs are
a regression signal, not evidence.

### 30-second version

"After the main phases I closed the gaps I had written down as deferred. The chaos checker did not compare an
idempotency key with the message body it carried, so I added a separate violation kind for it, showed with a
local mutation that it fires, and found in CI that one of my own DB tests needed updating. The CI gate used to
parse only the violation counts, so a run that silently dropped `-outbox` or ran one worker would still pass;
now it requires those fields. I re-ran a red proof I had only argued by reading: with the checker made a
no-op, `TestDBCheckStateRules` now fails in CI, and so does the naive control. I checked that the action pins
were already current. I left undo compensation out on purpose and say so. There is also a demo script and a
GIF, which are an illustration, not evidence."

### Likely questions

**Why a new violation kind, `effect_key_mismatch`, instead of reporting under `effect_conflict`?**
"`effect_conflict` already means the sink saw the same key with two different bodies. A key that does not match
its own body is a different fault. Rules that report the same kind can mask each other, so the checker gives
each rule its own kind (`internal/sim/outbox_check.go:17-19`, `:52-57`). My Phase 9 note had said the flag would go under
`effect_conflict` (`docs/phase9-plan.md:196-198`); in the Final polish plan I made it a question and the user
confirmed the new kind (plan `:135-136`, `:3`). Before the rule, the bug showed up only indirectly, as
`effect_duplicate` and `effect_missing` (results `:94-95`). With it, the same mutation reports
`effect_key_mismatch=104` next to `effect_duplicate=15` and `effect_missing=80` for seed 1 (results `:119`)."

**Why is the check in the checker and not the sink?**
"The plan keeps the sink answering 200, because a real provider does not know our key format, and it rejected
having the sink answer 422 (plan `:48`). So the checker is where the check lives (results `:93-94`). Keyless
effects from the naive sender are skipped, so naive results are not affected (plan `:50-51`)."

**Why does the CI gate check required fields, not just violations?**
"Before, the gate parsed only `seeds`, `failing_seeds` and `violations`, so a run that lost `-outbox` or fell
back to one worker still passed (results `:21-22`). Now R3 requires the outbox fields and R4 requires `workers=3`
(results `:19-21`). I wrote self-test cases for each: a missing, duplicated or non-numeric field, and
`workers=2` when 3 is required are all rejected (results `:48-54`). Two mutations of the gate script each failed
the self-test as intended (results `:68-70`). It checks presence, not a floor like `duplicates_absorbed >= 1`,
because a probabilistic floor could flake (results `:84-85`, plan `:137-138`)."

**What did the red proof for the checker show?**
"An earlier red proof, a checker that returns nothing, passed every Go test and was caught only by the naive
control (`docs/phase8-results.md:284`, `:297-298`). I then added `TestDBCheckStateRules`. In this phase I
re-applied the same one-line mutation on a branch and pushed it: the test job failed on that test, all 9
subtests including the positive control, and no other package failed. R1 to R4 stayed green, which is
expected because a silent checker looks like a correct system, and the naive control went red with
`GATE FAIL (violations): chaos exit code was 0, expected 1` (results `:193-237`). It is one run, 1 of 1, not
a detection rate (results `:10`, `:193-194`)."

**Tell me about a bug you found.** (the FP-b CI failure)
"I added the key/body rule, ran unit tests and chaos smokes, and pushed. CI failed on `TestDBCheckOutboxSinkSide`.
It delivers a message under a fresh key `rg:random:1` and expected only `effect_duplicate`, but my new rule
also reports that key, which is the designed behaviour. I had skipped the DB tests because I had not changed any
DB test file, but that test reaches the changed code through `CheckOutbox` (results `:141-153`). I updated the
expected list, ran the DB tests locally (170 top-level `TestDB*` pass, 0 fail, 0 skip) and CI went green
(results `:155-157`). The lesson is to run the DB tests whenever code that a DB test calls changes, not only when
a test file changes."

**Did you bump the CI action pins?**
"No. I checked the latest release of each (checkout v7.0.1, setup-go v7.1.0, upload-artifact v7.0.2) and they
were already the pinned versions, so there was no commit (results `:165-178`). The procedure for the next check
is in `docs/decisions/0007-ci.md:61-66`. Pins going stale is a known cost of having no Dependabot (0007 `:59`)."

**Why is undo compensation out of scope?**
"Undo reverts `change_log` images and leaves the outbox alone, so after an undo a customer may hold an email about
a state that no longer exists (0008 `:83-86`). Compensation, a follow-up message, is a separate design: the plan
lists it as out of scope because it changes the undo transaction, adds message kinds and keys, and changes the
checker's expected set (plan `:28`, Q3 at `:139`). The plan also notes it would invalidate assumptions behind the Phase 6 and 9
evidence (plan `:28`), so I documented the limitation instead."

- 2026-11-30: this answer describes the state before undo compensation was built; see docs/undo-compensation-results.md and docs/decisions/0011-undo-compensation.md.

**Is there a demo?**
"There is a 2-minute script, `docs/demo-script.md`, and a dashboard GIF, `docs/img/demo.gif`. The per-beat timings
are an estimate from reading the script, not a timed rehearsal (`docs/demo-script.md:7-11`). The GIF is an
illustration, not evidence; the evidence for the dashboard is `docs/phase7-results.md`
(`docs/demo-script.md:149-150`)."

### Tradeoffs and limitations to admit openly

- Red proofs are one run each, not detection rates (results `:10`).
- Local smokes in the FP-b section ran on a dirty tree, their exact command lines were not saved, and they are
  not evidence (results `:107-111`, `:137-138`). The lead ran one of the five unit-test mutations (output
  not saved); the reviewer ran two, and the implementer reported two that were not re-run (results `:100-105`).
- The earlier results (for example the Phase 9 runs) predate the new rule; they were not re-run (plan `:146-147`).
- Seed 1 of the local proof took 1m22.033s against 10.64s for seed 2, and that was not investigated (results `:128`).
- The gate checks field presence and equality only; it does not require that faults actually fired (results `:84-85`).
- Undo cannot unsend an outbox message (0008 `:83-86`).
- 2026-11-30: undo now cancels or retracts outbox messages (a retraction is a follow-up, not an unsend), see docs/undo-compensation-results.md and docs/decisions/0011-undo-compensation.md.

## Undo compensation: retracting sent side effects

Sources: `docs/undo-compensation-plan.md` ("plan"), `docs/undo-compensation-results.md` ("results"),
`docs/decisions/0011-undo-compensation.md` ("0011"), and the code in `internal/admin/undo.go`,
`internal/outbox/outbox.go`, `migrations/00008_undo_compensation.sql`, `internal/sim/outbox_check.go` and
`.github/workflows/ci.yml`. Statements marked "author's reasoning" are mine and were not tested. Numbers come from the
RESULT lines in the results doc; each run was done once. Scratchpad smokes are not evidence and are not quoted as such.

### 30-second version

"Phase 9 added outbox messages (emails) and left undo alone, so an admin could undo an event whose receipt email had
already gone out and nobody was told. You cannot unsend an email, so undo now looks at each of the event's outbox
messages inside its own transaction. A message that was never claimed is cancelled. A message with a delivery attempt
in progress or scheduled makes the undo refuse. A message that was sent, or died after retries, gets one follow-up
`undo_notice` message that retracts it. The chaos checker was extended to judge this, and I ran it three ways: 20
seeds with the outbox and undo-all, 5 with random undo order, and 5 with no relay. All had 0 violations. I also
show that the checker fails when I remove the retraction, using a red CI run. The sink is synthetic and the checker's
expectation is partly circular, and I say so."

### Likely questions

**You can't unsend an email. What does undo do now?**
"Three things per original message, decided in `planOutbox` (`internal/admin/undo.go:422-433`): never claimed
(`pending`, `attempts = 0`) is cancelled; `pending` with `attempts > 0` is refused; `sent` or `dead` gets one `undo_notice`
retraction (plan D1 `:60-75`). A retraction is a follow-up message, not an unsend: a customer may already have read
the original (results `:44-45`, `0011:84-85`)."

**Why cancel only when `attempts = 0`? What is the race with the relay?**
"`attempts` is incremented only by the relay's claim (`cmd/relay/main.go:246`), and a send happens only after a
claim, so `attempts = 0` means never claimed and therefore never sent. The relay holds no
lock during the HTTP call, so a `pending` row with attempts may already have reached the consumer and can be neither
cancelled nor safely retracted yet (plan `:68`). Undo locks the original rows `FOR NO KEY UPDATE`, and the relay's
claim uses `SKIP LOCKED`, so a relay cannot claim a row while undo holds it (plan `:67`, D5 `:137-140`). As a second
layer the database refuses a cancelled row with `attempts <> 0` (`outbox_cancel_unclaimed`,
`migrations/00008_undo_compensation.sql:33-34`; plan `:117-118`). The cancel-versus-claim race is covered by DB tests
such as `TestDBUndoWaitsForRelayClaim`, not by the chaos runs (0011 `:104-106`)."

**Why refuse instead of retracting while a message is in flight?**
"The retraction could reach the consumer before the original (plan `:68`, rejected option D3 at `:81`). Refusing is
audited like other undo refusals and reuses `ErrNotUndoable` / 409 `not_undoable` (plan Q13 `:442-443`). The wording
says 'in progress or scheduled' because it also covers retry backoff (`internal/admin/undo.go:101`, `0011:53-55`).
The cost is that the operator must retry later."

**Why is the retraction in the same transaction as the undo?**
"Cancel, retraction enqueue, the revert and the audit row commit together, and the result lists outbox actions only
after commit (plan `:72-75`, `0011:56-57`). If the commit fails, none of them exist, so there is no retraction for an
undo that did not happen. This is the same transactional-outbox idea as Phase 9, applied to undo."

**Why no generation in the idempotency key?**
"The key is `rg:stripe:<event_id>:undo_notice` (plan D3 `:101-110`). Replay refuses undone events
(`internal/admin/replay.go:161-172`) and `admin_actions_undo_once` allows one done undo per inbox row
(`migrations/00006_undo.sql:12-13`), so there is at most one undo per event. If that reasoning is wrong, the unique constraints make the
second enqueue fail with 23505 instead of colliding silently (0011 `:38-44`). I would add a generation to both key
formats if undone events ever became replayable (plan `:107-108`)."

**Why lock the outbox rows last? Is there a deadlock?**
"Plan D5 (`:124-134`) argues there is none: the relay holds outbox row locks only inside single autocommit statements,
its claim never waits, and workers only insert new rows. I argued this, I did not measure the wait. A relay update on a
claimed pending row can wait for the rest of an undo transaction, bounded by undo's timeouts (plan `:135-136`; 0011
`:69-71` says it was not measured)."

**Why retract dead messages too?**
"A dead row may still have been delivered, for example a lost ack on the last attempt (`TestDBRelayDeadButDelivered`,
plan `:70`). A needless 'disregard that' costs less than a stale email left standing. The retraction for a dead
original the sink never saw is counted as `retractions_unmatched` and is not a violation (plan `:163-165`)."

**How does the checker know a retraction is expected? Is it circular?**
"Partly, yes. The expected retraction is derived from the DB status of the original (`sent` or `dead` on an undone
event), so it trusts the system's own verdict (results `:46-48`, plan D6 `:144-147`). What is not circular:
the sink records what was actually delivered, so given the expected set, `effect_missing` (retraction never reached
the sink), `effect_after_cancel` (the sink holds an effect under a cancelled row's key) and `effect_compensation_order`
(sink sequence numbers) judge observed deliveries rather than the system's own report of them (plan `:152`,
`:161-163`). The expected set itself still comes from DB status. Separately, the `changelog_*` undo rules independently check paired undo rows, though not the outbox
(0011 `:93-96`). What does not: the checker and the code are written by the same project, and the sink is synthetic.
'0 violations' means the checker found nothing under its own rules (results `:43-45`)."

**How do you know the checker catches a missing retraction?**
"In CI I replaced the retraction enqueue with a no-op on a throwaway branch (`ci-red/uc-nocomp`, commit ccb0d05).
Run 46450217901 failed, caught in 1 of 1 attempts. R5 reported
`RESULT target=relayguard seeds=2 failing_seeds=2 violations=326 ... undone=163 ... compensations=0 cancellations=0`
with seed 1 `effect_missing=81 outbox_missing=81` and seed 2 `effect_missing=82 outbox_missing=82`, and the test job
failed 5 top-level DB tests (results `:152-161`). The matching green run 46450149540 had `violations=0` and
`compensations=163` (results `:146-150`). That is one run, not a detection rate."

**What do the numbers show?**
"U1, 20 seeds, outbox plus `-undo-all newest`: `undone=1521 compensations=1521 cancellations=0 violations=0`. U2,
random order, seeds 1-5: `undone=385 undo_refusals=202 compensations=385 violations=0`. U3, no outbox and no relay,
seeds 1-5: `undone=387 cancellations=387 compensations=0 violations=0` (results `:89`, `:101`, `:114`). Each is one
sample of a timed fault schedule, not proof of absence of bugs (results `:51`). Phase 6 and Phase 9 numbers are not
like-for-like with these (results `:53`). There is no naive comparison, because naive has no undo (results `:52`)."

**Why not compensate the ledger too?**
"Undo deletes the `credit_grants` row from before-images (0003). An external effect cannot be restored from an image,
so the reasons differ and I did not reopen 0003 (0011 `:86-88`)."

### Tell me about a bug: the checker that passed a missing cancel

"The first version of the compensation checker had a hole, found in review (plan `:156-158`, `:331-334`). In a run
with no relay, if undo skipped the cancel, the original message stayed `pending` and nothing judged it: 0
violations. The reviewer's point was that an undone event with a `pending` original is never a valid state, because
undo must either cancel it or refuse. I added a separate kind, `outbox_not_compensated`, with its own negative control:
`outbox_bad_cancel` judges a cancel that happened, this judges a cancel or refusal that did not, and rules that share a
kind mask each other (plan `:154`, `:331-334`). The proof in the plan (scratchpad, not evidence): with undo mutated to
skip the cancel, no outbox, seed 1, `-undo-all newest`, the run before the new rule reported `violations=0 ...
undone=80` and the run with it `violations=81 ... undone=81`, all `outbox_not_compensated` (plan `:343-346`). Lesson: a checker needs its own failing test for every rule, and a
missing action is harder to see than a wrong one."

### Tradeoffs and limitations to admit openly

- The sink is synthetic and honours the idempotency key; a real provider's treatment of a retraction, including one
  for a key it never saw or one arriving first, is not tested (results `:43-44`, 0011 `:89-92`).
- The expected-retraction rule is partly circular (above), and `effect_compensation_order` only compares the
  synthetic sink's own sequence numbers (results `:49-50`).
- U1 and U2 had `cancellations=0` by construction: the harness waits until no outbox row is pending before the undo
  phase (`cmd/chaos/main.go:384`) and undo cancels only a pending never-claimed row (`internal/admin/undo.go:427-428`).
  Cancel was measured only in U3, which has no relay (results `:165-170`). `outbox_rows` counts the original
  messages, not retractions (results `:92-93`).
- `retractions_unmatched` was 0 in all runs, but no run had an `outbox_dead` original, so that path is covered
  only by unit and DB tests (results `:56-59`).
- The UI branch that shows undo outcomes is untested (results `:61-62`, plan UC-d `:361`).
- Undo still does not compensate the ledger (results `:60`).
- Relayguard runs carry extra `changelog_*`, `outbox_*` and `effect_*` checks (results `:52`; there is no naive
  run to compare against here).
- U1 seed 9 took 1m0.529s against 12.177 s to 47.997 s for the other seeds; not investigated (results `:78-79`).
- The lock-wait cost of undo on the relay was not measured (0011 `:69-71`).

### What I'd do next

- Add a chaos run where an original is `dead`, so `retractions_unmatched` is exercised outside unit tests (author's
  reasoning, from the limitation above; not planned).
- Run cancel under load with a live relay, so the cancel-versus-claim race is covered by more than DB tests (author's
  reasoning; not planned).
- Add a UI test for the undo-outcome branch (author's reasoning; not planned).

