## 1. Approval

- [x] 1.1 Judge accepted D1–D4 in `proposal.md` and `design.md` at `sha256:cf11568636e4`. Q2 was ruled (c) on PR #43
  (2026-12-03T00:36:04Z). Q1 was ruled on PR #43
  (2026-12-03T00:24:24Z); the approval at `sha256:5e04ce107b7f` was declined (2026-12-03T00:27:39Z) and D2/D4 revised.

## 2. Implementation (owned by #37, on the SemEngine port branch per Q1)

- [ ] 2.1 Publisher exclusion and barrier (D1). Premise: snapshots are marshalled per boid on the publisher goroutine
  (`internal/boidgraph/publisher.go:142-159`) and consumed one at a time (`publisher.go:121-130`). Add an exclusion
  set consulted while marshalling and a fence request `Run` answers only between snapshots. Check: unit test with a
  fake `StreamPublisher` that blocks a batch carrying boid 7, issues the fence, and asserts the reply arrives only
  after that batch returns and that the next queued snapshot publishes no boid 7 (literal IDs); mutation check
  reports `detection`.
- [ ] 2.2 Fence waiter (D2, D3). Premise: today the delete is submitted at observation (`internal/sim/lifecycle.go:
  159-162`). After the publisher confirms, publish one fence Graphable for the boid (its last published state, no
  lifecycle triple) with `PublishToStreamWithAck` and keep its stream sequence F; hold `(F, entityID)` until
  graph-ingest's supported read (C360Studio/semengine#863) reports the boid applied through F in the current
  generation, never by decoding `GRAPH_INGEST_APPLIED_SEQ`; then submit today's `deleteEntity`
  (`lifecycle.go:174-217`) unchanged. One waiter polls every 250 ms only while entries are pending; a missing key,
  read error or publish error holds and is counted. Add the `boids_lifecycle_reclaims_pending` gauge. Check: table
  test over fakes with literals (F = 10: applied 9 holds, 10 and 11 release, other generation holds; not-found, read
  error and publish error hold); mutation check on the comparison reports `detection`; the physics loop gains no call
  (`internal/sim/component.go:575-640` unchanged). Blocked until semengine#863 ships in the port's pin.
- [ ] 2.3 Rewrite `TestReclaimedBoidRejectsDelayedPreCullSnapshot` (D4). Premise: it publishes the held bytes after
  the delete (`internal/boidgraph/reclamation_qualification_test.go:46-50`). Run graph-ingest with two lanes,
  `max_deliver` 1 and a short `ack_wait`; queue the held pre-cull snapshot behind a burst on the boid's FNV-1a lane
  (`pkg/dispatch/keyed_pool.go:203-215`) while the other lane acks; assert its sequence is in `MAX_DELIVERY_EVENTS`
  and below the ack floor (else `inconclusive`, retried); run the fenced reclaim; assert no delete while it is
  unapplied, then not-found once graph-ingest is idle. On alpha.10, also observe an older same-generation input of
  the boid reach the absent entity after the fence and the delete (for example, release one held after the delete
  and see graph-ingest settle it with the entity still absent); a quiet-period absence alone does not prove the late
  path ran (approval ruling on PR #43, 2026-12-03T00:41:26Z). Negative control: an ack-floor release in the same
  schedule must observe the resurrection. Check: both pass at the port branch's pin,
  and the test joins the ordinary integration gate.
- [ ] 2.4 Update `reclaimRetries`' premise comment (`lifecycle.go:35-38`) and cite the new requirements from each
  new or changed test (`// spec: boid-lifecycle / Reclamation waits until no queued snapshot can recreate the boid`,
  `// spec: graph-snapshots / The publisher stops publishing a culled boid`). Check: `task test:spec`.

## 3. Verification and close

- [x] 3.1 `task spec:check` passes on this change.
- [ ] 3.2 Archive this change in #37's pull request once section 2 is done and its review record approves; this
  design PR merges it unarchived, because archiving now would write unbuilt behavior into `openspec/specs/` (Q1).
