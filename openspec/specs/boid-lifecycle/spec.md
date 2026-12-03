# boid-lifecycle Specification

## Purpose
TBD - created by archiving change add-lifecycle-population. Update Purpose after archive.
## Requirements
### Requirement: Boids are lifecycle participants
Each boid SHALL be a `pkg/lifecycle` participant under a single `flock.boid`
workflow (phases `active → culled`; `culled` terminal), registered on one
`lifecycle.Manager` in the host and reached by the rule processor and the sim
through `Dependencies.LifecycleManager`. Its entity ID SHALL be the boid's
6-part graph ID, so the phase triple lands in the boid's `ENTITY_STATES`
entity. The seed population and each spawned boid SHALL be created `active`.

#### Scenario: Spawned boid enters the graph as active
- **GIVEN** the boid workflow registered on the host Manager
- **WHEN** a boid spawns
- **THEN** `Manager.Create` records it with phase `active` in ENTITY_STATES

#### Scenario: Cull is a phase transition, not a delete
- **GIVEN** an active boid
- **WHEN** the predator-cull rule fires `lifecycle_transition`
- **THEN** the boid's `flock.lifecycle.phase` becomes `culled` (terminal) and
  the entity persists until the sim reclaims it

#### Scenario: The workflow has no expired phase
- **GIVEN** the boid workflow registered on the host Manager
- **WHEN** its phases are listed
- **THEN** they are exactly `active` and `culled`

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

### Requirement: A reused boid ID is reclaimed once per lifetime
Each observed cull SHALL open a lifetime for the boid's key: one physics
removal of the boid live then, one fence marker and one delete; repeated
culled updates in it SHALL NOT start another reclaim. The lifetime SHALL end
only when its delete has completed (success or not-found) and the ordered
entity watch has delivered the key's deletion, in either order. A failed
read, a timeout or an ambiguous delete SHALL NOT end it, nor SHALL a
notification from an earlier lifetime.

#### Scenario: A lifetime ends only when both completions arrive
- **GIVEN** a successor held on a culled boid's ID
- **WHEN** only one of the delete's completion and the watch's deletion of
  that key has arrived, in either order
- **THEN** the successor stays held, and it is released once the other
  arrives

#### Scenario: A successor's cull is its own reclaim
- **GIVEN** an active successor at a reused ID, in either spawn ordering
- **WHEN** it is culled through lifecycle, with the culled update delivered
  more than once
- **THEN** it gets its own physics removal, its own fence marker and one
  fenced delete, and is authoritatively absent once graph-ingest drains

### Requirement: A spawn reusing a culled boid's ID waits for its delete
After a restart the sim SHALL admit fresh spawns only once the cull watcher's
initial replay has delivered every retained entry. A fresh spawn given an ID
whose lifetime is open (a successor) SHALL fly in physics without stalling
ticks or other boids, and its lifecycle Create SHALL wait for that lifetime to
end without holding a reclaim worker; an "already managed" answer fails it.
Seeds keep their existing reattachment semantics.

#### Scenario: Spawns wait for the boot replay
- **GIVEN** a restart with a retained culled entry the watcher has not yet
  replayed
- **WHEN** a fresh spawn is requested before the replay completes
- **THEN** no fresh boid is allocated until the replay has delivered every
  retained entry

#### Scenario: A spawn before the old delete waits for it
- **GIVEN** a restarted sim with a retained culled boid 2 whose fence or
  delete is still held
- **WHEN** a fresh spawn is handed ID 2 and ticks and snapshots continue
- **THEN** other boids keep moving and publishing, no Create or graph write is
  made for the successor, and the retained boid 2 stays culled; once its
  delete completes the successor is created, becomes active and publishes
  new positions at ID 2

#### Scenario: A spawn after the old delete is a new lifetime
- **GIVEN** a restarted sim whose retained culled boid 2 was deleted and is
  authoritatively absent
- **WHEN** a fresh spawn is handed ID 2
- **THEN** it is created at ID 2, becomes active and publishes fresh positions

