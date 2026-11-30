#!/usr/bin/env bash
# Self-test for scripts/ci-chaos-gate.sh on canned logs (scripts/testdata/ci-gate,
# all SYNTHETIC). A gate that cannot fail proves nothing, so every FAIL case is
# asserted too. Exits non-zero if any expectation is wrong.
set -u
cd "$(dirname "$0")/.." || exit 2
gate=scripts/ci-chaos-gate.sh
d=scripts/testdata/ci-gate
bad=0

# expect <pass|fail|usage> <description> <gate args...>  (usage = exit 2)
expect() {
  want=$1 desc=$2; shift 2
  out=$(bash "$gate" "$@" 2>&1); rc=$?
  if [ "$want" = pass ] && [ "$rc" -eq 0 ]; then
    echo "ok   $desc"
  elif [ "$want" = fail ] && [ "$rc" -eq 1 ]; then
    echo "ok   $desc (rejected: ${out##*FAIL})"
  elif [ "$want" = usage ] && [ "$rc" -eq 2 ]; then
    echo "ok   $desc (usage error: $out)"
  else
    echo "BAD  $desc: wanted $want, gate exit $rc: $out"; bad=1
  fi
}

for f in "$d"/*.txt; do
  head -n 1 "$f" | grep -q '^SYNTHETIC' || { echo "BAD  $f lacks the SYNTHETIC first line"; bad=1; }
done

expect pass "clean run passes"                      clean 3 0 "$d/clean-pass.txt"
expect fail "violations under clean"                clean 3 1 "$d/clean-violations.txt"
expect fail "violations in the log even with exit 0" clean 3 0 "$d/clean-violations.txt"
expect fail "clean log but exit 1"                  clean 3 1 "$d/clean-pass.txt"
expect fail "seeds mismatch"                        clean 3 0 "$d/seeds-mismatch.txt"
expect fail "two RESULT lines"                      clean 3 0 "$d/two-results.txt"
expect fail "no RESULT, exit 0"                     clean 3 0 "$d/fatal-no-result.txt"
expect fail "missing RESULT with exit 1 (log.Fatal) under violations" violations 3 1 "$d/fatal-no-result.txt"
expect fail "naive with violations=0"               violations 3 1 "$d/naive-zero.txt"
expect pass "valid naive control"                   violations 3 1 "$d/naive-valid.txt"
expect fail "violations mode with exit 2"           violations 3 2 "$d/naive-valid.txt"
expect fail "violations mode with exit 0"           violations 3 0 "$d/naive-valid.txt"
expect fail "relayguard RESULT under violations mode" violations 3 1 "$d/clean-pass.txt"
expect fail "missing log file"                      clean 3 0 "$d/does-not-exist.txt"
expect fail "duplicate violations= field (last would win)" clean 3 0 "$d/dup-field.txt"
expect pass "clean outbox run (extra RESULT fields)"   clean 2 0 "$d/outbox-clean.txt"
expect fail "outbox run with violations, exit 1"   clean 2 1 "$d/outbox-violations.txt"
expect fail "outbox violations in the log even with exit 0" clean 2 0 "$d/outbox-violations.txt"
expect pass "clean multi-worker run (workers=3 field; format guard, same path as outbox-clean)"  clean 2 0 "$d/workers-clean.txt"
# Required RESULT fields (optional args after <log>): R3 and R4 call the gate this way.
outbox_req="outbox_rows raw_deliveries effects duplicates_absorbed relay_restarts"
# shellcheck disable=SC2086 # word splitting of $outbox_req is intended
expect pass "outbox run with all required outbox fields" clean 2 0 "$d/outbox-clean.txt" $outbox_req
# shellcheck disable=SC2086
expect fail "required outbox field missing (relay_restarts)" clean 2 0 "$d/outbox-missing-field.txt" $outbox_req
# shellcheck disable=SC2086
expect fail "required field duplicated (duplicates_absorbed)" clean 2 0 "$d/outbox-dup-field.txt" $outbox_req
# shellcheck disable=SC2086
expect fail "required field non-numeric (effects=n/a)" clean 2 0 "$d/outbox-nonnumeric.txt" $outbox_req
# R5 (undo compensation): undone and compensations present, cancellations=0.
undo_req="undone compensations cancellations=0"
# shellcheck disable=SC2086
expect pass "undo run with all required undo fields" clean 2 0 "$d/undo-clean.txt" $undo_req
# shellcheck disable=SC2086
expect fail "required undo field missing (compensations)" clean 2 0 "$d/undo-missing-comp.txt" $undo_req
# shellcheck disable=SC2086
expect fail "cancellations=1 when cancellations=0 required" clean 2 0 "$d/undo-cancelled.txt" $undo_req
# shellcheck disable=SC2086
expect fail "plain outbox run lacks the undo fields" clean 2 0 "$d/outbox-clean.txt" $undo_req
expect fail "plain run lacks the outbox fields"      clean 3 0 "$d/clean-pass.txt" outbox_rows
expect pass "workers=3 required and present"         clean 2 0 "$d/workers-clean.txt" workers=3
expect fail "workers=2 when workers=3 required"      clean 2 0 "$d/workers-two.txt" workers=3
expect fail "workers=3 required, field absent"       clean 2 0 "$d/outbox-clean.txt" workers=3
expect usage "required arg with empty name"          clean 2 0 "$d/workers-clean.txt" =3
expect usage "required arg with empty value"         clean 2 0 "$d/workers-clean.txt" workers=
expect usage "required arg with non-numeric value"   clean 2 0 "$d/workers-clean.txt" workers=three
expect usage "required arg with bad name"            clean 2 0 "$d/workers-clean.txt" Workers-3
expect usage "required arg with two '=' (workers=3=4)" clean 2 0 "$d/workers-clean.txt" workers=3=4
expect usage "non-numeric exit_code"                clean 3 x "$d/clean-pass.txt"
expect usage "non-numeric expected_seeds"           clean three 0 "$d/clean-pass.txt"
expect usage "expected_seeds 0"                     clean 0 0 "$d/clean-pass.txt"
expect usage "unknown mode"                         dirty 3 0 "$d/clean-pass.txt"
expect usage "wrong argument count"                 clean 3 0

if [ "$bad" -ne 0 ]; then echo "gate self-test FAILED"; exit 1; fi
echo "gate self-test passed"
