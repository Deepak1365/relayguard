# RelayGuard

[![ci](https://github.com/Deepak1365/relayguard/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Deepak1365/relayguard/actions/workflows/ci.yml?query=branch%3Amain)

Crash-safe processing for inbound webhooks (Go + Postgres): each event's effect is applied exactly once, even through
crashes, duplicates, and out-of-order delivery. The point of the project is the proof: reproducible chaos experiments
against a deliberately naive baseline, with every measured number recorded in a results document. All data is synthetic.

## The problem

A webhook provider (here Stripe) delivers at least once, in any order, and retries when you do not answer. A handler that
applies each request as it arrives (the naive receiver in `cmd/naive`, kept flawed on purpose) goes wrong in four ways.
Observed outputs, synthetic fixtures, 2026-11-04 (docs/baseline-failures.md:3, table at :6-11):

| Scenario | Correct outcome | Observed (naive) |
|---|---|---|
| `invoice.paid` delivered twice | balance 20, 1 grant, ledger 20 | balance 40, 2 grants, ledger 40 |
| crash between writes, then provider retry | balance 20, 1 grant, ledger 20 | balance 20, 2 grants, ledger 40 (inconsistent) |
| `invoice.paid` arrives before `customer.created` | balance 20 | balance 0; event acknowledged and lost |
| older "active" event arrives after "canceled" | status canceled | status active |

Side effects (an email, an HTTP call) are a fifth problem: they cannot be rolled back with the database transaction
(see the outbox section).

## How it works

```mermaid
flowchart LR
    stripe["Stripe (or any signed sender)"] -->|signed POST| receiver["receiver<br/>verify signature, store raw event"]

    subgraph pg["Postgres"]
        direction TB
        inbox[("inbox<br/>unique provider + event_id")]
        app[("app tables<br/>customers, credit_grants, subscriptions")]
        changelog[("change_log")]
        outbox[("outbox")]
    end

    receiver -->|"INSERT, duplicates ignored"| inbox
    inbox -->|"claim with lease"| worker["worker(s)<br/>fence, apply in a savepoint,<br/>mark done / stale / dead"]
    worker -->|"one transaction"| app
    worker -->|"same transaction"| changelog
    worker -->|"same transaction"| outbox
    outbox -->|"claim with lease"| relay["relay(s)<br/>no lock held during the call"]
    relay -->|"POST + Idempotency-Key"| consumer["consumer<br/>(a synthetic sink in the harness)"]

    admin["admin CLI / dashboard<br/>preview, replay, undo (audited)"] --> pg
    chaos["chaos harness<br/>seeded history, dup / reorder,<br/>checks the final state"] -->|"signed events"| receiver
    chaos -.->|"spawns, crashes, kills, restarts"| worker
    chaos -.->|"spawns, crashes, kills, restarts"| relay
    chaos -->|"invariant checks"| pg
```

- **Receiver** (`cmd/receiver`): verifies the Stripe signature, stores the raw event in `inbox` (unique on provider +
  event id), answers 200. Duplicates die at the unique key.
- **Worker** (`cmd/worker`): claims an event (attempts + 1, lease), then in one transaction checks a fence token (so a
  worker whose lease expired cannot commit),
  applies the business rule inside a savepoint, writes `change_log` and `outbox` rows, and marks the event
  done, stale (an older event than the state already reflects) or dead (8 attempts). A crash rolls everything back.
- **Relay** (`cmd/relay`): delivers `outbox` rows at least once with a stable `Idempotency-Key`.
- **Admin** (`cmd/admin`): preview (writes nothing), replay and undo, each audited with an actor and a reason.
- **Chaos harness** (`cmd/chaos`, `internal/sim`): a seeded generator and reference model, duplicate/reorder delivery,
  a supervisor that crashes and hard-kills the worker (and relay), and an invariant checker. The same harness runs
  against the naive receiver, which is how the comparison below is made.

Design decisions with alternatives: [docs/decisions/](docs/decisions/) (0001 to 0011).

## Results

Each row is one claim; the value is copied from the cited results document (file:line). Each chaos row is one run; L1 and L2
are three runs per setting; all on synthetic seeded data, on this machine (a Windows laptop, Postgres 17 in Docker). Nothing in the table is a claim about
other hardware or production traffic. The table is the claim; the linked documents carry the commands, the git commits
and the limits.

| Phase | Claim | Value (verbatim) | Date, commit | Source |
|---|---|---|---|---|
| 2 | A duplicate delivery is applied once | RelayGuard: balance 20, 1 grant, ledger 20 (naive: balance 40, 2 grants, ledger 40) | 2026-11-04, commit not recorded | [phase2-results.md:8](docs/phase2-results.md) |
| 3 | An older event arriving after a newer one does not overwrite it | Phase 3: status canceled (naive and Phase 2: status active) | 2026-11-04, commit not recorded | [phase3-results.md:8](docs/phase3-results.md) |
| 4 | Chaos run (Phase 4 part 2), dup + reorder + crashes, 20 seeds | RelayGuard **0 violations**, 0/20 seeds failing; naive **406 violations**, 20/20 seeds failing | 2026-11-04, stamped 2e1663a (provenance note in the doc) | [phase4-results.md:14](docs/phase4-results.md) |
| 5 and 6 | Poison events are dead-lettered, the rest still completes | `seeds=5 failing_seeds=0 violations=0 restarts=161 hard_kills=20`; every seed has `dead=2` | 2026-11-13, 6c5a66c | [phase6-results.md:114,117](docs/phase6-results.md), [results/phase6-relayguard-poison.md](results/phase6-relayguard-poison.md) |
| 6 | Crash run vs the naive baseline, same seeds and fault flags (RelayGuard adds `-lease 1s`) | RelayGuard `seeds=20 failing_seeds=0 violations=0 restarts=257 hard_kills=36`; naive `seeds=20 failing_seeds=20 violations=402 restarts=276 hard_kills=12` | 2026-11-13, 6c5a66c | [phase6-results.md:99,294,309-330](docs/phase6-results.md), [results/phase6-relayguard-crash.md](results/phase6-relayguard-crash.md), [results/phase6-naive-crash.md](results/phase6-naive-crash.md) |
| 6 | Undo-all (newest first) leaves no violation | `seeds=20 failing_seeds=0 violations=0 restarts=277 hard_kills=40 undone=1534 undo_refusals=0 undo_skipped=0` | 2026-11-13, 6c5a66c | [phase6-results.md:177](docs/phase6-results.md), [results/phase6-undo-all-newest.md](results/phase6-undo-all-newest.md) |
| 7 | Dashboard: a poison event becomes dead (one run, `WORKER_LEASE=1s`) | dead status observed after 11.7971117 s wall time | 2026-11-19, 0b42f07 | [phase7-results.md:21](docs/phase7-results.md), [results/phase7-dashboard-smoke.md](results/phase7-dashboard-smoke.md) |
| 9 | Crash + outbox + relay, 20 seeds | `seeds=20 failing_seeds=0 violations=0 restarts=343 hard_kills=121 outbox_rows=1526 raw_deliveries=1792 effects=1526 duplicates_absorbed=266 relay_restarts=248 relay_kills=47` | 2026-11-26, d3a1406 | [phase9-results.md:71](docs/phase9-results.md), [results/phase9-outbox-crash.md](results/phase9-outbox-crash.md) |
| 9 | The same outbox flags against the naive sender (keyless, no retry) | `seeds=20 failing_seeds=20 violations=780 restarts=276 hard_kills=15 outbox_rows=0 raw_deliveries=1716 effects=1716 duplicates_absorbed=0`; `effect_duplicate` 255, `effect_missing` 104 | 2026-11-26, d3a1406 | [phase9-results.md:138,145-146,157-170](docs/phase9-results.md), [results/phase9-naive-outbox.md](results/phase9-naive-outbox.md) |
| 10 | Crash chaos with 4 worker processes, 20 seeds | `seeds=20 failing_seeds=0 violations=0 restarts=370 hard_kills=127 workers=4` | 2026-11-28, 15b5157 | [phase10-results.md:110](docs/phase10-results.md), [results/phase10-chaos-workers4-crash.md](results/phase10-chaos-workers4-crash.md) |
| 10 | Hot-customer chaos (`-customers 2 -max-invoices 20`), 4 workers | `seeds=10 failing_seeds=0 violations=0 restarts=104 hard_kills=57 workers=4` | 2026-11-28, 15b5157 | [phase10-results.md:120](docs/phase10-results.md), [results/phase10-chaos-hot-workers4.md](results/phase10-chaos-hot-workers4.md) |
| 10 | L1 drain (preload, then time the workers) throughput, median of three runs (computed), 2000 events | 1 worker 196.47, 2 workers 384.85, 4 workers 508.42, 8 workers 633.26 events/s | 2026-11-28, 15b5157 | [phase10-results.md:217-220](docs/phase10-results.md), [results/phase10-l1-drain.md](results/phase10-l1-drain.md) |
| 10 | L2 open-loop rate, 4 workers: 254 events/s (50% of the L1 4-worker median) sustainable in 3 of 3 runs (my reading of the backlog samples, phase10-results.md:263-264); 407 events/s (80%) grew a backlog in 2 of 3 runs | 407/s: `backlog_max=2981 backlog_end=2981` and `backlog_max=4083 backlog_end=4083` in repeats 1 and 3; cause not investigated | 2026-11-28, 15b5157 | [phase10-results.md:241,249,256-261,266-268](docs/phase10-results.md), [results/phase10-l2-rate.md](results/phase10-l2-rate.md) |

Reading the table honestly:

- The RelayGuard rows are held to more checks than the naive rows (`changelog_*` checks, and `outbox_*` and stricter
  `effect_*` rules in the outbox runs), so violation totals are not like-for-like. RelayGuard is held to more and still
  reports `violations=0` (phase6-results.md:309-316; phase9-results.md:42,174).
- The naive sender in the Phase 9 comparison has no key and never retries, so that gap combines the inbox dedupe, the
  outbox with retries and the key; it does not isolate the key (phase9-results.md:175-176).
- The Phase 2 and 3 rows are from hand-written fixtures; phases 2 and 3 did not record the commit; Phase 4's stamp is
  inexact (phase3-results.md:12-15,
  phase4-results.md:24-30).
- The Phase 10 L1 and L2 numbers are timings on one laptop. They show that adding workers helped sub-linearly; what
  limits it was not measured.

### CI proof runs (a regression signal, not evidence)

CI (`.github/workflows/ci.yml`) re-checks every push: gofmt, vet, and all Go tests including the DB tests against
Postgres 17, then short chaos runs (crash seeds 1-3, a poison seed, an outbox run with the relay on seeds 1-2, and a
three-worker hot-customer crash run on seeds 1-8 must report 0 violations; the naive receiver must still report
violations, so a blind checker cannot keep CI green). The CI numbers are not comparable to the local ones (GitHub-hosted
runners, wall-clock fault timing) and go in no results table (docs/phase8-results.md:11-15).

"Does the guard catch a deliberate bug?" was checked with throwaway `ci-red/*` branches, one run each, "caught in 1 of 1",
not a detection rate. Outcomes are recorded in [docs/phase8-results.md](docs/phase8-results.md) (a removed cross-origin
check, a missing DB-test flag, a wrong credit amount, a no-op state checker),
[docs/phase9-results.md](docs/phase9-results.md) (a random idempotency key per attempt),
[docs/phase10-results.md](docs/phase10-results.md) (a lost-update mutation, caught by the three-worker run) and
[docs/final-polish-results.md](docs/final-polish-results.md) (the no-op state checker, caught by `TestDBCheckStateRules`,
run 46304251715, final-polish-results.md:193). Phase 8 also found that a no-op checker passed every Go test and was
caught only by the naive control; `TestDBCheckStateRules` was added for that (phase8-results.md:331-333 and
final-polish-results.md:180-199).

## Quick start (Windows PowerShell)

Needs Go (see `go.mod`), Docker, and the Stripe CLI for the first path only. On macOS/Linux the same commands work
directly (`docker compose up -d`, `go run ./cmd/receiver`, and so on).

**With the Stripe CLI** (real signed test events):

```powershell
Copy-Item .env.example .env
.\dev.ps1 up          # start Postgres in Docker
.\dev.ps1 migrate     # apply the schema
.\dev.ps1 listen      # terminal 1: prints a whsec_ secret; put it in .env as STRIPE_WEBHOOK_SECRET
.\dev.ps1 receiver    # terminal 2 (start after the secret is set)
.\dev.ps1 worker      # terminal 3: applies stored events
.\dev.ps1 trigger     # terminal 4: send a test event
```

**Without Stripe** (fixtures and the chaos harness sign events themselves with `STRIPE_WEBHOOK_SECRET`):

```powershell
Copy-Item .env.example .env   # then set STRIPE_WEBHOOK_SECRET to any value you invent; the placeholder whsec_replace_me is refused
.\dev.ps1 up
.\dev.ps1 migrate
.\dev.ps1 build               # bin\worker.exe, relay, naive, chaos, admin, loadgen
.\dev.ps1 reset-data          # start from empty tables
.\dev.ps1 receiver            # terminal 1; leave running

# terminal 2: the crash experiment, seeds 1-3 (the harness starts, crashes and restarts the worker itself)
.\bin\chaos.exe -target relayguard -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s -seeds 1-3
```

The last line prints `RESULT ... violations=0` when the invariants hold. To see one fixture by hand instead: run
`.\dev.ps1 worker` in a terminal, then `.\dev.ps1 send testdata\events\customer_created.json`,
`.\dev.ps1 send testdata\events\invoice_paid.json 2` (the second delivery is a duplicate), and `.\dev.ps1 state`.
For the naive baseline, stop the receiver (port 8080 must be free; the harness starts, crashes and restarts the naive
receiver itself), run `.\dev.ps1 reset-data`, then
`.\bin\chaos.exe -target naive -seeds 1-3 -dup 0.2 -reorder 10 -supervise bin/naive.exe -crash-rate 0.1 -kill-interval 2s`
(it exits 1 and prints violations, as expected).
Run `.\dev.ps1` with no task to list every task; `.\dev.ps1 test` runs vet and the unit tests (the DB tests need
`.\dev.ps1 db-test` and a database no experiment is using: they truncate the tables).

## Admin dashboard (Phase 7)

`admin serve` runs a local dashboard over the same audited code the `admin` CLI uses. It lists events by status
(dead, stale, failing, all), shows a customer's timeline, events whose payload could not be attributed to a customer
("unattributed"), and the audit log. The event page shows the change history and offers Preview (writes nothing),
Replay and Undo; replay and undo require an actor and a reason every time and are audited, including refusals.

```powershell
.\dev.ps1 build
bin\admin.exe serve          # run from the repo root; DATABASE_URL comes from the environment or .env; optional flag: -addr 127.0.0.1:8090 (the default)
```

Then open http://127.0.0.1:8090/. The only accepted address form is `127.0.0.1:<port>`.

![Undo refused with conflicts](docs/img/dashboard-undo-conflict.png)

Fixture data from testdata/events, 2026-11-19, 0b42f07. Undo of an event whose customer has later changes is refused and lists the conflicts.

![Event after undo](docs/img/dashboard-event-undone.png)

Fixture data from testdata/events, 2026-11-19, 0b42f07. An event after a successful undo.

![Dead events list](docs/img/dashboard-dead-list.png)

Fixture data from testdata/events, 2026-11-19, 0b42f07. The dead list (the poison event).

Safety: there is no login. The server binds only to loopback and defends against hostile web pages in your own
browser (Host allow-list, cross-origin protection, JSON-only POSTs); see
[docs/decisions/0006-dashboard-localhost-security.md](docs/decisions/0006-dashboard-localhost-security.md).
Evidence and limits: [docs/phase7-results.md](docs/phase7-results.md).

## Outbox for side effects (Phase 9)

A webhook's effect can include an email or an HTTP call, which is not part of the database transaction. The worker
writes each side effect as an `outbox` row in the same transaction (and savepoint) as the effect, so a stale, failed
or crashed apply leaves no row. A separate relay claims rows with a lease and POSTs them at least once with a stable
`Idempotency-Key` (`rg:stripe:<event_id>:<kind>`), holding no transaction or lock during the HTTP call. A consumer that
honours the key then records each effect once even when the relay resends.

```powershell
.\dev.ps1 relay   # needs DATABASE_URL and SINK_URL; optional RELAY_LEASE, RELAY_SEND_TIMEOUT
```

The chaos harness has its own in-process synthetic sink (`-outbox`, `-supervise-relay bin/relay.exe`).

Caveats (phase9-results.md:38-44, :170-178, :209-217): the sink is synthetic and honours keys; "0 duplicates" means 0
duplicate effects (raw duplicate deliveries are measured separately and absorbed by the key); the naive sender is keyless
and never retries, so the gap does not isolate the key; relayguard runs carry extra `changelog_*`/`outbox_*` checks
and stricter `effect_*` rules, so violation totals are not like-for-like (phase9-results.md:42); one run each. Undo reverts database state and, since 2026-11-30, compensates the outbox (cancel an unclaimed message,
refuse while one is in flight, queue a retraction for a sent or dead one); a retraction is a follow-up message, not an
unsend of an email or HTTP call (docs/decisions/0011-undo-compensation.md). Numbers: Results table above.

Results and limits: [docs/phase9-results.md](docs/phase9-results.md). Design and alternatives:
[docs/decisions/0008-transactional-outbox.md](docs/decisions/0008-transactional-outbox.md).

## Scaling and load (Phase 10)

Several workers (and relays) can share one database: each claims rows with `SKIP LOCKED` and fences its writes, with no
per-customer serialization. The chaos harness runs them as separate supervised processes
(`bin/chaos.exe ... -workers 4`, `-relays 2`, at most 8 each; fault rates apply to each process, so the total grows with N).
`cmd/loadgen` measures throughput and latency with synthetic events:

```powershell
bin\loadgen.exe drain -workers 4 -k 2000                        # L1: preload via the receiver, then time N workers draining
bin\loadgen.exe rate -rate 254 -warmup 10s -measure 60s -workers 4   # L2: open-loop fixed send rate (latency from the intended send time)
```

Both need `dev.ps1 build`, a running receiver and an empty inbox (`dev.ps1 reset-data`); `scripts/hw-info.ps1` records the hardware.

Caveats (phase10-results.md:73-90): synthetic data, on this machine (a laptop on AC with Postgres in Docker Desktop),
three runs each for L1 and L2; the L1 medians are computed; the speedup is sub-linear and what limits it was not
measured; "sustainable" is my reading of the backlog samples; one sample of a timed fault schedule is not proof; and
naive is not in the load numbers. Numbers: Results table above.

Results and limits: [docs/phase10-results.md](docs/phase10-results.md). Design:
[docs/decisions/0009-concurrent-workers-lock-order.md](docs/decisions/0009-concurrent-workers-lock-order.md) and
[docs/decisions/0010-horizontal-workers-and-load.md](docs/decisions/0010-horizontal-workers-and-load.md).

## Undo compensation

Undo now also handles the outbox: it cancels a message that was never claimed, refuses while one is in flight, and
queues a retraction (`undo_notice`) for a sent or dead one, all in the undo's transaction. Checked against the SYNTHETIC
sink; a retraction is a follow-up message, not an unsend. The checker derives which retractions are owed from the DB
status of each original, so that expectation is partly circular. Results and limits:
[docs/undo-compensation-results.md](docs/undo-compensation-results.md). Design and alternatives:
[docs/decisions/0011-undo-compensation.md](docs/decisions/0011-undo-compensation.md).

## Limitations

- **Synthetic everywhere.** Events are hand-written fixtures or seeded generated histories, and the consumer is a
  synthetic in-process sink that honours `Idempotency-Key` and never expires keys. Real providers, real networks, TLS
  and key TTLs are not tested (phase9-results.md:209-217).
- **One laptop.** All timings are "on this machine" (a laptop on AC power, Postgres in Docker Desktop); none is a claim
  about other hardware (phase10-results.md:5-6).
- **Not like-for-like against naive.** RelayGuard runs carry extra `changelog_*` checks, and in outbox runs extra
  `outbox_*` checks and stricter `effect_*` rules. Compare failing seeds and violation kinds, not just totals
  (phase6-results.md:309-316, phase9-results.md:42,174).
- **Red proofs are 1 of 1, not rates.** Each `ci-red/*` branch was run once (final-polish-results.md:10;
  phase10-results.md:331).
- **CI counts are a regression signal, not evidence.** Hosted runners and wall-clock fault timing make them
  incomparable to local runs (phase8-results.md:11-15).
- **One sample of a timed fault schedule is not proof.** A chaos pass shows no violation in that run, not the absence of
  bugs (phase10-results.md:73-90; phase6-results.md:350: each experiment was run once).
- **Undo cannot unsend.** It reverts the database rows recorded in `change_log` and compensates the outbox: an
  unclaimed message is cancelled, an in-flight one makes the undo refuse, a sent or dead one gets a retraction message.
  A retraction is a follow-up, not an unsend, and the ledger is not compensated (decisions/0011-undo-compensation.md;
  undo-compensation-results.md, "What these runs are, and are not").
- **No login on the dashboard.** Loopback-only plus browser-side defences; anyone with a shell or browser on this machine
  can replay or undo (decisions/0006-dashboard-localhost-security.md:76).
- **Load limits unmeasured.** Why 8 workers gave a sub-linear speedup in L1, and why the L2 backlog grew at 407 events/s
  in 2 of 3 runs, were not investigated (phase10-results.md:224, :266-272).
- **Key/body mismatch rule postdates the evidence.** The chaos checker's `effect_key_mismatch` rule (the sink answers 200
  and only the checker judges a key that disagrees with its body) was added on 2026-11-29 (final-polish-results.md:87-100).
  The Phase 9 and Phase 10 runs above were made before it, so they were not judged by it.
- **Poison is simulated.** With `FAULT_POISON=1`, `test.poison` events make the worker exit; real panics, hangs and
  handler bugs were not tested, and the poison samples are small (phase5-results.md:986-997).
- **Ordering resolution.** Subscription ordering uses Stripe's `created` timestamp (1-second resolution), so two events in
  the same second cannot be ordered (phase3-results.md:56-59).
- **Undo and the chaos harness.** Undo is not crash-injected and not concurrent with live processing; undo-all is a
  property check, not an operator workflow (phase6-results.md:343-350).
- **Several of the earliest numbers have weak provenance.** Phase 2 and 3 did not record commits, Phase 4's commit stamp
  is inexact, and Phase 4 part 1 has no raw output (phase3-results.md:12-15, phase4-results.md:24-30,45-48); the table cites only what is documented.

## Layout

- `cmd/` runnable programs (receiver, worker, relay, naive baseline, chaos harness, load generator, admin CLI and dashboard server)
- `internal/` application code (including `internal/outbox`, the synthetic `internal/sink` and `internal/loadgen`)
- `internal/adminhttp/` dashboard API and the embedded UI (plain HTML/CSS/JS, no build step)
- `migrations/` SQL schema changes (goose)
- `docs/` results per phase, `docs/decisions/` short notes on design decisions, `results/` chaos and load outputs
- `scripts/` CI chaos gate and its self-test, hardware info
