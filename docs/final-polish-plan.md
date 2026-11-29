# Final polish plan: honest README, demo, resume bullets, and the deferred checker/CI fixes

Status: APPROVED 2026-11-29 (all defaults Q1-Q9; Q1 = new kind `effect_key_mismatch`, confirmed by the user). Planner: Opus (read-only). Steps FP-a to FP-g,
one commit each; checkpoint B before each commit and each push.

Goal: a portfolio reviewer with about two minutes sees the problem, the design and the measured proof, with every
number traceable to a committed results doc. Before the docs, close the small correctness/CI gaps the earlier
phases deferred, so the docs describe the final state.

## Roadmap corrections

1. ROADMAP "Final polish" (`docs/ROADMAP.md`) lists only README/demo/resume. The deferred checker/CI items live
   elsewhere: `docs/phase9-plan.md:196-198` (key/body mismatch), `:230` (R3 gate does not require outbox fields),
   `docs/decisions/0007-ci.md:58` (SHA pins go stale), `docs/interview-notes.md:709` (CheckStateRules red proof).
   This plan adds them explicitly.
2. README Quick start (`README.md:21-29`) needs the Stripe CLI (`dev.ps1:41-42` listen/trigger); a reader without
   Stripe cannot run anything. The rework adds a Stripe-free path (build, receiver, chaos seeds 1-3).

## Scope decisions

| Item | Decision | Reason |
|---|---|---|
| A. README, diagram, results table, limitations | IN (FP-e) | The core of the phase |
| A. Demo script + GIF | IN (FP-f) | |
| A. Resume bullets | IN (FP-g) | |
| B1. Key/body mismatch flag | IN (FP-b) | Today the checker never checks key vs body (`internal/sim/outbox_check.go:294-298`); a relay sending row A's key with row B's body goes unflagged if counts balance. Small, checker-only. |
| B2. R3/R4 gate requires the scale fields | IN (FP-a) | Today R3 can drop `-outbox` and R4 can lose `-workers 3` and still pass; the gate parses only seeds/failing_seeds/violations (`scripts/ci-chaos-gate.sh:51-62`). |
| B3. Undo compensation | OUT (future work, Q3) | Changes the undo tx, adds outbox kinds + keys per generation, changes the checker's expected set, invalidates Phase 6/9 evidence assumptions (`0008:83-85`). Phase-sized Opus design; already documented as a limitation. |
| B4. CI action SHA pin bump | IN (FP-c), lead | Minutes of work; open item in `0007:58`. |
| C. CI red proof for TestDBCheckStateRules | IN (FP-d), lead | Cheap; replaces "argued by reading" (`interview-notes.md:679-682,700-701`) with a recorded CI run. |

Order: code/CI first (FP-a to FP-d) so README, demo and bullets (FP-e to FP-g) describe the final checker and CI.

## Steps (one commit each)

### FP-a: gate requires scale fields (lead or implementer sonnet; reviewer Opus, light)
- `scripts/ci-chaos-gate.sh`: optional args after `<log>`, each `name` (must be present exactly once, numeric) or
  `name=value` (must equal). Reuses the duplicate-key rule.
- `.github/workflows/ci.yml`: R3 `... clean 2 "$code" log outbox_rows raw_deliveries effects duplicates_absorbed
  relay_restarts`; R4 `... clean 8 "$code" log workers=3`. R1, R2, N1 unchanged.
- Self-test: new SYNTHETIC canned logs: outbox field missing -> BAD; required field duplicated -> BAD; `workers=2`
  when `workers=3` required -> BAD; non-numeric -> BAD; existing outbox/workers logs with the requirement -> PASS;
  malformed required arg -> exit 2.
- Mutations: skip the required-field loop -> "missing field" fails; value comparison always passes -> "workers=2" fails.
- Acceptance: self-test all pass; main CI green with R3/R4 `GATE PASS`. See Q2.

### FP-b: key/body mismatch rule (implementer sonnet; reviewer Opus)
- Checker-only; the sink keeps answering 200 (a real provider does not know our key format; rejected: sink 422).
- In `judgeEffects` (`outbox_check.go:299`): for every effect with a non-empty key, if
  `outbox.ParseIdempotencyKey(e.Key)` fails or gives a different (event, kind) than the body attribution, one
  violation per key. Keyless (naive) effects skipped, so naive results are unaffected.
- Kind: Q1 (default new `effect_key_mismatch`, not `effect_conflict`: rules that report the same kind mask each
  other, and `effect_conflict` already means "same key, different body", `:51-52,356`).
- Update comments at `:294-298` and `sink.go:229-233`.
- Unit tests (exact violation lists): key A + body B -> mismatch; unparsable key -> mismatch; match -> clean;
  keyless -> clean. Mutations: drop the `Key != ""` guard; compare only event_id, not kind; always skip the rule.
- Proof (scratchpad, not evidence): apply the 9e mutation locally (relay key + ":" + UnixNano); R3-style seeds 1-2
  should report `effect_key_mismatch` > 0 next to `effect_duplicate`. Restore, cmp.
- Regression: outbox seeds 1-3 (R3 flags) and R1 crash 1-3 at 0 violations; `dev.ps1 test`; db-test if a DB test
  file changes (reset-data first). Earlier results docs unchanged; FP-e says their runs predate this rule.

### FP-c: CI action SHA pin bump (lead directly)
- Current: checkout v7.0.1, setup-go v7.1.0, upload-artifact v7.0.2 (`ci.yml:42,45,80,117,118,200`).
- `gh api repos/actions/<name>/releases/latest`, resolve tag -> commit SHA (dereference annotated tags), read release
  notes for runtime/breaking changes. If nothing is newer: no commit, record "checked, current" with the date.
- Update the `0007:58` "To revisit" line with date and procedure (Q4). Acceptance: main CI green.

### FP-d: CI red proof for TestDBCheckStateRules (lead; push and branch delete need the user's OK)
- Branch `ci-red/fp-checker` from main with the 8b-checker mutation (`CheckState` returns `nil, 0, nil`, as eb06742).
- Expected: test job red at `TestDBCheckStateRules`; chaos R1-R4 green, N1 `GATE FAIL (violations)`. If the test job
  stays green, that is a finding: report it. Record every attempt; delete the branch local + origin.
- Main commit is docs only: new `docs/final-polish-results.md` (FP-a self-test output; FP-b proof and regression
  RESULT lines labelled scratchpad smoke / CI regression signal, not evidence; FP-c CI run; FP-d run id and verbatim
  failing lines); interview-notes `:679-682,700-701,709` cite it; one appended dated pointer line in
  `docs/phase8-results.md` (existing text unchanged).

### FP-e: README rework (implementer sonnet drafts; reviewer Opus; lead applies fixes)
- Problem: duplicates, reordering, crashes mid-apply, side effects; cite the naive baseline failures
  (`docs/baseline-failures.md`).
- Architecture: Mermaid `flowchart LR`: Stripe -> receiver (verify, inbox) -> Postgres (inbox, app tables,
  change_log, outbox) -> worker(s) (claim/lease, fence, apply in savepoint) -> relay(s) -> consumer
  (Idempotency-Key); admin CLI/dashboard -> Postgres; chaos harness supervising worker and relay.
- Quick start: Stripe CLI path (existing) and a Stripe-free path (build, receiver, `bin\chaos.exe` seeds 1-3 or
  `dev.ps1 send testdata/...`); every command dry-run once by the implementer (scratchpad).
- Results table: one row per claim: phase, claim, value verbatim, date/commit, links to `docs/phaseN-results.md` and
  `results/*.md`; the reviewer grep-checks every number against the cited line.
- Limitations (must keep): synthetic data and sink; one laptop, "on this machine"; relayguard runs carry extra
  `changelog_*`/`outbox_*` checks (and stricter `effect_*` rules), so totals vs naive are not like-for-like; red
  proofs are 1 of 1, not rates; CI counts are a regression signal, not evidence; one sample of a timed fault
  schedule is not proof; undo cannot unsend; no login on the dashboard; L1 limits and L2 backlog cause unmeasured;
  the mismatch rule postdates the Phase 9 evidence.
- Existing phase sections condensed, caveats kept, links to decisions.
- Acceptance: no number without a citation, no dropped caveat; Mermaid renders on github.com after push (lead
  checks; fix in a follow-up commit if not).

### FP-f: demo script and GIF (lead or experiment-runner sonnet; reviewer Opus, light)
- `docs/demo-script.md`, 2 minutes, 4 beats: (1) problem: naive chaos result; (2) same chaos vs RelayGuard, 0
  violations; (3) dashboard: dead event -> preview -> replay, undo refused with conflicts; (4) CI badge + red proofs.
  Shows recorded RESULT lines from committed docs (cited); a live run is optional and not quoted as a result.
  Timings per beat from one measured rehearsal.
- GIF without new dependencies: node 24 + headless Edge over CDP (Phase 7 approach), `Page.captureScreenshot` per
  step (about 12-20 frames); encoded by a tiny stdlib-only Go program (`image/gif`, `draw.FloydSteinberg` onto
  `palette.Plan9`). Tools stay in the scratchpad (Q5).
- Data: chaos poison run on the dev DB, as Phase 7; clean-tree build. Output `docs/img/demo.gif` under 3 MB (Q6),
  caption with date, commit, data source, "illustration, not evidence". Browser only, never a terminal (no risk of
  showing secrets).
- Stop every process by PID (headless Edge children survive `taskkill /T`: match the edgeprof command line);
  reset-data after.

### FP-g: resume bullets, interview notes, ROADMAP (interview-coach sonnet; reviewer Opus)
- "Resume bullets" section in `docs/interview-notes.md` (Q7): 4-6 bullets, numbers verbatim from committed results
  docs with `file:line`; the caveat goes in the bullet when it changes the meaning.
- "Final polish" interview section: why a new kind, why the gate checks fields, the red proof outcome, why undo
  compensation stays out. Tick ROADMAP Final polish.
- Acceptance: the reviewer opens every cited line and finds the exact number.

## Tests and regression summary
FP-a: gate self-test + 2 mutations; CI green. FP-b: unit cases + 3 mutations; local 9e-style proof; outbox and
crash smokes; CI green. FP-c, FP-d: CI runs (green / red as expected). FP-e to FP-g: reviewer citation checks.
`/verify` before each commit; chaos smoke only for FP-b (the others change no `.go` code).

## Evidence
`docs/final-polish-results.md` (CI run ids, verbatim RESULT/FAIL lines, smoke lines labelled not evidence);
`docs/img/demo.gif` (illustration only). No new `results/*.md`: no measured experiment is run (Q8).

## Risks
- Caveats lost while condensing the README -> caveat checklist in the reviewer brief.
- GIF bloats git history permanently (public repo) -> size cap, one GIF, ask the user before committing it.
- Pin bump breaks CI -> read release notes; revert commit.
- Mismatch rule fires on a clean run -> a real finding (or parsing bug); report, do not hide.
- FP-d test job stays green -> contradicts "argued by reading"; record it and fix the test.
- Mermaid renders differently on GitHub -> check the page after push.

## Questions (recommended default in each)
- Q1: Mismatch kind: new `effect_key_mismatch` or `effect_conflict`? Default: new kind (no masking). The Phase 9
  user wording said "under effect_conflict", so this needs explicit confirmation.
- Q2: Gate also requires `duplicates_absorbed >= 1` in R3 (faults fired)? Default: no; presence only, a
  probabilistic floor could flake.
- Q3: Undo compensation out of scope, documented limitation + future work? Default: yes, out.
- Q4: Dependabot for pins? Default: no; manual bump, procedure in 0007.
- Q5: Commit the GIF capture tools under `scripts/demo/`? Default: no, scratchpad only.
- Q6: GIF size and placement? Default: under 3 MB, one GIF at the top of the README; the 7 PNGs stay in the
  dashboard section.
- Q7: Resume bullets location? Default: section in `docs/interview-notes.md`. Alternative: keep them out of the
  public repo.
- Q8: Re-run evidence (e.g. O1) after FP-b? Default: no; CI R3 regression + local proof, and the README says older
  runs predate the rule.
- Q9: FP-d red proof push + branch delete? Default: yes, as in Phases 8-10 (needs the user's OK at the time).

## Likely interview questions
- Why is the key/body check in the checker, not the sink? Why a new kind instead of effect_conflict?
- What did the gate miss before FP-a, and how would anyone have noticed?
- Why no undo compensation, and what would it take?
- Why pin actions to SHAs, and how do you keep them current?
- Every README number: where is it from, and what does it not prove?
- What does "1 of 1 red proof" mean, and why not a detection rate?
