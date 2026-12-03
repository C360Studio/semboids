# Design: A Culled Boid Stays Deleted

Drafted by claude (opus, high) as the developer run on #23, read at `1fbc86a` against the frozen pin (semstreams
`8b99efe9`). Track: `design` (adds Requirements, touches two capabilities, changes durability/ack ordering).

## Context

- Cull path: the watcher sees `phase=culled`, stages physics removal, and hands the delete to the drain pool at once
  (`internal/sim/lifecycle.go:155-162`). The delete reads the authoritative revision and deletes at it, five attempts,
  no blind retry on commit-unknown (`lifecycle.go:174-217`). Its premise, "the boid left physics at observation, so
  its writes stop and the retry converges" (`lifecycle.go:35-38`), is the defect: writes already queued do not stop.
- Removal applies at the next tick (`internal/sim/component.go:671-683`); snapshots are copied on the tick loop
  (`component.go:341-358`) into a capacity-2 channel (`internal/boidgraph/publisher.go:87,94-103`), and the publisher
  joins one whole-snapshot batch before the next (`publisher.go:121-130,142-170`). So at a cull up to two queued
  snapshots and one in-flight batch can still carry the boid, and an acked batch may sit unapplied in the stream.
- graph-ingest submits each delivery, from one consume callback, to a lane chosen by entity ID
  (`processor/graph-ingest/keyed_ingest.go:97`); a lane is a buffered channel drained by one goroutine
  (`pkg/dispatch/keyed_pool.go:184,293`), so deliveries for one boid are handled in arrival order, one at a time.
- On that lane, before any write, a delivery whose stream sequence is not above the last sequence applied to that
  entity from that stream is acked and dropped (`keyed_ingest.go:144-160,261-282`). After a successful write the lane
  stamps that sequence in the durable `GRAPH_INGEST_APPLIED_SEQ` bucket, then in memory, then acks
  (`keyed_ingest.go:167,212-222`). The bucket has no TTL (`processor/graph-ingest/component.go:1233-1243`) and no
  delete path touches it (its only writers are `keyed_ingest.go:212,220`).
- JetStream can drop a message from pending when its final delivery's ack wait expires while a lane still holds it,
  and its ack floor can then pass it (judge ruling on PR #43, 2026-12-03T00:27:39Z; semengine#18). So the ack floor
  cannot prove that a held write will not land later. An applied-sequence stamp can: it is written by the same lane
  that would perform the held write, after every delivery queued ahead of it.
- The retained qualifier publishes the held bytes after the delete (`reclamation_qualification_test.go:46-50`).
- `PublishToStreamWithAck` returns the stream sequence (semstreams `natsclient/stream.go:977-981`). The bucket name is
  the exported `graph.BucketGraphIngestAppliedSeq` (`component.go:1239`), but its value has no supported decoder:
  8 bytes here (`keyed_ingest.go:289-296`), 16 bytes with the stream generation first at SemEngine `v0.1.0-alpha.10`,
  where an older input of the same generation takes a late path that never creates an absent entity (semengine
  `processor/graph-ingest/keyed_ingest.go:51-111,308-331`).

## Goals / Non-Goals

Goals: nothing handed to the stream before a reclaim recreates the boid after it; no new durable store; no per-tick
substrate traffic. Non-goal: rejecting input published after a delete (substrate, deferred upstream).

## Decisions

**D1. Where the fence lives.** Recommended: **(a) at the delete.** The publisher drops the boid from every snapshot
it has not yet marshalled and confirms between batches; the reclaim then publishes one fence snapshot of the boid
and waits for the release condition (D2), then runs today's fenced delete unchanged.
Cost: a publisher exclusion set and barrier, one fence waiter. Blast radius: `internal/boidgraph/publisher.go`,
`internal/sim/lifecycle.go`. Forecloses nothing; entity IDs and specs elsewhere are unchanged.
(b) **In the identity**: an incarnation segment in each boid's entity ID. A late snapshot then recreates a dead ID
rather than a live one, which still needs (a) or a sweep to remove it, and it changes the 6-part ID every pane,
clustering and rule keys on. Forecloses stable IDs across restarts.
(c) **Repair**: delete again when a reclaimed ID reappears; the ghost is visible, and the memory must survive restarts
(a private journal, the shape SemSource removed in its PR #223). Adopter seam for (a): reclaims arrive later, by the
ingest backlog; doing nothing leaves resurrection in place.

**D2. The release condition.** Ruled: **(a) a fence snapshot plus graph-ingest's applied sequence, read only through a
supported graph-ingest read** (Q2). After the publisher confirms, the waiter publishes one more Graphable for the boid
(its last published state, changing no lifecycle triple) with `PublishToStreamWithAck`; its stream sequence F is the
fence and is above every sequence that can carry the boid. The boid is released when graph-ingest reports, through the
read requested in C360Studio/semengine#863, that it has applied the boid's input F or a newer one in the current
stream generation. That record is written on the boid's lane only after the fence snapshot was written, and so after
every earlier delivery queued ahead of it, including one held past its final ack wait; any delivery of the boid that
reaches the lane later is older than F and is dropped (frozen pin) or takes the late path that never creates an absent
entity (alpha.10) (Context). Not-found, a read error, a failed fence publish, or a dropped fence snapshot keeps the
boid pending and counted until the next start re-fences it; nothing deletes on doubt. One waiter polls every 250 ms
only while reclaims are pending. Cost: one publish per cull and one read per pending boid per poll. Forecloses:
shipping the fence before semengine#863 ships; hold 1 stays open until then.
(b) **Fence snapshot visible in ENTITY_STATES and ack floor ≥ F**: public facts only, but the fence can be visible
while its stamp failed, and exhaustion can then let an older delivery write after the delete (Q2 ruling). (c) **Ack
floor ≥ F, held while the `MAX_DELIVERY_EVENTS` ledger names a sequence ≤ F**: the ledger fills asynchronously, so a
release can read it before the advisory lands. (d) **Ack floor alone**: the first decline's counterexample.

**D3. Under sustained backlog.** Recommended: **(a) wait without a deadline**; the boid stays `phase=culled` in the
graph and a `boids_lifecycle_reclaims_pending` gauge shows the queue. (b) Delete after a deadline: reopens
resurrection exactly when the dial is being pushed. (c) Give up after a deadline: same zombie as (a), less visible.

**D4. How the qualifier proves it.** Recommended: **(a) rewrite it to hold a delivered snapshot past its final ack
wait.** Run graph-ingest with two lanes and a one-delivery, short-ack-wait consumer; apply the boid's first snapshot;
publish a burst for other entities whose FNV-1a lane (`pkg/dispatch/keyed_pool.go:203-215`) is the boid's, then the
held pre-cull snapshot, so it waits queued while the other lane keeps acking. Assert the precondition: the held
sequence appears in `MAX_DELIVERY_EVENTS` and the floor passes it; a run without it is `inconclusive`, retried. Start
the fenced reclaim; assert no delete while the held snapshot is unapplied, then not-found once graph-ingest is idle,
then still not-found after a second quiet period. A negative control releases on the ack floor (D2 d) in the same
schedule and must observe the resurrection. A unit test pins the release rule with literals (F = 10: applied 9 holds,
10 releases; missing key, read error and publish error hold). #37 runs both on the port branch. (b) Pause the consumer
before delivery: passes with the race present (judge). (c) Keep the post-delete publish: no app-owned fence can pass
it.

## Restart and in-flight batches

Nothing new is persisted. The intent is the `phase=culled` triple already in ENTITY_STATES; on boot the watcher's
initial sync (`lifecycle.go:124-162`) replays each retained culled boid through the same fence, so the fence covers
both the old process's queued snapshots and the new process's re-seeded copy of that boid. A batch already handed to
the stream when the cull lands has a sequence below the fence: it is applied before the fence snapshot on the boid's
lane, or, arriving later, cannot create the boid (Context). graph-ingest runs in the SemBoids process (`configs/flock.json:154-158`), and its
applied-sequence record is durable, so the argument holds across a restart.

## Risks / Trade-offs

- Boot race, pre-existing and out of scope: a re-seeded boid's `Manager.Create` (`lifecycle.go:287-306`) can run after
  its retained culled entry is reclaimed and recreate it `active` (deterministic IDs across restarts, not snapshots).
- Reclaim latency grows with ingest backlog (D3). The fence cannot ship before semengine#863; until then culled
  boids can still be recreated (hold 1 open).
- A recreated or restored stream can carry an old generation (an alpha.10 declared limitation; semengine#15).
- A second graph-ingest instance on the same consumer would break the one-lane-per-boid argument.

## Migration Plan

None on main: this change is documents only and merges unarchived, so `openspec/specs/` keeps describing today's
code and hold 1 stays open. #37 builds and first proves the fence on the SemEngine `v0.1.0-alpha.10` port branch,
moves the passing qualifier into the ordinary integration gate, and archives the change after its approving review.
#30 re-proves it and records that only the port arm carries the fence when it interprets churn measurements.

## Open Questions

- **Q1 — ruled 2026-12-03** on PR #43 (judge, codex gpt-6.2-astra, high): the recommended option, as in the
  Migration Plan; the frozen-pin baseline (#17) stays without the fence; #23's done-when was edited to match.
- **Q2 — ruled 2026-12-03** by a judge, codex (gpt-6.2-astra, high), on PR #43: **(c)**. SemBoids does not read
  `GRAPH_INGEST_APPLIED_SEQ` itself: graph-ingest owns the meaning of the fact that licenses the delete, and the
  alpha.10 record already changed format. Filed C360Studio/semengine#863 for a supported, generation-aware read of
  one entity's applied sequence. Hold 1 stays open until it ships and #37 proves the reclaim on the port branch,
  including the late-input-skips-creation behavior. No questions remain open.
