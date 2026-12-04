# graph-snapshots Specification

## Purpose
TBD - created by archiving change add-graph-pane. Update Purpose after archive.
## Requirements
### Requirement: Snapshots derive on the tick loop at a tunable cadence
The sim SHALL derive a boid graph snapshot every Nth physics tick, where N
follows from the snapshot cadence (`graph_hz` config / `--graph-hz` flag,
default 1Hz; runtime-adjustable via the boids API). Derivation SHALL read
the current engine state and neighbor sets (query radius configurable,
default the physics neighbor radius) and copy them into an immutable
snapshot value. The per-boid tick path gains no NATS, KV, rule, or graph
traffic from this change.

#### Scenario: Cadence follows the dial
- **GIVEN** a simulation at 30Hz with graph_hz = 1
- **WHEN** 300 ticks execute
- **THEN** approximately 10 snapshots are derived

#### Scenario: Runtime dial change
- **GIVEN** a running host at graph_hz = 1
- **WHEN** the dial is set to 10 via the boids API
- **THEN** subsequent snapshots derive at ~10Hz without restart

### Requirement: Publication is decoupled and drop-oldest
Snapshots SHALL pass to a dedicated publisher goroutine through a bounded
channel with non-blocking send: when the publisher lags, new snapshots are
dropped and counted, and the tick loop proceeds unimpeded. The publisher
SHALL publish each boid as a BaseMessage-wrapped Graphable
(`boids.boid.v1`, entity ID `<org>.<platform>.sim.flock.boid.<id>`,
position/velocity properties and `flock.neighbor.of` relationships) to the
ENTITY stream consumed by graph-ingest. The entity ID SHALL be the canonical
6-part form and every emitted predicate SHALL be canonical 3-part
(`domain.category.property`), so graph-ingest's canonical-contract validation
accepts the mutation rather than rejecting it.

Within a snapshot, per-boid publishes SHALL be dispatched as one async
batch (SemEngine `natsclient` `PublishBatchToStream`) — pipelined past the
per-ack RTT ceiling and joined on every ack before the snapshot completes.
Snapshots SHALL be consumed strictly one at a time: every publish for
snapshot N is acknowledged before snapshot N+1 begins, so no entity's
updates can reorder across snapshots (each boid appears at most once per
snapshot, and all publish to one subject, in-order per connection).
Stateful bookkeeping (neighbor-empty tracking and removals) SHALL remain on
the coordinator goroutine, after the batch joins.

#### Scenario: Physics unaffected by publisher pressure
- **GIVEN** a publisher stalled (or a dial far beyond ingest budget)
- **WHEN** ticks execute
- **THEN** tick timing is unchanged and the drop counter increases

#### Scenario: Boids land in the graph
- **GIVEN** a running flow with graph-ingest
- **WHEN** a snapshot publishes
- **THEN** boid entities appear in ENTITY_STATES with position triples and
  their current neighbor relationships (`flock.neighbor.of`)

#### Scenario: Conforming snapshots pass the canonical-contract gate
- **GIVEN** graph-ingest's fail-closed canonical-contract validation
- **WHEN** a snapshot of canonical 6-part boid entities carrying only 3-part
  predicates (`flock.position.*`, `flock.velocity.*`, `flock.neighbor.count`,
  `flock.neighbor.of`) is published
- **THEN** the mutation is persisted and the predicate/entity contract-reject
  counters stay flat at zero

#### Scenario: No cross-snapshot reordering per entity
- **GIVEN** async batch publishing and consecutive snapshots N and N+1 both
  containing boid B
- **WHEN** both snapshots publish
- **THEN** B's snapshot-N publish is acknowledged before B's snapshot-N+1
  publish is issued

#### Scenario: Async publish raises the instrument ceiling
- **GIVEN** a dial that saturated the old serial publisher (the ~21.6/s
  ceiling at 200 boids)
- **WHEN** the same dial runs with async batch publishing
- **THEN** the achieved snapshot rate matches the dial and the drop counter
  stays flat (the instrument is no longer the bottleneck)

### Requirement: Neighbor sets replace on each snapshot
Each snapshot SHALL publish the boid's full current neighbor set under
SemBoids' one source identity, `semboids-sim`, replacing that source's previous
`flock.neighbor.of` set. On a non-empty→empty transition, tracked off the tick
loop, the publisher SHALL clear the edges with a `Reconcile` of the neighbor
group to an empty set under the same source, defined once and read by the
snapshot statements, envelope and clear. Each snapshot SHALL also publish
`flock.neighbor.count`.

#### Scenario: Neighbor churn does not accumulate
- **GIVEN** a boid whose neighbor set changes between snapshots
- **WHEN** the second snapshot lands
- **THEN** ENTITY_STATES holds only the current neighbor relationships (no
  union of past sets)
- **AND** no `Reconcile` is issued (ordinary updates stay on the batch
  stream lane)

#### Scenario: Emptying a neighbor set clears the edges
- **GIVEN** a boid that had `flock.neighbor.of` edges in the previous snapshot
- **WHEN** its next snapshot has an empty neighbor set
- **THEN** the publisher issues a `Reconcile` with an empty desired set for
  the neighbor group on that boid, under the source `semboids-sim`
- **AND** the boid's `flock.neighbor.of` edges are cleared from ENTITY_STATES
  and the INCOMING index (the stream lane alone does not clear them)

#### Scenario: A clear under another source removes nothing
- **GIVEN** a boid whose `flock.neighbor.of` edges were written by snapshots
- **WHEN** a `Reconcile` with an empty desired set is issued under a source
  other than `semboids-sim`
- **THEN** the mutation returns no error and the edges remain in ENTITY_STATES

#### Scenario: Clearing an already-empty set costs nothing
- **GIVEN** a boid whose `flock.neighbor.of` edges are already cleared
- **WHEN** a `Reconcile` with an empty desired set is issued for it
- **THEN** the mutation reports unchanged and writes no new entity revision

#### Scenario: A concurrent write does not permanently defeat the clear
- **GIVEN** an emptying transition racing other writes to the same boid
- **WHEN** the reconcile returns a revision conflict
- **THEN** the publisher retries (bounded) with a fresh authoritative read
  and the edges are cleared
- **AND** an ambiguous (`commit_unknown`) outcome is logged and counted, not
  retried

### Requirement: Snapshot pipeline is observable
The pipeline SHALL expose Prometheus metrics: snapshots published, boid
entities published, snapshots dropped, per-snapshot publish duration, and
the current cadence — sufficient for a sweep window to be classified as
publisher-bound (drops rising) or not from :9090 alone, and for achieved
snapshot/entity rates to be derived without log scraping.

#### Scenario: Drops are visible
- **WHEN** the dial exceeds what the publisher sustains
- **THEN** the drop counter on :9090 increases while tick metrics stay flat

#### Scenario: Achieved rate is derivable
- **GIVEN** a sweep window at a fixed dial
- **WHEN** :9090 is scraped at the window's start and end
- **THEN** achieved snapshots/s and entities/s over the window follow from
  the published counters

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

