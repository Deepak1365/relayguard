# Final polish results (FP-a to FP-d)

Plan: docs/final-polish-plan.md (approved 2026-11-29, all defaults Q1-Q9). Date of all runs: 2026-11-29.

## What these runs are, and are not

- Nothing here is a measured experiment and nothing here goes in a results table (plan Q8). CI runs on
  GitHub-hosted runners are a regression signal, not evidence (docs/decisions/0007-ci.md); local smokes were run
  on a dirty tree and are labelled as such.
- Red proofs are one run each ("caught it in 1 of 1"), not a detection rate.
- The canned logs used by the gate self-test are SYNTHETIC (each file's first line says so).
- Raw CI logs were saved with `gh run view <id> --log` to the lead's scratchpad (not committed); every line quoted
  below is copied verbatim from them, with the GitHub Actions prefix (job, step, timestamp) removed. Job start/end
  times are the jobs' `startedAt`/`completedAt` from `gh run view <id> --json jobs`.

## FP-a: the chaos gate requires the scale fields (commit a98b8ed)

Change: `scripts/ci-chaos-gate.sh` takes optional arguments after `<log>`: `name` (the RESULT field must appear
exactly once with a numeric value) or `name=value` (it must also equal the value). CI step R3 now requires
`outbox_rows raw_deliveries effects duplicates_absorbed relay_restarts`, R4 requires `workers=3`
(`.github/workflows/ci.yml`). Before this, a run that silently lost `-outbox` or fell back to one worker
still passed, because the gate parsed only `seeds`, `failing_seeds` and `violations`.

Gate self-test in CI run 46303391770 (commit a98b8ed), step "Gate self-test", verbatim (38 lines; identical to
the local run before the commit):

```
ok   clean run passes
ok   violations under clean (rejected:  (clean): chaos exit code was 1, expected 0)
ok   violations in the log even with exit 0 (rejected:  (clean): failing_seeds=1, expected 0)
ok   clean log but exit 1 (rejected:  (clean): chaos exit code was 1, expected 0)
ok   seeds mismatch (rejected:  (clean): seeds=2, expected 3 (a run that skipped seeds proves less))
ok   two RESULT lines (rejected:  (clean): expected exactly one 'RESULT target=relayguard' line in scripts/testdata/ci-gate/two-results.txt, found 2)
ok   no RESULT, exit 0 (rejected:  (clean): expected exactly one 'RESULT target=relayguard' line in scripts/testdata/ci-gate/fatal-no-result.txt, found 0)
ok   missing RESULT with exit 1 (log.Fatal) under violations (rejected:  (violations): expected exactly one 'RESULT target=naive' line in scripts/testdata/ci-gate/fatal-no-result.txt, found 0)
ok   naive with violations=0 (rejected:  (violations): naive control found violations=0; the checker may be blind)
ok   valid naive control
ok   violations mode with exit 2 (rejected:  (violations): chaos exit code was 2, expected 1)
ok   violations mode with exit 0 (rejected:  (violations): chaos exit code was 0, expected 1)
ok   relayguard RESULT under violations mode (rejected:  (violations): expected exactly one 'RESULT target=naive' line in scripts/testdata/ci-gate/clean-pass.txt, found 0)
ok   missing log file (rejected:  (clean): log file scripts/testdata/ci-gate/does-not-exist.txt not found)
ok   duplicate violations= field (last would win) (rejected:  (clean): duplicate violations= field: RESULT target=relayguard seeds=3 failing_seeds=0 violations=5 restarts=38 hard_kills=5 violations=0)
ok   clean outbox run (extra RESULT fields)
ok   outbox run with violations, exit 1 (rejected:  (clean): chaos exit code was 1, expected 0)
ok   outbox violations in the log even with exit 0 (rejected:  (clean): failing_seeds=1, expected 0)
ok   clean multi-worker run (workers=3 field; format guard, same path as outbox-clean)
ok   outbox run with all required outbox fields
ok   required outbox field missing (relay_restarts) (rejected:  (clean): required field relay_restarts= missing: RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=30 hard_kills=3 outbox_rows=160 raw_deliveries=200 effects=160 duplicates_absorbed=40 relay_kills=4)
ok   required field duplicated (duplicates_absorbed) (rejected:  (clean): duplicate duplicates_absorbed= field: RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=30 hard_kills=3 outbox_rows=160 raw_deliveries=200 effects=160 duplicates_absorbed=40 relay_restarts=35 relay_kills=4 duplicates_absorbed=0)
ok   required field non-numeric (effects=n/a) (rejected:  (clean): required field effects= is not numeric ('n/a'): RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=30 hard_kills=3 outbox_rows=160 raw_deliveries=200 effects=n/a duplicates_absorbed=40 relay_restarts=35 relay_kills=4)
ok   plain run lacks the outbox fields (rejected:  (clean): required field outbox_rows= missing: RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=38 hard_kills=5)
ok   workers=3 required and present
ok   workers=2 when workers=3 required (rejected:  (clean): workers=2, expected 3)
ok   workers=3 required, field absent (rejected:  (clean): required field workers= missing: RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=30 hard_kills=3 outbox_rows=160 raw_deliveries=200 effects=160 duplicates_absorbed=40 relay_restarts=35 relay_kills=4)
ok   required arg with empty name (usage error: required field must be name or name=value with name in [a-z0-9_], got '=3')
ok   required arg with empty value (usage error: required value must be a number, got 'workers=')
ok   required arg with non-numeric value (usage error: required value must be a number, got 'workers=three')
ok   required arg with bad name (usage error: required field must be name or name=value with name in [a-z0-9_], got 'Workers-3')
ok   required arg with two '=' (workers=3=4) (usage error: required value must be a number, got 'workers=3=4')
ok   non-numeric exit_code (usage error: exit_code must be a number, got 'x')
ok   non-numeric expected_seeds (usage error: expected_seeds must be a number, got 'three')
ok   expected_seeds 0 (usage error: expected_seeds must be >= 1, got '0')
ok   unknown mode (usage error: unknown mode 'dirty' (want clean or violations))
ok   wrong argument count (usage error: usage: scripts/ci-chaos-gate.sh <clean|violations> <expected_seeds> <exit_code> <log> [name|name=value ...])
gate self-test passed
```

Mutations (local, before the commit; each restored, `cmp`-identical afterwards):
- the required-field loop iterates nothing -> 6 cases BAD, including "required outbox field missing (relay_restarts)";
- the value comparison always passes (`true ||`) -> 1 case BAD: "workers=2 when workers=3 required".

CI run 46303391770 (main, a98b8ed): success. Test job 19:53:24Z -> 19:54:20Z, 170 top-level `TestDB*` PASS,
0 FAIL, 0 SKIP. Chaos job 19:53:24Z -> 19:55:36Z, the new gate output for R3 and R4 verbatim:

```
RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=37 hard_kills=15 outbox_rows=160 raw_deliveries=200 effects=160 duplicates_absorbed=40 relay_restarts=39 relay_kills=7
required fields ok: outbox_rows=160 raw_deliveries=200 effects=160 duplicates_absorbed=40 relay_restarts=39
GATE PASS (clean): exit 0, seeds=2 failing_seeds=0 violations=0
RESULT target=relayguard seeds=8 failing_seeds=0 violations=0 restarts=63 hard_kills=29 workers=3
required fields ok: workers=3
GATE PASS (clean): exit 0, seeds=8 failing_seeds=0 violations=0
```

R1, R2 and N1 (unchanged calls) also printed `GATE PASS`. The gate checks presence only, not a floor such as
`duplicates_absorbed >= 1` (plan Q2: a probabilistic floor could flake).

## FP-b: key/body mismatch rule

Change: new violation kind `effect_key_mismatch` in `judgeEffects` (`internal/sim/outbox_check.go`). Every
keyed effect that can be attributed must carry a key that parses (`outbox.ParseIdempotencyKey`) to the same
(event, kind) as its body; one violation per key. Keyless effects (the naive sender) and unattributable effects
(already `effect_unexpected`) are skipped. It is a kind of its own, not `effect_conflict` (plan Q1), so the two
rules cannot mask each other. The sink is unchanged (comment only): it still answers 200 for such a delivery and
only the checker judges it. Before this, the 9e key-per-attempt bug showed only indirectly, as
`effect_duplicate` and `effect_missing`.

Unit tests: `TestJudgeEffectsKeyMismatch` (match is clean, keyless is skipped, key names another event, same
event with a different kind, unparsable key, key per attempt in the 9e shape -> mismatch plus `effect_duplicate`,
one violation per key). Four existing `TestJudgeEffectsControls` cases now use well-formed keys, so they still
test only their own rule. Mutations (each restored, `cmp`-identical afterwards):
- compare the event only, not the kind -> `same_event,_different_kind` fails (outbox_check_test.go:241) (lead, output not saved);
- drop the per-key dedupe -> `one_violation_per_key` fails; skip unparsable keys -> `unparsable_key` fails
  (reviewer);
- drop the `Key != ""` guard -> `keyless_is_skipped` and the keyless duplicate control fail; always skip the
  check -> 3 subtests fail (implementer, reported, not re-run by the lead).

Local proof, a scratchpad smoke on a dirty tree (not evidence): the 9e red-proof mutation (relay sends the stored
key + ":" + UnixNano) applied locally, then restored. The exact command line was not saved. It used the CI R3
flags (`.github/workflows/ci.yml:163`, seeds 1-2, Windows binaries under `bin/`); the header line below confirms
the target, seeds, dup, reorder, crash and kill flags, and the omitted banner confirms the sink rates (0.1 each),
but `-lease` and `-v` are not shown by any output line. Verbatim excerpt; omitted: the two check-banner lines,
seed 1's mismatch lines 2-5 and its `... and 194 more`, and seed 2's five mismatch lines and its `... and 196
more` (chaos `-v` lists 5 per seed):

```
target=relayguard seeds=1-2 customers=20 dup=0.20 reorder=10 poison=0 crash-rate=0.10 kill-interval=2s supervise="bin/worker.exe" relay-crash-rate=0.05 relay-kill-interval=5s
seed=1    events=84   deliveries=99   provider_retries=0   gave_up=0   inbox[done=80 stale=4] violations=199 (1m22.033s)
    outbox: rows=80 raw_deliveries=104 effects=104 duplicates_absorbed=0 sink_503=12 sink_lost_acks=17
    kinds: effect_duplicate=15 effect_key_mismatch=104 effect_missing=80
    effect_key_mismatch        key rg:stripe:evt_s1_00001:welcome_email:1795982746035095500 effect #1: body names evt_s1_00001/welcome_email, key does not parse to the same event and kind
seed=2    events=83   deliveries=97   provider_retries=0   gave_up=0   inbox[done=80 stale=3] violations=201 (10.64s)
    outbox: rows=80 raw_deliveries=103 effects=103 duplicates_absorbed=0 sink_503=10 sink_lost_acks=15
    kinds: effect_duplicate=18 effect_key_mismatch=103 effect_missing=80
RESULT target=relayguard seeds=2 failing_seeds=2 violations=400 restarts=58 hard_kills=39 outbox_rows=160 raw_deliveries=207 effects=207 duplicates_absorbed=0 relay_restarts=52 relay_kills=18
```

`effect_key_mismatch` equals `effects` for each seed (104, 103): every delivered effect carried a bad key.
Seed 1 took 1m22.033s against 10.64s for seed 2; not investigated.

Regression on the restored build, scratchpad smokes on a dirty tree (not evidence), seeds 1-3:

```
RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=32 hard_kills=3
RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=52 hard_kills=25 outbox_rows=240 raw_deliveries=298 effects=240 duplicates_absorbed=58 relay_restarts=54 relay_kills=8
```

(first: R1 flags, `.github/workflows/ci.yml:146` with seeds 1-3; second: R3 flags with `-outbox`, ci.yml:163 with
seeds 1-3; exact command lines not saved; their header lines confirm the flags they print, `-lease` is not printed). After the review the lead changed only comments in non-test
code and added one test case, so these smokes were not rerun.

CI run 46305762411 (main, 5f33c62): failure, test job only (chaos job green). `TestDBCheckOutboxSinkSide`
delivers a stored message under a fresh key `rg:random:1` and still expected only `effect_duplicate`; the new
rule also reports that key, as designed. The lead had not run the DB tests locally, because no DB test file
changed, but this DB test reaches `judgeEffects` through `CheckOutbox`. Verbatim:

```
    outbox_check_db_test.go:217: violations:
        effect_duplicate evt_dbtest_os_inv/receipt_email
        effect_key_mismatch key rg:random:1
        want:
        effect_duplicate evt_dbtest_os_inv/receipt_email
--- FAIL: TestDBCheckOutboxSinkSide (0.06s)
```

Fix 56623e3 (expected list updated; local `dev.ps1 db-test` 170 top-level `TestDB*` PASS, 0 FAIL, 0 SKIP).
CI run 46306233704 (main, 56623e3): success. Test job 20:23:30Z -> 20:24:26Z, 170 top-level `TestDB*` PASS,
0 FAIL, 0 SKIP. Chaos job 20:23:33Z -> 20:25:47Z, all five gates passed; R3 verbatim:

```
RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=37 hard_kills=18 outbox_rows=163 raw_deliveries=207 effects=163 duplicates_absorbed=44 relay_restarts=40 relay_kills=9
required fields ok: outbox_rows=163 raw_deliveries=207 effects=163 duplicates_absorbed=44 relay_restarts=40
GATE PASS (clean): exit 0, seeds=2 failing_seeds=0 violations=0
```

## FP-c: CI action SHA pins checked (no change)

Checked 2026-11-29 with `gh api repos/actions/<name>/releases/latest` and `gh api
repos/actions/<name>/git/ref/tags/<tag>`:

```
checkout latest=v7.0.1 ref=commit 3d3c42e5aac5ba805825da76410c181273ba90b1
setup-go latest=v7.1.0 ref=commit d8cbb8045d7f43706b9177cceb36c1f91a6644d5
upload-artifact latest=v7.0.2 ref=commit cf430e030ddbb5b0abf93d22962f4752f3646cd9
```

All three equal the pins already in `.github/workflows/ci.yml` (each tag points directly at a commit, so no
dereferencing was needed). No bump and no commit for FP-c; the procedure for the next check is recorded in
docs/decisions/0007-ci.md (Consequences, "Pin check 2026-11-29").

## FP-d: CI red proof for TestDBCheckStateRules

Purpose: Phase 8 found that a no-op `sim.CheckState` passed every Go test (red proof `ci-red/8b-checker`,
docs/phase8-results.md); `TestDBCheckStateRules` (446218e) was added for it, but whether it fails in CI under
the same mutation had only been argued by reading the test.

Branch `ci-red/fp-checker`, commit ba6c67e (from a98b8ed), the same one-line mutation as eb06742:

```
-	return checkState(ctx, pool, seedScope(seed), exp)
+	return nil, 0, nil // RED PROOF: deliberate checker no-op
```

(internal/sim/check.go, in `CheckState`). CI run 46304251715: failure, both jobs. Caught in 1 of 1 attempts (no
rerun).

Test job (20:02:51Z -> 20:04:01Z): the only failing top-level test, and the only failing package:

```
--- FAIL: TestDBCheckStateRules (0.15s)
FAIL	github.com/Deepak1365/relayguard/internal/sim	6.052s
```

All 9 subtests failed, including the positive control:

```
--- FAIL: TestDBCheckStateRules/positive_control:_undamaged_state_is_clean (0.01s)
--- FAIL: TestDBCheckStateRules/balance_changed_without_a_grant (0.01s)
--- FAIL: TestDBCheckStateRules/invoice_applied_twice_(grant_and_balance_both_doubled_up) (0.01s)
--- FAIL: TestDBCheckStateRules/grant_lost,_balance_kept (0.01s)
--- FAIL: TestDBCheckStateRules/subscription_in_the_wrong_status (0.01s)
--- FAIL: TestDBCheckStateRules/expected_customer_never_created (0.01s)
--- FAIL: TestDBCheckStateRules/expected_subscription_never_created (0.01s)
--- FAIL: TestDBCheckStateRules/customer_not_in_the_history (0.01s)
--- FAIL: TestDBCheckStateRules/subscription_not_in_the_history (0.01s)
```

The positive control failed on its foreign-row count, the other 8 on their expected violation lists
(`check_db_test.go:133: foreign rows: 0, want 2 (seed 9900010's customer and subscription)` once,
`check_db_test.go:131: violations:` 8 times). The other 169 top-level `TestDB*` passed.

Chaos job (20:02:51Z -> 20:05:01Z): R1-R4 stayed green, as expected (a silent checker looks like a correct
system), and the naive negative control went red:

```
RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=32 hard_kills=2
GATE PASS (clean): exit 0, seeds=3 failing_seeds=0 violations=0
RESULT target=relayguard seeds=1 failing_seeds=0 violations=0 restarts=29 hard_kills=2
GATE PASS (clean): exit 0, seeds=1 failing_seeds=0 violations=0
RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=37 hard_kills=15 outbox_rows=160 raw_deliveries=200 effects=160 duplicates_absorbed=40 relay_restarts=36 relay_kills=6
required fields ok: outbox_rows=160 raw_deliveries=200 effects=160 duplicates_absorbed=40 relay_restarts=36
GATE PASS (clean): exit 0, seeds=2 failing_seeds=0 violations=0
RESULT target=relayguard seeds=8 failing_seeds=0 violations=0 restarts=76 hard_kills=36 workers=3
required fields ok: workers=3
GATE PASS (clean): exit 0, seeds=8 failing_seeds=0 violations=0
RESULT target=naive seeds=3 failing_seeds=0 violations=0 restarts=37 hard_kills=2
GATE FAIL (violations): chaos exit code was 0, expected 1
```

Compared with Phase 8's `ci-red/8b-checker` (run 44774125003), where the test job stayed green, the test job now
catches this mutation. The branch was deleted locally and on origin after the run (user OK, 2026-11-29); the run
stays in the Actions history.
