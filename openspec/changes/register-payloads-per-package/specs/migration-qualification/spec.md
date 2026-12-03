## ADDED Requirements

### Requirement: Payloads are registered per package from one list

The binary SHALL build its payload registry from one SemBoids list of per-package registration calls, and SHALL NOT
use a substrate-supplied payload aggregator. The list SHALL name every payload type a SemBoids component, rule input
or lifecycle participant reads. The `boidgraph` and `sim` integration fixtures SHALL use that list; the zone
package's in-package integration fixture SHALL register the generic JSON and zone types directly.

#### Scenario: The binary's payload set is exactly the list

- **GIVEN** a fresh payload registry
- **WHEN** the SemBoids list registers into it
- **THEN** the registry holds generic JSON, the lifecycle participant, the zone and the boid types, and no others

#### Scenario: Registering twice is refused

- **GIVEN** a registry the list has already registered into
- **WHEN** the list registers into it again
- **THEN** registration returns an error rather than silently replacing a type

#### Scenario: Integration fixtures register what they can reach

- **GIVEN** the six `boidgraph` and two `sim` integration fixtures, and the zone package's in-package fixture, which
  cannot import the list without an import cycle
- **WHEN** each builds its payload registry
- **THEN** the `boidgraph` and `sim` fixtures call the list, and the zone fixture registers only generic JSON and the
  zone type
