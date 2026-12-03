## ADDED Requirements

### Requirement: A population ceiling bounds spawn waves and churn

The sim SHALL accept a `max_boids` ceiling (default 1000) and SHALL reject a configuration whose seed population
exceeds it. A spawn wave, whether from the API or the churn dial, SHALL be trimmed so live, staged and in-flight
boids never exceed the ceiling, and each refused boid SHALL be counted in `boids_lifecycle_spawns_refused_total`.

#### Scenario: A wave past the ceiling is trimmed and counted

- **GIVEN** a running sim with 990 live boids and `max_boids` 1000
- **WHEN** `POST /boids/population/spawn {"n": 50}`
- **THEN** the flock grows to 1000, `boids_lifecycle_spawns_refused_total` increases by 40, and the response
  reports 10 admitted

#### Scenario: Churn cannot grow the flock past the ceiling

- **GIVEN** a churn dial with no culls and `max_boids` 1000
- **WHEN** the sim runs until churn would exceed the ceiling
- **THEN** the flock stays at 1000 and further waves are counted as refused

## MODIFIED Requirements

### Requirement: Spawn waves add boids on demand
The boids API SHALL expose `POST /boids/population/spawn` with body `{"n": N}`
that adds up to `N` new boids (fresh stable IDs) to the flock, as many as the
population ceiling admits — created as `active` lifecycle participants and
staged into physics between ticks. It SHALL answer 200 with
`{"requested": N, "admitted": A, "refused": N − A}`, including when `A` is 0.

#### Scenario: A spawn wave grows the flock
- **GIVEN** a running sim of N boids, at least 50 below the ceiling
- **WHEN** `POST /boids/population/spawn {"n": 50}`
- **THEN** the response is `{"requested": 50, "admitted": 50, "refused": 0}`,
  the flock is N+50 within one tick and 50 new active entities appear in the graph

#### Scenario: A partial wave reports what it admitted
- **GIVEN** a running sim with 990 live boids and `max_boids` 1000
- **WHEN** `POST /boids/population/spawn {"n": 50}`
- **THEN** the response is 200 `{"requested": 50, "admitted": 10, "refused": 40}`

#### Scenario: A fully refused wave is a normal answer
- **GIVEN** a running sim with 1000 live boids and `max_boids` 1000
- **WHEN** `POST /boids/population/spawn {"n": 50}`
- **THEN** the response is 200 `{"requested": 50, "admitted": 0, "refused": 50}`
  and `boids_lifecycle_spawns_refused_total` increases by 50

### Requirement: A churn dial drives steady spawn load
The API SHALL expose `PUT /boids/population/churn-hz` setting a spawn-wave rate
(clamped ≥ 0; 0 disables) so a sweep can hold a steady entity-churn load — the
create/delete counterpart to the graph snapshot dial. Churn waves SHALL obey
the population ceiling.

#### Scenario: Churn holds a spawn rate
- **GIVEN** `PUT /boids/population/churn-hz {"hz": 5}`
- **WHEN** the sim runs below the population ceiling
- **THEN** spawn waves fire at ~5 Hz until the dial changes
