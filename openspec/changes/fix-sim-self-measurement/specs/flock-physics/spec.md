## ADDED Requirements

### Requirement: The tick loop measures its achieved rate and dropped ticks

The simulation SHALL measure its achieved tick rate over one-second windows and count ticks the ticker dropped,
from wall-clock gaps between ticks, exporting both as Prometheus metrics. `Health()` SHALL report unhealthy with
status `degraded` when the last window's rate is below 95% of target or no tick has run for one second, and
`DataFlow()` SHALL report the measured frame rate. Measurement SHALL add no substrate traffic to the tick path.

#### Scenario: A half-speed loop is not healthy

- **GIVEN** a sim configured at 30 Hz whose ticks arrive every 66.7 ms
- **WHEN** a one-second window closes
- **THEN** `boids_physics_tick_rate_hz` is 15, `Health()` reports `Healthy: false` with status `degraded`, and
  `DataFlow()` reports about 15 messages per second

#### Scenario: A dropped tick is counted

- **GIVEN** a sim configured at 30 Hz
- **WHEN** consecutive ticks arrive 100 ms apart
- **THEN** `boids_physics_missed_ticks_total` increases by 2 (a gap of `g ≥ 1.5` intervals counts `round(g) − 1`)
  and `boids_physics_ticks_total` by 1

#### Scenario: A full-speed loop stays healthy

- **GIVEN** a sim configured at 30 Hz whose ticks arrive every 33.3 ms
- **WHEN** a one-second window closes
- **THEN** no tick is counted as missed and `Health()` reports `Healthy: true` with status `running`
