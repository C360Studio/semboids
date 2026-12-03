## ADDED Requirements

### Requirement: The publisher stops publishing a culled boid
The snapshot publisher SHALL accept a fence request for a boid ID, after which
it SHALL omit that boid from every snapshot it has not yet marshalled, queued
snapshots included. It SHALL answer the request only between snapshots, so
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
