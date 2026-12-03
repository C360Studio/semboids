## 1. Approval

- [ ] 1.1 Hold: OPEN-Q proposal awaits owner approval. The owner (or, under hold-my-beer, a judge) approves
  `proposal.md` and `design.md` at the digest `task spec:queue` prints, ruling D1–D4. Q1 was ruled by a judge on
  PR #43 (2026-12-03).

## 2. Implementation (owned by #37, on the SemEngine port branch per Q1)

- [ ] 2.1 Publisher exclusion and barrier (D1). Premise: snapshots are marshalled per boid on the publisher goroutine
  (`internal/boidgraph/publisher.go:142-159`) and consumed one at a time (`publisher.go:121-130`). Add an exclusion
  set consulted while marshalling and a fence request `Run` answers only between snapshots. Check: unit test with a
  fake `StreamPublisher` that blocks a batch carrying boid 7, issues the fence, and asserts the reply arrives only
  after that batch returns and that the next queued snapshot publishes no boid 7 (literal IDs); mutation check
  reports `detection`.
- [ ] 2.2 Fence waiter (D2, D3). Premise: today the delete is submitted at observation (`internal/sim/lifecycle.go:
  159-162`). After the publisher confirms, read the ENTITY stream's last sequence (stream found from
  `boidgraph.IngestSubject`), hold `(fence, entityID)` until the named consumer's AckFloor stream sequence ≥ fence,
  then submit today's `deleteEntity` (`lifecycle.go:174-217`) unchanged. One waiter polls every 250 ms only while
  entries are pending; read errors are counted and never delete. Add the consumer-name setting and the
  `boids_lifecycle_reclaims_pending` gauge. Check: table test over a fake info source with hand-written floors
  (fence 10: floor 9 holds, floor 10 releases, floor 11 releases; read error holds); mutation check on the comparison
  reports `detection`; the physics loop gains no call (`internal/sim/component.go:575-640` unchanged).
- [ ] 2.3 Rewrite `TestReclaimedBoidRejectsDelayedPreCullSnapshot` (D4). Premise: it publishes the held bytes after
  the delete (`internal/boidgraph/reclamation_qualification_test.go:46-50`). Pause `graph-ingest-entity-wildcard`
  with `PauseConsumer`, publish the held snapshot, run the fenced reclaim, assert presence after two waiter polls,
  resume, assert not-found after the consumer drains; add the unfenced negative control, which must see the
  resurrection. Check: both pass at the branch's pin, and the test joins the ordinary integration gate.
- [ ] 2.4 Update `reclaimRetries`' premise comment (`lifecycle.go:35-38`) and cite the new requirements from each
  new or changed test (`// spec: boid-lifecycle / Reclamation waits until no queued snapshot can recreate the boid`,
  `// spec: graph-snapshots / The publisher stops publishing a culled boid`). Check: `task test:spec`.

## 3. Verification and close

- [ ] 3.1 `task spec:check` passes on this change.
- [ ] 3.2 Archive this change in #37's pull request once section 2 is done and its review record approves; this
  design PR merges it unarchived, because archiving now would write unbuilt behavior into `openspec/specs/` (Q1).
