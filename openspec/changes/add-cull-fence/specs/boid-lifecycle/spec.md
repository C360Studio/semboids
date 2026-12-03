## MODIFIED Requirements

### Requirement: The sim observes culls and reclaims entities
Because lifecycle exposes no despawn primitive, the sim SHALL watch
ENTITY_STATES for boids reaching `phase = culled`, independently of any UI
client, stage the boid's physics removal, and, once the cull fence releases
it, delete the entity at its authoritative revision through the typed
`entity.delete` mutation. A revision conflict SHALL retry the read-then-delete
pairing (bounded); a `commit_unknown` outcome SHALL NOT be blindly retried and
SHALL be surfaced via log and metric.

#### Scenario: A culled boid leaves physics and the graph
- **GIVEN** the sim's cull watcher running
- **WHEN** a boid's phase becomes `culled`
- **THEN** the boid is removed from the next tick and its ENTITY_STATES entry
  is deleted once the cull fence releases it

#### Scenario: Reclaim needs no browser
- **GIVEN** an active dial and zero UI clients
- **WHEN** a boid is culled
- **THEN** the entity is still deleted

#### Scenario: Reclaim survives a racing snapshot write
- **GIVEN** a boid culled while its final snapshot writes are still applying
- **WHEN** the fenced delete returns a revision conflict
- **THEN** the sim re-reads the authoritative revision, retries, and the
  entity is deleted once the in-flight writes drain

## ADDED Requirements

### Requirement: Reclamation waits until no queued snapshot can recreate the boid
After the snapshot publisher confirms it will not publish a culled boid
again, the sim SHALL publish one identity-only fence marker for the boid,
take its stream sequence as the fence, and SHALL NOT delete the boid until graph-ingest's
supported applied-sequence read reports that boid applied through the fence
in the current stream generation. Any doubt SHALL keep the boid pending.
Polling SHALL run off the physics loop, with no deadline, and the fence
SHALL NOT be persisted. The supported read answers "not reached" alike for a
missing record, a sequence below the fence and another generation, so the
sim SHALL hold all three without counting them as errors; a supported
missing-versus-pending distinction is requested as C360Studio/semengine#867
and is not required here.

#### Scenario: A snapshot queued ahead of the fence is applied before the delete
- **GIVEN** a pre-cull snapshot delivered to graph-ingest and queued on the
  boid's lane ahead of the fence marker, including one still held there when
  its final ack wait expires while other lanes advance the acknowledgement
  floor past it
- **WHEN** the boid is culled and reclaimed
- **THEN** no delete is issued until that snapshot and then the fence marker
  are applied, and the boid stays absent after graph-ingest drains

#### Scenario: A snapshot reaching the lane after the fence cannot recreate the boid
- **GIVEN** a pre-cull snapshot accepted by the ENTITY stream but delayed
  until after the fence marker was applied and the boid was deleted
- **WHEN** graph-ingest delivers that snapshot
- **THEN** the delete was not held for it, and graph-ingest settles it
  without recreating the boid

#### Scenario: A boid with no snapshot is fenced and reclaimed
- **GIVEN** a boid culled before any snapshot of it was published, with the
  snapshot cadence at zero
- **WHEN** the boid is reclaimed
- **THEN** its fence marker is applied and the entity is deleted, without
  enabling snapshots or writing position facts

#### Scenario: Backlog delays reclamation visibly
- **GIVEN** graph-ingest far behind the fence
- **WHEN** boids are culled
- **THEN** they stay in ENTITY_STATES with `phase = culled`, the pending
  gauge counts them, and none is deleted until its fence is recorded applied

#### Scenario: A not-reached answer holds the boid without an error
- **GIVEN** a pending reclaim
- **WHEN** graph-ingest answers the applied-sequence read with "not
  reached", including when it holds no record for the boid
- **THEN** the boid stays pending, the pending gauge counts it once across
  repeated polls, no delete is issued, and no fence error is counted

#### Scenario: A failed applied-sequence read holds the boid and counts the error
- **GIVEN** a pending reclaim
- **WHEN** the applied-sequence request fails, returns a classified server
  error, or returns a reply that cannot be decoded
- **THEN** the boid stays pending in the gauge, no delete is issued, and one
  fence error is counted for that failed attempt

#### Scenario: A retained culled boid is fenced after restart
- **GIVEN** a culled boid retained in ENTITY_STATES across a restart, either
  with snapshots of it from before and after the restart in the stream or
  holding only its lifecycle phase
- **WHEN** the cull watcher's initial sync observes it
- **THEN** its delete waits for a fence marker published after the new
  publisher confirms the exclusion, and no missing snapshot state licenses
  the delete
