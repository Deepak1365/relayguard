# RelayGuard roadmap

Each phase is done only when its acceptance criteria are met AND the evidence is committed.

## Done
- [x] Phase 1: schema, migrations, naive baseline, 4 baseline failures recorded (docs/baseline-failures.md)
- [x] Phase 2: signed intake, durable inbox, single-transaction worker, retries (docs/phase2-results.md)
- [x] Phase 3: ordering for subscription events, stale status (docs/phase3-results.md)
- [x] Phase 4: seeded chaos harness, crash injection, supervisor, batch results (docs/phase4-results.md, results/)
- [x] Phase 5: claim with lease, fencing, poison dead-lettering (docs/phase5-results.md, results/relayguard-crash-lease.md,
      results/relayguard-poison.md). Before: poison invoice stuck pending/0 attempts across 99 crashes, later event blocked.
      After: invoice dead after 8 attempts, later event done. Chaos: 0 violations (seeds 1-20 with lease; seeds 1-5 with poison, dead=2 each).
      Open questions recorded in the doc: a poison event still blocks later events until it is dead (claim ORDER BY id, restart > lease;
      unmeasured); fencing not exercised with concurrent workers (Phase 10).

## Phase 6: change log, preview, replay, undo
- Record before/after row images for every applied event (change_log table, written in the same transaction).
- Preview: run an event's handler in a transaction that is rolled back; return the would-be changes.
- Replay: re-queue a dead or stale event deliberately (audited).
- Undo: reverse an applied event only if the affected rows are unchanged since (row versions); otherwise refuse with a conflict explanation.
- Acceptance: unit/integration tests for preview, replay, undo-success and undo-conflict; chaos regression still 0 violations; results doc.
- Status: DONE (2026-11-18). Approved plan: docs/phase6-plan.md (7 steps, one commit each). Evidence:
  docs/phase6-results.md, results/phase6-*.md; decisions: docs/decisions/0001-0005.
  - [x] Step 1: migration 00004 (change_log, admin_actions, row_version trigger), TRUNCATE sites, internal/dbtest (fe27b99)
  - [x] Step 2: change capture in internal/app + worker, subprocess crash test (review fix: FOR NO KEY UPDATE pre-reads)
  - [x] Step 3: CheckChangeLog in the harness + negative controls (incl. per-rule attribution controls, -changelog-check flag)
  - [x] Step 4: preview (internal/admin, cmd/admin preview/log; inbox-first KEY SHARE lock avoids a worker deadlock)
  - [x] Step 5a: migration 00005 (replay_count, CHECKs), fence token (replay_count, attempts), claim/fence FOR NO KEY UPDATE, generation-aware checker
        (review fixes: preview re-reads status+replay_count at the end and after a failed apply -> ErrChanged)
  - [x] Step 5b: admin replay (dead/stale only, audited, -actor/-reason required, undone guard)
  - [x] Step 6: undo with conflict explanations (plan approved 2026-11-12: rule B, migration 00006, Q1-Q6 in the plan)
    - [x] 6a: migration 00006 (undone status, undo-once index), admin undo with rule-B conflicts incl. chain check,
          FormatUndo, CLI `admin undo`, preview refuses undone (2 review rounds; review found the unlogged-write chain hole)
    - [x] 6b: harness checker for undo rows (checkUndoRows, changelog_bad_undo) + one negative control per rule
          (2 review rounds; review added the "done undo audit row but nothing reverted" case and a single-snapshot read)
  - [x] Step 7: evidence runs from a clean tree, docs/phase6-results.md, decision records
    - [x] 7a: chaos -undo-all newest|random (E4 harness), 2 review rounds (6c5a66c)
    - [x] 7b: evidence R1/R2/E4a/E4b/E4c/E5 run from clean 6c5a66c, docs/phase6-results.md (3 doc review rounds)
    - [x] 7c: decision records 0001-0005 (docs/decisions/; 1 review round, fixes by the lead)
    - [x] 7d: interview notes for Phase 6 (docs/interview-notes.md; 1 review round, fixes by the lead)

## Phase 7: dashboard
- Small web UI (served by a Go admin API on localhost): event timeline per customer, failed/dead/stale events,
  preview / replay / undo buttons, audit log.
- Acceptance: works end to end on fixtures; screenshots/GIF for README; admin API has tests.
- Status: DONE (2026-11-19). Approved plan: docs/phase7-plan.md (2026-11-18, Q1-Q7 defaults; 4 steps, one commit each).
  - [x] 7a: read API (ListEvents/CustomerTimeline/ListUnattributed/ListActions, keyset paging), admin.Log in one
        REPEATABLE READ READ ONLY snapshot, ReplayReportable/UndoReportable shared with the CLI (2 review rounds)
  - [x] 7b: HTTP API + `admin serve` (127.0.0.1:8090, Host allow-list, CrossOriginProtection, error mapping,
        JSON DTOs; 2 review rounds)
  - [x] 7c: UI (embedded vanilla JS; 1 review round + nits; automated headless-Edge click-through found and fixed
        the undo notice's "status now" label)
  - [x] 7d: evidence from a clean tree, screenshots, docs/phase7-results.md, decision 0006, interview notes
        (evidence review 2 rounds; 0006+README and interview notes 1 review round each, fixes by the lead)

## Phase 8: CI that re-proves the claims
- GitHub Actions with a Postgres service: migrations, go test, and a short chaos run (e.g. seeds 1-3 with crashes) on every push.
- Acceptance: green badge in README; CI fails if the harness reports any violation.
- Status: DONE (2026-11-20). Approved plan: docs/phase8-plan.md (2026-11-19, Q1-Q10 defaults; steps 8a-8c, one commit each).
  Evidence (a regression signal, not measured evidence): docs/phase8-results.md; decision: docs/decisions/0007-ci.md.
  - [x] 8a: test job with Postgres 17 service, DB tests, skip guard, SHA pins (0ca60ff; main run green, red proofs
        ci-red/8a-db red at Go tests, ci-red/8a-skip red at Skip guard)
  - [x] 8b: chaos job (crash 1-3, poison 1, naive negative control) + gate script with self-test (b20348a; main run
        green, red proofs ci-red/8b-app red at R1, ci-red/8b-checker red at N1)
  - [x] 8c: README badge, docs/phase8-results.md (8 CI runs, verbatim), decision 0007, interview notes
        (results+0007+README 2 review rounds; interview notes 2 review rounds; fixes by the lead). Gap found by
        8b-checker closed by 446218e (TestDBCheckStateRules; not re-run as a CI red proof)

## Phase 9: transactional outbox for side effects
- Emails / external calls recorded in an outbox table in the same transaction, sent by a relay with idempotency keys.
- Acceptance: harness counts side effects at the outbox consumer; 0 duplicates under crashes vs naive.
  ("0 duplicates" = 0 duplicate effects at a consumer honouring idempotency keys; raw duplicate deliveries are measured.)
- Status: DONE. Approved plan: docs/phase9-plan.md (2026-11-20; Q1 yes = gated keyless naive sender, Q2-Q10 defaults).
  Evidence: docs/phase9-results.md (O1 relayguard seeds 1-20 0 violations, 266 resends absorbed; N9 naive 780 violations,
  effect_duplicate 255; synthetic sink); decision: docs/decisions/0008-transactional-outbox.md.
  - [x] 9a: outbox schema (00007) + enqueue in the apply savepoint (1 review round, fixes by the lead)
  - [x] 9b: relay (lease, idempotency key, fault points) + synthetic sink (2 review rounds, fixes by sonnet + the lead)
  - [x] 9c: harness (-outbox, relay supervisor) + outbox/effect checker (1 review round, fixes by sonnet + the lead)
  - [x] 9d: gated naive sender (SINK_URL) + naive effect checks (2 review rounds, fixes by sonnet + the lead)
  - [x] 9e: CI step R3 + red proof ci-red/9e-key (1 review round, fixes by the lead; red proof: R3 effect_duplicate + effect_missing)
  - [x] 9f: evidence O1-O4, N9, results doc, decision 0008, interview notes (results 4 review rounds, 0008 and
        README 2, interview notes 2; fixes by the lead; recordFailure status-guard mutation re-run and recorded in the 9b note)

## Phase 10 (stretch): scaling and load
- Multiple workers (SKIP LOCKED), per-entity ordering under concurrency, throughput and p50/p99 latency with k6 or a Go load generator on stated hardware.
- Status: DONE (docs/phase10-results.md, docs/decisions/0010-horizontal-workers-and-load.md). Approved plan:
  docs/phase10-plan.md (2026-11-27, Q1-Q9 defaults; steps 10a-10e, one commit each).
  - [x] 10a: chaos -workers N -relays M (N supervisors, disjoint fault seeds)
  - [x] 10b: concurrency proofs (hot-customer DB test, insert race, chain id order, lock-order argument)
  - [x] 10c: Go load generator (open-loop) + hardware capture
  - [x] 10d: CI step R4 (-workers 3) + red proof ci-red/10d-lostupdate
  - [x] 10e: evidence C1-C4, L1/L2, results doc, decision 0010 (0009 was taken by 10b), README, interview notes

## Final polish
- Status: DONE 2026-11-29. Plan APPROVED 2026-11-29 (all defaults): docs/final-polish-plan.md (steps FP-a to FP-g; adds the
  deferred items: gate requires outbox/workers fields, key/body mismatch rule, CI SHA pin bump, CI red proof for
  TestDBCheckStateRules; undo compensation proposed OUT).
    - [x] FP-a: chaos gate requires R3 outbox fields and R4 workers=3 (a98b8ed; CI run 46303391770 green)
    - [x] FP-b: chaos checker reports effect_key_mismatch (5f33c62 + test fix 56623e3; CI run 46306233704 green)
    - [x] FP-c: action SHA pins checked 2026-11-29, all current, no bump (0007)
    - [x] FP-d: checker red proof in CI (run 46304251715, caught 1 of 1); docs/final-polish-results.md
    - [x] FP-e: README rework (problem, Mermaid architecture, cited results table, limitations)
    - [x] FP-f: docs/demo-script.md (4 beats, cited RESULT lines; timings estimated, not rehearsed) + docs/img/demo.gif
      (illustration, not evidence) (81029a8)
    - [x] FP-g: resume bullets + "Final polish" section in docs/interview-notes.md
- README: problem, architecture diagram, quick start, results table with links, limitations, demo GIF.
- 2-minute demo script. Resume bullets using ONLY measured numbers.

## Undo compensation (post-polish)
- Status: plan APPROVED 2026-11-29 (all defaults Q1-Q13): docs/undo-compensation-plan.md. Undo cancels unclaimed
  outbox rows, refuses while a message is in flight, and enqueues one `undo_notice` retraction for sent/dead rows.
    - [x] UC-a: migration 00008 + outbox package (undo_notice kind, cancelled status, retracts_id)
    - [x] UC-b: undo cancels / refuses / retracts (implementer Opus; pushed together with UC-c)
    - [x] UC-c: checker + harness (CheckCompensation, narrowed GuardedUndo; implementer Opus)
    - [x] UC-d: CLI, HTTP, UI surface
    - [x] UC-e: CI step R5 + red proof ci-red/uc-nocomp
    - [x] UC-f: evidence U1-U3, results doc, decision 0011, README, interview notes
- DONE 2026-11-30: docs/undo-compensation-results.md, docs/decisions/0011-undo-compensation.md.
