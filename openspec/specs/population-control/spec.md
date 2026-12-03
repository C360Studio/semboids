# population-control Specification

## Purpose
TBD - created by archiving change add-lifecycle-population. Update Purpose after archive.
## Requirements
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

### Requirement: Population churn is observable
The pipeline SHALL expose Prometheus metrics — spawns total, culls total, an
active-boid gauge, and spawn/cull publish duration — so a churn sweep is
attributable from :9090 (alongside the substrate's `ingest_lag_seconds`).

#### Scenario: Spawn and cull counters advance
- **WHEN** spawn waves and culls occur
- **THEN** `boids_lifecycle_spawns_total` / `boids_lifecycle_culls_total`
  increase and `boids_lifecycle_active` tracks the live count

### Requirement: Lifecycle churn IO drains with bounded concurrency
The sim SHALL dispatch its off-loop lifecycle IO — `Manager.Create` for spawned
boids and the revision-fenced entity delete (authoritative read, then
`entity.delete` at that revision) for reclaimed (culled) boids — through a
single bounded worker pool whose size is set by a `lifecycle_drain_concurrency`
sim-config value (default 8, matching graph-ingest's `ingest_lanes`; clamped
≥ 1, where 1 is the serial path). A reclaim now costs two substrate round
trips (read + fenced delete) instead of one; both run inside the pooled
operation so the pool still bounds total in-flight reclaim work. Distinct-boid
operations SHALL run concurrently across graph-ingest's keyed-concurrent
lanes; the pool SHALL bound the number of in-flight operations so a burst
never spawns unbounded goroutines. This SHALL NOT touch the physics tick loop:
`AddBoids`/`RemoveBoids` stay staged between ticks, and a boid's removal from
physics (`stageRemoval`) SHALL remain synchronous with observing its cull,
independent of when the reclaim delete completes.

#### Scenario: Concurrent creates lift the spawn ceiling
- **GIVEN** `lifecycle_drain_concurrency` at its default (8)
- **WHEN** a large spawn burst stages many boids
- **THEN** up to 8 `Manager.Create` calls are in flight at once and the achieved
  create rate exceeds the serial (`=1`) baseline for the same burst

#### Scenario: Serial mode reproduces the old path
- **GIVEN** `lifecycle_drain_concurrency` set to 1
- **WHEN** spawns and culls occur
- **THEN** at most one lifecycle Create/reclaim operation is in flight at a
  time (the pre-change behavior, for A/B measurement)

#### Scenario: Reclaim deletes no longer block cull observation
- **GIVEN** a stream of boids reaching `phase=culled`
- **WHEN** their read-then-delete round-trips are slow
- **THEN** the cull watcher keeps observing further culls (reclaims run in the
  pool) while each culled boid still leaves physics immediately

#### Scenario: A burst does not exhaust goroutines
- **GIVEN** a spawn burst far larger than the concurrency limit
- **WHEN** the drain runs
- **THEN** in-flight operations stay bounded by `lifecycle_drain_concurrency`
  and the backlog waits in the pending queue, not in goroutines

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

