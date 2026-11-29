# RelayGuard 2-minute demo script

Four beats. Every number spoken or shown comes from a RESULT line recorded in a committed doc (cited below). A live
run is optional: if you do one, say it is a live run and never quote its numbers as a result. The recorded lines are
the evidence.

## Timing (estimate, not a measured rehearsal)

Timings are word counts of the "Say" text below at 140 words per minute (a calm speaking pace), plus a fixed 5 s per
beat for the screen action. They are an estimate from reading the script, not a stopwatch run by a presenter. No
rehearsal was timed. (The automated browser walk behind `docs/img/demo.gif` is not a talking-pace measure: it has no
human pauses.) The plan asks for timings from one measured rehearsal; this is a deviation. Time one run-through
before using the script for real and replace the table.

| Beat | Say (words) | Say (s at 140 wpm) | Screen action (s) | Total (s) |
| --- | --- | --- | --- | --- |
| 1. Problem: naive baseline | 45 | 19 | 5 | 24 |
| 2. Same chaos vs RelayGuard | 74 | 32 | 5 | 37 |
| 3. Dashboard | 56 | 24 | 5 | 29 |
| 4. CI and red proofs | 82 | 35 | 5 | 40 |
| Total | 257 | 110 | 20 | 130 |

## Before you start (presenter checklist)

Commands (from README Quick start and `dev.ps1`; nothing here prints a result you have not run yourself):

```powershell
.\dev.ps1 up
.\dev.ps1 migrate
.\dev.ps1 build
```

Beats 1 and 2 can be shown from the recorded docs alone (open the cited files at the cited lines). To also run them
live (optional, about a minute each for 3 seeds, results vary run to run and are not quoted):

```powershell
# naive: port 8080 must be free; the harness starts and crashes the naive receiver itself
.\dev.ps1 reset-data
.\bin\chaos.exe -target naive -seeds 1-3 -dup 0.2 -reorder 10 -supervise bin/naive.exe -crash-rate 0.1 -kill-interval 2s

# relayguard: receiver in one terminal, harness in another
.\dev.ps1 reset-data
.\dev.ps1 receiver
.\bin\chaos.exe -target relayguard -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s -seeds 1-3
```

For beat 3, data with two dead (poison) events (stop the receiver first, then start the dashboard):

```powershell
.\dev.ps1 reset-data
.\dev.ps1 receiver     # terminal 1
.\bin\chaos.exe -target relayguard -dup 0.2 -reorder 10 -supervise bin/worker.exe -crash-rate 0.1 -kill-interval 2s -lease 1s -seeds 1 -poison 2
# stop the receiver (Ctrl+C in terminal 1), then:
.\bin\admin.exe serve  # open http://127.0.0.1:8090/
```

## Beat 1: the problem (about 24 s)

Show: `docs/phase6-results.md` line 294 (command at line 262).

Say: "Webhook providers retry, deliver twice and deliver out of order, and processes crash. Here is a deliberately
naive receiver, the baseline, under the same chaos: 20 seeds, duplicates, reordering, crashes and hard kills. Every
one of the 20 seeds fails. 402 invariant violations in total."

The recorded line (`docs/phase6-results.md:294`):

```text
RESULT target=naive seeds=20 failing_seeds=20 violations=402 restarts=276 hard_kills=12
```

## Beat 2: same chaos, RelayGuard (about 37 s)

Show: `docs/phase6-results.md` line 99 (same flags except `-supervise bin/worker.exe -lease 1s`, see lines 311-314).

Say: "Same generator, same fault rates, but the RelayGuard receiver and worker. The receiver stores the raw event in an
inbox first, the worker claims it with a lease and applies it in one transaction. Same 20 seeds, 257 restarts, 36 hard
kills: zero violations. One caveat I always state: the RelayGuard runs also carry extra change-log checks that the
naive runs do not, so the two result lines are not a like-for-like check count."

The recorded line (`docs/phase6-results.md:99`):

```text
RESULT target=relayguard seeds=20 failing_seeds=0 violations=0 restarts=257 hard_kills=36
```

The caveat is recorded at `docs/phase6-results.md:311-314` (relayguard runs use `-lease 1s` and carry extra `changelog_*`
checks; naive has neither).

## Beat 3: the dashboard (about 29 s)

Show: the browser at http://127.0.0.1:8090/ (or `docs/img/demo.gif`). Steps, as in the GIF:

1. Dead list: two poison events that used up all 8 attempts (the worker crashed or was killed on each) and were dead-lettered, not retried forever.
2. Open a dead event, click "Preview apply (writes nothing)". For these test events it says "skip - unhandled event
   type"; a real payload shows a change list.
3. Fill actor and reason, click Replay. The event goes back to pending, generation 1, and an audit row is written.
4. Open an older, already applied invoice of a customer who has newer invoices, click Undo. It is refused with the
   conflict list (undo the later events first). The refusal is itself audited.
5. Undo the newest invoice: allowed. Audit log shows replay done, undo refused, undo done.

Say: "When an event dies, nothing is silent. The dashboard shows it, previews what applying it would do without
writing, and replays it with an actor and a reason that go into an audit log. Undo is strict: if later events changed
the same rows, it refuses and lists exactly which ones. The refusal is recorded too."

Evidence for this beat is the Phase 7 run, not the demo GIF: `docs/phase7-results.md` and
`results/phase7-dashboard-smoke.md` (screenshots `docs/img/dashboard-*.png`).

## Beat 4: CI and the red proofs (about 40 s)

Show: the CI badge at the top of `README.md` (line 3) and the Actions page.

Say: "Every push runs the unit and database tests, then the chaos harness. RelayGuard runs must report zero
violations, and the naive run must report violations: a checker that stops finding bugs fails the build. Proof that
the gates can fail: a deliberate change to the credit calculation turned the chaos job red with 144 violations, and a
deliberate no-op in the state checker turned its own database test red and made the naive control step of the chaos
job fail its gate."

The recorded lines:

```text
chaos	R1 crash run (RelayGuard, must be clean) RESULT target=relayguard seeds=3 failing_seeds=3 violations=144 restarts=33 hard_kills=3
```

(`docs/phase8-results.md:261`, red proof `ci-red/8b-app`, run 44774125059; the next line, `:262`, is the matching
`GATE FAIL (clean)`.)

```text
RESULT target=naive seeds=3 failing_seeds=0 violations=0 restarts=37 hard_kills=2
GATE FAIL (violations): chaos exit code was 0, expected 1
```

(`docs/final-polish-results.md:235-236`, red proof `ci-red/fp-checker`, run 46304251715: the no-op checker makes the
naive negative control report nothing, and the gate fails.)

## GIF caption

![Dashboard walk-through](img/demo.gif)

Dashboard walk-through: dead list, preview, replay, undo refused with conflicts, undo of the newest event, audit log
(12 frames).

- Date: 2026-11-29.
- Binaries: built from commit 034e484 (`admin.exe`, `chaos.exe`, `worker.exe`, all `vcs.modified=false`).
- Data: chaos poison run, seed 1, `-poison 2`, on the dev database
  (`chaos -target relayguard -dup 0.2 -reorder 10 -supervise <worker.exe> -crash-rate 0.1 -kill-interval 2s -lease 1s
  -seeds 1 -poison 2`), then `admin serve` on 127.0.0.1:8090.
- Frames are headless-browser screenshots (Edge over the DevTools protocol), encoded to a GIF with a small Go program
  (256-colour palette, so colours are approximate).
- Illustration, not evidence. The numbers it shows come from one run on the dev database; the evidence for the
  dashboard is `docs/phase7-results.md`.
