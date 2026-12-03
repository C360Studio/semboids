# Proposal: One Source Identity for Neighbor Snapshots and Their Clear

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:18ea7c339967

Track: `quick` — modifies one existing Requirement in one capability (`graph-snapshots`); adds no Requirement, no
surface an adopting repository can reach, no boot path, and no ack or durability change (the clear's fence, retry
and ambiguity policy are unchanged; only its required source field is filled).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- When the publisher clears a boid's emptied neighbor set, the clear names the source `semboids-sim`, the name every
  snapshot statement and message already carries, so no stored edge changes owner. (Alternative: a new name such as
  `semboids-boidgraph`; edges already stored under `semboids-sim` would then never be cleared.)
- That name is written once, as a `boidgraph` constant, and the snapshot statements, the message envelope and the
  clear all read it; it is not configurable. A test checks that the clear's source equals the snapshot statements'.
- The `graph-snapshots` requirement is rewritten for SemEngine: a snapshot now replaces the neighbor set from its own
  source, so a shrinking set needs no clear; only emptying needs one, and it removes only `semboids-sim`'s edges,
  leaving any other writer's `flock.neighbor.of` statements in place.
- The two tests #24 set aside for this issue come back with only their skip removed (and the source set on the
  test's own clear); a new integration test adds the shrink, the empty clear and the mismatched-source case.

## Why

On SemEngine `v0.1.0-alpha.10`, `Reconcile` refuses a request with an empty `Metadata.Source`, and graph-ingest
replaces only that source's statements of the group (`pkg/projection/mutation_client.go:342-347`;
`processor/graph-ingest/canonical_mutations.go:535-565`). `clearNeighbors` sends no metadata
(`internal/boidgraph/publisher.go:207-211`), so every clear is refused today. Filling the field is one line; the risk
is a source that differs from the snapshot statements' (`internal/boidgraph/payload.go:66`,
`publisher.go:152`): the clear then succeeds and removes nothing, and stale edges accumulate silently, the defect
`retire-neighbor-empty-workaround` closed.

## What Changes

- `internal/boidgraph`: one source constant read by `Entity.Triples`, the snapshot envelope and `clearNeighbors`,
  which sets `Metadata.Source` from it.
- Tests: `TestNeighborEmptyGate` and `TestSnapshotsPreserveLifecycleFactsAndRetractDeletedNeighbors` restored; a new
  real-graph-ingest test writes neighbors through the snapshot lane, reconciles to a smaller set and to empty under
  `semboids-sim`, then repeats under a mismatched source and reads back that nothing was removed.
- `graph-snapshots`: "Neighbor sets replace on each snapshot" modified (SemEngine semantics, one source identity).

## Non-goals

Lifecycle's reclaim `Delete` (needs no source); the cull fence (#37, which also edits `publisher.go` and adds a
`graph-snapshots` requirement); strict-decoder configuration (#25); flock communities (#27). Physics does not move.

Closes #26.
