# Proposal: Pin SemEngine v0.1.0-alpha.16

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:3e5ce8d2d3a3

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- When this merges, the main build runs on the newest SemEngine pre-release without a fresh load qualification.
  The earlier qualification stays the latest measured evidence, and a re-run is a separate issue if you want one.
- The flow file stops telling the two graph-writing components which stores they write, because the new engine
  refuses that and declares them itself. The components still read from the same inputs as before.
- The simulation's health report keeps the same three words on the wire. Only the type that carries them changes.
- No readiness check changes. Nothing in SemBoids waits for a "fully caught up" reading, and the test suites pass
  on the new engine. If the demo later needs a "keeping up" gate, that is a new issue.
- The README and the migration index name the new pin and say the qualification was done on the earlier one.
  The substrate decision record and the qualification evidence keep their history and are not changed.

## Why

SemEngine `v0.1.0-alpha.16` shipped on 2026-12-10; `main` pins `v0.1.0-alpha.11` (`go.mod:6`). The owner asked
for the pin and its adaptations (#60). An offline probe on alpha.16 (design Context) shows one compile error and
two boot refusals. They fail the shipped-flow unit test and 11 integration tests; nothing else fails.

## What Changes

- `go.mod`/`go.sum` pin `github.com/c360studio/semengine v0.1.0-alpha.16`, `go mod tidy` clean.
- `configs/flock.json`: the `ports.outputs` blocks of `graph-ingest` and `graph-index` are deleted.
- The integration test fixtures that build graph-ingest or graph-index drop the same `outputs` blocks (8 files).
- `internal/sim`: the tick meter reports `component.HealthState` using the engine's named words.
- `README.md` Status and `docs/migration/README.md` name alpha.16 as the current pin.

## Capabilities

None changed. `flock-physics` already says `running` / `degraded`, and those words stay on the wire. No spec states
the current pin.

## Non-goals

- Workload re-qualification or a perf re-baseline (#60). The PR offers it as a follow-up.
- New upstream capabilities: spatial or temporal indexes, `message.RuleKeyed`. Moving zone events off
  `core.json.v1` stays in #13.
- Rewriting ADR-002 or the alpha.11 qualification records.
- Physics: the tick loop and the hot path do not change. Only the health word's Go type changes, and it stays off
  NATS, rules and graph-ingest. No upstream gap was found, so no SemEngine issue is filed.

Closes #60.
