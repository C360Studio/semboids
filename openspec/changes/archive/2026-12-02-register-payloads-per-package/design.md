# Design: Register Payloads per Package

Drafted by claude (opus, high) on 2026-12-02. Claims read in this run at SemBoids `1fbc86a`, SemStreams
`8b99efe9c66a` (module cache) and SemEngine tag `v0.1.0-alpha.10`.

## Context

- Call sites (`grep -rn payloadbuiltins --include='*.go'`): `cmd/semboids/main.go:26,173`;
  `internal/boidgraph/{probe:84, debug_index:34, migration:38, neighbor_empty_verify:57, clustering_spike:151,
  snapshot:41}_integration_test.go` (all `package boidgraph_test`, each followed by `boidgraph.RegisterPayloads`);
  `internal/zone/ingest_integration_test.go:35` (`package zone`, then `RegisterPayloads`);
  `internal/sim/{cull:112, roundtrip:69}_integration_test.go` (`package sim`, builtins only). All tests carry
  `//go:build integration`. `main.go:176,179` add `zone.RegisterPayloads` and `boidgraph.RegisterPayloads`.
- What the bundle registers (SemStreams `payloadbuiltins/register.go`): `message`, `agentic`, `gated-dag`,
  `objectstore`, `governance`, `lifecycle`, `inference`.
- What SemBoids needs: `core.json.v1` (`message/generic_json.go:28-45`; rule inputs stay generic JSON, #22 comment)
  and `lifecycle.harness.v1` (`pkg/lifecycle/harness_entity.go:63-73`; boids are lifecycle participants,
  `main.go:182-188`). Not needed: `inference` is required only when graph-ingest sets `enable_hierarchy`
  (`processor/graph-ingest/component.go:735-742`), default false (`:408`), unset in `configs/flock.json`; the rule
  processor's verdict auditor publishes governance envelopes without the registry (`processor/rule/
  verdict_auditor.go:45-70`); no SemBoids non-test file references `agentic`, `governance`, `objectstore`,
  `inference` or `gated-dag` (grep at `1fbc86a`).
- SemEngine alpha.10: `message.RegisterPayloads` (`message/generic_json.go:33`) and `lifecycle.RegisterPayloads`
  (`pkg/lifecycle/harness_entity.go:67`) keep the `*payloadregistry.Registry` signature; `payloadbuiltins` is not
  ported (`docs/tier1-cross-check.md:92`); the contract says `main` registers "each payload type it uses"
  (`docs/contract.md`).
- Import graph: `internal/sim` imports `boidgraph`, `zone`, `flock`; `boidgraph` imports `flock`; `zone` imports
  nothing in SemBoids (`go list -deps`). SemBoids' own `componentregistry` imports `internal/sim` and `internal/api`
  (`componentregistry/register.go`).
- `payloadregistry.Registry.List()` returns every registration by key (`payloadregistry/registry.go:371`).

## Goals / Non-Goals

Goals: no SemBoids file imports `payloadbuiltins`; the binary's payload set is one visible list; the integration suite
proves that list is sufficient by using it. Non-goals: see proposal.

## Decisions

**D1. Where the list lives.** (a, recommended) New `internal/payloads.Register(reg)`, called by `main` and by the
`boidgraph_test` and `sim` integration tests. Cost: one ~20-line package plus a unit test. Integration tests then run
on the binary's exact set, so a dropped entry fails CI. The zone test (`package zone`) cannot import it (cycle) and
registers `message` and its own type directly. (b) Add `RegisterPayloads` to SemBoids' `componentregistry`: one
composition-root package for both lists, but it imports `internal/sim`, so the two `package sim` tests cannot use it
and would hand-register. (c) Inline the four calls in `main.go`; each test registers what it needs. Smallest diff, but
the integration suite stops exercising the binary's set, so "integration suite passes" no longer proves the list.
Seam: a developer adding a payload type adds one line to `internal/payloads`; doing nothing leaves the type
unregistered and graph-ingest refuses it at first arrival.

**D2. Which types the list names.** (a, recommended) Exactly `message` and `lifecycle` from SemStreams plus `zone`
and `boidgraph`: four keys, each with a reader in SemBoids (Context). (b) Also keep `inference` and `objectstore`,
which SemEngine still ports, to match the old set more closely. Cost: two registrations with no reader; turning on
hierarchy later would work without an edit. Forecloses nothing either way; one line moves a type in or out. Seam:
enabling `enable_hierarchy` under (a) fails graph-ingest construction with an error naming the missing type
(`component.go:738-740`), loud at startup.

## Risks / Trade-offs

- A component reads a type the list omits only at runtime. Mitigation: the integration suite runs graph-ingest, the
  rule processor and lifecycle on the list itself (D1a), and `task dev` boots the binary once before ready.
- The nine test files are the same files #21 (PR #39) converts to its NATS fixture; edits are a few lines apart, so a
  textual merge conflict is possible and resolved by whichever lands second.

## Migration Plan

Record integration pass counts at `1fbc86a`, add the package and its unit test, switch `main` and the nine tests,
re-measure, and boot the binary against the dev broker. Rollback is a revert.

## Open Questions

- **Q1: D1, where the list lives.** Recommended (a). Owner ruling needed only to pick (b) or (c).
- **Q2: D2, which types.** Recommended (a). Owner ruling needed only to keep the two unused types.
