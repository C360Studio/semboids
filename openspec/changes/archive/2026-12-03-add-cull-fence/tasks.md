## 1. Approval

- [x] 1.1 Owner (or judge under hold-my-beer) approves the proposal and design amended for the round 2 finding 1
  ruling (option B, D5). History: Q1 ruled (2026-12-03T00:24:24Z); approval at `sha256:5e04ce107b7f` declined
  (00:27:39Z); Q2 ruled (c) (00:36:04Z); accepted at `sha256:cf11568636e4` (00:41:26Z), superseded by the review
  round 1 edits to D2 and D4 (section 4); accepted at `sha256:6c04b69c51d0`, superseded by this amendment
  (#37 issuecomment-7388807578).

## 2. Implementation (owned by #37, on the SemEngine port branch per Q1)

- [x] 2.1 Publisher exclusion and barrier (D1). Premise: snapshots are marshalled per boid on the publisher goroutine
  (`internal/boidgraph/publisher.go:142-159`) and consumed one at a time (`publisher.go:121-130`). Add an exclusion
  set consulted while marshalling and a fence request `Run` answers only between snapshots. Check: unit test with a
  fake `StreamPublisher` that blocks a batch carrying boid 7, issues the fence, and asserts the reply arrives only
  after that batch returns and that the next queued snapshot publishes no boid 7 (literal IDs); mutation check
  reports `detection`.
  Done in #37 (PR #52): `Publisher.Fence` plus a Run-owned exclusion set; a pending fence is taken before the
  next snapshot, and a fenced boid gets no neighbor reconcile. Not wired into the cull path yet: that is 2.2's
  waiter. Mutants (buffered fence channel, no marshal skip, no neighbor-loop skip, no fence priority) all report
  `detection`.
- [x] 2.2 Fence waiter (D2, D3). Premise: today the delete is submitted at observation (`internal/sim/lifecycle.go:
  159-162`). After the publisher confirms, publish one fence marker for the boid (a SemBoids-owned Graphable built
  from the entity ID alone: one reclaim-fence triple with a per-cull token; no position, velocity, neighbor or
  lifecycle facts; its payload registration lands wherever #22 puts payload registration) with `PublishToStreamWithAck` and keep its stream sequence F; hold `(F, entityID)` until
  graph-ingest's supported read (C360Studio/semengine#863) reports the boid applied through F in the current
  generation, never by decoding `GRAPH_INGEST_APPLIED_SEQ`; then submit today's `deleteEntity`
  (`lifecycle.go:174-217`) unchanged. One waiter polls every 250 ms only while entries are pending; a "not reached"
  answer (a missing record included) holds and is gauged without an error, and a failed read or publish holds and
  counts one error per failed attempt (finding 3 ruling, #37, 2026-12-03). Add the `boids_lifecycle_reclaims_pending` gauge. Check: table
  test over fakes with literals (F = 10: applied 9 holds, 10 and 11 release, other generation holds; not-found, read
  error and publish error hold); mutation check on the comparison reports `detection`; the physics loop gains no call
  (`internal/sim/component.go:575-640` unchanged). Blocked until semengine#863 ships in the port's pin.
  Done in #37 (PR #52) on SemEngine v0.1.0-alpha.11, whose `appliedSequence` verb (semengine#866) is the read:
  `internal/sim/reclaim.go` (waiter), `internal/boidgraph/fence.go` (`boids.fence.v1` on `entity.boid.fence`), and
  the `boids_lifecycle_reclaim_fence_errors_total` counter. The verb answers `reached` and compares the generation and
  F itself, so "applied 9 holds, 10 and 11 release, other generation holds" is SemEngine's tested answer
  (`processor/graph-ingest/applied_sequence.go`); the unit table pins what SemBoids owns: the request carries
  (entity, stream, F = 10) exactly, only `reached: true` releases, and not reached, a read error, an undecodable
  reply and a failed publish hold. The verb answers a missing record, a sequence below F and another generation alike
  (`reached: false`); per the finding 3 ruling these hold and are gauged without an error, while failed requests,
  classified server errors, undecodable replies and failed marker publishes count one error each; a supported
  missing-versus-pending distinction is requested as C360Studio/semengine#867 (not a prerequisite). Mutants (release on not reached, ask F+1, ask an unpublished marker, publish before the fence, record
  F-1) all report `detection`.
- [x] 2.3 Rewrite `TestReclaimedBoidRejectsDelayedPreCullSnapshot` (D4). Premise: it publishes the held bytes after
  the delete (`internal/boidgraph/reclamation_qualification_test.go:46-50`). Run graph-ingest with two lanes,
  `max_deliver` 1 and a short `ack_wait`, and verify four schedules independently, each asserting its precondition
  (else `inconclusive`, retried):
  (1) queued ahead: hold the pre-cull snapshot behind a burst on the boid's FNV-1a lane
  (`pkg/dispatch/keyed_pool.go:203-215`) while the other lane acks; assert its sequence is in `MAX_DELIVERY_EVENTS`
  and below the ack floor; assert no delete until it and the marker apply, then not-found once graph-ingest is idle.
  Negative control: an ack-floor release in this schedule must observe the resurrection.
  (2) delayed past the fence: hold an older same-generation pre-cull snapshot out of the lane until the marker has
  applied and the delete has committed, then release it; observe graph-ingest settle that delivery (its sequence
  acked, or the late-path drop counted) with the entity still absent. A quiet-period absence alone does not prove the
  late path ran (approval ruling on PR #43, 2026-12-03T00:41:26Z).
  (3) cull before the first snapshot with `graph_hz` 0 (`internal/sim/component.go:345-348`): the marker applies and
  the entity is reclaimed; the dial stays 0 and no position triple is written.
  (4) restart with a retained lifecycle-only culled entry: the initial sync fences it, the marker applies, the entity
  is reclaimed, and no position triple is written.
  Check: all pass at the port branch's pin, and the test joins the ordinary integration gate.
  Done in #37 (PR #52): the qualifier moved to `internal/sim/cull_fence_integration_test.go` (tag `integration`
  only; the `qualification`-tagged file is retired) so it drives the sim's own fence, watcher and waiter. Measured
  at alpha.11: an ack timer starts when graph-ingest pulls a delivery, and the floor passes a given-up delivery only
  when a later input is acked, so (1) uses `ack_wait` 100ms, heavy same-lane fillers, and a stream of other-lane
  probes until the held snapshot applies; its precondition samples the floor past the held sequence while the boid
  lacks the held snapshot. (2) uses `max_deliver` 2 and a second same-lane burst after the marker, and proves the late
  path from graph-ingest's own debug line for that sequence ("its entity is absent"). (3) and (4) cull through
  lifecycle with the cull watcher running or before it starts. A wrong outcome fails before the precondition is
  weighed. Runs: 4/4 plain and 3/3 under `-race`, every schedule on its first attempt. Overlay mutant (release without
  waiting) fails (1) with "delete issued before the held snapshot and the marker applied".
- [x] 2.4 Update `reclaimRetries`' premise comment (`lifecycle.go:35-38`) and cite the new requirements from each
  new or changed test (`// spec: boid-lifecycle / Reclamation waits until no queued snapshot can recreate the boid`,
  `// spec: graph-snapshots / The publisher stops publishing a culled boid`). Check: `task test:spec`.

## 3. Verification and close

- [x] 3.1 `task spec:check` passes on this change.
- [x] 3.2 Archive this change in #37's pull request once section 2 is done and its review record approves; this
  design PR merges it unarchived, because archiving now would write unbuilt behavior into `openspec/specs/` (Q1).

## 4. Review round 1 (PR #43, codex gpt-6.2-astra high, REQUEST CHANGES at 7b433c0)

- [x] 4.1 Finding 1: fence a boid with no published snapshot. D2's fence input is now an identity-only marker built
  from the entity ID; D4 and task 2.3 add the dial-0 and lifecycle-only restart schedules; the restart scenario says
  no missing snapshot state licenses a delete.
- [x] 4.2 Finding 2: the pre-cull scenario is split into "queued ahead of the fence" (delete waits) and "reaching the
  lane after the fence" (delete proceeds; the late delivery settles without recreation), matching task 2.3.

## 5. Review round 1 (PR #52, codex gpt-6.2-astra high, REQUEST CHANGES at 2878d4b)

- [x] 5.1 Finding 1: a retained cull hid a later boid handed the same ID by the restarted allocator. The fence now
  carries the boid's physics removal number (`populationState.stageRemoval`); snapshots carry `RemovalsApplied`,
  and the publisher hides the ID only in snapshots taken before that removal applied, dropping the entry once one
  at or past it publishes (retires the process-lifetime `// shortcut:`). `applyPopulation` now applies removals
  before spawns, so a spawn in the same drain keeps a reused ID. Tests: `TestPublisherFenceHidesOnlyTheCulledBoid`,
  `TestRetainedCullDoesNotHideASpawnReusingItsID` (the reviewer's reproduction, both drain orders), and the
  qualifier's `restart-then-spawn-reuses-id` schedule on the real sim; graph-snapshots delta gains the scenario.
  Mutants (`<=`, always hide, spawn-before-remove, no applied-removal stamp) report `detection`; an overlay of the
  old process-lifetime exclusion fails the new schedule. The prune loop alone is memory-only (equivalent mutant).
- [x] 5.2 Finding 2: the pending gauge is set inside `reclaimQueue`'s lock. `TestReclaimGaugeTracksQueueUnderInterleaving`
  pauses one writer inside a real gauge's Set; mutants setting the gauge after unlock (add, remove) report `detection`.
- [x] 5.3 Finding 3, ruled option A (judge, #37 issuecomment-7387984550): the boid-lifecycle scenario splits into a
  "not reached" answer (held, gauged once, no delete, no error) and a failed read (held, no delete, one error per
  attempt); metrics and the fail-closed delete are unchanged. `TestFenceMetricsFollowTheReadOutcome` and
  `TestFenceMetricsOnMarkerPublishFailure` drive the ruling's sequences with registered metrics and the delete spy.
  Follow-up filed as C360Studio/semengine#867; proposal.md and design.md unchanged (no re-approval, per the ruling).
- [x] 5.4 Finding 4: the late-delivery schedule judges the outcome (delete succeeded, boid absent) before the
  late-path log classifies the attempt. Overlays releasing without waiting fail attempt 1 as "recreated", with
  the log present and with the log capture dropped.
- [x] 5.5 Non-blocking: the sim's default and shipped ports declare `entity.boid.fence` and
  `graph.ingest.query.appliedSequence`; `TestDeclaredPortsCoverFenceSubjects` checks both against the runtime
  subjects (Go mutants and a cp + SHA-256 mutant of `configs/flock.json` report `detection`). Boot with
  `configs/flock.json` adds no composition finding.

## 6. Review round 2 (PR #52, codex gpt-6.2-astra high, REQUEST CHANGES at cab9c9f)

- [x] 6.1 Finding 1: reclamation and the watcher still treat a reused ID's two lifetimes as one boid. A spawn
  before the old delete loses its entity to the old reclaim; a spawn after it is never culled (`seen[id]` in
  `runCullWatcher`). Ruled option B (#37 issuecomment-7388807578): built in section 7 after task 1.1.
- [x] 6.2 Finding 3: closed at 857ad63 by the ruling (section 5.3).
- [x] 6.3 Finding 4: the schedules await the reclaim worker's delete result (`deleteWitness.awaitDeleted`, failing
  with the last delete error) before draining, checking absence and classifying the log. Overlays: a success
  witness delayed 4 s passes schedules 1, 1-control and 2; a release-without-waiting fence with that delay still
  fails schedule 2 on attempt 1 as "recreated".
- [x] 6.4 The restart schedule's waits (the retained boid's reclaim, live boids' position facts) count only a
  classified not-found as absence and re-poll on any other read error. That is right for a readiness wait and wrong
  for a verdict: a transport failure followed by a later not-found would pass. Task 7.4 makes every final absence
  verdict a single read.
- [x] 6.5 Flake: one uncaptured negative-control failure under `-race` with concurrent load (~1 in 30 runs) was not
  reproduced in 70 runs (two parallel loops). Two load-only classes that could have caused it are handled at 383dd38:
  - `fenceRig.entity` re-polls a read error other than a classified not-found within the attempt's deadline, for
    the readiness waits; the final absence verdicts still call it and move to the single read in task 7.4.
  - A held snapshot that is never observed applied (with `max_deliver` 1, a retryable failure Naks its only delivery
    and nothing logs it) is inconclusive and retried, not a fence verdict.
  graph-ingest warnings now reach the test log. Overlays: the release-early mutant still reports `detection`, and a
  lost held snapshot exhausts as inconclusive in both the schedule and its control; 40/40 `-race` runs passed after.


## 7. Reused-ID lifetimes (round 2 finding 1, option B, design D5; after task 1.1)

- [x] 7.1 Admission: in `internal/sim/{component,population,lifecycle}.go`, fresh spawns are drained and allocated
  only after the cull watcher's initial replay completes; a watch that cannot start keeps them held; seeds keep
  reattachment. The predecessor's staged removal applies to the predecessor only. Check: a focused test pins the
  boot replay/admission race (spawn requested before replay completes gets no retained culled ID).
- [x] 7.2 Lifetimes: replace the process-long `seen[id]` with a per-key lifetime that distinguishes marker applied,
  delete submitted and lifetime ended; repeated culled updates start one reclaim; the lifetime ends on a completed
  delete (success or not-found) plus the ordered KV delete/purge, in either order; stale callbacks are ignored; a
  failed read, timeout or ambiguous delete never ends it. D2's positive check, the revision-fenced delete, bounded
  conflict retry and the finding 3 metrics are unchanged. Check: focused tests for delayed watch and delayed
  delete-worker completion, each order.
- [x] 7.3 Held successor: the publisher keeps a key closed (snapshots and neighbor reconciles) until the sim
  releases it, with the removal watermark still rejecting stale snapshots afterwards; the spawn creator parks a
  closed key's Create without holding a worker, runs it on release, and treats "already managed" as a failure for a
  successor. Check: unit tests over the publisher and creator.
- [x] 7.4 Qualifier: extend `restartThenSpawn` (two seeds, retained culled ID 2, real allocator, watcher, creator,
  publisher and reclaimer; bounded event waits) with both spawn orderings as the boid-lifecycle scenarios state:
  - Spawn before the old delete: hold the old fence and delete, request the spawn, keep ticks and snapshots running,
    and witness an unrelated boid's progress, no successor Create or graph write for 2 and boid 2 still culled,
    including the interval after marker release and before delete completion; release the delete, then witness the
    fresh admission.
  - Spawn after the old delete: witness the old delete's success and boid 2's authoritative absence, then spawn.
  - In both: observe the successor active at ID 2 with a fresh position, then stop periodic snapshots (dial to
    zero); cull it through lifecycle with duplicate culled updates; witness its own physics removal, its own marker
    and one successful fenced delete; drain graph-ingest; then require a classified not-found.
  - Every absence verdict (the two above and the existing schedules' final checks) is a single authoritative read:
    a classified not-found passes; a present entity, a transport failure or any other read error fails the check
    and is never re-polled into a later not-found. Re-polling stays only in readiness waits (6.4, 6.5).
  Existing schedules stay. Check: mutants reopening the key early, restoring process-long `seen[id]` and re-polling
  the absence verdict report `detection`; `task verify` and the integration gate pass.
- [x] 7.5 Built in #37 (PR #52), round 3:
  - Admission: `populationState.holdSpawns` until the watcher's replay-end marker; removals still drain.
  - Lifetimes: `internal/sim/lifetime.go` (`keyLifetimes`) replaces `seen[id]`. It ends a generation on a completed
    delete (`deleteEntity` now reports success or not-found) plus the watch delete or purge, in either order, and
    ignores a stale generation.
  - Held successor: `Publisher.CloseKey`/`OpenKey` toggle a closed-key set under the lifetime lock. The creator parks
    a fresh spawn on an open key and re-stages it at the end. Seeds (IDs below the seed count) are never parked.
  - Create's "already exists" is decided by the entity's phase (`alreadyManaged`): a successor fails on any phase but
    active (its predecessor's), and a seed or spawn reattaches. With no phase, the boid's first snapshot created the
    entity between Create's read and its create, so Create retries and attaches. `task verify` caught that race on
    the successor. It already existed for every fresh spawn: the old code counted it as success and left a boid with
    no phase, which could never be culled.
  - Tests: `TestSpawnsWaitForTheCullWatchersReplay`, `TestKeyOpensOnlyAfterDeleteAndWatchDelete` (both orders and a
    failed delete), `TestRepeatedCulledUpdatesAreOneReclaimPerLifetime`,
    `TestStaleDeleteCompletionCannotEndTheNextLifetime`, `TestSuccessorCreateFailsOnAlreadyManaged`,
    `TestPublisherClosedKeyHoldsALaterBoidUntilOpened`, and the qualifier
    `TestReusedBoidIDWaitsForItsPredecessorsDelete` (both orderings through the successor's own cull; single-read
    verdicts, which also replace the existing schedules' final absence checks).
  - Mutants, all `detection`: early reopen, process-long seen, no dedupe, spawns not held, admit on any entry, stale
    generation accepted, successor accepting its predecessor's phase, a phaseless race counted as success, seeds parked,
    failed delete completing, closed key ignored, parked Create run. In the qualifier, reopen at marker release fails
    the spawn-before ordering (successor writes key 2 during the held delete), and a process-long seen fails it at the
    successor's own delete.

## 8. Review round 3 (PR #52, codex gpt-6.2-astra high, REQUEST CHANGES at 44072a1; judge ruled option A)

- [x] 8.1 Finding 1: the cull watcher acts only on this sim's full canonical key (`localBoidID` compares
  `boidgraph.BoidEntityID(org, platform, id)`) for puts, deletes and purges. `TestForeignKeyCannotDriveTheLocalLifetime`
  covers another platform's cull and, after the local delete worker succeeds, another platform's delete then a
  duplicate local cull: the successor stays parked with one marker until the local delete. Mutants (delete by suffix,
  cull by suffix) report `detection`.
- [x] 8.2 Finding 2: a successor's Create fails on any phased, already-managed key after one call. The phaseless
  snapshot retry and seed reattachment rows still pass. Mutant (successor accepts an active phase): `detection`.
- [x] 8.3 Non-blocking: the held-delete helper also returns on cancellation, and the restart schedules fail if the
  sim does not stop within its deadline. With a failure injected during the held window, the sim stops in under 1 s;
  the old helper hit the 5 s stop deadline.
