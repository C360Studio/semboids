# Design: A Culled Boid Stays Deleted

Drafted by claude (opus, high) as the developer run on #23, read at `1fbc86a` against the frozen pin (semstreams
`8b99efe9`); D5 added by the #37 developer run on the round 2 finding 1 ruling (option B, #37 comment 7388807578).
Track: `design` (adds Requirements, touches two capabilities, changes durability/ack ordering and the boot path).

## Context

- Cull path: the watcher stages physics removal and submits the revision-fenced delete at once (`internal/sim/
  lifecycle.go:155-162,174-217`), assuming a culled boid's writes stop (`lifecycle.go:35-38`); queued writes do not.
- Removal applies at the next tick (`internal/sim/component.go:671-683`); snapshots are copied on the tick loop
  (`component.go:341-358`) into a capacity-2 channel (`internal/boidgraph/publisher.go:87,94-103`), and the publisher
  joins one whole-snapshot batch before the next (`publisher.go:121-130,142-170`). So at a cull up to two queued
  snapshots and one in-flight batch can still carry the boid, and an acked batch may sit unapplied in the stream.
- graph-ingest submits each delivery, from one consume callback, to a lane chosen by entity ID
  (`processor/graph-ingest/keyed_ingest.go:97`); a lane is a buffered channel drained by one goroutine
  (`pkg/dispatch/keyed_pool.go:184,293`), so deliveries for one boid are handled in arrival order, one at a time.
- On that lane a delivery not above the entity's last applied sequence from that stream is acked and dropped
  (`keyed_ingest.go:144-160,261-282`); after a write the lane stamps the sequence in the durable, TTL-less
  `GRAPH_INGEST_APPLIED_SEQ` bucket that no delete touches, then acks (`keyed_ingest.go:167,212-222`).
- JetStream's ack floor can pass a message whose final ack wait expired while a lane still holds it (PR #43;
  semengine#18); the applied-sequence stamp cannot, since the lane that would perform the held write writes it.
- From SemEngine `v0.1.0-alpha.10` an older input of the same generation takes a late path that never creates an
  absent entity (semengine `keyed_ingest.go:51-111,308-331`); `PublishToStreamWithAck` returns the stream sequence.
- After a restart the allocator starts again at the seed count (`internal/flock/engine.go:53,87`), so a fresh spawn
  can be handed the ID of a culled boid the graph still holds; the watcher deduplicates culls by numeric ID for the
  whole process (`internal/sim/lifecycle.go:155`), and the delete targets the shared key.

## Goals / Non-Goals

Goals: nothing handed to the stream before a reclaim recreates the boid after it; no new durable store; no per-tick
traffic. Non-goal: rejecting input published after a delete (substrate, deferred upstream).

## Decisions

**D1. Where the fence lives.** Recommended: **(a) at the delete.** The publisher drops the boid from every snapshot
it has not yet marshalled that was taken before its physics removal applied, and confirms between batches; the reclaim
then publishes one fence marker and waits for the release condition (D2), then runs today's fenced delete unchanged.
A later boid on the same key is a successor, held until that delete completes (D5). Cost: a publisher exclusion set
and barrier, one fence waiter. Blast radius: `internal/boidgraph/publisher.go`, `internal/sim/`. IDs are unchanged.
(b) **In the identity**: a late snapshot still recreates the dead ID, and the 6-part ID everything keys on changes.
(c) **Repair**: delete again when the ID reappears; the ghost is visible and needs a journal (SemSource PR #223).

**D2. The release condition.** Ruled: **(a) a fence marker plus graph-ingest's applied sequence, read only through a
supported graph-ingest read** (Q2). After the publisher confirms, the waiter publishes one fence marker for the boid
with `PublishToStreamWithAck`: a SemBoids-owned Graphable built from the boid's entity ID alone, carrying one triple,
a reclaim-fence predicate whose value is a token unique to this cull, and no position, velocity, neighbor or lifecycle
facts. It needs no earlier snapshot, so a boid culled before its first snapshot (dial at zero,
`internal/sim/component.go:345-348`) or a lifecycle-only culled entry replayed at boot is fenced the same way; runtime
triples need no vocabulary declaration (`internal/boidgraph/vocabulary.go:11-14`). Its stream sequence F is the fence
and is above every sequence that can carry the boid. The boid is released when graph-ingest reports, through the read
requested in C360Studio/semengine#863, that it has applied the boid's input F or a newer one in the current stream
generation. That record is written on the boid's lane only after the marker was written, and so after every delivery
queued ahead of it on that lane, including one held past its final ack wait; a delivery of the boid that reaches the
lane after F is older than F and takes the late path that never creates an absent entity, even after the delete.
Not reached (a missing record included), a read error, a failed marker publish, or a dropped marker keeps the boid
pending until the next start re-fences it; only failed operations count as errors (finding 3 ruling, Q3); no cache
miss or absence of snapshot state licenses a delete. One waiter polls every 250 ms only while reclaims are pending.
Cost: one publish per cull and one read per pending boid per poll.
(b) **Marker visible and ack floor ≥ F**: visible while its stamp failed (Q2 ruling). (c) **Ack floor ≥ F unless the
`MAX_DELIVERY_EVENTS` ledger names a sequence ≤ F**: the ledger fills asynchronously. (d) **Ack floor alone**: fails.

**D3. Under sustained backlog.** Recommended: **(a) wait without a deadline**; the boid stays `phase=culled` in the
graph and a `boids_lifecycle_reclaims_pending` gauge shows the queue; a successor held by D5 waits as long. (b) Delete
after a deadline: reopens resurrection exactly when the dial is being pushed. (c) Give up: same zombie, less visible.

**D4. How the qualifier proves it.** Recommended: **(a) rewrite it as schedules on the port branch**, each with its
precondition asserted (else `inconclusive`, retried; detail in tasks 2.3 and 7): (1) a pre-cull snapshot queued ahead
of F and held past its final ack wait while another lane advances the floor: no delete until it applies, and an
ack-floor release (D2 d) must observe the resurrection; (2) a pre-cull snapshot delayed past the applied F and the
delete settles without recreating the boid; (3) a cull before the first snapshot, dial at zero; (4) a restart with a
retained lifecycle-only culled entry, extended through a successor in both orderings (D5). (b) Pause the consumer
before delivery: passes with the race present. (c) Keep the post-delete publish: no app-owned fence can pass it.

**D5. A key reused after restart.** Ruled: **(b) serialize the key across the witnessed delete**; the deterministic
allocator and 6-part IDs stay. Each observed cull opens a lifetime for its key: one physics removal for the boid live
then (D1's removal number), one marker, one delete; repeated culled updates in it are that one reclaim. The lifetime
ends only when its delete worker has returned success or not-found *and* the ordered KV watch has delivered the key's
delete, in either order; a failed read, a timeout or an ambiguous delete never ends it, and a stale callback cannot end
the next lifetime. Fresh spawns are admitted only after the watcher's initial replay has delivered every retained
entry, so none claims a key whose retained cull is unseen; seeds keep their reattachment semantics. A fresh spawn
handed a key with an open lifetime (a successor) flies in physics and frames but stays out of the graph: the publisher
omits it from snapshots and neighbor reconciles, and its lifecycle Create is parked, not run on a drain worker. When
the lifetime ends the watcher retires its deduplication and the key opens: the parked Create runs, an "already
managed" answer fails it, and snapshots taken before the predecessor's removal stay rejected; the successor then
publishes and is culled as its own lifetime. Cost: the successor's lifecycle and graph visibility wait for the
predecessor's delete with no deadline (D3), and while parked it has no lifecycle entry, so it cannot be culled.
(a) Raise the allocation floor above every retained ID: changes which IDs a restart hands out and still needs the
replay complete first. (c) Persist a counter or add an incarnation to the ID: changes every consumer's identity.

## Restart and in-flight batches

Nothing new is persisted. The intent is the `phase=culled` triple already in ENTITY_STATES; on boot the watcher's
initial sync (`lifecycle.go:124-162`) replays each retained culled boid through the same fence before any fresh spawn
is admitted (D5), so the fence covers the old process's queued snapshots and the re-seeded copy of that boid; an entry
holding only the lifecycle phase is fenced by the same marker; a successor waits for the replayed boid's delete. A
batch handed to the stream before the cull has a sequence below the fence: applied before the marker if queued ahead
of it on the boid's lane, or, reaching the lane later, unable to create the boid (Context). graph-ingest runs in the
SemBoids process (`configs/flock.json:154-158`) and its applied-sequence record is durable, so this holds across a
restart. A delete interrupted by a restart leaves the culled entry retained, so the next boot replays it as above.

## Risks / Trade-offs

- Boot race, pre-existing and out of scope: a re-seeded original boid's `Manager.Create` (`lifecycle.go:287-306`) can
  run after its retained culled entry is reclaimed and recreate it `active`; fresh spawns are covered by D5.
- Reclaim latency, and a successor's lifecycle and graph visibility (D5), grow with ingest backlog without a deadline;
  an unresolvable delete keeps the successor out of the graph until restart. If the cull watch cannot start, fresh
  spawns are never admitted (fail closed).
- A retained *active* entry whose ID the allocator reuses is not fenced (no cull is observed); pre-existing.
- A recreated or restored stream can carry an old generation (an alpha.10 declared limitation; semengine#15).
- A second graph-ingest instance on the same consumer would break the one-lane-per-boid argument.

## Migration Plan and Open Questions

#37 builds and proves the fence on `main` at SemEngine `v0.1.0-alpha.11` (owner decision on #16, 2026-12-03), moves
the qualifier into the ordinary integration gate and archives this change after its approving review; #30 re-proves it.
All ruled by the judge (codex gpt-6.2-astra, high), 2026-12-03. **Q1** (PR #43): #37 builds the fence; the frozen-pin
baseline (#17) stays without it. **Q2** (PR #43): **(c)**, no direct read of `GRAPH_INGEST_APPLIED_SEQ`; the supported
read shipped as semengine#863 in alpha.11. **Q3** (#37, finding 3): **A**, a not-reached answer holds without an error;
a missing-versus-pending distinction is requested as semengine#867. **Q4** (#37, round 2 finding 1): **B**, D5.
