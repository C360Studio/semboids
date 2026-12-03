## MODIFIED Requirements

### Requirement: Boids are lifecycle participants
Each boid SHALL be a `pkg/lifecycle` participant under a single `flock.boid`
workflow (phases `active → culled`; `culled` terminal), registered on one
`lifecycle.Manager` in the host and reached by the rule processor and the sim
through `Dependencies.LifecycleManager`. Its entity ID SHALL be the boid's
6-part graph ID, so the phase triple lands in the boid's `ENTITY_STATES`
entity. The seed population and each spawned boid SHALL be created `active`.

#### Scenario: Spawned boid enters the graph as active
- **GIVEN** the boid workflow registered on the host Manager
- **WHEN** a boid spawns
- **THEN** `Manager.Create` records it with phase `active` in ENTITY_STATES

#### Scenario: Cull is a phase transition, not a delete
- **GIVEN** an active boid
- **WHEN** the predator-cull rule fires `lifecycle_transition`
- **THEN** the boid's `flock.lifecycle.phase` becomes `culled` (terminal) and
  the entity persists until the sim reclaims it


#### Scenario: The workflow has no expired phase
- **GIVEN** the boid workflow registered on the host Manager
- **WHEN** its phases are listed
- **THEN** they are exactly `active` and `culled`
