## MODIFIED Requirements

### Requirement: SemEngine migration requires separate consumer admission

The frozen-pin baseline SHALL use SemStreams exclusively, and the SemEngine port branch SHALL use SemEngine
exclusively: no commit on it SHALL import both modules. A SemEngine contract SHALL explicitly admit the required
graph, relationship, rule, lifecycle, clustering, transport and host capabilities with owners, provenance, closure,
side effects and proving workload before `main` is cut over. Simulation semantics SHALL remain in SemBoids.

#### Scenario: SemSource's SemEngine workload qualifies

- **GIVEN** SemSource passes its own SemEngine contract
- **WHEN** SemBoids migration readiness is assessed
- **THEN** its additional rule/lifecycle/clustering/browser contracts still require separate qualification
- **AND** `main` remains on its frozen SemStreams reference until that work completes

#### Scenario: The port branch builds against one substrate

- **GIVEN** the SemEngine port branch at any commit
- **WHEN** its package dependencies are listed with every build tag the repository uses
- **THEN** no `github.com/c360studio/semstreams` package appears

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
