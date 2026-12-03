## ADDED Requirements

### Requirement: The tick loop measures its achieved rate and dropped ticks

With `W = max(1 s, 3 / tick_hz)`, the simulation SHALL measure its tick rate over tick-bounded windows of at least
`W` and count ticks the ticker dropped from gaps between ticks, exporting both as metrics. `Health()` SHALL report
`degraded` (unhealthy) when the last window's rate is below 95% of `tick_hz` or no tick has run for longer than `W`;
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

#### Scenario: A punctual slow loop stays healthy

- **GIVEN** a sim configured at 0.5 Hz whose ticks arrive at 0, 2, 4 and 6 s
- **WHEN** `Health()` is read at 7 s
- **THEN** the window that closed at 6 s measured 0.5 Hz (3 intervals in 6 s) and `Health()` reports `Healthy: true`

#### Scenario: A stalled slow loop degrades

- **GIVEN** a sim configured at 0.5 Hz whose last tick arrived at 6 s
- **WHEN** `Health()` is read at 12.1 s with no further tick
- **THEN** `Health()` reports `Healthy: false` with status `degraded`, because 6.1 s exceeds the 6 s window
