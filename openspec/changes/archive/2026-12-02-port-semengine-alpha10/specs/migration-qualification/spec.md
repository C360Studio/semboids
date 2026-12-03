## MODIFIED Requirements

### Requirement: SemEngine migration requires separate consumer admission

No commit SHALL import both SemStreams and SemEngine. `main` through `f0d9ce7`, the frozen comparison baseline,
SHALL use SemStreams only; the atomic swap commit on `main` and every later commit SHALL use SemEngine only. A
SemEngine contract SHALL admit the graph, relationship, rule, lifecycle, clustering, transport and host capabilities with owners, provenance, closure, side effects and proving workload before the
migration closes. Simulation semantics SHALL remain in SemBoids.

#### Scenario: SemSource's SemEngine workload qualifies

- **GIVEN** SemSource passes its own SemEngine contract
- **WHEN** SemBoids migration readiness is assessed
- **THEN** its additional rule/lifecycle/clustering/browser contracts still require separate qualification
- **AND** its comparisons stay against the frozen SemStreams reference `f0d9ce7` until that work completes

#### Scenario: Each commit on main builds against one substrate

- **GIVEN** any commit on `main`, the SemStreams baseline `f0d9ce7` and the atomic swap commit included
- **WHEN** its package dependencies are listed with every build tag the repository uses
- **THEN** they name SemStreams packages or SemEngine packages, never both
- **AND** from the atomic swap commit on, no `github.com/c360studio/semstreams` package appears

## ADDED Requirements

### Requirement: The host owns substrate work it starts on SemEngine

Each graph view SHALL run on a goroutine the API service starts and joins before its Stop returns, or Stop SHALL
report its timeout. A view whose watch cannot open SHALL be retried until the service stops; a view lost after it
was live SHALL stay failed and SHALL NOT be replaced silently. The host SHALL give the sim a lifecycle manager it
built before registering components, and SHALL shut down its profiling server after its services stop.

#### Scenario: Stop joins every running view

- **GIVEN** the API service running with both graph views attached
- **WHEN** Stop is called with a bounded context
- **THEN** it returns only after both views' Run calls have returned, or returns the context's error

#### Scenario: A bucket that appears late is attached

- **GIVEN** a bucket whose watch fails to open on the first attempts
- **WHEN** it later opens
- **THEN** a view of it is published and reads succeed once it has caught up

#### Scenario: A lost view stays lost

- **GIVEN** a graph view that caught up and then lost its watch
- **WHEN** the service keeps running
- **THEN** the same failed view stays published and no new watch is opened for that bucket

#### Scenario: The sim spawns through the host's manager

- **GIVEN** the host built a lifecycle manager and registered the components with it
- **WHEN** the sim component is constructed from the registry
- **THEN** its spawn and cull calls go to that manager
