## ADDED Requirements

### Requirement: The publisher stops publishing a culled boid
The snapshot publisher SHALL accept a fence request for a boid ID and the
boid's physics removal, then omit that boid from every unmarshalled
snapshot taken before the removal applied, queued ones included. A
later boid on that ID SHALL be omitted from snapshots and neighbor reconciles
until the sim releases the ID, and published after. The publisher SHALL answer
only between snapshots, so no batch carrying the boid is in flight or will
start; the tick loop and `Offer` SHALL stay non-blocking.

#### Scenario: A queued snapshot omits the fenced boid
- **GIVEN** a snapshot containing boid B queued behind an in-flight batch
- **WHEN** a fence request for B is made
- **THEN** the queued snapshot publishes without B

#### Scenario: The fence answer waits for the in-flight batch
- **GIVEN** a batch carrying boid B awaiting its acknowledgements
- **WHEN** a fence request for B is made
- **THEN** the answer arrives only after that batch has returned

#### Scenario: A later boid reusing the fenced ID waits for the delete
- **GIVEN** a restarted sim whose cull watcher fenced a retained culled boid B
  whose delete has not completed
- **WHEN** a later spawn is handed B's ID and snapshots keep being taken
- **THEN** no snapshot or neighbor reconcile writes that ID, while other live
  boids keep publishing

#### Scenario: A later boid reusing the fenced ID publishes after release
- **GIVEN** a later spawn holding a fenced boid B's ID
- **WHEN** B's delete completes and the sim releases the ID
- **THEN** that boid's snapshots publish, like every other live boid's, and
  snapshots taken before B's removal applied stay omitted
