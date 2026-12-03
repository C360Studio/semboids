## MODIFIED Requirements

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
