## MODIFIED Requirements

### Requirement: Comparison measurements preserve workload and accounting meaning

Correctness and performance baseline evidence SHALL be captured before upgrading. Repeated interleaved
baseline/target load runs SHALL use identical seeds, populations, snapshot cadence, churn schedule,
warmup, duration, limits and immutable NATS image, with isolated broker/store per independent run.
Evidence SHALL distinguish offered, acknowledged and applied load, backlog, latency, drops and physics
responsiveness. Each interpreted metric SHALL have verified name, labels, units and increment semantics.

#### Scenario: A counter name overstates its implementation

- **GIVEN** a snapshot counter increments even when its publish batch fails
- **WHEN** migration throughput is reported
- **THEN** the counter is labeled by its actual coordinator-iteration semantics
- **AND** acknowledged and applied work use independently verified evidence

#### Scenario: Scrape or state is unavailable

- **GIVEN** a required metric or authoritative backlog observation is missing
- **WHEN** results are evaluated
- **THEN** the value is unknown and does not become zero, a pass, or a performance improvement

#### Scenario: A substrate renames its metric families

- **GIVEN** a baseline arm on SemStreams and a target arm on SemEngine, whose families differ only in namespace
- **WHEN** each arm is measured
- **THEN** the run is told its substrate, refuses to start if the binary's module list names another, and reads
  that substrate's family names
- **AND** a family absent from a scrape is reported as missing, distinct from a present zero
