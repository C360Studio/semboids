## ADDED Requirements

### Requirement: Live flocks keep distinct colors
While there are no more live flocks than palette colors, the pane SHALL draw
distinct flocks in distinct colors, and a flock SHALL keep its color for as
long as its identifier persists.

#### Scenario: Two flocks, two colors
- **GIVEN** two visibly separate flocks on the canvas
- **WHEN** their neighbor relationships have been applied
- **THEN** the graph pane draws them in two different colors

#### Scenario: A merged flock keeps a color it had
- **GIVEN** two flocks drawn in two colors
- **WHEN** they merge into one flock under one of their identifiers
- **THEN** the merged flock is drawn in that identifier's existing color

## MODIFIED Requirements

### Requirement: Sigma.js graph view of the substrate state
The right pane SHALL render the boid graph with sigma.js (WebGL): nodes at
the boids' real world positions (normalized from graph data — no force
layout), edges from `flock.neighbor.of` relationships, node color derived from
the entity's flock assignment via the categorical palette (a neutral color for
unassigned). The pane SHALL reflect the SSE stream — the
substrate's view of the flock, including its lag relative to the canvas
pane when the dial exceeds ingest budget.

#### Scenario: Topology mirrors the flock
- **GIVEN** the demo running at dial 1Hz
- **WHEN** both panes are visible
- **THEN** the graph pane shows node clusters matching the canvas flocks,
  updating as snapshots land

#### Scenario: Communities recolor on merge/split
- **GIVEN** two flocks visible as two node colors
- **WHEN** the flocks merge and the next batch arrives
- **THEN** the merged cluster converges to a single color

#### Scenario: Lag is visible, not fatal
- **GIVEN** a dial setting beyond ingest budget
- **WHEN** the canvas pane keeps animating smoothly
- **THEN** the graph pane updates late or sparsely (dropped snapshots) but
  the page remains responsive and recovers when the dial lowers

### Requirement: Pane degrades gracefully without graph data
The pane SHALL show a connection/empty status message — never an error
state that requires reload — when the SSE stream is unavailable or has no
data yet (stream down, no snapshots applied yet), and SHALL recover
automatically when data arrives.

#### Scenario: Late-arriving substrate
- **GIVEN** the UI loaded before any flock assignment existed
- **WHEN** the first assignments arrive
- **THEN** nodes recolor from neutral to flock colors without reload
