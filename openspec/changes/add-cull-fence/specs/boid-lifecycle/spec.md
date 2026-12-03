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
again, the sim SHALL publish one fence snapshot of the boid, take its stream
sequence as the fence, and SHALL NOT delete the boid until graph-ingest's
applied-sequence record for that boid and the ENTITY stream is at or above
it. Any doubt (missing record, read or publish error) SHALL keep the boid
pending. Polling SHALL run off the physics loop, with no deadline, and the
fence SHALL NOT be persisted.

#### Scenario: A pre-cull snapshot already in the stream cannot recreate the boid
- **GIVEN** a boid whose pre-cull snapshot has been accepted by the ENTITY
  stream but not yet applied by graph-ingest
- **WHEN** the boid is culled and reclaimed
- **THEN** no delete is issued while that snapshot is unapplied, and once it
  is applied the boid is deleted and stays absent after graph-ingest drains

#### Scenario: A snapshot held past its final delivery cannot recreate the boid
- **GIVEN** a pre-cull snapshot delivered to graph-ingest and still queued
  on the boid's lane when its final ack wait expires, while other lanes
  advance the consumer's acknowledgement floor past it
- **WHEN** the boid is culled and reclaimed
- **THEN** the delete waits until the fence snapshot is recorded as applied,
  and the held snapshot cannot write the boid back afterwards

#### Scenario: Backlog delays reclamation visibly
- **GIVEN** graph-ingest far behind the fence
- **WHEN** boids are culled
- **THEN** they stay in ENTITY_STATES with `phase = culled`, the pending
  gauge counts them, and none is deleted until its fence is recorded applied

#### Scenario: A failed applied-sequence read never deletes
- **GIVEN** a pending reclaim
- **WHEN** reading the boid's applied-sequence record fails or finds none
- **THEN** the boid stays pending and the failure is counted, and the
  pending gauge still includes it

#### Scenario: A retained culled boid is fenced after restart
- **GIVEN** a culled boid retained in ENTITY_STATES across a restart, and
  snapshots of it from before and after the restart in the stream
- **WHEN** the cull watcher's initial sync observes it
- **THEN** its delete waits for a fence snapshot published after the new
  publisher confirms the exclusion, covering both sets of snapshots
