# RelayGuard

[![ci](https://github.com/Deepak1365/relayguard/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Deepak1365/relayguard/actions/workflows/ci.yml?query=branch%3Amain)

Crash-safe processing for inbound webhooks: each event's effect is applied exactly once,
even through crashes, duplicates, and out-of-order delivery.

> Status: phases 1-9 done (naive baseline, inbox + transactional worker, ordering, chaos harness with crashes,
> lease + dead-lettering, audited replay/undo, local admin dashboard, CI with a naive negative control, transactional
> outbox with an idempotent relay). Measured results, each with date, command and commit: docs/phase2-results.md to
> docs/phase7-results.md and docs/phase9-results.md (phase 1 has no results file); CI proof runs:
> docs/phase8-results.md (a regression signal, not measured evidence).
>
> CI (.github/workflows/ci.yml) re-checks on every push: gofmt, vet and all Go tests including the DB tests against
> Postgres 17, then short chaos runs (crash seeds 1-3, a poison seed, and an outbox run with the relay on seeds 1-2
> must report 0 violations; the naive receiver
> must still report violations, so a blind checker cannot keep CI green). A regression signal on GitHub-hosted
> runners, not evidence: CI counts go in no results table (docs/phase8-results.md).

## Quick start (Windows PowerShell)

```powershell
Copy-Item .env.example .env
.\dev.ps1 up          # start Postgres in Docker
.\dev.ps1 receiver    # terminal 1
.\dev.ps1 listen      # terminal 2 (copy the whsec_ secret into .env)
.\dev.ps1 trigger     # terminal 3: send a test event
```

On macOS/Linux the same commands work directly: `docker compose up -d`, `go run ./cmd/receiver`, and so on.

## Admin dashboard (Phase 7)

`admin serve` runs a local dashboard over the same audited code the `admin` CLI uses. It lists events by status
(dead, stale, failing, all), shows a customer's timeline, events whose payload could not be attributed to a
customer ("unattributed"), and the audit log. The event page shows the change history and offers Preview (writes
nothing), Replay and Undo; replay and undo require an actor and a reason every time and are audited, including refusals.

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File dev.ps1 build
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
now writes each side effect as an `outbox` row in the same transaction (and savepoint) as the effect, so a stale,
failed or crashed apply leaves no row. A separate relay claims rows with a lease and POSTs them at least once with a
stable `Idempotency-Key` (`rg:stripe:<event_id>:<kind>`), holding no transaction or lock during the HTTP call. A
consumer that honours the key then records each effect once even when the relay resends.

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File dev.ps1 relay   # needs DATABASE_URL and SINK_URL; optional RELAY_LEASE, RELAY_SEND_TIMEOUT
```

The chaos harness has its own in-process synthetic sink (`-outbox`, `-supervise-relay bin/relay.exe`).

Headline (docs/phase9-results.md, 2026-11-26, d3a1406, 20 seeds each): O1 relayguard
`violations=0 outbox_rows=1526 raw_deliveries=1792 effects=1526 duplicates_absorbed=266`; N9 naive
`violations=780 raw_deliveries=1716 effects=1716 duplicates_absorbed=0` (effect_duplicate 255). Caveats: the sink is
synthetic and honours keys, "0 duplicates" means 0 duplicate effects (raw duplicate deliveries are measured, 266
absorbed), and the naive sender is keyless and never retries, so the gap does not isolate the key, and relayguard runs carry
extra `changelog_*`/`outbox_*` checks and stricter `effect_*` rules, so violation totals are not like-for-like (one run each).

Results and limits: [docs/phase9-results.md](docs/phase9-results.md). Design and alternatives:
[docs/decisions/0008-transactional-outbox.md](docs/decisions/0008-transactional-outbox.md).

## Layout

- `cmd/` runnable programs (receiver, worker, relay, naive baseline, chaos harness, admin CLI and dashboard server)
- `internal/` application code (including `internal/outbox` and the synthetic `internal/sink`)
- `migrations/` SQL schema changes
- `docs/decisions/` short notes on design decisions
- `internal/adminhttp/` dashboard API and the embedded UI (plain HTML/CSS/JS, no build step)
