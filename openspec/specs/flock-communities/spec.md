# flock-communities Specification

## Purpose
TBD - created by archiving change add-graph-pane. Update Purpose after archive.
## Requirements
### Requirement: Communities stream to the browser
The boids API service SHALL expose an SSE endpoint
(`GET /boids/graph/stream`) backed by a shared read-side view subscription over
ENTITY_STATES (boid entities), sending each client an initial full sync
captured atomically at a view sequence, and then batched updates (coalesced per
entity, flush interval ~500ms) carrying boid positions, neighbor lists, and
per-entity flock assignments.

Each client SHALL be a subscriber to the shared view rather than an
independent bucket watcher. The snapshot and the delta stream that follows it
SHALL be consistent at one sequence: every key applied at or before that
sequence present in the snapshot, every subsequent change delivered on the
stream, with no gap, no duplicate, and no inversion.

The wire format and flush cadence are unchanged.

#### Scenario: Initial sync then increments
- **WHEN** a client connects to the stream
- **THEN** it first receives the current graph state and its flock
  assignments, then periodic batches reflecting subsequent KV changes

#### Scenario: Assignments travel only when they change
- **GIVEN** a client that has received the current flock assignments
- **WHEN** a batch is flushed whose entity changes leave every flock as it was
- **THEN** that batch omits the assignment map, and the next batch after a
  flock changes carries the full map

#### Scenario: The last flock disappearing is sent
- **GIVEN** a client whose last sent assignments name at least one flock
- **WHEN** a batch is flushed after every flock has shrunk below three boids
- **THEN** that batch carries an empty assignment map

#### Scenario: Snapshot and stream do not overlap or gap
- **GIVEN** entities are being written continuously while a client connects
- **WHEN** the client receives its initial sync and then its first batches
- **THEN** no entity change is missed between the snapshot and the stream, and
  no change already reflected in the snapshot is redelivered as an increment

#### Scenario: Bounded browser traffic
- **GIVEN** the dial at 30Hz
- **WHEN** updates flood the KV bucket
- **THEN** SSE messages remain bounded by the flush interval (latest state
  per entity per batch), not by the dial rate

### Requirement: Read-side fan-out is shared, not per client
The service SHALL open at most one bucket watcher on ENTITY_STATES for the
lifetime of the process, independent of how many SSE clients are connected, and
SHALL decode and contract-validate each write exactly once regardless of
subscriber count.

Connecting or disconnecting clients SHALL NOT create or destroy bucket watchers.

#### Scenario: Consumer count is flat in client count
- **GIVEN** the service is running with no SSE clients connected
- **WHEN** N clients connect to `GET /boids/graph/stream`
- **THEN** the number of JetStream consumers on ENTITY_STATES is unchanged
  from the zero-client baseline, for any N

#### Scenario: Disconnect leaves the shared view running
- **GIVEN** several clients are connected and receiving batches
- **WHEN** every client disconnects
- **THEN** the shared view remains running and a subsequently connecting client
  is served its initial sync without a new bucket watcher being opened

### Requirement: A slow client degrades alone
A subscriber that cannot keep pace SHALL have its pending changes coalesced
last-writer-wins per entity rather than accumulating unboundedly, SHALL NOT be
disconnected for slowness, and SHALL NOT block the shared watcher or any other
subscriber.

#### Scenario: Slow client does not stall its peers
- **GIVEN** two clients connected, one consuming the stream slowly
- **WHEN** entity updates flood the buckets
- **THEN** the fast client continues receiving current batches at the flush
  cadence, and the slow client receives fewer batches carrying latest state per
  entity rather than a backlog of superseded ones

### Requirement: Watcher loss ends the stream fail-closed
The service SHALL end the affected SSE responses with an explicit terminal
signal when the shared view loses its bucket watcher and can no longer
guarantee the projection is current, rather than continue serving a frozen
projection, and SHALL re-establish the view when a client next attaches.

#### Scenario: Stale projection is not served silently
- **GIVEN** clients connected and receiving batches
- **WHEN** the shared view loses its watcher
- **THEN** the affected responses end rather than continuing to emit the last
  known state as though it were current

#### Scenario: Recovery needs no reload
- **GIVEN** a stream ended because of watcher loss
- **WHEN** the browser's `EventSource` reconnects automatically
- **THEN** the pane resumes with a fresh initial sync and continues updating,
  without the user reloading the page

### Requirement: Flocks derive from applied neighbor relationships
The graph stream SHALL group boids into flocks from the `flock.neighbor.of`
relationships in the ENTITY_STATES state it serves: boids connected by a chain
of those relationships, read in either direction, share a flock, named by its
smallest member ID. Flocks under three boids SHALL carry no assignment. The
grouping SHALL run on the read side, off the physics loop, SHALL add no NATS
traffic, and SHALL NOT compose `graph-clustering`.

#### Scenario: Separate flocks get separate assignments
- **GIVEN** two sets of at least three boids whose neighbor relationships
  connect boids within each set and never across the sets
- **WHEN** the next batch is flushed
- **THEN** every boid in a set carries that set's assignment and the two sets
  carry different assignments

#### Scenario: Flocks merge when a relationship joins them
- **GIVEN** two flocks with different assignments
- **WHEN** an applied neighbor relationship joins a boid of one to a boid of
  the other
- **THEN** the next batch assigns every boid of both flocks one identifier,
  the smaller of the two

#### Scenario: Stray boids stay neutral
- **GIVEN** a boid with no neighbors, or two boids neighboring only each other
- **WHEN** the next batch is flushed
- **THEN** those boids carry no assignment

#### Scenario: A departed boid joins nothing
- **GIVEN** two flocks whose boids each list, as a neighbor, a boid absent
  from the entity state
- **WHEN** the next batch is flushed
- **THEN** the two flocks keep different assignments

#### Scenario: Grouping lags with the graph, never the physics
- **GIVEN** a dial setting that saturates ingest
- **WHEN** neighbor relationships apply late
- **THEN** assignments follow the applied state, and physics, frames and zone
  steering are unaffected

