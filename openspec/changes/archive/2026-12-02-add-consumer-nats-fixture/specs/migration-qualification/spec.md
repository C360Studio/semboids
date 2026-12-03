## ADDED Requirements

### Requirement: Integration tests own their NATS broker fixture

Real-NATS integration tests SHALL obtain their broker from a SemBoids-owned internal test package that starts one
JetStream-enabled NATS server per test from a single digest-pinned image line and returns a connected production
`natsclient.Client`. No SemBoids file SHALL call a substrate-supplied test-broker helper. Streams the fixture creates
SHALL declare a maximum age, a maximum size and discard-old. CI SHALL pre-pull the image from that same line.

#### Scenario: The substrate ships no test broker

- **GIVEN** the substrate exports no test-broker helper
- **WHEN** SemBoids' unit and integration suites run under the race detector
- **THEN** every real-NATS test gets its broker from the SemBoids fixture
- **AND** every test and subtest, identified by package and full name, that passed in each suite before the fixture
  replaced the helper still passes, and no test fails or skips
- **AND** the only tests new to either suite are the fixture's own, reported separately from the baseline

#### Scenario: The image line is content-addressed

- **GIVEN** the fixture's image line
- **WHEN** the fixture's unit test reads it
- **THEN** it names a `nats` image with a `sha256` digest, so a re-pointed tag cannot change the broker under test
