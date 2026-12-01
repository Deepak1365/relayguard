# RelayGuard: project guide for Claude Code

## What this is
RelayGuard is a crash-safe inbound webhook processor (Go + Postgres), built as a portfolio project
for SWE job applications. Goal: apply each webhook's effect exactly once, even through crashes,
duplicates, and out-of-order delivery, and PROVE it with measured, reproducible experiments against
a deliberately naive baseline. Honest evidence matters more than features.

## Environment (Windows, native)
- Project: C:\dev\relayguard. Postgres 17 in Docker (docker-compose.yml), host port 5433.
- Settings come from .env (loaded by internal/config). Never read, print, log or commit .env or the whsec_ secret.
- Local dev DATABASE_URL (non-secret, same as .env.example): postgres://relayguard:relayguard@localhost:5433/relayguard?sslmode=disable
  Use it for DB tests (`dev.ps1 db-test`). .env itself stays off-limits because of the webhook secret.
  Never run the DB tests while an experiment is running: they truncate the same tables.
- Claude Code's shell is Git Bash. Run project tasks through PowerShell:
  `powershell.exe -NoProfile -ExecutionPolicy Bypass -File dev.ps1 <task> [args]`
  Tasks: up, down, psql, migrate, migrate-status, receiver, worker, naive, send <file> [n], state, inbox,
  reset-data, test, db-test, build. Run with no task to list them.
- Binaries built by `dev.ps1 build`: bin/worker.exe, bin/naive.exe, bin/chaos.exe.
- Port 8080 is shared by the RelayGuard receiver and the naive receiver. Only one may run at a time.
  Startup lines tell them apart: "RelayGuard receiver listening" vs "NAIVE receiver listening".

## Architecture
- cmd/receiver: verifies the Stripe signature, stores the raw event in `inbox` (unique on provider+event_id), returns 200.
- cmd/worker: CLAIM (own statement: attempts+1, lease via next_attempt_at) then PROCESS (one transaction:
  fencing check, apply via internal/app inside a savepoint, mark done/skipped/stale; retries with backoff;
  dead after 8 attempts). Fault points: after_grant, before_commit; FAULT_POISON for test.poison events.
- internal/app: business rules (customers, credit_grants ledger, subscriptions with last_event_created ordering).
- cmd/naive: the BASELINE receiver. Its flaws are deliberate. Never fix or refactor it. Only fault-injection points may be added.
- internal/stripesig: signing/verification (unit tested). internal/fault: crash injection.
- internal/sim + cmd/chaos: seeded generator, reference model, delivery plan (dup/reorder/poison), supervisor
  (crash/kill/restart), invariant checker, markdown results (-out results/*.md).
- migrations/: goose, embedded. docs/: per-phase results and decisions. results/: chaos run outputs (committed).

## Status
Phases 1-5 complete and pushed (baseline, inbox + transactional worker, ordering, chaos harness with
crashes, claim with lease + poison dead-lettering). Phase 6 steps 1-5b pushed (fe27b99, d2e3cf3, b56731c, 052c0f5,
425f62d, dcde809), plus 9959dce (agent model tiers + token discipline). Step 6 pushed: 370f3eb, 14ae77f, b4c9405.
Step 6 (undo) plan APPROVED 2026-11-12 (Q1-Q6 = planner defaults, recorded in docs/phase6-plan.md).

Handoff (2026-11-13): Phase 6 step 6 DONE and pushed: 370f3eb (hook + plan), 14ae77f (6a undo), b4c9405 (6b checker);
main level with origin. This Status edit is committed with 7a (step 7's first commit).
- Step 7 plan APPROVED 2026-11-13 (all defaults; E4 and E5 INCLUDED; full plan in docs/phase6-plan.md "## Step 7").
  7a (chaos -undo-all newest|random, internal/sim/undoall.go) done: 2 review rounds + nits, APPROVED; 146 top-level DB
  tests; mutations in the plan. Smoke7a (scratchpad, not evidence): crash 1-3, poison 1-2 (dead=2), both also with
  -undo-all newest (0 refusals), random seed 1 (refusals=39, passes=3), all 0 violations. 7a COMMITTED 6c5a66c,
  NOT pushed (user: push later together with 7b).
- Handoff (2026-11-14): 7b evidence RUN from clean 6c5a66c (all 4 binaries vcs.modified=false): R1 crash 1-20, R2
  poison 1-5, E4a undo-all newest 1-20 (undone=1534 refusals=0), E4b random 1-20 (undone=1530 refusals=814), E4c
  poison+newest 1-5, all 0 violations; E5 naive 1-20: failing_seeds=20 violations=402. UNCOMMITTED, on purpose:
  docs/phase6-results.md + results/phase6-{relayguard-crash,relayguard-poison,undo-all-newest,undo-all-random,
  undo-all-poison,naive-crash}.md. Doc review round 1 CHANGES REQUIRED (comparison caveats, E4 framing) -> fixed;
  round 2 CHANGES REQUIRED (1 blocking: "first vcs.modified=false" was false, Phase 5 had it for worker-phase4.exe;
  plus wording) -> fixed by the lead; round 3 (2026-11-18) found the same "first" claim still at lines 8 and 336
  (a superseded Phase 5 E2 main-tree worker also had false, phase5:434) -> fixed by the lead with the reviewer's
  wording; all other checks (numbers vs 7b_times.txt/RESULT lines, changelog_* caveat, citations) passed. Raw outputs (7b_*.txt, phase6-results.old):
  C:\Users\adabs\AppData\Local\Temp\claude\bae3b7b563753f5f\8920b4f6-0d4c-4479-8d2e-ad5ca1948b13\scratchpad
  Dev DB reset, no processes running. 7b COMMITTED 7068ef2 and PUSHED with 6c5a66c (2026-11-18); main level with
  origin. 7c (2026-11-18): docs/decisions/0001-0005 written (implementer sonnet), review CHANGES REQUIRED
  (2 blocking: 0001 date, 0003 overclaim/citations; 4 nits on untested deadlock claims) -> fixed by the lead with
  the reviewer's wording. Options not in the plan are labelled as the author's reasoning. 7c committed f955677 and
  pushed. 7d (2026-11-18): Phase 6 section in docs/interview-notes.md (interview-coach sonnet), review CHANGES
  REQUIRED (1 blocking: retries/gave_up paraphrase inverted; changelog_* caveat in the 30-second version; 2 citation
  nits) -> fixed by the lead. PHASE 6 DONE: 7d committed ac5c427 and pushed.
- Phase 7 (2026-11-18): plan APPROVED (all defaults Q1-Q7), docs/phase7-plan.md. 7a done (implementer sonnet):
  internal/admin/list.go, Log one-snapshot tx (mutation tx->pool fails TestDBLogIsOneSnapshot), reportable.go moved
  from cmd/admin. Review r1 CHANGES REQUIRED (unattributed negative controls; cursor id<$1 with MaxInt64) -> fixed,
  mutations (a)-(d) each fail list_db_test.go:284; r2 APPROVED. 114 TestDB* pass (156 top-level tests in the DB
  packages, was 146). Do NOT merge the simple-CASE WHEN branches (Postgres rejects WHEN 'a','b'; r2 nit ignored).
  Docker Desktop lives at %LOCALAPPDATA%\Programs\DockerDesktop (start it if port 5433 refuses).
  7a COMMITTED 3c525e5 and PUSHED (main level with origin). /verify before the commit: test ok (10 pkgs), build ok,
  chaos seeds 1-3 crash smoke `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=38 hard_kills=5`
  (scratchpad, not evidence); receiver stopped, reset-data done.
- Handoff (2026-11-18, session 2): 7b (HTTP API + `admin serve`) IMPLEMENTED by a sonnet implementer, NOT yet
  reviewed, NOT committed. Its report (verified by it; vet, gofmt, test, db-test, build ok; reset-data run):
  files internal/adminhttp/{server,handlers,errors}.go + addr_test.go + handlers_db_test.go; cmd/admin/serve.go +
  serve_test.go (main.go only dispatches); dev.ps1 db-test now includes ./internal/adminhttp/ (not in the plan).
  Routes as the plan; unattributed = GET /api/events/unattributed (separate route); GET / is a text placeholder.
  Tests: TestParseAddr, TestSecurityHeadersOnEveryResponse, TestParseServeArgs, TestDBReplayOK,
  TestDBReplayRefusedIsAudited, TestDBInvalidInput400NoAudit, TestDBNotFound404, TestDBGetOnPostRoute405,
  TestDBCrossSitePost403, TestDBWrongHost403, TestDBWrongContentType415, TestDBBodyTooLarge413, TestDBUndoConflict409,
  TestDBPreviewAndReads, TestDBBusy503 (-count=20: 20/20), TestDBInternalErrorNotLeaked. Counts (reviewer-verified): 171 top-level / 127 TestDB*
  across the 5 DB packages incl. internal/adminhttp (worker 26, dbtest 7, sim 56, admin 67, adminhttp 15 of which 13 TestDB*).
  Mutations (each restored): no Host check -> addr_test.go:60 + handlers_db_test.go:260; no CrossOriginProtection ->
  :234; no content-type check -> :284; result always returned -> :422 and :461.
  Implementer decisions for the reviewer to judge: only literal 127.0.0.1:<port> accepted (::1 and `localhost`
  refused as bind addresses); 413 for oversized bodies, 400 for unknown JSON fields; preview requires JSON content type
  though it reads no body; admin result structs have no JSON tags (Go field names like InboxID, Conflicts; Conflict
  fields snake_case) -> consider adding json tags (in 7b fix round or 7c) so the UI gets consistent keys; ErrChanged
  message may include wrapped apply error text (check against "500 does not leak" intent).
  Handoff (2026-11-18, session 3): review r1 CHANGES REQUIRED (1 blocking: untested not_undoable/undone/changed
  mappings; should-fix: raw pg text in 409 changed/503 busy, JSON shape -> DTOs; 5 nits) -> ALL FIXED by a sonnet
  implementer (dto.go, errors_test.go, TestDBUndoTwiceAndPreviewUndone, TestDBWireKeysOnRealResponses; 8 mutations
  each fail a named test; 129 TestDB* pass: worker 24, dbtest 7, sim 31, admin 52, adminhttp 15; adminhttp 21 top-level).
  Lead added the 7b implementation note in docs/phase7-plan.md.
- 2026-11-19: review r2 APPROVED (all r1 findings fixed; reviewer re-ran 2 mutations). Its should-fix done by the lead:
  mux 404 code is now no_route (handler 404 stays not_found), TestDBNotFound404 checks code+message (mutation
  "jsonErrors ignores Content-Type" fails it at handlers_db_test.go:208). Open r2 nits for 7c: a mounted FileServer's
  plain-text 404s will become JSON no_route (decide deliberately); rawJSON maps invalid JSON to null silently.
  /verify: test ok (11 pkgs), build ok (now also bin/admin.exe), db-test 129 TestDB* pass, chaos seeds 1-3
  `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=38 hard_kills=5` (scratchpad, not
  evidence). Note: run reset-data BEFORE db-test after a chaos run (the truncate guard refuses foreign rows).
  7b COMMITTED 9cb1405 and PUSHED (main level with origin).
- Handoff (2026-11-19, session 4): 7c (UI) IMPLEMENTED (sonnet), review r1 APPROVED (Opus, no blocking), all 5 nits
  FIXED (sonnet): numeric-only #/event ids, "."/".." customer ids refused, el() attribute allow-list (throws) +
  TestElAttributeAllowList, more banned sinks, actor maxlength 200, paging null guard, nav re-click refresh, Loading...,
  timeline "newest arrival first". Files (UNCOMMITTED): internal/adminhttp/server.go (M), static.go, static_test.go,
  static/{index.html,app.js,style.css}. GET /{$} index; GET /static/{name} only the 3 embedded names (explicit
  content-type map; else JSON no_route 404, a lead decision). adminhttp 27 top-level tests; TestDB* 129 unchanged.
  vet/gofmt/test ok after the nits; db-test last ran green BEFORE the nits (nits touched only app.js + static_test.go).
  OPEN acceptance (plan 7c): manual click-through. USER DECISION: the lead AUTOMATES it (headless Edge via the
  DevTools protocol, driven by a node 24 script in the scratchpad (built-in WebSocket, no deps); not evidence).
  Plan for it: dev.ps1 build; reset-data; receiver in background; chaos poison run (e.g. -seeds 1 -poison 2 with
  -supervise bin/worker.exe; it leaves the last seed's ~80 rows incl. dead=2, enough for "Older" paging); stop the
  receiver; bin/admin.exe serve (default 127.0.0.1:8090) in background; msedge --headless --remote-debugging-port.
  Steps: dead list -> event; Preview; Replay (actor+reason) -> ok notice + re-read; Replay again -> refusal with
  action #; Undo a done event (newest for its customer) -> ok; Undo again -> not_undoable; Undo an older event of a
  customer with newer changes -> conflict list; buttons disabled in flight; "Older" paging; #/event/abc -> Unknown
  page; check no console errors. UI hooks: buttons "Preview apply (writes nothing)", "Replay", "Undo", "Older";
  inputs #actor, #reason; notices div.notice.{ok,error,...}. Stop every process by PID; reset-data after.
  EXACT NEXT STEP: that click-through, then fix anything found (re-review if behaviour changes), /verify (reset-data
  BEFORE db-test), checkpoint B commit of 7c (user OK), ask push, then 7d (evidence, screenshots, results doc, 0006,
  interview notes). No agents or project processes running at handoff; Postgres container up.
- 2026-11-19 (session 5): click-through DONE (scratchpad clickthrough.mjs + ct_run2.txt + shots/, not evidence):
  29/29 checks pass on chaos seed 1 poison 2 data (86 rows). It found 1 UI bug, fixed by the lead: undoNotice said
  "event status now <d.status>" but UndoResult.Status is the status BEFORE the undo (showed "now done"); now
  "was <status>, generation N; event status now undone" (mirrors FormatUndo). Only expected 409/404 network logs,
  no JS errors. Headless Edge children survive taskkill /T: stop them by PID matched on the edgeprof command line.
  dev.ps1 test ok; dev DB reset. User skipped a re-review of that fix. /verify ok (11 pkgs, build, chaos 1-3
  `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=34 hard_kills=4`, 129 TestDB*).
  7c COMMITTED 0b42f07 and PUSHED (main level with origin).
- Handoff (2026-11-19, session 5): 7d IN PROGRESS, all UNCOMMITTED (on purpose, checkpoint B pending):
  evidence run (experiment-runner sonnet) from clean 0b42f07 (admin/worker/receiver vcs.modified=false):
  results/phase7-dashboard-smoke.md, docs/phase7-results.md, docs/img/dashboard-*.png (7). All plan-7d expectations
  met; poison dead in 11.7971117 s with WORKER_LEASE=1s (one run). Evidence review r1 CHANGES REQUIRED (unrecorded
  console 404 claim, lease context, limitations, loop not shown, wording) -> fixed by the lead; r2 APPROVED, its 2
  nits fixed. Deviations (in the doc): curl.exe not Invoke-RestMethod (PS 5.1 throws on 4xx); screenshots via CDP.
  DONE, NOT reviewed (implementer sonnet, docs only): docs/decisions/0006-dashboard-localhost-security.md (new) and
  README.md "Admin dashboard (Phase 7)" section between Quick start and Layout (+ Layout line `dashboard/ React UI`
  replaced by internal/adminhttp/). Implementer's uncited claims for the reviewer: 0006 Consequences cites mutation
  results only from CLAUDE.md Status (labelled; maybe cut); README says admin serve needs DATABASE_URL in .env and
  dev.ps1 build makes bin/admin.exe (true: verified this session); README nav labels not checked against app.js.
  2026-11-19 (session 6): 0006+README review CHANGES REQUIRED (1 blocking: Consequences overclaimed "each layer has
  a test" + mutation claim cited only CLAUDE.md -> cut) -> all fixed by the lead with the reviewer's wording; README
  status line updated now (phases 1-7). Interview notes Phase 7 (interview-coach sonnet) review CHANGES REQUIRED
  (1 blocking: same "each layer" overclaim; added Q10 audit-id-never-committed) -> fixed by the lead. ROADMAP 7d
  ticked, Phase 7 DONE. Open code nits for Final polish: server.go:34 comment says actor <= 100 (code/UI: 200);
  addr_test.go:50 case name "placeholder 200" is stale; cmd/chaos/main.go:440 `b.WriteString(line + "\n")`
  (gopls writestring lint, style only); internal/sim/sim_test.go:152 `PoisonID(5, 0) != PoisonID(5, 0)` (SA4000,
  intentional determinism check, assign to vars; the assertion is weak by nature).
  7d COMMITTED 192baae and PUSHED. PHASE 7 DONE.
- Phase 8 (2026-11-19): plan APPROVED (all defaults Q1-Q10), docs/phase8-plan.md. Existing ci.yml was green but
  skipped every TestDB* (no RELAYGUARD_DB_TESTS). GitHub checked: repo PUBLIC, Actions enabled, workflow
  permissions read. 8a review r1 APPROVED (should-fix: per-SHA concurrency group on main). /verify ok (11 pkgs,
  build; chaos skipped: no .go change since 0b42f07). 8a COMMITTED 0ca60ff and PUSHED. CI runs (raw facts for 8c's
  phase8-results.md; logs in scratchpad run_8a*.log, not evidence):
  main 0ca60ff run 44674527638 success, job 04:27:35Z->04:28:43Z, 6 migrations OK, 11 pkgs ok, 129 TestDB* PASS,
  0 SKIP (gh log shows 131 "--- PASS: TestDB" matches: 2 are the guard script's own source echoed);
  ci-red/8a-db 8e2c0e7 run 44676583712 failure at "Go tests": handlers_db_test.go:243 status 200, want 403,
  --- FAIL: TestDBCrossSitePost403; ci-red/8a-skip 737c9db run 44676583762 failure at "Skip guard" ("DB tests were
  skipped (dbtest skip message found in the log)."), Go tests step green. Branches not merged; both DELETED (user
  OK 2026-11-20; runs stay in Actions history). User gets GitHub failure emails for red-proof runs: expected,
  nothing to "resolve" (explained to the user).
- Handoff (2026-11-20, session 6): 8b IMPLEMENTED (sonnet), NOT reviewed, NOT committed. Files (UNCOMMITTED):
  .github/workflows/ci.yml (new `chaos` job; `test` unchanged), scripts/ci-chaos-gate.sh,
  scripts/ci-chaos-gate-test.sh (14 cases, passes in Git Bash), scripts/testdata/ci-gate/*.txt (7 SYNTHETIC logs;
  .txt because .gitignore ignores *.log). Also uncommitted on purpose (go with the 8b commit): CLAUDE.md Status,
  docs/ROADMAP.md (8a ticked). Implementer notes for the reviewer: committed results/phase6-*.md hold no RESULT
  line (gate was checked against RESULT lines rebuilt from their numbers, scratchpad rg.log/nv.log); receiver stop
  via PID file + kill -0 poll; no -timeout flag (default 3 min/seed); gate parses key=value by name; chaos job
  steps: checkout, setup-go, gate self-test, migrate, secret, build, start receiver, R1, R2, stop receiver, N1, upload.
  8b review r1 APPROVED (Opus; workflow, PIPESTATUS, receiver across steps, masking, SHAs, N1 ordering all ok).
  TO APPLY (should-fix): (1) scripts/ci-chaos-gate.sh:49-55 repeated keys: last value wins (`violations=5 ...
  violations=0` passes clean) -> in each case arm fail if already set, e.g. `seeds=*) [ -z "$seeds" ] || fail
  "duplicate seeds= field"; seeds=${field#seeds=} ;;` (same for failing_seeds, violations) + canned dup-field.txt
  self-test case; (2) :49 unquoted `for field in $lines` glob-expands -> `read -r -a fields <<< "$lines"; for field
  in "${fields[@]}"`. Nits: :32 require expected_seeds >= 1 (exit 2); self-test `expect usage` cases (non-numeric
  exit_code/expected_seeds -> exit 2); optional: stop-receiver step polls until 8080 is free
  (`! (exec 3<>/dev/tcp/127.0.0.1/8080) 2>/dev/null`). Small: lead or a sonnet implementer; rerun the self-test.
  2026-11-20 (session 7): ALL of the above APPLIED by the lead (dup-key fail + dup-field.txt, read -a, expected>=1,
  5 `usage` self-test cases, stop step also polls port 8080). Self-test 20/20; mutation "drop the violations dup
  check" -> dup-field case BAD. /verify: test ok (11 pkgs), build ok; chaos skipped (no .go change since 0b42f07).
  8b COMMITTED b20348a and PUSHED. CI runs (raw facts for 8c; logs in scratchpad run_8b_{main,app,checker}.log of
  session 7, not evidence): main b20348a run 44766247687 success (test 15:44:13Z->15:44:58Z, 129 TestDB* PASS,
  0 SKIP; chaos 15:44:13Z->15:45:22Z): R1 `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0
  restarts=35 hard_kills=4`, R2 `RESULT target=relayguard seeds=1 failing_seeds=0 violations=0 restarts=28
  hard_kills=2` (dead=2 done=80 stale=4), N1 `RESULT target=naive seeds=3 failing_seeds=3 violations=60 restarts=35
  hard_kills=1`, all GATE PASS. ci-red/8b-app 9b2a718 (credits := AmountPaid/100*2) run 44774125059 failure, both
  jobs: R1 `RESULT target=relayguard seeds=3 failing_seeds=3 violations=144 restarts=33 hard_kills=3` + GATE FAIL
  (clean) exit 1; test job 31 top-level TestDB* FAIL. ci-red/8b-checker eb06742 (CheckState returns nil, 0, nil)
  run 44774125003 failure, chaos only: R1/R2 green (R1 restarts=32 hard_kills=2), N1 `RESULT target=naive seeds=3
  failing_seeds=0 violations=0 restarts=35 hard_kills=1` + `GATE FAIL (violations): chaos exit code was 0, expected
  1`; test job GREEN. FINDING: no Go test calls CheckState/checkState, so a no-op checker passes all unit/DB tests;
  only N1 catches it (record in 8c results + 0007; whether to add a DB test is the user's call). Both branches
  DELETED (user OK 2026-11-20). ROADMAP 8b ticked.
  446218e (TestDBCheckStateRules, closes the 8b-checker gap; 130 TestDB*; CI run 44782779433 green) committed and
  pushed. 2026-11-20 (session 8): 8c docs (sonnet drafts) reviewed: results+0007+README r1 CHANGES REQUIRED (2 blocking:
  wrong DB-package timing range, 0007 CLAUDE.md-only citation; red-proof mutations now quoted verbatim from
  `git show`) -> fixed by the lead, r2 APPROVED; interview notes Phase 8 r1 CHANGES REQUIRED (121 vs 149 SKIP,
  "proves" wording, coach-session leakage) -> fixed, r2 one fix ("4 runs with a chaos job") -> APPROVED. Raw CI
  logs: scratchpad of session 2996b1f6-... (run_<id>.log, meta_<id>.json). ROADMAP 8c ticked. PHASE 8 DONE once
  the 8c commit lands. Open: optional CI red proof for TestDBCheckStateRules (interview notes "What I'd do next").
  8c COMMITTED 6db7584 and PUSHED; CI run 44824303836 success. PHASE 8 DONE.
- Phase 9 (2026-11-20, session 8): plan APPROVED (Q2-Q10 defaults; Q1 = yes, gated keyless naive sender, rule-4
  exception now written in Rule 4), docs/phase9-plan.md (steps 9a-9f, one commit each; 9b implementer OPUS).
  UNCOMMITTED (on purpose, go with the 9a commit): docs/phase9-plan.md, CLAUDE.md (Status, Rule 4, Final polish
  nits), docs/ROADMAP.md (Phase 9 status line). No agents or project processes running at handoff.
  2026-11-20 (session 9): 9a IMPLEMENTED (sonnet): migrations/00007_outbox.sql (applied to dev DB),
  internal/outbox (Writer, IdempotencyKey rg:stripe:<event_id>:<kind>; Message unused until 9b),
  internal/dbtest/outbox.go, app.Apply(ctx, tx, rec, out, evt, hooks) at 4 call sites (worker, preview, dbtest,
  preview_db_test), outbox in the 3 TRUNCATE sites, 12 new DB tests (cmd/worker/outbox_db_test.go + admin/sim).
  Payloads {to, customer_id} / {to, invoice_id, credits} / {to, subscription_id, status}; to = stored email or null.
  Review r1 (Opus) APPROVED; should-fix (test rename -> TestDBOutboxNoneOnFailedApply, deviation note in the plan)
  + nits (worker savepoint comment, Message comment) done by the lead; skipped nits: generation CHECK, outbox unit test.
  Mutations (each fails a named test): pool not tx -> outbox_db_test.go:229 + preview_db_test.go:620; enqueue before
  stale decision -> :159 (after strengthening the test); drop outbox_once -> :281; omit outbox from Reset ->
  reset_db_test.go:44. 142 TestDB* pass (was 130). Smoke (scratchpad, not evidence): crash 1-3 `RESULT
  target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=38 hard_kills=6`; poison 1 `RESULT
  target=relayguard seeds=1 failing_seeds=0 violations=0 restarts=28 hard_kills=2` (dead=2 done=81 stale=3).
  Note: block-env.ps1 hook blocks commands containing ".Env" (e.g. cmd.Env); write such files with Write.
  9a COMMITTED b341991 and PUSHED. CI run 44834650059 success (test 23:09:20Z->23:10:04Z, 142 TestDB* PASS,
  0 SKIP; chaos 23:09:20Z->23:10:24Z): R1 `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0
  restarts=32 hard_kills=2`, R2 `RESULT target=relayguard seeds=1 failing_seeds=0 violations=0 restarts=28
  hard_kills=3`, N1 `RESULT target=naive seeds=3 failing_seeds=3 violations=61 restarts=37 hard_kills=2`, all GATE
  PASS (log: scratchpad of session ca2cddec-..., run_44834650059.log, not evidence).
  Handoff (2026-11-20, session 9): 9b IMPLEMENTED (implementer OPUS), NOT reviewed, NOT committed. Files
  (UNCOMMITTED; CLAUDE.md Status also goes with the 9b commit): cmd/relay/{main.go,main_test.go,relay_db_test.go},
  internal/sink/{sink.go,sink_test.go} (SYNTHETIC), internal/outbox/outbox.go (+HeaderIdempotencyKey,
  ParseIdempotencyKey) + outbox_test.go, dev.ps1 (build relay, `relay` task, db-test ./cmd/relay/).
  Relay: claim own stmt FOR NO KEY UPDATE SKIP LOCKED ORDER BY next_attempt_at,id, attempts+1, token (id,attempts)
  (no generation: outbox.attempts never resets; add one if an admin resend is ever built); attempts>8 at claim ->
  dead fenced; 2xx mark-sent unfenced (status='pending' guard only); retryable (no response/timeout/5xx/409/429) and
  permanent (other non-2xx, incl. 3xx: redirects not followed) fenced on attempts=$tok AND status='pending'; dead at 8.
  No tx/lock during HTTP (TestDBRelayHoldsNoLockDuringSend). Defaults RELAY_LEASE 10s, RELAY_SEND_TIMEOUT 5s,
  SINK_URL required. Implementer report: vet/gofmt ok, test 14 pkgs ok, build ok (bin/relay.exe), 153 TestDB*
  (worker 33, relay 11, dbtest 7, sim 33, admin 54, adminhttp 15), -race ok on sink+relay (50 concurrent same-key
  -> 1 effect). Mutations: random key -> relay_db_test.go:416; unfenced failure -> :454; mark-sent before send ->
  :188; extra: fenced mark-sent -> :487. 4 tests beyond plan (StaleSuccessStillMarksSent, DeadButDelivered,
  TimeoutRetries, HoldsNoLockDuringSend). OPEN for the reviewer/user: (1) 9a payloads carry no event_id/kind, so
  the sink attributes by parsing the key; the 9e red proof (random key) would then show effect_unexpected, not
  effect_duplicate; options: add event_id+kind to payloads (changes 9a tests) or 9c handles unattributed keyed
  effects; 9d's keyless naive sender needs event_id/kind in the body anyway. (2) 9c must pass RELAY_SEND_TIMEOUT
  below -lease (e.g. 500ms with -lease 1s) or the relay refuses to start.
  Handoff (2026-11-22, session 10): 9b review r1 (Opus) APPROVED with 3 should-fixes; USER DECISION: do all fixes
  incl. open item 1 option (a). Applied (sonnet): recordFailure status guard now tested
  (TestDBRelayStaleFailureAfterDeadIgnored / ...AfterSentIgnored: deadLetterCrashed lowers attempts 9->8, so a stale
  claim-8 token matches again; only status='pending' protects); claim-token comment corrected; *url.Error stripped
  so SINK_URL path/query never reaches last_error/logs; TestSendDoesNotFollowRedirects; 408 retryable (lead
  choice), 3xx permanent (commented); `_, _ = io.Copy`; payloads carry event_id + kind, stamped once in
  outbox.Writer.Enqueue (map[string]any, rejects caller-set keys; TestEnqueueRejectsReservedPayloadKeys; 9a
  expected payloads updated); 9b implementation note added in docs/phase9-plan.md. r2 (Opus) CHANGES REQUIRED only
  for a duplicated sameRow (pasted by a late stray process of the implementer) -> removed by the lead. Lead re-ran:
  vet/gofmt ok, test 14 pkgs ok, db-test 155 TestDB* PASS 0 FAIL 0 SKIP (relay 13); mutation drop
  `AND status='pending'` from recordFailure (main.go:423) fails relay_db_test.go:597 and :633 (restored, cmp ok).
  Other mutations (implementer): no url.Error strip -> relay_db_test.go:315; no CheckRedirect -> main_test.go:132.
  Careful: running `go test` on DB packages directly needs DATABASE_URL + RELAYGUARD_DB_TESTS=1, else they SKIP
  silently and "pass". Open nit for 9c: sink ignores the key when the body has event_id/kind; 9c may report a
  body/key mismatch. 9c must pass RELAY_SEND_TIMEOUT below -lease (e.g. 500ms with -lease 1s).
  No r3 needed (the only r2 finding was the duplicate). 2026-11-22 (session 11): build ok (bin/relay.exe); smoke
  (scratchpad smoke9b_*.txt, not evidence): crash 1-3 `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0
  restarts=35 hard_kills=5`; poison 1 `RESULT target=relayguard seeds=1 failing_seeds=0 violations=0 restarts=29
  hard_kills=3` (dead=2 done=80 stale=4). ROADMAP 9b ticked. 9b COMMITTED 5d7971b and PUSHED. CI run 45090255699
  success (test 00:41:37Z->00:42:26Z, 155 TestDB* PASS, 0 SKIP; chaos ->00:42:44Z): R1 `RESULT target=relayguard
  seeds=3 failing_seeds=0 violations=0 restarts=33 hard_kills=2`, R2 `RESULT target=relayguard seeds=1 failing_seeds=0
  violations=0 restarts=27 hard_kills=2` (dead=2 done=82 stale=2), N1 `RESULT target=naive seeds=3 failing_seeds=3
  violations=60 restarts=35 hard_kills=1`, all GATE PASS (log: scratchpad of session 88db2bfb-..., not evidence).
  9c (session 11): implementer OPUS (expected-set + undo-snapshot logic, per plan): internal/sim/outbox_check.go
  (CheckOutbox, WaitOutboxIdle, GuardedUndo), cmd/chaos -outbox/-sink-*/-supervise-relay, Supervisor.SeedOffset.
  Smoke 1 (relay shares worker faults) had 1 outbox_dead -> USER DECISION: keep the rule, lighter relay faults via new
  -relay-crash-rate/-relay-kill-interval (sonnet); 0.05/5s seeds 1-3 and 4-6 0 violations (absorbed 54, 27).
  USER DECISION: key/body mismatch at the sink = option (a), document only (0008/results; flag = Final polish).
  Review r1 (Opus) APPROVED; should-fixes done: GuardedUndo + TestDBGuardedUndo, TestDBOutboxCheckReplayedEvent
  (sonnet); plan note lists all beyond-plan choices, smoke-1 wording matches saved output (lead). Skipped nit: main's
  meta-line gating untested. 161 TestDB* (sim 39). /verify ok (14 pkgs, build, chaos 1-3 `RESULT target=relayguard
  seeds=3 failing_seeds=0 violations=0 restarts=34 hard_kills=4`). 9c COMMITTED 2ca19e1 and PUSHED. CI run 45102207025
  success (test 02:47:39Z->02:48:27Z, 161 TestDB* PASS, 0 SKIP; chaos ->02:48:47Z): R1 `RESULT target=relayguard
  seeds=3 failing_seeds=0 violations=0 restarts=32 hard_kills=1`, R2 `RESULT target=relayguard seeds=1 failing_seeds=0
  violations=0 restarts=28 hard_kills=2`, N1 `RESULT target=naive seeds=3 failing_seeds=3 violations=62 restarts=35
  hard_kills=0`, all GATE PASS. This Status edit is uncommitted, goes with 9d.
  Handoff (2026-11-22, session 11): 9d IMPLEMENTED (sonnet) but the agent was STOPPED by the user's request right after
  its last smoke, BEFORE its final report: no report, so its checks/mutations are UNVERIFIED. Files (UNCOMMITTED):
  cmd/naive/main.go (M; Rule 4: only the gated keyless send is allowed, verify the hunk), cmd/naive/{sink.go,
  sink_test.go,handler_db_test.go} (new), internal/sim/{outbox_naive.go,outbox_naive_test.go} (new),
  cmd/chaos/{main.go,main_test.go} (M), dev.ps1 (M, probably db-test adds ./cmd/naive/: check). Scratchpad (session
  88db2bfb-..., not evidence): smoke9d_1 naive seeds 1-3 -outbox `RESULT target=naive seeds=3 failing_seeds=3
  violations=116 restarts=38 hard_kills=2 outbox_rows=0 raw_deliveries=297 effects=297 duplicates_absorbed=0
  relay_restarts=0 relay_kills=0` (per-kind counts not yet checked: smoke9d_1v.txt); smoke9d_2 N1 no outbox
  `RESULT target=naive seeds=3 failing_seeds=3 violations=62 restarts=37 hard_kills=1`; smoke9d_3 relayguard outbox
  (relay 0.05/5s) `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=51 hard_kills=25
  outbox_rows=240 raw_deliveries=300 effects=240 duplicates_absorbed=60 relay_restarts=55 relay_kills=9`;
  dbtest9d.txt (tail ok). No processes running, ports 8080/8091 free, dev DB reset.
  EXACT NEXT STEP: lead verifies 9d itself (git diff cmd/naive/main.go vs Rule 4; vet, gofmt, dev.ps1 test,
  reset-data + db-test with TestDB* count (was 161); per-kind counts in smoke9d_1v.txt, hypothesis effect_duplicate
  > 0; the 3 mutations from the brief: send without SINK_URL, send with a key, naive judged with relayguard notice
  rules), fix gaps with a small sonnet follow-up if needed, then reviewer (Opus) r1, /verify, commit 9d (user OK).
  No agents or project processes running; dev DB reset; Postgres container up.
  2026-11-26 (session 12): lead VERIFIED 9d, no gaps. naive/main.go hunk = sinkURL field + doc comment + one
  s.notify before before_response (Rule 4 ok). vet/gofmt ok, test 15 pkgs ok, db-test 164 TestDB* PASS 0 FAIL 0 SKIP
  (naive 3). Mutations (each restored, cmp ok): no SINK_URL gate -> TestNotifyUnsetMakesNoRequest (via nil-pool
  panic); Idempotency-Key sent -> sink_test TestNotifySendsOnceWithoutKey + handler_db_test.go:90 (2 DB tests);
  notice exemption dropped from unexpected -> outbox_naive_test.go:73 "notice for unknown event"; lastSub notices
  required -> :73 "missing notice". Lead smoke (scratchpad smoke9d_lead_*, not evidence): naive 1-3 -outbox
  `RESULT target=naive seeds=3 failing_seeds=3 violations=121 restarts=38 hard_kills=2 outbox_rows=0
  raw_deliveries=298 effects=298 duplicates_absorbed=0 relay_restarts=0 relay_kills=0` (effect_duplicate 17/17/14,
  effect_missing 2/3/0); N1 `RESULT target=naive seeds=3 failing_seeds=3 violations=69 restarts=40 hard_kills=2`
  (no effect_*/Outbox lines). Review r1 (Opus) APPROVED + 4 should-fixes, USER DECISIONS: naive notices also judged
  effect_unexpected by history+kind (plan deviation, 9d note in docs/phase9-plan.md); keep O1 sink fault rates for N9
  with a no-retry caveat. Fixes (sonnet): superviseEnv always passes SINK_URL (empty without -outbox); failed-apply
  step in handler_db_test; outboxCheckLine caveats; nits. r2 (Opus) APPROVED; its should-fix done by the lead:
  Supervisor.childEnv + TestChildEnvExtraOverridesInherited (checks Cmd.Environ) and TestLoadDotEnvKeepsExistingEmptyValue;
  mutations flipped append order -> supervise_test.go:35, dotenv `Getenv != ""` -> dotenv_test.go:26. /verify: test
  16 pkgs ok, build ok, chaos 1-3 `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=32
  hard_kills=2`, db-test 164 TestDB* PASS 0 FAIL 0 SKIP; receiver stopped, dev DB reset. 9d COMMITTED 0a09383 and
  PUSHED (main level with origin). CI run 45897381660 success (test 21:19:59Z->21:21:02Z, 164 top-level TestDB* PASS,
  0 SKIP; chaos ->21:21:10Z): R1 `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=38
  hard_kills=5`, R2 `RESULT target=relayguard seeds=1 failing_seeds=0 violations=0 restarts=27 hard_kills=2`, N1
  `RESULT target=naive seeds=3 failing_seeds=3 violations=60 restarts=35 hard_kills=1`, all GATE PASS (log: scratchpad
  of session a5933d99-..., run_45897381660.log, not evidence; other RESULT lines in it are the gate self-test's canned logs).
  Commit-message tip: the block-env hook blocks any command whose text names the dotenv file; write the message with
  Write and `git commit -F <file>`. `gh run list --commit` needs the FULL sha (short sha -> empty list).
  Handoff (2026-11-26, session 12): this Status edit is uncommitted (goes with the 9e commit). No agents or project
  processes running; dev DB reset; Postgres container up (Docker Desktop had to be started this session).
  EXACT NEXT STEP: 9e per docs/phase9-plan.md "### 9e" (sonnet implementer): ci.yml builds relay, step R3 (outbox
  run, gate `clean 2`, upload bin/relay-supervised.log), gate self-test canned SYNTHETIC log with outbox fields; review;
  /verify; commit + push (user OK); then red proof branch ci-red/9e-key (random key per attempt -> R3 red with
  effect_duplicate; push and later delete need the user's OK). Note from the 9d review: CI N1 runs without -outbox,
  so the naive CheckNaiveEffects wiring is covered only by smokes and 9f's N9.
  Watch tip: `gh run list --commit <sha>` may be empty right after push; retry before `gh run watch`.
  2026-11-26 (session 13): 9e IMPLEMENTED (sonnet): ci.yml builds relay, step R3 (plan command + -v) between R2 and
  the receiver stop, uploads bin/relay-supervised.log; gate unchanged; 2 SYNTHETIC canned logs, self-test 23/23.
  Local R3 (scratchpad, not evidence) `RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=42
  hard_kills=24 outbox_rows=161 raw_deliveries=202 effects=161 duplicates_absorbed=41 relay_restarts=40
  relay_kills=10`, GATE PASS. Review r1 (Opus) APPROVED; should-fix -v + timeout comment done by the lead, 9e note
  in docs/phase9-plan.md (red proof may also show effect_missing). /verify: test 16 pkgs ok, build ok; chaos skipped
  (no .go change since 0a09383). 9e COMMITTED 77e86a9 and PUSHED. CI run 45903007860 success (test
  22:10:12Z->22:11:11Z, 164 top-level TestDB* PASS, 0 FAIL, 0 SKIP; chaos 22:10:13Z->22:12:00Z): R1 `RESULT
  target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=35 hard_kills=2`, R2 `RESULT target=relayguard
  seeds=1 failing_seeds=0 violations=0 restarts=27 hard_kills=2`, R3 `RESULT target=relayguard seeds=2
  failing_seeds=0 violations=0 restarts=36 hard_kills=15 outbox_rows=162 raw_deliveries=204 effects=162
  duplicates_absorbed=42 relay_restarts=39 relay_kills=7`, N1 `RESULT target=naive seeds=3 failing_seeds=3
  violations=60 restarts=35 hard_kills=1`, all GATE PASS (log: scratchpad of session 088d93f0-...,
  run_45903007860.log, not evidence). Red proof ci-red/9e-key e821ec3 (relay header key = stored key + ":" +
  UnixNano, cmd/relay/main.go:332) run 45903656357 failure, both jobs: R1/R2 GATE PASS, R3 `RESULT
  target=relayguard seeds=2 failing_seeds=2 violations=192 restarts=39 hard_kills=21 outbox_rows=163
  raw_deliveries=205 effects=205 duplicates_absorbed=0 relay_restarts=39 relay_kills=9` kinds seed 1
  effect_duplicate=14 effect_missing=81, seed 2 effect_duplicate=15 effect_missing=82, `GATE FAIL (clean): chaos
  exit code was 1, expected 0`; N1 not run (job stops at R3). Test job: FAIL cmd/relay only (TestDBRelayCrashAfterSend
  ResendsSameKey, DeadButDelivered, Permanent4xxDead, SendsAndMarksSent, StaleSuccessStillMarksSent).
  Log: run_45903656357.log same scratchpad. Branch DELETED local + origin (user OK 2026-11-26). ROADMAP 9e ticked.
  Status + ROADMAP tick committed d3a1406 and pushed. Next: 9f per docs/phase9-plan.md "### 9f".
  Handoff (2026-11-26, session 13): 9f IN PROGRESS, all UNCOMMITTED (on purpose, checkpoint B pending). Evidence run
  (experiment-runner sonnet) from clean d3a1406 (worker/relay/naive/chaos vcs.modified=false; receiver via go run):
  O1 `RESULT target=relayguard seeds=20 failing_seeds=0 violations=0 restarts=343 hard_kills=121 outbox_rows=1526
  raw_deliveries=1792 effects=1526 duplicates_absorbed=266 relay_restarts=248 relay_kills=47`; O2 poison 1-5 0 viol
  dead=2 each; O3 undo-all newest 1-5 0 viol undone=382 undo_refusals=0; O4 lost-ack only 1-5 0 viol, 0 restarts/kills,
  absorbed 43 = lost acks 43; N9 `RESULT target=naive seeds=20 failing_seeds=20 violations=780 ... raw_deliveries=1716
  effects=1716 duplicates_absorbed=0` (effect_duplicate 255, effect_missing 104). R1/R2 regression clean (scratchpad).
  Files: results/phase9-{outbox-crash,outbox-poison,outbox-undo,outbox-lostack,naive-outbox}.md (byte-identical to
  scratchpad copies), docs/phase9-results.md, docs/decisions/0008-transactional-outbox.md (implementer sonnet),
  README.md (Phase 9 section, Layout, status 1-9), CLAUDE.md (this). Raw outputs: scratchpad of session 088d93f0-...,
  9f/ (O1..O4.txt, N9.txt, vcs.txt, ...) and run_45903007860.log / run_45903656357.log.
  Results doc review r1 (Opus) CHANGES REQUIRED (blocking: unsaved go version -m block; should-fix: timeout claim,
  O2 poison weak by construction, O4 lost-ack match, raw_deliveries excludes 503 attempts, commands as recorded;
  nits) -> ALL FIXED by the lead (vcs.txt pasted; CI section now cites the CI logs, not CLAUDE.md).
  Review (Opus) of results r2 + 0008 r1 + README r1 FINISHED: all CHANGES REQUIRED (results: 1 blocking = slowest
  seed is 34.312 s O1 seed 20, not 33.272; 1 should-fix CI job times; nits. 0008: 3 should-fix (option 7 UUID fair,
  TTL bound, "unit-level" -> DB tests); nits. README: 1 should-fix (extra-checks caveat in headline)). Findings with
  exact replacement wording saved in scratchpad of session 088d93f0-...: review_9f_r2.md. NOT yet applied (handoff).
  No agents running. interview-coach FINISHED: Phase 9 section appended to
  docs/interview-notes.md (uncommitted, NOT reviewed). Its uncited claims for the reviewer: dead-letter lowers
  attempts 9->8 so a stale token matches again, and the status='pending' mutation (both only in CLAUDE.md Status:
  cite code/tests or cut); "several relays are Phase 10" (plan question list only); cross-refs by section name to the
  results doc/0008 (re-check after their fixes); it left out "relay DB tests failed in the red proof" (not in the
  results doc; could add to phase9-results 9e section from run_45903656357.log). EXACT NEXT STEP: apply review_9f_r2.md
  findings (lead, small wording; full path C:\Users\adabs\AppData\Local\Temp\claude\bae3b7b563753f5f\088d93f0-b3c7-49d0-b947-ca9fbbe63860\scratchpad\review_9f_r2.md), re-review (r3 results, r2 0008/README), then review the interview
  notes (reviewer), tick ROADMAP 9f + Phase 9 DONE status line, /verify (no .go change since d3a1406: chaos may be
  skipped), checkpoint B: commit 9f (user OK), push (user OK), watch CI. Dev DB reset, no project processes running.
  2026-11-27 (session 14): review_9f_r2.md fixes applied (lead). Review r3 (Opus): README r2 + 0008 r2 APPROVED (nits
  applied); results r3 CHANGES REQUIRED (effect_* caveat; red-proof test job line) and interview notes r1 CHANGES
  REQUIRED (1 blocking Q10 "same checker code", 8 should-fix, nits) -> ALL applied by the lead (summary: scratchpad of
  session 9d97b8ca-..., review_9f_r3.md). Mutation re-run by the lead (drop `AND status = 'pending'`, main.go:423):
  exactly 2/13 TestDBRelay* fail, :597 (dead row overwritten) and :633 (outbox_check CHECK violation); restored,
  cmp-identical; recorded in docs/phase9-plan.md 9b note. Review r4 (Opus): results, plan note, 0008, README APPROVED;
  interview notes 1 should-fix ("rescheduling" -> "rewriting", dead case) + nits -> applied by the lead, no further round.
  ROADMAP 9f ticked, Phase 9 DONE. /verify: test 16 pkgs ok, build ok; chaos skipped (no .go change since d3a1406).
  9f COMMITTED dc30959 and PUSHED (main level with origin). CI run 46052200884 success (test 18:48:47Z->18:49:48Z,
  164 top-level TestDB* PASS, 0 FAIL, 0 SKIP; chaos ->18:50:37Z): R1 `RESULT target=relayguard seeds=3 failing_seeds=0
  violations=0 restarts=34 hard_kills=4`, R2 `RESULT target=relayguard seeds=1 failing_seeds=0 violations=0 restarts=30
  hard_kills=2`, R3 `RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=36 hard_kills=14
  outbox_rows=161 raw_deliveries=200 effects=161 duplicates_absorbed=39 relay_restarts=34 relay_kills=6`, N1 `RESULT
  target=naive seeds=3 failing_seeds=3 violations=62 restarts=38 hard_kills=2`, all GATE PASS (log: scratchpad of
  session 9d97b8ca-..., run_46052200884.log, not evidence). PHASE 9 DONE. This Status edit is uncommitted (goes with
  the next commit). Next: Phase 10 (stretch, scaling and load) needs a planner + user approval, or Final polish nits.
  Handoff (2026-11-27, session 14): USER DECISION: do the Final polish NITS first, before Phase 10. Nothing started yet.
  Collected list (lead, not yet confirmed with the user as the full scope): (1) internal/adminhttp/server.go:34 comment
  says actor <= 100 (code/UI: 200); (2) internal/adminhttp/addr_test.go:50 stale case name "placeholder 200";
  (3) cmd/chaos/main.go:440 `b.WriteString(line + "\n")` (gopls writestring lint); (4) internal/sim/sim_test.go:152
  `PoisonID(5, 0) != PoisonID(5, 0)` (SA4000; assign to vars). Line numbers are from Phase 7: re-grep before editing.
  Larger "Final polish" candidates (behaviour changes, need a plan/user OK, NOT nits): key/body mismatch flag under
  effect_conflict (phase9-plan 9c note); R3 gate requiring outbox fields (9e note); undo compensation (Q3); CI SHA pin
  bump (0007, Q6); ROADMAP "Final polish" items (README diagram, demo GIF, demo script, resume bullets).
  EXACT NEXT STEP: show the user nits (1)-(4), confirm scope; lead edits directly (small); vet/gofmt, dev.ps1 test
  (+ reset-data then db-test if a DB test file changes), /verify (chaos may be skipped for comment/test-only changes:
  (3) touches cmd/chaos non-test code, so run the chaos smoke), commit with this Status edit (user OK), push (user OK).
  Tree: only CLAUDE.md modified (this Status). No agents or project processes running; dev DB reset; Postgres up.
  2026-11-27 (session 15): nits (1)-(4) DONE by the lead (user OK on scope): server.go comment now actor <= 200,
  reason <= 1000 (reason was stale too); addr_test case "index 200"; chaos WriteString+WriteByte; sim_test assigns
  id1/id2 (%q). /verify: vet/gofmt ok, test 16 pkgs ok, build ok, chaos 1-3 `RESULT target=relayguard seeds=3
  failing_seeds=0 violations=0 restarts=38 hard_kills=4` (scratchpad, not evidence); db-test not needed (no DB test
  changed); receiver stopped, reset-data done. COMMITTED e21fee9 and PUSHED (user OK). CI run 46057114963 success
  (test 19:30:07Z->19:31:05Z, 164 top-level TestDB* PASS, 0 SKIP; chaos ->19:32:10Z): R1 `RESULT target=relayguard
  seeds=3 failing_seeds=0 violations=0 restarts=34 hard_kills=3`, R2 seeds=1 0 viol, R3 seeds=2 0 viol
  (duplicates_absorbed=42), N1 naive violations=60, all GATE PASS (log: scratchpad of session f95e1b9d-...,
  run_46057114963.log, not evidence; its violations=5 RESULT line is the gate self-test's canned dup-field.txt).
  This line is uncommitted (goes with the next commit).
- Phase 10 (2026-11-27, session 15): plan APPROVED (all defaults Q1-Q9), docs/phase10-plan.md (steps 10a-10e, 10b
  implementer OPUS). Lead deviation in 10a: fault-seed offsets spaced 5000 (not 1000), N/M <= 8 (note in the plan).
  UNCOMMITTED (go with the 10a commit): docs/phase10-plan.md, ROADMAP Phase 10 status, CLAUDE.md. 10a IMPLEMENTED
  (sonnet): internal/sim/supervise.go (SeedSpacing 5000, MaxStartsPerSupervisor 4999, MaxSupervisors 8,
  WorkerSeedOffset/RelaySeedOffsetFor, Supervisor.MaxStarts + Err()), cmd/chaos -workers/-relays (validateScale,
  supervisor slices, stopSups, supervisorsErr checked after each runOne -> exit 2), tests in both packages; 6
  mutations each fail a named test. Lead smokes (scratchpad smoke10a_*, not evidence): crash 1-3 -workers 4 `RESULT
  target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=38 hard_kills=12 workers=4` (all 4 logs applied
  events); -workers 1 `... restarts=32 hard_kills=0`, rerun `... restarts=32 hard_kills=2` (0 = timing); naive
  -workers 2 refused exit 1. Receiver stopped, reset-data done.
  Review r1 (Opus) CHANGES REQUIRED (1 blocking: per-copy SeedOffset/MaxStarts built inline in main, untested;
  should-fix: relay binary missing -> orphaned workers; guard only checked after runOne; nits) -> ALL FIXED (sonnet):
  buildSupervisors(supervisorSpec) + exported (*Supervisor).FaultSeedForStart (childEnv uses it),
  TestBuildSupervisorsPerCopySettings (mutations: all workers WorkerSeedOffset(0) -> main_test.go:523; drop MaxStarts
  -> :526), os.Stat both binaries before any Start, comment at the supervisorsErr check, nits; vet/gofmt/test/build ok.
  The r1 note "CI R4 must also upload bin/supervised-*.log" is in the plan's 10d section.
  Handoff (2026-11-27, session 15): review r2 (Opus) APPROVED (re-ran mutation A: fails main_test.go:523; restored,
  cmp ok). Open r2 nits (lead, small): main.go:686 supervisorLogPath doc comment detached (move above :729);
  optional: TestBuildSupervisorsPerCopySettings also asserts Seed/CrashRate/KillInterval/env for worker 0 vs relay 0.
  The smokes above ran BEFORE the r1 fixes (buildSupervisors refactor): rerun them (crash 1-3 -workers 4, then
  -workers 1) as part of /verify. EXACT NEXT STEP: r2 nits -> /verify (test, build, chaos smokes; db-test not needed, no DB
  test changed) -> checkpoint B: commit 10a with docs/phase10-plan.md, ROADMAP, CLAUDE.md (user OK) -> push (user
  OK) -> watch CI -> tick ROADMAP 10a -> 10b (implementer OPUS, per plan).
  Uncommitted: cmd/chaos/{main.go,main_test.go}, internal/sim/{supervise.go,supervise_test.go} (10a),
  docs/phase10-plan.md (new), docs/ROADMAP.md (Phase 10 status), CLAUDE.md. e21fee9's CI line above is also uncommitted.
  No project processes running; dev DB reset; Postgres up.
  2026-11-27 (session 16): r2 nits DONE by the lead (supervisorLogPath comment moved; per-copy test also checks
  Path/Seed/CrashRate/KillInterval/ExtraEnv per kind; mutation relay CrashRate = worker's -> main_test.go:567,
  restored, cmp ok). /verify: test 16 pkgs ok, build ok, chaos 1-3 `RESULT target=relayguard seeds=3 failing_seeds=0
  violations=0 restarts=35 hard_kills=5`; -workers 4 `... restarts=49 hard_kills=16 workers=4` (all 4 logs active);
  -workers 1 `... restarts=37 hard_kills=6` (scratchpad, not evidence); receiver stopped, reset-data done.
  10a COMMITTED 4d3c7e7 and PUSHED (user OK). CI run 46063698925 success (test 20:26:58Z->20:28:02Z, 164 top-level
  TestDB* PASS, 0 FAIL/SKIP; chaos ->20:28:56Z): R1 `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0
  restarts=33 hard_kills=2`, R2 `RESULT target=relayguard seeds=1 failing_seeds=0 violations=0 restarts=31
  hard_kills=3`, R3 `RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=36 hard_kills=18
  outbox_rows=162 raw_deliveries=203 effects=162 duplicates_absorbed=41 relay_restarts=37 relay_kills=8`, N1 `RESULT
  target=naive seeds=3 failing_seeds=3 violations=69 restarts=40 hard_kills=2`, all GATE PASS (log: scratchpad of
  session cda7b95f-..., run_46063698925.log, not evidence). ROADMAP 10a ticked (uncommitted, goes with 10b).
  10b (session 16): IMPLEMENTED (implementer OPUS): cmd/worker/concurrency_db_test.go (TestDBConcurrentWorkersHotCustomer,
  TestDBConcurrentSubscriptionInsertRace, TestDBChainIdOrderMatchesCommitOrder), lock-order comment at app.Apply +
  main.go fence, docs/decisions/0009-concurrent-workers-lock-order.md, exported sim.CheckChangeLogPrefixes (+test).
  No production behaviour change. Mutations (a)-(d) each fail a named test 20/20 (details: phase10-plan.md 10b note).
  Review r1 (Opus) CHANGES REQUIRED (1 blocking: false wait-chain sentence in 0009; plan note missing; subscription
  contention overclaim; nits) -> all fixed by the lead; r2 APPROVED, its 3 optional nits applied. 10e: 0009 already
  taken, so 10e extends 0009 or adds 0010. /verify: test 16 pkgs ok, build ok, db-test 167 TestDB* PASS 0 FAIL 0 SKIP,
  chaos 1-3 `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=35 hard_kills=5`, hot -workers 4
  -customers 2 -max-invoices 20 `... restarts=24 hard_kills=9 workers=4` (scratchpad, not evidence); receiver stopped,
  reset-data done. 10b COMMITTED d801231 and PUSHED (user OK). CI run 46106071591 success (test
  04:07:42Z->04:08:32Z, 167 top-level TestDB* PASS, 0 FAIL/SKIP; chaos 04:07:43Z->04:09:30Z): R1 `RESULT
  target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=32 hard_kills=3`, R2 `RESULT target=relayguard
  seeds=1 failing_seeds=0 violations=0 restarts=27 hard_kills=2`, R3 `RESULT target=relayguard seeds=2 failing_seeds=0
  violations=0 restarts=37 hard_kills=15 outbox_rows=160 raw_deliveries=200 effects=160 duplicates_absorbed=40
  relay_restarts=39 relay_kills=7`, N1 `RESULT target=naive seeds=3 failing_seeds=3 violations=60 restarts=35
  hard_kills=1`, all GATE PASS (log: scratchpad of session cda7b95f-..., run_46106071591.log, not evidence).
  ROADMAP 10b ticked.
  Handoff (2026-11-28, session 16): 10a and 10b DONE and pushed (main level with origin). Uncommitted: only this
  Status edit and the ROADMAP 10b tick (go with the 10c commit). No agents or project processes running; dev DB
  reset; Postgres up. EXACT NEXT STEP: 10c (load generator, cmd/loadgen) per docs/phase10-plan.md "### 10c"
  (implementer sonnet, reviewer Opus); it needs only the plan, no new user decision.
  Handoff (2026-11-27, session 17): 10c IMPLEMENTED (sonnet), NOT verified by the lead, NOT reviewed, NOT committed.
  Files (UNCOMMITTED): cmd/loadgen/main.go, internal/loadgen/{percentile,openloop,db,workers,report}.go +
  loadgen_test.go, helpers_test.go, db_test.go (3 TestDB*), scripts/hw-info.ps1, dev.ps1 (loadgen task, build
  bin/loadgen.exe, db-test adds ./internal/loadgen/). Implementer report: vet/gofmt ok, test 17 pkgs ok, build ok,
  db-test 170 TestDB* PASS 0 FAIL 0 SKIP (was 167). Workers started by loadgen via plain exec (not Supervisor),
  PlainWorkerEnv strips FAULT_* and sets crash/poison 0; both modes refuse a non-empty inbox; drain start =
  clock_timestamp() before worker launch, end = max(processed_at) (caveat printed). Smoke (scratchpad of session
  a03edfc9-..., drain.txt/rate.txt, not evidence): `RESULT mode=drain workers=2 k=200 processed=200 dead=0
  drain_seconds=2.504094 events_per_sec=79.87 ...`; `RESULT mode=rate rate=20 warmup=2s measure=5s workers=1 sent=140
  measured=100 ack_ok=100 ack_failed=0 ack_p50_ms=2.220 ack_p99_ms=4.352 db_p50_ms=246.463 db_p99_ms=490.510 ...`.
  Mutations: closed loop -> loadgen_test.go:112/:116; latency from actual send -> :145; nearest-rank off by one ->
  :49; all-measured -> :164. OPEN for reviewer/user: dev.ps1 loadgen takes args as ONE quoted string (param-block
  clash with -out/-Count); L1 N=8 conn estimate 200 > max_connections 100 (WARNING only; decide pool size or
  max_connections before 10e); db percentiles cover only 2xx-acked events. Receiver stopped, reset-data done.
  EXACT NEXT STEP: lead checks the diff (git diff dev.ps1, read cmd/loadgen + internal/loadgen), then reviewer (Opus)
  r1, fixes, /verify (reset-data BEFORE db-test), checkpoint B commit 10c with CLAUDE.md + ROADMAP (tick 10c), push.
  Handoff (2026-11-28, session 18): lead checked the diff (ok); hw-info.ps1 ran fine once Docker Desktop was started
  (i7-12700H 14c/20t, 15.7 GiB, AC; Docker 20 CPUs ~8 GB; PG 17.11 max_connections=100). Review r1 (Opus) APPROVED,
  0 blocking, 5 should-fix + 7 nits: (1) hw-info docker errors land in values -> check $LASTEXITCODE; (2)
  deadlocks_after may undercount (stats flush on backend exit) -> wait for backends; (3) signal.NotifyContext so
  Ctrl+C stops workers, ctx into send/wait loops (10e brief: tasklist worker.exe empty before each run, stop loadgen
  with Ctrl+C not /F); (4) measured conn_peak in both RESULT lines (reviewer: do NOT change Postgres for N=8; pools
  are lazy, expect ~1-2 conns/worker; cap via pool_max_conns=2 only if conn_peak nears 100); (5) helper-process test
  for "worker exit fails the run"; nits: drain caveat wording, reject stray args, db_* coverage caveat, Plan
  ns-truncation comment, "fault injection: off for workers started by loadgen", `<` window edge. Nit 6 for the 10e
  brief: record `go version -m bin\loadgen.exe bin\worker.exe` and how the receiver was started; 10e should call
  bin\loadgen.exe directly (dev.ps1 quoting accepted). Reviewer verified Go NearestRank == SQL percentile_disc for
  n 1..1e6 (scratchpad pct/). ALL fixes APPLIED (sonnet, finished): hw-info $LASTEXITCODE checks; settleStats fixed
  2 s wait (no app_name to tell backends apart; caveat says so); NotifyContext + exit 130 "interrupted, no RESULT
  line"; NEW sim.Sender.SendContext in internal/sim/deliver.go (Send wraps it; outside the brief, touches the chaos
  send path -> run the chaos smoke in /verify); conn_peak via loadgen.ConnCount (0 on -workers 0 path);
  workers_test.go TestMain helper (LOADGEN_HELPER), mutation drop `w.failed <-` -> workers_test.go:40; nits done.
  Its report: vet/gofmt/test/build ok, db-test 170 TestDB* PASS 0 FAIL 0 SKIP; smoke `RESULT mode=drain workers=2
  k=200 processed=200 dead=0 drain_seconds=2.738915 events_per_sec=73.02 ... conn_peak=4`, rate 20/s `... conn_peak=3`
  (scratchpad, not evidence). NOT done: Ctrl+C smoke (Windows console ctrl event would hit its shell); cancel path
  only by reading. Receiver stopped, reset-data done, LF endings. EXACT NEXT STEP: lead skims git diff (esp.
  internal/sim/deliver.go), decides on a short r2 (SendContext is beyond the list: a light Opus r2 of the r1 fixes is
  reasonable), /verify incl. chaos 1-3, checkpoint B: commit 10c with CLAUDE.md + ROADMAP (tick 10c) (user OK), push.
  2026-11-28 (session 19): lead skimmed the diff (SendContext = Send with Background ctx; chaos path unchanged).
  Review r2 (Opus) APPROVED; its should-fix + 3 nits done by the lead: TestOpenLoopStopsOnCancel (mutations: drop
  the cancel break -> loadgen_test.go:294; Send gets context.Background() -> :288; restored, cmp ok);
  loadgen.ErrWorkerExited wraps Failed() errors, rate mode prints no RESULT line on a dead worker (drain timeout
  still prints one); interrupt message "treat any output of this run as incomplete"; -workers 0 caveat. /verify:
  test 17 pkgs ok, build ok, chaos 1-3 `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=36
  hard_kills=4`, db-test 170 TestDB* PASS 0 FAIL 0 SKIP (scratchpad, not evidence); receiver stopped, reset-data done.
  10e brief: a loadgen run that exits non-zero is not evidence.
  10c COMMITTED 1371fff and PUSHED (user OK). CI run 46195224109 success (test 22:09:37Z->22:10:36Z, 170 top-level
  TestDB* PASS, 0 SKIP; chaos ->22:11:34Z): R1 `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0
  restarts=34 hard_kills=1`, R2 `RESULT target=relayguard seeds=1 failing_seeds=0 violations=0 restarts=27
  hard_kills=2`, R3 `RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=39 hard_kills=21
  outbox_rows=161 raw_deliveries=202 effects=161 duplicates_absorbed=41 relay_restarts=37 relay_kills=8`, N1 `RESULT
  target=naive seeds=3 failing_seeds=3 violations=60 restarts=35 hard_kills=1`, all GATE PASS (log: scratchpad of
  session 258d5e0d-..., run_46195224109.log, not evidence). This line is uncommitted (goes with 10d).
  USER (2026-11-28): do 10d and 10e in one pass; PRE-APPROVED: commit+push 10d, push ci-red/10d-lostupdate and delete
  it after, commit+push 10e (reviews etc. unchanged).
  10d (session 19): IMPLEMENTED (sonnet): ci.yml R4 (R1 flags + -workers 3 -customers 2 -max-invoices 20), upload
  bin/supervised-*.log, SYNTHETIC workers-clean.txt + self-test case (24/24). Review r1 (Opus) APPROVED; should-fixes
  done by the lead: R4 seeds 1-8 / gate clean 8 (plan deviation, note in the plan); red proof uses 10b mutation (a)
  (unlocked read, write before+credits), not the lock-only mutation; up to 3 attempts via `gh run rerun`, all recorded.
  Local (scratchpad, not evidence): R4 clean `RESULT target=relayguard seeds=8 failing_seeds=0 violations=0
  restarts=58 hard_kills=25 workers=3` (21 s); with mutation (a) R4 `failing_seeds=4 violations=18` and
  `failing_seeds=5 violations=15`, R1 `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=34
  hard_kills=3`. apply.go restored (cmp). test 17 pkgs ok.
  10d COMMITTED a535f24 and PUSHED (pre-approved). Handoff (2026-11-28, session 19): CI for a535f24 NOT yet watched.
  Uncommitted: only this Status edit (goes with the next commit). No agents or project processes running; receiver
  stopped; dev DB reset. EXACT NEXT STEP: (1) watch CI for a535f24 (`gh run list --commit <full sha>`), record R4
  RESULT line + job times here; tick ROADMAP 10d. (2) Red proof (push + delete PRE-APPROVED): branch
  ci-red/10d-lostupdate from a535f24, apply mutation with `python <scratchpad of session 258d5e0d-...>\mutate_10d.py`
  (full path C:\Users\adabs\AppData\Local\Temp\claude\bae3b7b563753f5f\258d5e0d-e6bb-441b-b4fc-967918502f02\scratchpad\mutate_10d.py),
  commit, push; expect test job red (TestDBConcurrentWorkersHotCustomer) and R4 red, R1-R3 green; if R4 green, up to
  3 attempts via `gh run rerun <id>`, record EVERY attempt ("R4 caught it in X of Y attempts"); save logs to the
  scratchpad; delete branch local + origin; return to main. (3) 10e per docs/phase10-plan.md "### 10e" (experiment-
  runner sonnet from a clean tree, laptop on AC; brief: tasklist worker.exe empty before each run, stop loadgen with
  Ctrl+C never /F, call bin\loadgen.exe directly, record `go version -m bin\loadgen.exe bin\worker.exe` + how the
  receiver was started, a loadgen run that exits non-zero is not evidence; 0009 exists -> extend it or add 0010).
  Then results review, interview notes, commit + push 10e (pre-approved).
  2026-11-28 (session 20): CI for a535f24 run 46204268639 success (test 00:00:27Z->00:01:27Z, 170 top-level TestDB*
  PASS, 0 FAIL/SKIP; chaos 00:00:25Z->00:02:44Z): R1 `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0
  restarts=32 hard_kills=2`, R2 `RESULT target=relayguard seeds=1 failing_seeds=0 violations=0 restarts=27
  hard_kills=2`, R3 `RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=41 hard_kills=22
  outbox_rows=163 raw_deliveries=205 effects=163 duplicates_absorbed=42 relay_restarts=39 relay_kills=9`, R4 `RESULT
  target=relayguard seeds=8 failing_seeds=0 violations=0 restarts=71 hard_kills=30 workers=3`, N1 `RESULT
  target=naive seeds=3 failing_seeds=3 violations=61 restarts=37 hard_kills=2`, all GATE PASS. Red proof
  ci-red/10d-lostupdate f8e2868 (mutate_10d.py, 10b mutation (a)) run 46205004870 failure, both jobs, R4 caught it in
  1 of 1 attempts (no rerun): R1/R2/R3 GATE PASS, R4 `RESULT target=relayguard seeds=8 failing_seeds=4
  violations=15 restarts=53 hard_kills=15 workers=3` (seeds 3/5/6/7 violations 3/3/6/3; kinds not printed, R4 runs
  without -v) + `GATE FAIL (clean): chaos exit code was 1, expected 0`; N1 not run. Test job: FAIL cmd/worker only
  (TestDBConcurrentWorkersHotCustomer, TestDBChainIdOrderMatchesCommitOrder). Logs: scratchpad of session
  79ee671a-..., run_46204268639.log / run_46205004870.log (not evidence). Branch DELETED local + origin
  (pre-approved). ROADMAP 10d ticked. Committed 15b5157 and pushed (user OK).
  Handoff (2026-11-28, session 20): 10e IN PROGRESS, all UNCOMMITTED. Evidence run (experiment-runner sonnet) from clean
  15b5157 (loadgen/worker/relay/chaos vcs.modified=false; receiver via `dev.ps1 receiver` = go run), all runs exit 0,
  no reruns: C1 crash -workers 4 seeds 1-20 `RESULT target=relayguard seeds=20 failing_seeds=0 violations=0
  restarts=370 hard_kills=127 workers=4`; C2 hot -workers 4 1-10 0 viol; C3 poison 1-5 -workers 4 vs 1 0 viol (seed
  times 9.416-9.661 s vs 10.921-12.686 s, observed only); C4 outbox -relays 2 1-5 0 viol (seed 2 29.004 s, not
  investigated); R1/R2 0 viol. L1 drain k=2000 medians (computed) N=1 196.47, 2 384.85, 4 508.42, 8 633.26 ev/s,
  conn_peak <= 10, deadlocks 0. L2 rates 254 (50%) sustainable 3/3; 407 (80%) backlog GREW in 2 of 3 (cause not
  investigated; post-send drain ~300/s). Files: docs/phase10-results.md, results/phase10-{chaos-workers4-crash,
  chaos-hot-workers4,chaos-poison-workers4,chaos-poison-workers1,chaos-relays2,regression-r1,regression-r2,l1-drain,
  l2-rate,hardware,chaos-stdout}.md (chaos-stdout added by the lead after r1). Raw: scratchpad of session
  79ee671a-... (C*.txt/.meta, L1_*, L2_*, vcs.txt, hw.txt, receiver.log, run_46204268639.log, run_46205004870.log).
  Results review r1 (Opus) CHANGES REQUIRED (B1 Q2 floor claim; S1-S4; nits) -> all applied by the lead; r2 APPROVED.
  Open r2 nit: phase10-results.md ~:267 duplicates :271 -> cut :267 to "...to 2981 at the end of the measured window."
  DRAFTED, NOT reviewed (implementer sonnet): docs/decisions/0010-horizontal-workers-and-load.md (plan name 0009 taken),
  README.md "Scaling and load (Phase 10)" section, status line 1-10, Layout. Its uncited claims for the reviewer:
  10d red-proof outcome not in any repo file (0010 says so) -> FIRST add a "CI (10d)" section to phase10-results.md
  citing the two CI logs above (R4 green run 46204268639; red proof run 46205004870, R4 caught it 1/1, test job FAIL
  cmd/worker 2 tests), then let 0010 cite it; R4 seed rationale and 5000 offset guard paraphrased from the plan (check
  internal/sim/supervise.go); "loadgen workers fault injection off, refuses non-empty inbox" from CLAUDE.md/dev.ps1
  help only (check internal/loadgen); README "needs build, receiver, empty inbox" from dev.ps1 help.
  EXACT NEXT STEP: r2 nit + CI (10d) section (lead) -> reviewer (Opus) on 0010 + README (+ the new CI section) ->
  interview-coach Phase 10 section -> reviewer -> tick ROADMAP 10e + Phase 10 DONE -> /verify (no .go change since
  a535f24: chaos may be skipped) -> commit + push 10e (pre-approved) -> watch CI. No agents or project processes
  running; dev DB reset.
  2026-11-29 (session 21): r2 nit cut; "CI (10d)" section added to phase10-results.md (lines checked verbatim against
  both CI logs and `git show f8e2868`). Review (Opus) of 0010 + README + CI section CHANGES REQUIRED (1 blocking: 0010
  stale "outcome not recorded"; should-fix: hw-info "every run" overclaim, README CI paragraph lacked R4, "L1 4-worker
  median"; nits) -> all applied by the lead with the reviewer's wording. Interview notes Phase 10 (interview-coach
  sonnet) review CHANGES REQUIRED (2 blocking: "workers waited through Go channels" -> test's Go-channel wait; Q4
  open-loop overclaim; should-fix: CI red proof used mutation (a), R4 seed caveats, Q6 lockstep -> labelled author's
  reasoning; nits) -> all applied by the lead. ROADMAP 10e ticked, PHASE 10 DONE. Docs-only commit (no .go change
  since a535f24): /verify not run (rule: never for docs). 10e COMMITTED 2d73a20 and PUSHED (pre-approved). CI run
  46301420679 success (test 19:32:04Z->19:32:57Z, 170 top-level TestDB* PASS, 0 FAIL/SKIP; chaos ->19:34:43Z): R1
  `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=32 hard_kills=2`, R2 seeds=1 0 viol, R3
  `RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=44 hard_kills=25 outbox_rows=163
  raw_deliveries=205 effects=163 duplicates_absorbed=42 relay_restarts=40 relay_kills=10`, R4 `RESULT target=relayguard
  seeds=8 failing_seeds=0 violations=0 restarts=54 hard_kills=21 workers=3`, N1 naive violations=61, all GATE PASS (log:
  scratchpad of session 4b4e0d0a-..., run_46301420679.log, not evidence). PHASE 10 DONE. This line is uncommitted
  (goes with the next commit).
- Final polish (2026-11-29, session 21): plan by planner (Opus) saved as docs/final-polish-plan.md, PROPOSED, NOT yet
  approved (Q1-Q9 open; Q1 needs explicit confirmation: new kind effect_key_mismatch vs the Phase 9 wording
  "under effect_conflict"). Plan + ROADMAP status committed 08f6a33 and pushed at the user's request.
  Handoff (2026-11-29, session 21): USER APPROVED the plan with ALL DEFAULTS Q1-Q9 (Q1 = new kind
  effect_key_mismatch, NOT effect_conflict; Q3 undo compensation OUT; Q5 GIF tools scratchpad only; Q6 one GIF
  < 3 MB, ask before committing it; Q7 resume bullets in interview-notes; Q9 FP-d push/delete still needs OK at the
  time). Recorded in docs/final-polish-plan.md Status + ROADMAP (UNCOMMITTED, go with the FP-a commit, as does this
  Status edit). CI for 08f6a33 not watched (docs only). Nothing of FP-a started. No agents or project processes
  running; dev DB reset. EXACT NEXT STEP: FP-a per docs/final-polish-plan.md "### FP-a" (lead or implementer sonnet:
  scripts/ci-chaos-gate.sh optional `name` / `name=value` args, ci.yml R3/R4 calls, SYNTHETIC canned logs +
  self-test cases, 2 mutations), light Opus review, /verify (no .go change: chaos may be skipped), commit + push
  (user OK), watch CI.
  2026-11-29 (session 22): FP-a DONE by the lead: gate optional args `name` (exactly once, numeric) / `name=value`
  (also equal), malformed -> exit 2; R3 requires outbox_rows raw_deliveries effects duplicates_absorbed
  relay_restarts, R4 workers=3; 4 SYNTHETIC canned logs, self-test 37/37 (was 23). Mutations: required loop
  iterates nothing -> 6 BAD incl. missing field; `true ||` value compare -> BAD workers=2; restored (cmp). Review
  (Opus) APPROVED, nits 1-2 applied, nit 3 (also require relay_kills) skipped (plan lists 5 fields). /verify: test
  17 pkgs ok, build ok; chaos skipped (no .go change since a535f24). Self-test output: scratchpad of session
  4b353ed3-..., fpa_selftest.txt (for FP-d's final-polish-results.md). FP-a COMMITTED a98b8ed and PUSHED (user OK).
  CI run 46303391770 success (test 19:53:24Z->19:54:20Z, 170 top-level TestDB* PASS, 0 FAIL/SKIP; chaos
  ->19:55:36Z): gate self-test passed; R1 `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=32
  hard_kills=1`, R2 seeds=1 0 viol, R3 `RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=37
  hard_kills=15 outbox_rows=160 raw_deliveries=200 effects=160 duplicates_absorbed=40 relay_restarts=39
  relay_kills=7` + `required fields ok: outbox_rows=160 raw_deliveries=200 effects=160 duplicates_absorbed=40
  relay_restarts=39`, R4 `RESULT target=relayguard seeds=8 failing_seeds=0 violations=0 restarts=63 hard_kills=29
  workers=3` + `required fields ok: workers=3`, N1 naive violations=60, all GATE PASS (log: scratchpad of session
  4b353ed3-..., run_46303391770.log, not evidence). This Status edit + ROADMAP FP-a tick are uncommitted (go with
  FP-b).
  Handoff (2026-11-29, session 22): USER said "start FP-b and finish everything that's pending": lead reads this as
  OK to commit + push FP-b..FP-g and to push/delete the FP-d red branch (done); STILL ASK before committing the GIF
  (Q6). FP-c DONE, no code change: all 3 pins already latest (checkout v7.0.1, setup-go v7.1.0, upload-artifact
  v7.0.2, gh api 2026-11-29); 0007 Consequences got a "Pin check 2026-11-29" line + procedure (uncommitted).
  FP-d red proof DONE: branch ci-red/fp-checker ba6c67e (eb06742's CheckState no-op) run 46304251715 failure, 1 of 1:
  test job only TestDBCheckStateRules FAIL (all 9 subtests incl. positive control; 169 other TestDB* PASS); R1-R4
  GATE PASS; N1 `RESULT target=naive seeds=3 failing_seeds=0 violations=0 restarts=37 hard_kills=2` + GATE FAIL
  (violations). Branch + worktree deleted local and origin. Logs: scratchpad of session 4b353ed3-...
  (run_46303391770.log, run_46304251715.log, fpd_subfails.txt, fpa_ci_selftest.txt).
  docs/final-polish-results.md WRITTEN (FP-a, FP-c, FP-d sections, verbatim from the logs), NOT reviewed; its FP-b
  section is the literal placeholder FPB_PLACEHOLDER.
  FP-b: implementer (sonnet) was STARTED in the background in session 22 and may still be running or have finished
  (its report goes to session 22 only). Brief: new kind effect_key_mismatch in internal/sim/outbox_check.go
  judgeEffects, comments in outbox_check.go + internal/sink/sink.go, unit tests (key A/body B, unparsable, same
  event other kind, match, keyless), 3 mutations, local 9e-style proof + R3 seeds 1-3 + R1 1-3 regression in the
  scratchpad (fpb_* files), reset-data, no commit. CHECK FIRST: tasklist (chaos/worker/relay/receiver), ports
  8080/8091, git status; if FP-b files exist, the lead verifies them itself (git diff, vet, gofmt, dev.ps1 test,
  the 3 mutations, scratchpad fpb_* outputs) since the report is lost.
  UPDATE: FP-b implementer FINISHED (report received in session 22; cmd/relay/main.go restored, tree shows only
  outbox_check.go, outbox_check_test.go, sink.go for FP-b). Report: KindEffectKeyMismatch (outbox_check.go ~:55),
  rule in judgeEffects ~:318-330 (non-empty key: ParseIdempotencyKey fails or (event,kind) != body attribution ->
  one violation per key, subject `key <key>`; keyless and unattributed effects skipped); comments updated;
  TestJudgeEffectsKeyMismatch (6 cases incl. 2 effects on one bad key -> mismatch + effect_duplicate); 4 existing
  cases switched from junk keys to well-formed keys (reviewer: check they still test their own rule). Mutations:
  drop Key!="" guard -> outbox_check_test.go:241 keyless_is_skipped + :191 keyless_duplicate; event-only compare ->
  :241 same_event,_different_kind; always skip -> :241 (3 subtests). Proof (9e mutation, scratchpad fpb_proof.txt,
  not evidence): `RESULT target=relayguard seeds=2 failing_seeds=2 violations=400 restarts=58 hard_kills=39
  outbox_rows=160 raw_deliveries=207 effects=207 duplicates_absorbed=0 relay_restarts=52 relay_kills=18`, seed 1
  effect_duplicate=15 effect_key_mismatch=104 effect_missing=80, seed 2 18/103/80. Regression restored build: R3
  flags 1-3 `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=52 hard_kills=25 outbox_rows=240
  raw_deliveries=298 effects=240 duplicates_absorbed=58 relay_restarts=54 relay_kills=8`; R1 1-3 `RESULT
  target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=32 hard_kills=3`. vet/gofmt/test/build ok; no DB
  test changed. Receiver stopped by PID, reset-data done (it had to start Docker Desktop + dev.ps1 up).
  NEXT for FP-b: lead skims git diff, Opus review r1, then /verify (chaos smoke above counts if build unchanged).
  Uncommitted: CLAUDE.md, docs/ROADMAP.md (FP-a tick), docs/decisions/0007-ci.md, docs/final-polish-results.md,
  + FP-b code. EXACT NEXT STEP: finish/verify FP-b -> Opus review -> /verify (chaos smoke) -> fill FP-b section of
  final-polish-results.md (proof + regression labelled scratchpad smoke) -> commit FP-b (code) -> CI; then the FP-d
  docs commit: final-polish-results.md (+ FP-b CI run), 0007, interview-notes.md :679-682,:700-701,:709 cite the
  results doc (red proof now done), docs/phase8-results.md one appended dated pointer line after :329 note (existing
  text unchanged); reviewer (Opus) on the results doc; then FP-e, FP-f, FP-g per the plan.
  2026-11-29 (session 23): lead checked the FP-b diff (vet/gofmt ok; mutation event-only compare -> :241
  same_event,_different_kind). Review r1 (Opus) APPROVED; its 2 should-fix (synthetic-input comments; new case "key
  per attempt (9e shape)") + nits 1-2 (Items comment; outbox_naive.go rule list) applied by the lead; nit 3 (detail
  wording) skipped. Reviewer mutations: drop per-key dedupe, skip unparsable keys, each fails a named subtest.
  /verify: test 17 pkgs ok, build ok; chaos not rerun (user OK: implementer's R1/R3 smokes on the same code, only
  comments + 1 test case changed since). FP-b section of docs/final-polish-results.md filled (FPB_CI_PLACEHOLDER
  left for the FP-b CI run); results doc + 0007 stay uncommitted for the FP-d docs commit.
  FP-b COMMITTED 5f33c62 and PUSHED. CI run 46305762411 FAILURE (test job only; chaos green): TestDBCheckOutboxSinkSide
  (outbox_check_db_test.go:217) expected only effect_duplicate for a fresh key rg:random:1, now also
  effect_key_mismatch (correct new behaviour; the lead skipped db-test because no DB test file changed, but the DB
  test calls judgeEffects via CheckOutbox). LESSON: run db-test whenever code a DB test calls changes. Fix: expected
  list updated; db-test 170 TestDB* PASS 0 FAIL 0 SKIP. Log: scratchpad of session 47ee0189-..., run_46305762411.log.
  Fix COMMITTED 56623e3 and PUSHED; CI run 46306233704 success (test 20:23:30Z->20:24:26Z, 170 TestDB* PASS, 0
  FAIL/SKIP; chaos ->20:25:47Z, R1-R4 + N1 GATE PASS; R3 duplicates_absorbed=44). FP-b section of the results doc
  now has both runs (red + green); ROADMAP FP-b ticked. FP-b DONE. Uncommitted (go with the FP-d docs commit):
  final-polish-results.md, 0007, ROADMAP tick, this line. NEXT: FP-d docs (interview-notes citations, phase8-results
  pointer line), Opus review of final-polish-results.md, commit + push; then FP-e, FP-f, FP-g.
  Handoff (2026-11-29, session 23): USER: "go ahead with the FP-d docs, then finish all the subsequent docs (FP-e,
  FP-f, FP-g) but we'll commit one by one" -> one commit per step, ask before each commit/push as usual; GIF still
  needs its own OK (Q6). FP-d docs IN PROGRESS: docs/interview-notes.md Phase 8 section edited by the lead (3 spots:
  "Tradeoffs" bullet, "Tell me about a bug" honest-status sentences, "What I'd do next" item struck as done), all
  citing docs/final-polish-results.md "FP-d" and CI run 46304251715. NOT yet done: one appended dated pointer line in
  docs/phase8-results.md after the :331-332 "not re-run in CI" note (existing text unchanged), e.g. "- 2026-11-29:
  red proof since run in CI, see docs/final-polish-results.md (FP-d, run 46304251715)." Then reviewer (Opus) on
  final-polish-results.md (all sections; numbers vs scratchpad logs: session 4b353ed3-... run_46303391770.log,
  run_46304251715.log, fpd_subfails.txt, fpa_ci_selftest.txt, fpb_*.txt; session 47ee0189-...
  run_46305762411.log, run_46306233704.log, fpb_dbtest.txt) + the interview-notes edits + 0007 pin-check lines.
  Then FP-d docs commit (user OK): final-polish-results.md, 0007, interview-notes.md, phase8-results.md, ROADMAP
  (FP-b tick; FP-d tick after commit), CLAUDE.md. Then push (user OK).
  Ordering tip for FP-f: right after the FP-d commit the tree is clean -> build the demo binaries THEN (plan: clean-tree
  build), before FP-e drafting dirties README. FP-e (implementer sonnet draft README, reviewer Opus), FP-f
  (docs/demo-script.md + GIF via headless Edge/CDP, tools in scratchpad), FP-g (interview-coach: resume bullets +
  Final polish section, reviewer Opus) per docs/final-polish-plan.md. No agents or project processes running; dev
  DB clean (db-test truncates its own rows). EXACT NEXT STEP: the phase8-results pointer line, then the Opus review.
  2026-11-29 (session 24): pointer line added (phase8-results.md:333). Review (Opus) of final-polish-results.md,
  interview-notes, 0007, phase8 pointer: 0 blocking, all numbers matched the logs; should-fix (0007:51 stale "not
  re-run" -> dated pointer appended) + 4 nits (excerpt omissions listed; smoke command lines NOT saved -> say so and
  cite ci.yml:146/:163; job times from gh --json jobs; lead mutation "output not saved") applied by the lead, no r2.
  ROADMAP FP-d ticked. FP-d docs committed and pushed (user OK). NEXT: build demo binaries on the clean tree (FP-f),
  then FP-e (README), FP-f, FP-g, one commit each, ask before each commit/push; GIF needs its own OK (Q6).
  FP-d docs = 034e484. Demo binaries built from clean 034e484 (all 6 vcs.modified=false), copies in scratchpad of
  session 3251a6a9-..., fpf_bin/ (use these for FP-f; bin/ may get rebuilt). FP-e README drafted (sonnet; only
  partial dry runs: dev.ps1 list, migrate-status, chaos/admin/loadgen help, scratchpad fpe_*.txt), review r1 (Opus)
  CHANGES REQUIRED (1 blocking: naive quick-start ran naive AND -supervise naive on 8080; 7 should-fix: Stripe listen
  before receiver, run counts, -lease flag diff, citations, effect_* caveat, L2 qualifiers, "out of scope"; nits)
  -> all applied by the lead; r2 APPROVED (nit applied). FP-e COMMITTED 7db4b40 and PUSHED (user OK; docs only, CI
  not watched). USER CONFIRMED (screenshot) the Mermaid diagram renders on github.com.
  Handoff (2026-11-29, session 24): FP-f NOT started (user OK to start it). Found: the Phase 7 click-through script
  (clickthrough.mjs) no longer exists in any scratchpad (cleared): FP-f must write its CDP driver fresh. Available:
  node v24.22.3, Edge at "C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe". Clean demo binaries (034e484,
  vcs.modified=false; worker-phase4.exe in that folder is NOT from this build, ignore it):
  C:\Users\adabs\AppData\Local\Temp\claude\bae3b7b563753f5f\3251a6a9-0015-4867-a7d4-48570964cbc5\scratchpad\fpf_bin\
  (bin/ still identical to them unless rebuilt). The user's own msedge.exe / msedgewebview2.exe processes run: never
  kill Edge by image name; stop only headless children by PID matched on the edgeprof command line.
  Uncommitted: only this Status edit (goes with the FP-f commit). No agents or project processes running; dev DB as
  left by db-test (reset-data before the FP-f data run).
  EXACT NEXT STEP: FP-f per docs/final-polish-plan.md "### FP-f" (experiment-runner sonnet, tight brief): docs/demo-
  script.md (4 beats, recorded RESULT lines cited from committed docs, timings from one rehearsal); GIF: reset-data,
  receiver in background, chaos poison run (-seeds 1 -poison 2, -supervise <fpf_bin>\worker.exe) for data, stop
  receiver, <fpf_bin>\admin.exe serve (127.0.0.1:8090) in background, headless Edge + node CDP script in the
  scratchpad, 12-20 Page.captureScreenshot frames (dead list -> event -> preview -> replay -> undo conflict), stdlib-
  only Go encoder in the scratchpad (image/gif, FloydSteinberg onto palette.Plan9) -> docs/img/demo.gif < 3 MB,
  caption with date, commit, data source, "illustration, not evidence"; browser only, never a terminal; stop every
  process by PID; reset-data after. Then light Opus review, ASK the user before committing the GIF (Q6), commit +
  push FP-f (user OK). Then FP-g (interview-coach sonnet: resume bullets + Final polish section; reviewer Opus).
  2026-11-29 (session 25): FP-f DONE (experiment-runner sonnet): docs/demo-script.md + docs/img/demo.gif (12 frames,
  1,678,367 bytes, 1280x800) from fpf_bin 034e484 (admin/chaos/worker vcs.modified=false); data: chaos poison seed 1
  -poison 2 `RESULT target=relayguard seeds=1 failing_seeds=0 violations=0 restarts=32 hard_kills=5` (dead=2).
  Raw: scratchpad of session f67ba6ad-... (vcs.txt, chaos.txt, demo.mjs, frames/, enc/main.go). Review (Opus) CHANGES
  REQUIRED (1 blocking: unsourced "7 s" walk time -> cut; timing heading, beat 4 "control job" -> step, beat 3
  attempts wording) -> applied by the lead, table recounted (257 words, 130 s). USER DECISION: keep the word-count
  timing estimate (labelled as a plan deviation). User OK'd the GIF commit (Q6) + push. ROADMAP FP-f ticked.
  FP-f COMMITTED 81029a8 and PUSHED (docs only, CI not watched).
  FP-g (session 25): interview-coach (sonnet) appended "## Resume bullets" (5 bullets, every number cited) and
  "## Final polish: closing the deferred items" to docs/interview-notes.md. Review (Opus) CHANGES REQUIRED (0
  blocking; should-fix: mutation count 5 not 3, masking sentence reversed, "proved"/"re-checks the claims"
  overclaim, Phase 9 limitations/"next" items now done -> struck/pointed to Final polish; nits: citations) -> all
  applied by the lead (reviewer's 0007:61-67 was wrong: file ends at :66, kept :61-66). ROADMAP FP-g ticked, FINAL
  POLISH DONE. All ROADMAP phases done. FP-g COMMITTED b54fd61 and PUSHED. CI run 46312953851 success (test
  21:35:07Z->21:36:12Z, 170 top-level TestDB* PASS, 0 FAIL/SKIP; chaos ->21:37:27Z): R1 `RESULT target=relayguard
  seeds=3 failing_seeds=0 violations=0 restarts=33 hard_kills=2`, R2 `RESULT target=relayguard seeds=1 failing_seeds=0
  violations=0 restarts=27 hard_kills=2`, R3 `RESULT target=relayguard seeds=2 failing_seeds=0 violations=0
  restarts=39 hard_kills=20 outbox_rows=163 raw_deliveries=205 effects=163 duplicates_absorbed=42 relay_restarts=39
  relay_kills=9` + required fields ok, R4 `RESULT target=relayguard seeds=8 failing_seeds=0 violations=0 restarts=71
  hard_kills=30 workers=3` + required fields ok, N1 `RESULT target=naive seeds=3 failing_seeds=3 violations=61
  restarts=37 hard_kills=2`, all GATE PASS (log: scratchpad of session f67ba6ad-..., run_46312953851.log, not
  evidence). Open future work (not planned): undo compensation, a timed demo rehearsal, Phase 10 scaling limit cause.
  Status commit 522e6a4 pushed; its CI run 46314429486 success.
  Handoff (2026-11-29, session 25): /audit DONE (no fixes beyond the 2 notes below): 18 PASS, 1 SKIP (5: receiver not
  running, user said), 1 FAIL (17). Highlights: test 17 pkgs, vet, gofmt, build, migrations 1-7 applied; deny,
  Read-deny and .env-hook canaries all blocked; secret scan count 0; naive diffs = fault points + the Rule 4
  exception only; each migration 1 commit; item 18 (reviewer) 0 summary-table mismatches, 3 untraceable cells
  (phase4 Part 1 table, phase9 wall-time seconds only in a scratchpad, phase5 log counts from bin\supervised.log);
  worktree C:/dev/relayguard-phase4 kept on purpose. FAIL 17 = 3 Phase 5 results files with vcs.modified=true
  (pre clean-tree rule) + results/phase10-hardware.md without a commit stamp. USER DECISION: add doc notes only,
  results files unchanged -> done: docs/phase5-results.md provenance note after the chaos table "Results files"
  paragraph; docs/phase10-results.md hardware sentence notes the snapshot was taken at 15b5157. Files: those 2
  docs + this Status edit (docs only, no /verify). bin/ was rebuilt by the audit (from 522e6a4, gitignored).
  No agents or project processes running. Audit notes + this Status COMMITTED and PUSHED (user OK). EXACT NEXT
  STEP: nothing is planned (all ROADMAP phases done; future work above needs a plan + user OK).
- Undo compensation (2026-11-29, session 26): plan by planner (Opus), USER APPROVED all defaults Q1-Q13,
  docs/undo-compensation-plan.md (steps UC-a..UC-f, one commit each; UC-b/UC-c implementer OPUS; UC-b pushed only
  with UC-c). ROADMAP section added. Plan + ROADMAP + this line UNCOMMITTED (go with the UC-a commit).
  Handoff (2026-11-29, session 26): UC-a IMPLEMENTED (sonnet), review (Opus) APPROVED, its should-fix + nits APPLIED by
  the lead; NOT committed. Files (UNCOMMITTED): migrations/00008_undo_compensation.sql (new; ALREADY APPLIED to the dev
  DB, version 8; lead later added a comment-only paragraph, no SQL change), internal/outbox/{outbox.go,outbox_test.go}
  (KindUndoNotice, StatusCancelled, Row, EnqueueRetraction, shared enqueue), internal/dbtest/outbox.go (RetractsID),
  cmd/worker/outbox_db_test.go (TestDBOutboxCancelRequiresUnclaimed, TestDBOutboxRetractionShape), cmd/relay/
  relay_db_test.go (TestDBRelayNeverClaimsCancelled, TestDBRelaySendsUndoNotice). Constraint names: outbox_kind_check,
  outbox_status_check (rewritten), new outbox_retraction_shape, outbox_cancel_unclaimed, outbox_retracts_id_key.
  Implementer deviations: defined outbox.Row; EnqueueRetraction refuses cross-inbox / undo_notice originals; CHECKs
  named. Review fixes (lead): EnqueueRetraction refuses eventID != event in the original's key; Enqueue refuses
  KindUndoNotice; test asserts each Go guard refuses with a non-PgError (goRefusal); migration comment notes the
  same-inbox rule is Go + checker only. Mutations: CHECK w/o attempts guard -> outbox_db_test.go:404 (implementer);
  undo_notice out of ParseIdempotencyKey -> outbox_test.go:28 (implementer + reviewer); relay claim incl. cancelled
  -> relay_db_test.go:158 (implementer); lead: event-id guard off -> outbox_db_test.go:463 (restored, cmp ok).
  Lead checks after the fixes: vet/gofmt ok, dev.ps1 test ok, reset-data + db-test 174 TestDB* PASS 0 FAIL 0 SKIP
  (was 170; db-test ran BEFORE the goRefusal test rewrite, TestDBOutbox* re-ran ok after it).
  Implementer smokes (scratchpad of session f843101e-..., uca_*.txt, not evidence): R1 1-3 `RESULT target=relayguard
  seeds=3 failing_seeds=0 violations=0 restarts=35 hard_kills=4`; R3 1-3 FIRST run failing_seeds=1 violations=2
  (seed 3 outbox_not_sent rows #68/#79; seed 3 took 44m56s vs 16-19 s, suspected laptop suspend, unconfirmed, asked
  the user, no answer yet); seed 3 alone 0 viol; R3 1-3 rerun `RESULT target=relayguard seeds=3 failing_seeds=0
  violations=0 restarts=49 hard_kills=15 outbox_rows=240 raw_deliveries=293 effects=240 duplicates_absorbed=53
  relay_restarts=51 relay_kills=8`. No agents or project processes running; dev DB has db-test leftovers (reset-data
  before any chaos run).
  EXACT NEXT STEP: /verify for UC-a (test, build, reset-data + db-test, chaos R1 1-3 AND R3 1-3 again to recheck the
  flake; reset-data after) -> checkpoint B: commit UC-a with the plan, ROADMAP (tick UC-a) and CLAUDE.md (user OK) ->
  push (user OK) -> watch CI -> UC-b (implementer OPUS, per plan; commit, but push only with UC-c, Q9).
  2026-11-30 (session 27): /verify for UC-a ok: test 17 pkgs ok, build ok, reset-data + db-test 174 TestDB* PASS 0
  FAIL 0 SKIP (after the goRefusal rewrite), chaos R1 1-3 `RESULT target=relayguard seeds=3 failing_seeds=0
  violations=0 restarts=37 hard_kills=5`; R3 1-3 (CI R3 flags) twice: `RESULT target=relayguard seeds=3
  failing_seeds=0 violations=0 restarts=50 hard_kills=19 outbox_rows=238 raw_deliveries=297 effects=238
  duplicates_absorbed=59 relay_restarts=53 relay_kills=8` and `... restarts=65 hard_kills=37 outbox_rows=239
  raw_deliveries=298 effects=239 duplicates_absorbed=59 relay_restarts=56 relay_kills=18` (seed 1 took 1m2.7s vs
  ~19 s usual, still 0 viol). Earlier seed-3 flake NOT reproduced (user doesn't know if the laptop slept; cause
  unconfirmed). Scratchpad of session d9578412-..., v_*.txt (not evidence). Receiver stopped by PID, reset-data done.
  UC-a COMMITTED ea89392 and PUSHED (user OK). CI run 46332769613 success (test 01:05:39Z->01:06:35Z, 174 top-level
  TestDB* PASS, 0 FAIL/SKIP; chaos 01:05:40Z->01:08:04Z): R1 `RESULT target=relayguard seeds=3 failing_seeds=0
  violations=0 restarts=32 hard_kills=3`, R2 `RESULT target=relayguard seeds=1 failing_seeds=0 violations=0
  restarts=28 hard_kills=3`, R3 `RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=42
  hard_kills=20 outbox_rows=160 raw_deliveries=202 effects=160 duplicates_absorbed=42 relay_restarts=41 relay_kills=9`
  + required fields ok, R4 `RESULT target=relayguard seeds=8 failing_seeds=0 violations=0 restarts=69 hard_kills=30
  workers=3` + required fields ok, N1 `RESULT target=naive seeds=3 failing_seeds=3 violations=60 restarts=35
  hard_kills=1`, all GATE PASS (log: scratchpad of session d9578412-..., run_46332769613.log, not evidence).
  USER (2026-11-30): the lead may delete/alter/modify anything INSIDE C:\dev\relayguard (and use the scratchpad)
  without asking until the project is done; outside paths need a request. Push still needs an OK unless pre-approved.
  UC-b (session 27): implementer OPUS: internal/admin/undo.go (lockOutbox, planOutbox = D1 table, applyOutboxPlan,
  UndoResult.Outbox after commit), internal/admin/undo_outbox_db_test.go (8 TestDB*), TestDBUndoLeavesOutboxUntouched
  removed, sim TestDBOutboxSnapshotAroundUndo now expects undo_outbox_changed (red window until UC-c). Review r1 (Opus)
  APPROVED; should-fix (fresh baseline before the delete control) + nit 1 (claim-SQL drift comment) + nit 2
  (TestPlanOutbox, mutation -> undo_test.go:74) done by the lead. Open nits for UC-d: refusal wording "is being
  delivered" also covers retry backoff (plan wording kept); DTO must emit outbox [] not null. Implementation note in
  the plan. /verify: vet/gofmt ok, test 17 pkgs, build ok, db-test 181 TestDB* PASS 0 FAIL 0 SKIP; chaos = implementer
  smokes on the same undo.go (R1 `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=35
  hard_kills=6`, R3 1-3 `... violations=0 restarts=51 hard_kills=23 outbox_rows=237 raw_deliveries=299 effects=237
  duplicates_absorbed=62 relay_restarts=54 relay_kills=9`, scratchpad ucb_*.txt). reset-data done. UC-b COMMITTED
  0437677 locally, NOT pushed (Q9: push together with UC-c).
  Handoff (2026-11-30, session 27): UC-c implementer (OPUS) STARTED in the background at handoff; its report goes to
  session 27 only. Brief = plan "### UC-c" + D6 exactly: outbox_check.go rules + 4 new kinds, CheckCompensation,
  narrowed GuardedUndo, cmd/chaos post-undo check + RESULT suffix compensations/cancellations/retractions_unmatched,
  TestDBOutboxSnapshotAroundUndo back to clean, sink undo_notice unit test, 4 mutations, smokes (O3 flags 1-3; no
  -outbox 1-2; -undo-all random -outbox 1-2; local proof with UC-b "no retraction" mutation) + R1/R3/N1 regression,
  outputs scratchpad of session d9578412-..., ucc_*.txt; no commit/push. CHECK FIRST in the new session: ListAgents /
  tasklist (chaos, worker, relay, receiver, naive), ports 8080/8091, git status. If the agent finished and its report
  is lost, the lead verifies it itself: git diff, vet, gofmt, dev.ps1 test, ci-chaos-gate-test.sh, reset-data +
  db-test (count was 181), the 4 mutations, ucc_*.txt RESULT lines vs the plan's predictions. If it is still running,
  wait. Then reviewer (Opus) r1, fixes, /verify (db-test mandatory; chaos smokes), commit UC-c, then PUSH 0437677 +
  UC-c together (push needs the user's OK), watch CI, then UC-d (sonnet).
  UPDATE: the UC-c agent FAILED (stream watchdog: no progress for 600 s) while running the sim DB tests. PARTIAL work
  left UNCOMMITTED, NOT verified: internal/sim/{outbox_check.go (+470), outbox_check_db_test.go, outbox_check_test.go},
  internal/sink/sink_test.go. cmd/chaos NOT touched yet (post-undo check, RESULT suffix, -v lines missing). Only
  scratchpad output: ucc_simdb1.txt. No mutations or smokes done. No project processes, ports 8080/8091 free.
  EXACT NEXT STEP: lead reads the partial diff (git diff internal/sim internal/sink) against plan D6/UC-c, runs vet,
  gofmt, go test ./internal/sim/ ./internal/sink/, reset-data + db-test; then a FRESH implementer (Opus) finishes UC-c
  from that state (cmd/chaos part, any failing tests, mutations, smokes, regression) with a tight brief listing
  what exists. Do not resume the failed agent.
  Uncommitted at handoff: this Status edit (goes with the UC-c commit) and the partial UC-c files above.
  2026-11-30 (session 28): lead verified the partial UC-c (diff matches D6; vet/gofmt ok; dev.ps1 test 17 pkgs ok;
  reset-data + db-test 182 top-level TestDB* PASS 0 FAIL 0 SKIP; Docker Desktop had to be started). A FRESH implementer
  (OPUS) was started in the background to finish UC-c: cmd/chaos wiring + RESULT suffix + -v lines, 4 mutations, smokes
  S1-S4 + R1/R3/N1 regression, outputs scratchpad of session 31513266-..., ucc2_*.txt; no commit. If its report is
  lost, verify from git diff + those files. Then reviewer (Opus) r1, /verify, commit UC-c, push 0437677 + UC-c (user OK).
  UPDATE (session 28): implementer FINISHED, lead checked its outputs against the files: cmd/chaos/{main.go,main_test.go}
  (WaitOutboxIdle inside the GuardedUndo step after UndoAll, then CheckCompensation; forward CheckOutbox stays before
  the undo phase; RESULT undo suffix + per-seed `compensation:` line; TestCompensationLine; 4 chaos tests updated);
  sim/sink files unchanged by it. Mutations: (a) want never filled -> outbox_check_test.go:530; (b) allowedCancel only
  Rest -> :363 + outbox_check_db_test.go:373; (c) order rule off -> :530; (d) no effect_after_cancel -> :530. vet/gofmt
  ok, test 17 pkgs, build ok, db-test 182 TestDB* PASS 0 FAIL 0 SKIP. Smokes (scratchpad ucc2_*.txt, not evidence):
  S1 O3 1-3 `... violations=0 ... undone=238 undo_refusals=0 undo_skipped=0 compensations=238 cancellations=0
  retractions_unmatched=0 ...`; S2 no outbox 1-2 `... violations=0 ... undone=163 ... compensations=0 cancellations=163`;
  S3 random+outbox 1-2 `... violations=0 ... undone=160 undo_refusals=62 ... compensations=160 cancellations=0`;
  S4 (undo.go no retraction) `failing_seeds=2 violations=326` (effect_missing=81/82, outbox_missing=81/82); undo.go
  restored (git diff clean); R1 1-3 0 viol, R3 1-3 0 viol, N1 naive violations=68. retractions_unmatched never > 0 in
  smokes (no dead originals in O3; unit tests only). Implementer open Qs: -out table has no compensation columns (UC-c
  or UC-f?); -undo-all header text changed; wait timeout inside guarded step -> outbox_not_sent (+ maybe guard
  violation); S3 refusal kinds sum > refusals (pre-existing).
  Handoff (2026-11-30, session 28): reviewer (Opus) r1 of UC-c was STARTED in the background at handoff (brief: D1/D6/
  UC-c, masking, forward/compensation gaps, guard narrowing, circularity label, retractions_unmatched, robustness, the
  open Qs above); its report goes to session 28 only. Uncommitted: cmd/chaos/{main.go,main_test.go},
  internal/sim/{outbox_check.go,outbox_check_test.go,outbox_check_db_test.go}, internal/sink/sink_test.go (UC-c) and
  this Status (goes with the UC-c commit). UC-b 0437677 still local only (Q9). No project processes; ports free; dev
  DB reset; Docker Desktop + Postgres up.
  UPDATE (session 28, after handoff): review r1 FINISHED: CHANGES REQUIRED. Full findings with fixes saved in
  C:\Users\adabs\AppData\Local\Temp\claude\bae3b7b563753f5f\31513266-ab32-4b7f-8c4b-59ed267c9081\scratchpad\review_ucc_r1.md.
  Summary: B1 (blocking) undone event with a still-pending original judged by no rule (no-relay run + undo skipping
  the cancel -> 0 violations) -> new rule in judgeCompensationRows (own kind or bad_cancel sub-case) + unit control +
  mutation with S2 flags + D6 note; S1 effect_unexpected "no sent or dead original" branch has no control; S2 chaos
  passes a fresh sink snapshot to CheckCompensation instead of the guard's `after`; S3 skip the undo phase when the
  forward outbox wait timed out (or document the double report); nits N1-N5 (N4 retractions_unmatched counts only
  sent/dead originals). Q1: add per-seed compensation columns to -out before UC-f (not blocking). Q2 ok. S3-smoke
  refusal-kind sum is by design. None applied yet.
  EXACT NEXT STEP: fresh implementer (OPUS: changes the judge's rules, same reason as UC-c) applies B1, S1-S3, N1-N5
  (+ Q1 columns if cheap) from review_ucc_r1.md, reruns the mutations it touches + the new one, S2-flag mutation
  proof, smokes S1-S3 + R1/R3, db-test; then reviewer (Opus) r2; /verify; commit UC-c (user OK); push 0437677 + UC-c
  together (user OK); watch CI; tick ROADMAP UC-c; then UC-d (sonnet).
  2026-11-30 (session 29): r1 fixes applied by a fresh implementer (OPUS): B1 new kind outbox_not_compensated
  (undone event + pending original, independent of delivery); proof undo.go skips the cancel, no -outbox, seed 1:
  before `failing_seeds=0 violations=0 ... undone=80 cancellations=0`, after `failing_seeds=1 violations=81 ...
  undone=81` kinds outbox_not_compensated=81. S1 control; S2 GuardedUndo returns its after sink snapshot -> chaos
  CheckCompensation; S3 undoAllSkip also skips on forward outbox-wait timeout (TestUndoAllSkipOutboxPending); N1-N5
  (N2 enforced: sink conflicts append-only, new ones only on undo_notice keys); Q1 -out columns Retractions/
  Cancellations/Unmatched for -undo-all. 11 mutations each fail a named test (scratchpad of session 5c771644-...,
  ucc3_mutations.txt). db-test 182 TestDB* PASS 0 FAIL 0 SKIP. Smokes (ucc3_*.txt, not evidence), all 0 viol: S1 O3
  1-3 `... undone=237 undo_refusals=0 undo_skipped=0 compensations=237 cancellations=0 retractions_unmatched=0 ...`;
  S2 1-2 `... undone=163 ... compensations=0 cancellations=163`; S3 random 1-2 `... undone=159 undo_refusals=73 ...
  compensations=159`; R1 1-3 `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=34 hard_kills=3`;
  R3 1-3 `... violations=0 restarts=48 hard_kills=14 outbox_rows=240 raw_deliveries=293 effects=240
  duplicates_absorbed=53 relay_restarts=51 relay_kills=8`. Review r2 (Opus) APPROVED; its 3 nits done by the lead
  (plan mutation wording; comment why a cancelled undo_notice is unreachable, undo.go:377; afterSink call-site
  comment). gofmt/vet/test/build ok after the nits (comments only, smokes still valid). For UC-f: say -undo-all tables
  gained the 3 columns from UC-c; retractions_unmatched only unit/DB covered, > 0 only on a seed with outbox_dead.
  UC-c COMMITTED f1ba8a8 and PUSHED with 0437677 (user OK). CI run 46429938119 success (test 13:35:34Z->13:36:40Z,
  182 top-level TestDB* PASS, 0 FAIL/SKIP; chaos 13:35:35Z->13:37:59Z): R1 `RESULT target=relayguard seeds=3
  failing_seeds=0 violations=0 restarts=33 hard_kills=2`, R2 `RESULT target=relayguard seeds=1 failing_seeds=0
  violations=0 restarts=27 hard_kills=2`, R3 `RESULT target=relayguard seeds=2 failing_seeds=0 violations=0
  restarts=41 hard_kills=22 outbox_rows=163 raw_deliveries=205 effects=163 duplicates_absorbed=42 relay_restarts=39
  relay_kills=9`, R4 `RESULT target=relayguard seeds=8 failing_seeds=0 violations=0 restarts=71 hard_kills=30
  workers=3`, N1 `RESULT target=naive seeds=3 failing_seeds=3 violations=61 restarts=37 hard_kills=2`, all GATE PASS
  (log: scratchpad of session 5c771644-..., run_46429938119.log, not evidence). ROADMAP UC-c ticked.
  UC-d (session 29, user OK to start): IMPLEMENTED (sonnet): FormatUndo outbox block + in-flight refusal; undoDTO.outbox
  always [] (outboxActions); refusal phrase admin.OutboxInFlightPhrase "has a delivery attempt in progress or
  scheduled" (UC-b r1 nit); app.js undo notice lists outcomes (el() only); TestFormatUndo 2 cases,
  TestDBUndoInFlight409 (new), TestDBWireKeysOnRealResponses + TestDTOWireShape extended. Mutations: DTO drops outbox
  -> errors_test.go:164 + handlers_db_test.go:589; outboxActions nil -> errors_test.go:164 + :608. Light review (Opus)
  APPROVED; 3 nits done by the lead (undo.go attempts-at-limit comment; OutboxActionLine -> unexported
  outboxActionLine; TestDBUndoInFlight409 null-vs-[] comment); plan note updated. Reviewer answers: keep
  undo_notice_id omitempty; CLI/UI separate wording ok; UI branch untested (Q12) -> list as untested UI in UC-f
  limitations. /verify after the nits: vet/gofmt ok, test 17 pkgs ok, build ok, reset-data + db-test 183 top-level
  TestDB* PASS 0 FAIL 0 SKIP (scratchpad of session 5c771644-..., ucd_v_dbtest.txt); chaos not run (no cmd/chaos,
  internal/sim or behaviour change in the worker/relay path; undo.go change is the refusal text only).
  Handoff (2026-11-30, session 29): UC-d NOT committed. Uncommitted: internal/admin/{undo.go,format.go,format_test.go,
  undo_outbox_db_test.go}, internal/adminhttp/{dto.go,errors_test.go,handlers_db_test.go,static/app.js},
  docs/undo-compensation-plan.md (UC-d note), docs/ROADMAP.md (UC-c tick), CLAUDE.md. No agents or project processes
  running; dev DB has db-test leftovers (reset-data before any chaos run). EXACT NEXT STEP: ask the user to commit
  UC-d (with ROADMAP + CLAUDE.md) and push; watch CI; tick ROADMAP UC-d; then UC-e per the plan (CI R5 + gate
  self-test + red proof ci-red/uc-nocomp; push and branch delete need the user's OK at the time).
  UC-d COMMITTED c04f7c2 and PUSHED (user OK). CI run 46436367394 success (test 14:12:26Z->14:13:28Z, 183 top-level
  TestDB* PASS, 0 FAIL/SKIP; chaos ->14:14:45Z): R1 `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0
  restarts=33 hard_kills=2`, R2 `RESULT target=relayguard seeds=1 failing_seeds=0 violations=0 restarts=28
  hard_kills=3`, R3 `RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=39 hard_kills=20
  outbox_rows=163 raw_deliveries=205 effects=163 duplicates_absorbed=42 relay_restarts=39 relay_kills=9`, R4 `RESULT
  target=relayguard seeds=8 failing_seeds=0 violations=0 restarts=72 hard_kills=28 workers=3`, N1 `RESULT
  target=naive seeds=3 failing_seeds=3 violations=61 restarts=37 hard_kills=2`, all GATE PASS (log: scratchpad of
  session 5c771644-..., run_46436367394.log, not evidence). ROADMAP UC-d ticked (uncommitted, goes with UC-e).
  EXACT NEXT STEP: UC-e per docs/undo-compensation-plan.md "### UC-e".
  2026-11-30 (session 30): UC-e DONE by the lead (uncommitted): ci.yml R5 (R3 flags + -undo-all newest, -out
  ci-out/relayguard-undo.md, gate `clean 2 ... undone compensations cancellations=0`) placed AFTER R4, before the
  receiver stop (reviewer should-fix: a red R5 still shows R1-R4); 3 SYNTHETIC canned logs undo-{clean,missing-comp,
  cancelled}.txt + 4 self-test cases, self-test 41/41 (was 37). Local R5 exact CI flags (scratchpad of session
  0962acd3-..., uce_r5.txt, not evidence): `RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=48
  hard_kills=29 undone=163 undo_refusals=0 undo_skipped=0 compensations=163 cancellations=0 retractions_unmatched=0
  outbox_rows=163 raw_deliveries=206 effects=163 duplicates_absorbed=43 relay_restarts=64 relay_kills=11`, GATE PASS.
  Light review (Opus) APPROVED; should-fix (order) + nits 1, 2, 4 (comment wording, canned numbers) applied; nit 3
  (more required fields) skipped: redundant. /verify: test 17 pkgs ok, build ok; no .go change. Red-proof mutation
  for ci-red/uc-nocomp: empty the `case OutboxCompensated:` arm in internal/admin/undo.go:465-471.
  UC-e COMMITTED 26c8123 and PUSHED (user OK). CI run 46450149540 success (test 15:25:31Z->15:26:29Z, 183 top-level
  TestDB* PASS, 0 FAIL/SKIP; chaos ->15:28:39Z): R1 `RESULT target=relayguard seeds=3 failing_seeds=0 violations=0
  restarts=32 hard_kills=2`, R2 seeds=1 0 viol, R3 `RESULT target=relayguard seeds=2 failing_seeds=0 violations=0
  restarts=39 hard_kills=20 outbox_rows=163 raw_deliveries=205 effects=163 duplicates_absorbed=42 relay_restarts=39
  relay_kills=9`, R4 `RESULT target=relayguard seeds=8 failing_seeds=0 violations=0 restarts=53 hard_kills=15
  workers=3`, R5 `RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=40 hard_kills=21 undone=163
  undo_refusals=0 undo_skipped=0 compensations=163 cancellations=0 retractions_unmatched=0 outbox_rows=163
  raw_deliveries=206 effects=163 duplicates_absorbed=43 relay_restarts=63 relay_kills=8` + `required fields ok:
  undone=163 compensations=163 cancellations=0`, N1 `RESULT target=naive seeds=3 failing_seeds=3 violations=61
  restarts=37 hard_kills=2`, all GATE PASS. Red proof ci-red/uc-nocomp ccb0d05 (arm replaced by
  `_, _, _ = w, eventID, originals`) run 46450217901 failure, both jobs, caught in 1 of 1 attempts: R1-R4 GATE PASS,
  R5 `RESULT target=relayguard seeds=2 failing_seeds=2 violations=326 restarts=41 hard_kills=22 undone=163
  undo_refusals=0 undo_skipped=0 compensations=0 cancellations=0 retractions_unmatched=0 outbox_rows=163
  raw_deliveries=205 effects=163 duplicates_absorbed=42 relay_restarts=39 relay_kills=9`, kinds seed 1
  effect_missing=81 outbox_missing=81, seed 2 effect_missing=82 outbox_missing=82, `GATE FAIL (clean): chaos exit
  code was 1, expected 0`; N1 not run. Test job: 5 top-level TestDB* FAIL (178 PASS): internal/admin
  TestDBUndoRetractsSent, TestDBUndoRetractsDead, TestDBUndoTwiceNoSecondRetraction; internal/sim TestDBGuardedUndo,
  TestDBCheckCompensationRealUndo. Logs: scratchpad of session 0962acd3-..., run_46450149540.log /
  run_46450217901.log (not evidence). Branch DELETED local + origin. ROADMAP UC-e ticked. UC-e DONE. Status + tick
  COMMITTED e03f1b5 and PUSHED (user OK; docs only, CI not watched).
  Handoff (2026-11-30, session 30): USER OK to start UC-f; NOT started (context handoff). Tree CLEAN at e03f1b5 (this
  Status edit is the only change; commit it first, docs only, user OK needed, OR brief the runner to build BEFORE any
  edit). No agents or project processes running; ports 8080/8091 free; dev DB reset; bin/ last built at 26c8123
  parents (same Go code as e03f1b5, but REBUILD on the clean tree for vcs.modified=false).
  UC-f commands (O3 = O1 flags from docs/phase9-results.md:65 + `-undo-all newest`): U1 `chaos -target relayguard
  -dup 0.2 -reorder 10 -supervise bin/worker.exe -supervise-relay bin/relay.exe -outbox -seeds 1-20 -crash-rate 0.1
  -kill-interval 2s -relay-crash-rate 0.05 -relay-kill-interval 5s -lease 1s -sink-lost-ack-rate 0.1
  -sink-fail-rate 0.1 -undo-all newest -out <scratchpad>/undo-comp-u1.md`; U2 same with `-undo-all random -seeds 1-5`;
  U3 `-undo-all newest -seeds 1-5` WITHOUT -outbox/-supervise-relay/relay/sink flags (R1-style crash flags); regression
  R1 crash 1-3 and R3 outbox 1-3 (ci.yml flags). Expectations per plan UC-f. Brief also: record `go version -m` of
  chaos/worker/relay, receiver started how, every command + exit code, reset-data before each run, stop processes by
  PID only (never by image name), outputs to the scratchpad then copy byte-identical to results/undo-comp-{u1,u2,u3}.md.
  EXACT NEXT STEP: experiment-runner (sonnet) for the runs + results files + docs/undo-compensation-results.md draft
  (caveats listed in plan UC-f; -undo-all tables gained Retractions/Cancellations/Unmatched columns in UC-c;
  retractions_unmatched only unit/DB covered, > 0 only on a seed with outbox_dead; UI undo-outcome branch untested
  (UC-d, Q12) -> limitations; UC-e red proof = the "before", cite CI run 46450217901) -> reviewer (Opus) -> 0011 +
  pointer lines + README :211/:256 (implementer sonnet) -> reviewer -> interview-coach -> reviewer -> ticks ->
  commit + push (user OK).
  2026-11-30 (session 31): UC-f evidence DONE (experiment-runner sonnet) from clean 3629984 (chaos/worker/relay
  vcs.modified=false; receiver via `dev.ps1 receiver` = go run), each run once, all exit 0: U1 `RESULT target=relayguard
  seeds=20 failing_seeds=0 violations=0 restarts=468 hard_kills=243 undone=1521 undo_refusals=0 undo_skipped=0
  compensations=1521 cancellations=0 retractions_unmatched=0 outbox_rows=1521 raw_deliveries=1794 effects=1521
  duplicates_absorbed=273 relay_restarts=499 relay_kills=84` (538 s); U2 `... seeds=5 ... violations=0 ... undone=385
  undo_refusals=202 ... compensations=385 cancellations=0 ...` (178 s); U3 `... seeds=5 ... violations=0 ... undone=387
  ... compensations=0 cancellations=387 retractions_unmatched=0` (24 s); R1 1-3 / R3 1-3 0 viol (scratchpad smoke). No
  outbox_dead. U1 seed 9 took 1m0.529s (not investigated); ~6 h 19 min real gap between U3 and R1 (likely sleep; no run
  spans it). Raw: scratchpad of session e21e1d31-..., ucf/. Lead verified RESULT lines + cmp of results/undo-comp-*.md.
  Results doc review r1 (Opus) CHANGES REQUIRED (2 blocking: outbox_rows = originals not retractions; cancellations=0
  cause = pre-undo WaitOutboxIdle main.go:384 + planOutbox undo.go:427-428) -> all 10 findings applied by the lead with
  the reviewer's wording, no r2. 0011 + README (:211, :256 rewritten, new "Undo compensation" section, 0001-0011) +
  pointer lines (0008 Consequences, phase9-results O3, interview-notes x3) drafted (implementer sonnet); review (Opus)
  APPROVED, its 4 should-fix + 3 nits applied by the lead (no r2 needed).
  Handoff (2026-11-30, session 31): ALL UNCOMMITTED: docs/undo-compensation-results.md, results/undo-comp-{u1,u2,u3}.md,
  docs/decisions/0011-undo-compensation.md (new), README.md, docs/decisions/0008-transactional-outbox.md,
  docs/phase9-results.md, docs/interview-notes.md (pointer lines), CLAUDE.md. No agents or project processes running;
  ports free; dev DB reset. EXACT NEXT STEP: interview-coach (sonnet) appends an "Undo compensation" section to
  docs/interview-notes.md (plan "Likely interview questions" list, cite results doc/0011/code only) -> reviewer (Opus)
  -> tick ROADMAP UC-f + Undo compensation DONE -> commit (docs only, no /verify) + push (user OK both).
  2026-11-30 (session 32): interview-coach (sonnet) appended "## Undo compensation: retracting sent side effects" to
  docs/interview-notes.md; review (Opus) CHANGES REQUIRED (0 blocking; should-fix: checker-independence explanation
  was wrong -> sink judges observed deliveries, expected set still from DB status; UI-untested citation -> plan UC-d
  :361; bug-proof = two runs undone=80/81; nits: citations for attempts/replay/undo_once, attempts > 0) -> all applied
  by the lead with the reviewer's wording, no r2 (reviewer said none needed). ROADMAP UC-f ticked, UNDO COMPENSATION
  DONE. Nothing else planned (open future work: timed demo rehearsal, Phase 10 scaling limit cause).
- Model policy ADOPTED by the user 2026-11-14 (see Token discipline, Agent models). Conserve tokens wherever possible.
- Incident (2026-11-13): the experiment-runner ran `taskkill /IM python.exe` to kill a stray interactive python it
  started (it said it was the only python.exe). Told the user. Brief runners: never kill by image name.
- Results docs comparing relayguard vs naive must say relayguard runs carry
  extra changelog_* checks. Evidence only from a clean tree (git status empty, so vcs.modified=false). Then interview notes
  for Phase 6 steps 1-6 (lessons listed below, plus 6a/6b: chain check found by review; audit row vs data consistency;
  checker must not panic on corrupt state; single-snapshot reads).
- Known, not a bug: the done/stale split varies run to run under crashes (docs/phase5-results.md:739).
- 6b: internal/sim/changelog_undo_check.go (checkUndoRows: presence -> changelog_missing/unexpected, incl. a done undo
  audit row with nothing reverted; action link, generation, pairing k<->n+1-k, restore -> changelog_bad_undo; one
  violation per event, first failing rule; both reads in one REPEATABLE READ READ ONLY tx). compareApplyRows treats
  undone as done. Chain/final/attribution checks verified to need no change. One DB control per rule plus
  TestDBChangeLogCheckRealUndoClean. 124 top-level tests in the DB packages pass. Regression smoke6b (scratchpad, not
  evidence): crash 1-3, poison 1-2 (dead=2), compat seed 1, all 0 violations. Dev DB empty.
- 6a: migration 00006 (status 'undone', unique index admin_actions_undo_once), changelog.NewUndo (source + action id),
  internal/admin/undo.go (rule B conflicts 1-5 plus a chain check: every later change_log entry's before image must
  equal the previous after image incl. row_version -> kind chain_break; reverse-seq locking, pinned by
  TestDBApplyWritesExistingRowLast), FormatUndo, CLI `admin undo <id> -actor -reason`, preview refuses undone (ErrUndone).
  Review round 1 found BLOCKING: an unlogged write between two logged entries was silently wiped after undoing the
  later event (fixed by the chain check, test reproduces it). Round 2 APPROVED; follow-ups added (undo across undo->apply
  links, subscription chain across undo+replay at generation 1). 117 top-level tests in the DB packages pass (91 TestDB*).
  Mutations listed in the plan note. FK-wait test 20/20 (fallback not needed).
  Regression on the dirty tree (scratchpad smoke6a, not evidence): crash seeds 1-3, poison 1-2 (dead=2 each), compat
  seed 1 with bin/worker-phase4.exe, all 0 violations. Dev DB empty (reset-data).
- Next: commit 6a (user OK), push 370f3eb + 6a (user OK), then 6b (harness checker) with a fresh implementer.
- User preference (2026-11-13): quality over speed; keep the full loop. The user hibernates the laptop at times:
  they will say so, and the lead then stops at a checkpoint (sleep mid-agent stalls the stream).

Handoff (2026-11-12, still relevant below):
- Earlier: Phase 6 step 5b. internal/admin/replay.go: Replay (dead/stale only; one tx with lock_timeout;
  SELECT inbox FOR NO KEY UPDATE; undone guard; refusals audited 'refused' and committed -> ErrNotReplayable;
  accept = one UPDATE resetting status/attempts/last_error/processed_at/next_attempt_at and bumping
  replay_count, plus a 'done' audit row with from_* detail and generation; input validated before the DB;
  Outcome set only after commit). CLI `admin replay <id> -actor <name> -reason "<text>"` (flags after the id;
  report printed only for success/refusal). Poison warning in two levels from shared constants in
  internal/app/deadletter.go (GaveUpPrefix, NoResultRecorded, DecodePayloadPrefix), so the worker text and the
  admin reader cannot drift. replayRaw removed; worker/sim tests use the real Replay. 2 review rounds; 87 DB
  tests pass; 15 mutations caught (plan note). Regression on the final build (uncommitted, not evidence): crash
  seeds 1-3, poison seeds 1-2 (dead=2 each) and compatibility seed 1 with bin/worker-phase4.exe all 0
  violations. Dev DB empty (reset-data after the smoke).
  Earlier this session: 5a (425f62d) replay_count fence token, FOR NO KEY UPDATE claim/fence, generation-aware
  checker, preview re-reads status+replay_count.
- Step 6 plan key finding: literal strict row-version undo cannot undo newest-first because the trigger bumps
  row_version, hence rule B (approved). Step 7 (evidence) needs approval too. Results docs that compare relayguard vs naive must say relayguard
  runs carry extra changelog_* checks.
- For step 6 (from reviews): undo must take the inbox row lock (FOR NO KEY UPDATE) FIRST, like Replay, or a
  concurrent undo could commit after Replay's undone guard has read. Undo rows take the generation of the
  apply they revert. bin/worker-phase4.exe ignores replay_count: do not use it once replays exist.
- Decisions not written elsewhere: commit and push each step separately; stop at checkpoint B before commit and
  before push. The user lets the lead pick routine commands/options without asking (still ask for deletions,
  pushes, and irreversible operations). The user does not start worker/receiver: the lead starts the receiver
  in the background for chaos runs and stops it afterwards. Regression smokes on a dirty tree go to the
  scratchpad, not results/ (evidence only from a clean tree, step 7). /verify's chaos step needs no rerun when
  the same smoke already ran on the same build. The user wants a handoff when context reaches ~140k (hook enforces it).
- User decisions (also in the plan): strict row-version undo (refuse if changed since; in practice newest
  first per customer); row_version via a BEFORE UPDATE trigger; reset-data also wipes admin_actions; undone
  events are not replayable; previews are not audited; no change_log retention for now. Optional step-7
  experiments E4 (undo-all property run) and E5 (naive rerun) are UNDECIDED: ask the user at step 7.
  Keep the Phase 4 worktree C:/dev/relayguard-phase4 and bin/worker-phase4.exe.
- The context-handoff hook (.claude/hooks/context-handoff.ps1, settings.json UserPromptSubmit + PostToolUse) is in 370f3eb.
  Keep the tree clean before any evidence build: untracked files set vcs.modified=true.
- Interview notes for steps 1-5 are deferred to the end of Phase 6 (lessons so far: lock strength vs FK
  KEY SHARE; consistent lock order prevents deadlocks (preview inbox-first); repeat tests whose bug depends
  on random map order; one control per rule, because rules that report the same kind mask each other;
  check attribution, not just counts; preview = real code + rollback, not a simulation; 5a: ABA on a reset
  counter needs a monotonic generation in the fence token; weaker lock modes change who overlaps whom, so
  re-check every "can't happen" race (preview now overlaps the worker); a test must be able to fail for the
  claim it makes (40P01 assert under a 200ms lock_timeout could not); re-read state after a failed statement
  via savepoint rollback; 5b: audit honesty (report an outcome only after its audit row commits); refusals
  are audited too; shared constants between a free-text writer and its parser; a heuristic warning must not
  claim more than its signal supports).
- Notes: gh is at "C:\Program Files\GitHub CLI\gh.exe" if it is not on PATH. Background agents survive
  /clear, so check for running agents and tasklist before builds or experiments.

## Rules (all agents)
1. Never run `dev.ps1 reset` or `docker compose down -v` (deletes the database). `dev.ps1 reset-data` is fine.
2. Never touch .env. Never commit secrets.
3. Never invent, round or "clean up" measured numbers. Results docs contain real outputs, pasted verbatim,
   with date, command and git commit. Label synthetic data as synthetic. Unexpected results are reported, not hidden.
4. Keep cmd/naive's flaws intact. One user-approved exception (2026-11-20, Phase 9 Q1): a keyless inline
   side-effect send, active only when SINK_URL is set (docs/phase9-plan.md 9d). Nothing else.
5. Every behaviour change needs a test or a harness experiment that proves it, plus a regression run.
6. Ask the user before: git push, deleting files, changing migrations that already ran, or anything irreversible.
7. Explain changes so the user can defend them in an interview: what, why, tradeoffs, alternatives.
8. Small, descriptive commits.

## Token discipline (all agents)
- Send long outputs to files (scratchpad, or results/ for evidence) and show only summaries: tail, grep/Select-String, RESULT lines.
- Review git diffs instead of reading whole files.
- Never print whole logs (bin/supervised.log, receiver logs, go test -v output).
- Prefer a direct request to the lead over /next-phase for small tasks.
- Lead: give each step a fresh subagent with a tight brief instead of resuming one agent across steps (its context keeps growing).
- Session handoff at ~140k context: .claude/hooks/context-handoff.ps1 (UserPromptSubmit + PostToolUse) injects a
  reminder; then update Status, tick ROADMAP, show the diff, and give the user the new-session prompt it contains.
  Threshold override: env RELAYGUARD_HANDOFF_TOKENS.
- Agent models: planner and reviewer inherit (Opus); implementer, experiment-runner and interview-coach sonnet.
  The lead overrides to Opus only for real concurrency/locking/correctness design, stating the reason; never for
  small follow-ups (nits, wording, one test). Small text edits: the lead does them directly, no agent (user, 2026-11-14).

## Team workflow
The main session is the lead. It delegates to project subagents in .claude/agents/:
planner (plan, read-only) -> user approves -> implementer (code + tests) -> reviewer (read-only review)
-> experiment-runner (runs experiments, records results verbatim) -> reviewer (checks results doc)
-> interview-coach (updates docs/interview-notes.md). Use /next-phase to run this loop and /verify for a quick health check.
