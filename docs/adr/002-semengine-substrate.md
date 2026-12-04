# ADR-002: SemEngine Replaces SemStreams as the Substrate, with a One-Time Fresh-Storage Break

## Status

**Accepted — 2026-12-04.** Records the mainline cutover carried by epic
[#16](https://github.com/C360Studio/semboids/issues/16) and closes
[#31](https://github.com/C360Studio/semboids/issues/31). Does not supersede
[ADR-001](001-hybrid-physics-substrate-split.md): its physics/substrate split
holds unchanged, with SemEngine as the substrate.

## Context

SemStreams is frozen, and its successor is `github.com/c360studio/semengine`.
SemBoids consumed SemStreams at the frozen shared pin
`v1.0.0-beta.162.0.20260930150212-8b99efe9c66a`. A new module path is a
contract migration, not a version bump, so the port ran as epic #16: one
substrate per binary, no app-side substitute for a missing substrate
primitive, and per-tick physics never routed through the substrate.

The port was qualified as a whole workload before this record was written
([#30](https://github.com/C360Studio/semboids/issues/30), report
[`docs/migration/semengine-port/qualification/README.md`](../migration/semengine-port/qualification/README.md)):

| | Baseline (A) | Target (B) |
| --- | --- | --- |
| SemBoids | `f0d9ce772ebcac1181a5acec2932587ee229be4f` | `84eb826b107b9fadfa34a05681579cafb1d7cfae` |
| Substrate | SemStreams `v1.0.0-beta.162.0.20260930150212-8b99efe9c66a` | SemEngine `v0.1.0-alpha.11` |

The report finds no measure worse on SemEngine than on the frozen SemStreams
build in both interleaved pairs, every hard floor passing, and the carried
WebSocket disconnect gone.

## Decision

1. **SemBoids runs on SemEngine `v0.1.0-alpha.11`**, the tag whose peeled
   commit is `4c91ebf8fb82f348639bf336aed0d04ebb8fd18e`, pinned by tag in
   `go.mod`. `main` has imported no SemStreams package since the atomic swap
   `caba006` ([#24](https://github.com/C360Studio/semboids/issues/24), PR
   [#47](https://github.com/C360Studio/semboids/pull/47)); the qualified state
   merged as `9c74e9f48e69f43cf69095807c17be856796bb66` (PR
   [#55](https://github.com/C360Studio/semboids/pull/55)).
2. **Three behaviors change** where a reader or operator would notice:
   - **Flock communities** are connected groups of applied
     `flock.neighbor.of` links, computed by SemBoids from the graph state the
     graph pane already reads. SemEngine has no label propagation, so
     graph-clustering is no longer composed (owner ruling on
     [#19](https://github.com/C360Studio/semboids/issues/19); built in
     [#27](https://github.com/C360Studio/semboids/issues/27)).
   - **An app-owned cull fence** stops a snapshot published before a cull from
     recreating the culled boid: the publisher excludes the boid, reclamation
     publishes one fence marker and waits until graph-ingest reports it applied
     through that sequence, and only then deletes. SemEngine left this barrier
     to the consumer
     ([semengine#18](https://github.com/C360Studio/semengine/issues/18)); the
     read it relies on is
     [semengine#863](https://github.com/C360Studio/semengine/issues/863)
     (designed in [#23](https://github.com/C360Studio/semboids/issues/23),
     built in [#37](https://github.com/C360Studio/semboids/issues/37)).
   - **Browser WebSocket frames** are read from the data envelope's `type`
     and `payload` only; an envelope without an `id` is accepted
     (`openspec/specs/flock-egress/spec.md`, *At-most-once browser broadcast*).
3. **Storage breaks once, by recreation, not migration.** Streams and buckets
   written by the SemStreams build are not migrated, and no migration tool is
   provided. Anyone who ran the SemStreams build recreates the dev broker once
   with fresh storage:

   ```sh
   task dev:nats:clean   # stops and removes the semboids-nats container and its data
   task dev:nats:start
   ```

   The qualification ran every arm on a fresh broker and never used the dev
   broker.
4. **Three known SemEngine defects are accepted risk**, waived by the owner by
   number as qualification holds; the upstream issues stay open:
   - [semengine#836](https://github.com/C360Studio/semengine/issues/836) and
     [semengine#867](https://github.com/C360Studio/semengine/issues/867),
     waived in [#30 comment 7392580342](https://github.com/C360Studio/semboids/issues/30#issuecomment-7392580342);
   - [semengine#871](https://github.com/C360Studio/semengine/issues/871),
     waived in [#30 comment 7392597411](https://github.com/C360Studio/semboids/issues/30#issuecomment-7392597411).

## Consequences

- Substrate gaps found from here on are filed against SemEngine, not
  SemStreams.
- Comparing against the frozen SemStreams baseline needs an older checkout.
  `9c74e9f48e69f43cf69095807c17be856796bb66` is the commit to check out: its
  `scripts/qualification` still measures a SemStreams arm
  (`--baseline-substrate semstreams`), and the post-cutover sweep
  ([#32](https://github.com/C360Studio/semboids/issues/32)) removes that
  support from `main`.
- SemStreams-measured and SemEngine-measured numbers are not compared as like
  for like; perf baselines carry the substrate they were measured on (#32).
- A local broker holding SemStreams-era data is not a supported starting
  state for the SemEngine build.
