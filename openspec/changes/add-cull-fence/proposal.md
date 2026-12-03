# Proposal: A Culled Boid Stays Deleted

Approved-by:

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- When a boid is culled, its graph entry is deleted only after every snapshot that could still carry that boid has
  been taken in by the graph, so a snapshot already on its way can no longer bring the culled boid back.
- To know that those snapshots have been taken in, SemBoids reads how far the graph's ingest has worked through its
  input queue, once per wait rather than once per tick; the name of that queue reader is a setting.
- When the graph falls behind, culled boids stay in the graph marked as culled until the backlog clears, and a gauge
  shows how many are waiting, rather than being deleted early and possibly coming back.
- The test that proves the fix holds a pre-cull snapshot in the graph's queue, untaken, while the cull runs; the old
  form of the test, which sends that snapshot only after the delete, is retired, because no fix inside SemBoids can
  stop a snapshot the graph receives after the boid is gone.

## Why

A boid snapshot published before a cull and still in flight is applied after the boid's revision-fenced delete, and
recreates the boid (PR #12 hold 1; `TestReclaimedBoidRejectsDelayedPreCullSnapshot`). SemEngine deferred a framework
barrier and recorded that the consumer fences it itself (C360Studio/semengine#18, ruled 2026-10-01). This change
designs that fence (#23); #37 builds it.

## What Changes

- The snapshot publisher stops publishing a culled boid and confirms it between batches.
- Reclamation waits until graph-ingest's durable consumer has settled every ENTITY stream message up to the stream's
  last sequence at that confirmation, then issues today's revision-fenced delete with today's retry policy.
- The retained qualifier is rewritten to hold the pre-cull snapshot in the stream while the cull runs.
- Specs: `boid-lifecycle` (MODIFIED reclamation, ADDED fence), `graph-snapshots` (ADDED publisher exclusion).

## Physics hot path

Not touched. The tick loop is unchanged; the exclusion check runs on the publisher goroutine, and the fence reads
substrate state once per poll while reclaims are pending, never per tick.

## Non-goals

- Implementing the fence: #37 builds and first proves it on the SemEngine port branch (Q1, ruled 2026-12-03).
- Making graph-ingest reject a snapshot that arrives after a delete: deferred upstream (semengine#18); nothing new to
  file.
- The boot race where a re-seeded boid's create runs after its retained culled entry was reclaimed (design Risks).

Closes #23 on acceptance of this design; #37 implements it.
