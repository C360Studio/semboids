## ADDED Requirements

### Requirement: Payloads are registered per package from one list

The binary SHALL build its payload registry by calling each needed package's own registration function from one
SemBoids list, and SHALL NOT use a substrate-supplied payload aggregator. The list SHALL name every payload type a
SemBoids component, rule input or lifecycle participant reads, and the integration tests SHALL build their registry
from the same list.

#### Scenario: The binary's payload set is exactly the list

- **GIVEN** a fresh payload registry
- **WHEN** the SemBoids list registers into it
- **THEN** the registry holds generic JSON, the lifecycle participant, the zone and the boid types, and no others

#### Scenario: Registering twice is refused

- **GIVEN** a registry the list has already registered into
- **WHEN** the list registers into it again
- **THEN** registration returns an error rather than silently replacing a type
