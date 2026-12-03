## ADDED Requirements

### Requirement: The publisher stops publishing a culled boid
The snapshot publisher SHALL accept a fence request for a boid ID and the
boid's physics removal, after which it SHALL omit that boid from every
snapshot it has not yet marshalled that was taken before the removal applied,
queued snapshots included. A boid with the same ID in a snapshot taken after
the removal applied is a different boid (a restarted allocator reuses IDs) and
SHALL be published. It SHALL answer the request only between snapshots, so
that when the answer arrives no batch carrying the boid is in flight and none
will start. The exclusion SHALL be applied on the publisher goroutine; the
tick loop and `Offer` SHALL remain unchanged and non-blocking.

#### Scenario: A queued snapshot omits the fenced boid
- **GIVEN** a snapshot containing boid B queued behind an in-flight batch
- **WHEN** a fence request for B is made
- **THEN** the queued snapshot publishes without B

#### Scenario: The fence answer waits for the in-flight batch
- **GIVEN** a batch carrying boid B awaiting its acknowledgements
- **WHEN** a fence request for B is made
- **THEN** the answer arrives only after that batch has returned

#### Scenario: A later boid reusing the fenced ID publishes
- **GIVEN** a restarted sim whose cull watcher fenced a retained culled boid B
- **WHEN** a later spawn is handed B's ID
- **THEN** that boid's snapshots publish, like every other live boid's
