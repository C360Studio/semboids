## MODIFIED Requirements

### Requirement: In-process simulation loop stays off the substrate
The physics engine SHALL run as an in-process Go loop with a fixed timestep
derived from a configurable tick rate (default 30Hz) over a configurable boid
population (default 200). The tick path SHALL NOT perform per-boid NATS
publishes, KV writes, rule evaluations, lifecycle transitions, or graph
mutations. Per-tick substrate interaction is limited to: one aggregated
frame handed to the egress capability, plus zone transition events published
only on containment edges (never steady-state). Zone containment checks and
steering-modifier application SHALL be in-process operations on in-memory
state. `internal/flock` SHALL NOT import SemEngine packages.

#### Scenario: Tick has no per-boid substrate traffic
- **GIVEN** a running simulation of N boids with zones configured
- **WHEN** one tick executes with no boid crossing a zone boundary
- **THEN** at most one message is published (the aggregated frame) and zero
  KV/graph/rule/lifecycle operations occur

#### Scenario: Edge ticks add only transition events
- **WHEN** K boids cross zone boundaries during a tick
- **THEN** exactly K transition events are published in addition to the
  frame, and no other substrate traffic occurs

#### Scenario: Tick budget holds at target scale
- **WHEN** `BenchmarkTick` runs at 200 and 500 boids with zones configured
- **THEN** a single tick completes in far less than the 33ms tick period on
  a developer machine
