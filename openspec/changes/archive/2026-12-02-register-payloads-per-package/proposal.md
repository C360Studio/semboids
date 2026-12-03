# Proposal: Register Payloads per Package

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:06b1624150bf

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- When the program starts, it reads the message types it understands from one short list in its own code, and the
  integration tests build their registry from that same list; a missing entry fails those tests instead of only the
  running program.
- When the list is written, it names only the four message types SemBoids uses today: generic JSON, the lifecycle
  participant, the zone and the boid. It drops the agent, governance, workflow, stored-object and hierarchy types the
  old bundle added and nothing here reads. A later feature that needs one adds a single line.

## Why

SemEngine drops the `payloadbuiltins` bundle: "not ported: aggregators; each consumer registers per package"
(`docs/tier1-cross-check.md:92` at `v0.1.0-alpha.10`). SemBoids calls it in `cmd/semboids/main.go:173` and nine
integration test files (the issue counted 19; `grep -rl payloadbuiltins --include='*.go'` at `1fbc86a` finds 10). The
per-package functions SemBoids needs, `message.RegisterPayloads` and `lifecycle.RegisterPayloads`, exist with the same
signature at the frozen pin and at alpha.10, so this lands on `main` now and survives the `go.mod` swap (#24) unchanged.

## What Changes

- A new package `internal/payloads` with one `Register` function listing the binary's payload set: SemStreams'
  generic JSON and lifecycle harness types, then SemBoids' zone and boid types.
- `cmd/semboids/main.go` calls it in place of `payloadbuiltins.Register` and the two SemBoids calls.
- The nine integration test files call it too (the zone test, which cannot import it, registers its two types
  directly).
- A new `migration-qualification` Requirement records that the binary registers payloads per package from one list.

The physics hot path is untouched; this runs once at startup and in test setup.

## Non-goals

- New boid or zone payload shapes (#13): they go into this list when #13 lands. Under SemEngine alpha.10 any message a
  stateful rule reads stays generic JSON (#22 comment, 2026-12-02); #13 owns that call.
- The component bundle (`componentregistry` aggregator): out of scope, as SemBoids already lists its components itself.
- Any SemEngine dependency or SemStreams issue: no substrate gap; the per-package functions exist.

Closes #22.
