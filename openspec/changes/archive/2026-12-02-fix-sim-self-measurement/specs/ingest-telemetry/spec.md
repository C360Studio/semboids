## MODIFIED Requirements

### Requirement: Campaign sweeps are reproducible
A Taskfile target SHALL run one sweep point — given a target boid count and
dial Hz, it applies the dial to a running stack, waits a warm-up period,
holds a measurement window (60–120s), scrapes :9090 at the window
boundaries, and emits a per-window summary for `docs/perf/`. A window SHALL
be valid only when the egress frame rate and the sim's own tick rate both
reach 95% of target, and the sweep SHALL exit non-zero on an invalid window.

#### Scenario: One command per sweep point
- **GIVEN** a running stack configured at the target boid count
- **WHEN** the sweep task runs with a dial value
- **THEN** it sets the dial, warms up, measures a full window, and emits
  the window summary with its classification inputs

#### Scenario: A starved window stops the caller
- **GIVEN** a window in which the sim's tick counter advanced at under 95% of the target rate
- **WHEN** the sweep finishes the window
- **THEN** it emits the summary marked invalid, with the missed-tick count, and exits with status 3

#### Scenario: A missing tick counter is not a pass
- **GIVEN** a scrape that lacks `boids_physics_ticks_total`
- **WHEN** the window is classified
- **THEN** it is invalid and the sweep exits with status 3
