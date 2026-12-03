## ADDED Requirements

### Requirement: A population ceiling bounds spawn waves and churn

The sim SHALL accept a `max_boids` ceiling (default 1000) and SHALL reject a configuration whose seed population
exceeds it. A spawn wave, whether from the API or the churn dial, SHALL be trimmed so live, staged and in-flight
boids never exceed the ceiling, and each refused boid SHALL be counted in `boids_lifecycle_spawns_refused_total`.

#### Scenario: A wave past the ceiling is trimmed and counted

- **GIVEN** a running sim with 990 live boids and `max_boids` 1000
- **WHEN** `POST /boids/population/spawn {"n": 50}`
- **THEN** the flock grows to 1000 and `boids_lifecycle_spawns_refused_total` increases by 40

#### Scenario: Churn cannot grow the flock past the ceiling

- **GIVEN** a churn dial with no culls and `max_boids` 1000
- **WHEN** the sim runs until churn would exceed the ceiling
- **THEN** the flock stays at 1000 and further waves are counted as refused

## MODIFIED Requirements

### Requirement: A churn dial drives steady spawn load
The API SHALL expose `PUT /boids/population/churn-hz` setting a spawn-wave rate
(clamped ≥ 0; 0 disables) so a sweep can hold a steady entity-churn load — the
create/delete counterpart to the graph snapshot dial. Churn waves SHALL obey
the population ceiling.

#### Scenario: Churn holds a spawn rate
- **GIVEN** `PUT /boids/population/churn-hz {"hz": 5}`
- **WHEN** the sim runs below the population ceiling
- **THEN** spawn waves fire at ~5 Hz until the dial changes
