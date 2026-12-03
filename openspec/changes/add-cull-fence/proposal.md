# Proposal: A Culled Boid Stays Deleted

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:6c04b69c51d0

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- When a boid is culled, its graph entry is deleted only after every snapshot that could still carry that boid has
  been taken in by the graph, so a snapshot already on its way can no longer bring the culled boid back.
- To know that those snapshots have been taken in, SemBoids sends one marker for the boid after it stops sending
  snapshots; the marker needs no earlier snapshot and adds no position. It waits until the graph says, through a read
  it supports, that the marker has been written; anything older for that boid can no longer bring it back. That read
  does not exist yet and has been requested from SemEngine, so culled boids can still come back until it ships and the
  fix is built on it.
- When the graph falls behind, culled boids stay in the graph marked as culled until the backlog clears, and a gauge
  shows how many are waiting, rather than being deleted early and possibly coming back.
- The test that proves the fix makes the graph hold a pre-cull snapshot past its last delivery deadline while other
  work moves on, the case a simpler check misses; the old form of the test, which sends that snapshot only after the
  delete, is retired, because no fix inside SemBoids can stop a snapshot the graph receives after the boid is gone.

## Why

A boid snapshot published before a cull and still in flight is applied after the boid's revision-fenced delete, and
recreates the boid (PR #12 hold 1; `TestReclaimedBoidRejectsDelayedPreCullSnapshot`). SemEngine deferred a framework
barrier and recorded that the consumer fences it itself (C360Studio/semengine#18, ruled 2026-10-01). This change
designs that fence (#23); #37 builds it.

## What Changes

- The snapshot publisher stops publishing a culled boid and confirms it between batches.
- Reclamation then publishes one identity-only fence marker for the boid and waits until graph-ingest reports, through a supported
  read (C360Studio/semengine#863), the boid applied through the fence's stream sequence; then today's delete runs.
- The retained qualifier is rewritten to hold a delivered pre-cull snapshot past its final ack wait.
- Specs: `boid-lifecycle` (MODIFIED reclamation, ADDED fence), `graph-snapshots` (ADDED publisher exclusion).

## Physics hot path

Not touched. The tick loop is unchanged; the exclusion check runs on the publisher goroutine, and the fence publishes
once per cull and reads substrate state once per poll while reclaims are pending, never per tick.

## Non-goals

- Implementing the fence: #37 builds and first proves it on the SemEngine port branch (Q1, ruled 2026-12-03).
- Making graph-ingest reject a snapshot that arrives after a delete: deferred upstream (semengine#18).
- Reading graph-ingest's applied-sequence bucket directly (Q2); the supported read is filed as semengine#863.
- The boot race where a re-seeded boid's create runs after its retained culled entry was reclaimed (design Risks).

Closes #23 on acceptance of this design; #37 implements it.
