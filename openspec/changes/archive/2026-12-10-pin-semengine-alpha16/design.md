# Design: Pin SemEngine v0.1.0-alpha.16

Drafted by claude (opus, xhigh) on 2026-12-10 for #60. SemBoids read at `9dd11af` (`origin/main`). SemEngine read
at tag `v0.1.0-alpha.16` in the module cache, with release notes `gh release view v0.1.0-alpha.1{2..6}`.
Track: `design`. The change touches the boot path: the engine version and `configs/flock.json`, which boot admission
decodes. It changes no spec and adds no exported surface.

## Context

- **Probe.** `go get …@v0.1.0-alpha.16` was run in the claimed worktree, then `go build`, `go vet` (plain and
  `-tags integration`), `go test ./...` and `go test -race -tags=integration ./...` against a local Docker broker.
  The tree was then reset to `HEAD`, and the diff was kept outside git (gitignored `.ateam/issue60-probe.patch`).
  It found the following:
  - **Compile.** One error: `internal/sim/component.go:484: cannot use status (variable of type string) as
    component.HealthState value`. `status` is a string from `tickMeter.health` (`internal/sim/tickrate.go:87`)
    and the `"stopped"` literal (`component.go:473`). `HealthStatus.Status` is now `HealthState`, with
    `HealthRunning`/`HealthDegraded`/`HealthStopped` = `running`/`degraded`/`stopped`
    (`component/discovery.go:66-85` at the tag). The wire words are unchanged.
  - **Boot.** `TestShippedFlowConfigPassesTheStrictDecoders` (`componentregistry/flockconfig_test.go:24`) reports
    three refusals. graph-ingest: `declares the buckets it writes itself; remove ports.outputs`
    (`processor/graph-ingest/config.go:37`). graph-index: the same (`processor/graph-index/config.go:39`). The
    third is a cascade: `graph mutation flow requires exactly one compatible provider, found 0`, because the
    refused graph-ingest provides nothing. The blocks are `configs/flock.json:195-203` (`entity_states`) and
    `:292-321` (four index buckets). Issue #60 named only graph-ingest; the alpha.13 note names both.
  - **Integration.** 11 tests fail at graph-ingest creation with the same refusal. Their fixtures carry the same
    `outputs` blocks in 8 files: `internal/{api/flocks,zone/ingest,boidgraph/{migration,probe,snapshot},
    sim/{cull,cull_fence}}_integration_test.go` and `internal/boidgraph/neighbor_empty_verify_test.go` (which
    also has graph-index's block). With the outputs blocks deleted (inputs kept) and the Health type fixed, every
    package passes: unit, vet and race+integration.
- **Bucket owners.** `configs/flock.json` composes one graph-ingest and one graph-index. graph-clustering and
  graph-embedding are absent; the shipped-flow test asserts that clustering is absent
  (`flockconfig_test.go:53-55`). The alpha.13 two-owner refusal cannot fire.
- **Removed buckets.** No SemBoids source, config or script names `SPATIAL_INDEX`, `TEMPORAL_INDEX` or
  `TEMPORAL_INDEX_REVERSE` (grep, excluding qualification evidence).
- **Readiness.** No production code reads readiness, `/readyz`, `GRAPH_STATUS` or staleness (grep). The only
  readiness waits are in `internal/sim/cull_fence_integration_test.go:878,893`, which poll graph-ingest's
  drained state and an entity's presence, not `readiness == 1`, and they pass on alpha.16. The waived defect behind
  the gauge, semengine#871 (ADR-002 Decision 4), is closed upstream.
- **Sweep metric names.** Every family `cmd/sweep` reads (`cmd/sweep/main_test.go:129-152`) is still declared
  in alpha.16 source, by a grep of both module trees.
- **Current-pin prose.** `README.md:53` and `docs/migration/README.md:4` state the current pin as alpha.11. The
  other alpha.11 mentions are historical: ADR-002, the qualification report and evidence, archived changes, and the
  sweep test's "names copied at alpha.11" oracle comment.

## Goals / Non-Goals

Goal: `main` builds, boots and passes `task verify` on alpha.16 with the smallest diff. Non-goals: see proposal.

## Decisions

### D1. Flow file: delete only the `outputs` blocks (recommended) vs drop whole `ports` blocks

- **(a) Delete `ports.outputs` on graph-ingest and graph-index; keep `inputs`.** The diff is 39 deleted lines.
  The declared inputs stay as they are, including graph-ingest's required `graph_mutations` provider, which
  composition counts. The probe shows it decodes and composes.
- (b) Delete each whole `ports` block and take the engine defaults. The diff is larger, and it hands the
  `ENTITY`-stream input and the mutation-provider declaration to upstream defaults that SemBoids does not check.
  The shipped-flow test would then judge defaults instead of the authored flow.
- Adopter seam: a developer adding a graph component copies (a): declare inputs, never outputs. Doing nothing
  means boot refuses.

### D2. Health word type: type the meter (recommended) vs convert at the call site

- **(a) `tickMeter.health` returns `component.HealthState` and uses the engine's named constants. `Health()`
  starts from `component.HealthStopped`.** About 4 lines. This follows the alpha.15 migration note ("declare the
  variable as `component.HealthState`"). A misspelled word cannot compile.
- (b) One-line `component.HealthState(status)` at `component.go:484`. This is the smallest diff, but the words
  stay untyped string literals.
- The oracle is the existing literal-word tests (`internal/sim/tickrate_test.go:83,107,140`) and the
  `flock-physics` scenarios. Both options leave wire output unchanged, so no test changes. This is a type change
  with no new branch: the mutation check targets the words and is reported, not skipped.

### D3. Readiness: no change (recommended) vs add a staleness gate

- **(a) No change.** Nothing waits for `readiness == 1` (Context), and the integration suite passes.
- (b) Add a boot gate on `semengine_graph_ingest_staleness_seconds < bound`. This is a new feature, and #60 says
  to change gates only if they fail.

### D4. Current-pin docs: README + migration index (recommended) vs amend ADR-002

- **(a) Update `README.md:53` and `docs/migration/README.md:4` to alpha.16. State that the qualification ran on
  alpha.11 and link ADR-002.** ADR-002 and the evidence stay as they are.
- (b) Add a dated note to ADR-002 Decision 1. This rewrites an accepted record for a routine pin move. A new ADR
  is only warranted if a later move changes a cross-repo contract.

## Risks / Trade-offs

- **Unqualified substrate on `main`.** alpha.12–16 changed graph-ingest (the `updated_at` stamp on create) and
  readiness gauges. That code sits on the measured ingest path, but no workload run is in scope. Mitigation: the
  owner may request a re-run as a follow-up (proposal decision 1).
- **`task dev` smoke.** This is a manual boot check (tasks 4.2), not CI. Clustering is not composed (ADR-002), so
  "graph-ingest/clustering ready" in #60's DoD is read as graph-ingest and graph-index ready, with communities
  coloring in the graph pane.

## Migration Plan

Use one PR. Commit the engine bump, flow file, fixtures and Health type together, because none of them builds or
boots alone. Commit the docs separately. The dev broker needs no recreation: no bucket SemBoids uses was renamed.

## Open Questions

None need an owner ruling beyond the proposal decisions. Each decision above names its recommended option.
