# Design: A Culled Boid Stays Deleted

Drafted by claude (opus, high) as the developer run on #23, read at `1fbc86a` against the frozen pin
(semstreams `8b99efe9`, nats.go v1.52.0). Track: `design` (adds spec Requirements, touches two capabilities, and
changes durability/ack-ordered behavior).

## Context

- Cull path: the watcher sees `phase=culled`, stages physics removal, and hands the delete to the drain pool at once
  (`internal/sim/lifecycle.go:155-162`). The delete reads the authoritative revision and deletes at it, five attempts,
  no blind retry on commit-unknown (`lifecycle.go:174-217`). Its premise, "the boid left physics at observation, so
  its writes stop and the retry converges" (`lifecycle.go:35-38`), is the defect: writes already queued do not stop.
- Removal applies at the next tick (`internal/sim/component.go:671-683`); snapshots are copied on the tick loop
  (`component.go:341-358`) into a capacity-2 channel (`internal/boidgraph/publisher.go:87,94-103`), and the publisher
  joins one whole-snapshot batch before the next (`publisher.go:121-130,142-170`). So at a cull up to two queued
  snapshots and one in-flight batch can still carry the boid, and an acked batch may sit unapplied in the stream.
- graph-ingest acks a stream message only after the entity write and its redelivery-guard stamp
  (`processor/graph-ingest/keyed_ingest.go:167,222`), Terms invalid input, Naks transient failures, and serialises
  work per entity ID on one lane (`keyed_ingest.go:97`), so a redelivery cannot overtake its own first delivery.
- Its durable consumer is named `graph-ingest-<subject>` (`processor/graph-ingest/component.go:1499-1502`); in the
  SemBoids flow and test fixture it is `graph-ingest-entity-wildcard`
  (`internal/boidgraph/reclamation_qualification_test.go:57`).
- semengine#18 records why "caught up" cannot prove every input applied: max-delivered messages leave the pending
  counts and AckFloor can jump past them. A max-delivered or Termed message was never applied, which is all this
  fence needs; it does not need "every input applied", only "nothing carrying this boid applies after the delete".
- The retained qualifier publishes the held bytes after the delete succeeds
  (`reclamation_qualification_test.go:46-50`): a fresh stream message the app never sends once it has fenced.
- nats.go v1.52.0 exposes consumer AckFloor (`jetstream/consumer_config.go:45-47`) and `PauseConsumer`
  (`jetstream/jetstream.go:210-211`, server ≥ 2.11; the dev broker is `nats:2.12-alpine`).

## Goals / Non-Goals

Goals: no snapshot handed to the stream before a reclaim recreates the boid after it; no new durable store; no
per-tick substrate traffic. Non-goals: rejecting input published after a delete (substrate, deferred upstream).

## Decisions

**D1. Where the fence lives.** Recommended: **(a) at the delete.** The publisher drops the boid from every snapshot
it has not yet marshalled and confirms between batches; the reclaim then waits for the settled signal (D2) to pass
the ENTITY stream's last sequence read after that confirmation, then runs today's fenced delete unchanged.
Cost: a publisher exclusion set and barrier, one fence waiter. Blast radius: `internal/boidgraph/publisher.go`,
`internal/sim/lifecycle.go`. Forecloses nothing; entity IDs and specs elsewhere are unchanged.
(b) **In the identity**: an incarnation segment in each boid's entity ID. A late snapshot then recreates a dead ID
rather than a live one, which still needs (a) or a sweep to remove it, and it changes the 6-part ID every pane,
clustering and rule keys on. Forecloses stable IDs across restarts.
(c) **Repair**: remember reclaimed IDs and delete again when one reappears. The ghost is visible until repaired, the
memory must survive restarts (a private journal, the shape SemSource removed in its PR #223), and it cannot prove
quiescence. Adopter seam for (a): a developer who never opens this file sees reclaims arrive later, by the ingest
backlog; doing nothing leaves resurrection in place.

**D2. The settled signal.** Recommended: **(a) graph-ingest's durable consumer AckFloor (stream sequence) ≥ the
fence sequence**, read by one waiter every 250 ms only while reclaims are pending, consumer named by a sim setting
defaulting to `graph-ingest-entity-wildcard`, stream found from the boid subject. Every message at or below the floor
is applied, stale-dropped, Termed or max-delivered, none of which can write later (Context). A read error keeps
waiting and is counted; it never deletes. Cost: one JetStream API call per poll. Forecloses: a second graph-ingest
instance on the same consumer would break the per-entity lane argument.
(b) **Minimum AckFloor across every consumer on the stream**: no name, but any stalled tool consumer blocks every
reclaim. (c) **A fixed delay**: no guarantee under backlog.

**D3. Under sustained backlog.** Recommended: **(a) wait without a deadline**; the boid stays `phase=culled` in the
graph and a `boids_lifecycle_reclaims_pending` gauge shows the queue. (b) Delete after a deadline: reopens
resurrection exactly when the dial is being pushed. (c) Give up after a deadline: same zombie as (a), less visible.

**D4. How the qualifier proves it.** Recommended: **(a) rewrite it**: apply the first snapshot, pause the consumer,
publish the held pre-cull snapshot (stream sequence S), start the fenced reclaim, and assert that after the waiter
has polled at least twice (synchronised on its poll counter, not a sleep) the entity still exists and no delete was
issued; resume, then assert not-found once the consumer has no pending or ack-pending work. A negative control runs
today's unfenced delete through the same steps and must observe the resurrection. (b) Keep the post-delete publish:
no app-owned fence can pass it, so hold 1 could only ever be waived.

## Restart and in-flight batches

Nothing new is persisted. The intent is the `phase=culled` triple already in ENTITY_STATES; on boot the watcher's
initial sync (`lifecycle.go:124-162`) replays each retained culled boid through the same fence, so the fence covers
both the old process's queued snapshots and the new process's re-seeded copy of that boid. A batch already handed to
the stream when the cull lands has a sequence below the fence: the delete waits until it is applied (and is then
deleted) or dead (never applied).

## Risks / Trade-offs

- Reclaim latency grows with ingest backlog (D3); the culled boid's graph lifetime is no longer bounded by retries.
- Boot race, pre-existing and out of scope: a re-seeded boid's `Manager.Create` (`lifecycle.go:287-306`) can run after
  its retained culled entry is reclaimed and recreate it `active`; it comes from deterministic IDs across restarts,
  not from snapshots.
- Residual hole: if a message's final allowed delivery is still writing when its ack wait expires, the server can
  mark it max-delivered and move the floor past it before the write lands. Earlier deliveries are covered by the
  per-entity lane; this one is bounded by the consumer's ack wait and is named for #37's review, not closed here.
- The consumer name is substrate naming; the SemEngine port re-proves it under #37 and #30.
- The stream-generation reset in semengine#15 would only delay reclaims until new sequences pass the fence.

## Migration Plan

None on main: this change is documents only and merges unarchived, so `openspec/specs/` keeps describing today's
code and hold 1 stays open. #37 builds and first proves the fence on the SemEngine `v0.1.0-alpha.10` port branch,
moves the passing qualifier into the ordinary integration gate, and archives the change after its approving review.
#30 re-proves it and records that only the port arm carries the fence when it interprets churn measurements.

## Open Questions

- **Q1 — ruled 2026-12-03** by a judge, codex (gpt-6.2-astra, high), on PR #43: the recommended option. #37 builds and
  first proves the fence on the port branch in milestone 2; this PR closes #23 on design acceptance and merges the
  change unarchived; the frozen-pin baseline (#17) stays without the fence. The edit to #23's done-when is owed by
  the owner. No questions remain open.
