## MODIFIED Requirements

### Requirement: Campaign sweeps are reproducible
A Taskfile target SHALL run one sweep point — given a target boid count and
dial Hz, it applies the dial to a running stack, waits a warm-up period,
holds a measurement window (60–120s), scrapes :9090 at the window
boundaries, and emits a per-window summary for `docs/perf/`. A window SHALL
be valid only when the egress frame rate and the sim's own tick rate both
reach 95% of target and every substrate family it needs is present, and the
sweep SHALL exit non-zero on an invalid window.

#### Scenario: One command per sweep point
- **GIVEN** a running stack configured at the target boid count
- **WHEN** the sweep task runs with a dial value
- **THEN** it sets the dial, warms up, measures a full window, and emits
  the window summary with its classification inputs

#### Scenario: A starved window stops the caller
- **GIVEN** a window in which the sim's tick counter advanced at under 95% of the target rate
- **WHEN** the sweep finishes the window
- **THEN** it emits the summary marked invalid, with the missed-tick count, and exits with status 3

#### Scenario: A missing tick counter is not a pass
- **GIVEN** a scrape that lacks `boids_physics_ticks_total`
- **WHEN** the window is classified
- **THEN** it is invalid and the sweep exits with status 3

#### Scenario: A renamed substrate family is not a zero
- **GIVEN** a scrape that lacks `semengine_datamanager_entities_updated_total`
- **WHEN** the window is classified
- **THEN** the summary lists every family it reads that was absent from either scrape, including that one
- **AND** the window is invalid and the sweep exits with status 3

### Requirement: Canonical-contract rejects are visible
The sweep SHALL expose graph-ingest's reject counters
`semengine_graph_ingest_{predicate_contract,entity_state_contract,mutation}_rejections_total`,
so a non-3-part predicate or a non-6-part entity ID surfaces as a counted,
classified reject rather than silent graph loss. Over a conforming corpus these
counters SHALL stay flat: a zero delta, or absent and listed as missing, never
reported as an observed zero. A non-zero delta SHALL classify the window as a
contract-reject loss.

#### Scenario: A conforming flock keeps the counters flat
- **GIVEN** semboids emitting only canonical 6-part entity IDs and 3-part
  predicates
- **WHEN** a sweep window elapses at any dial
- **THEN** the predicate- and entity-state-contract reject deltas are zero or
  the families are listed as missing, and the window is not classified as a
  contract-reject loss

#### Scenario: A non-conforming token surfaces as a counted reject
- **GIVEN** a regression that reintroduces a non-3-part predicate or a
  non-6-part entity ID
- **WHEN** a snapshot carrying it reaches graph-ingest under the fail-closed
  contract
- **THEN** the matching contract-reject counter increments with its `reason`
  (e.g. `arity`) and the sweep reports the loss rather than the entity silently
  vanishing from the graph
