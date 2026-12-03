## MODIFIED Requirements

### Requirement: Rules translate transitions into steering modifiers
Zone behavior SHALL be SemEngine JSON rules whose conditions match
transition-event fields and whose `publish` actions emit steering modifiers to
`boids.steering`, forwarding the event's `boid_id` and `zone_id`. A modifier carries `boid_id`, `zone_id` and
`kind` (`flee`|`attract`|`wind`|`cancel`); `ttl_ticks` is required for `flee`, `attract` and `wind` only. Exit
transitions SHALL produce `cancel` modifiers for the boid/zone pair. Every steering publish
SHALL fire on every match, uncapped.

#### Scenario: Predator entry produces flee modifier
- **GIVEN** the predator rule enabled
- **WHEN** a boid's `entered` event for a predator zone is processed
- **THEN** a `flee` modifier for that boid and zone arrives on
  `boids.steering`

#### Scenario: Disabled rule produces nothing
- **GIVEN** the predator rule disabled
- **WHEN** a boid enters a predator zone
- **THEN** no modifier is emitted and the boid's motion is unaffected

#### Scenario: Repeated entries keep steering
- **GIVEN** the predator rules enabled and one boid
- **WHEN** the boid enters and leaves a predator zone five times
- **THEN** five `flee` modifiers and five `cancel` modifiers for that boid
  arrive on `boids.steering`

### Requirement: Rule toggling changes behavior live
Toggling a zone rule SHALL take effect on a running simulation without
restarting the host or the sim component, and the behavioral change SHALL be
observable in the flock within a few seconds. A toggle SHALL replace the
live rule set and SHALL NOT be persisted: a restart starts from the rule
files. With the rule processor disabled in the flow configuration, rule
requests SHALL answer 503.

#### Scenario: Toggle off mid-run
- **GIVEN** a running demo with boids scattering at a predator zone
- **WHEN** the predator rule is toggled off
- **THEN** subsequent zone entries produce no reaction, with no process
  restart

#### Scenario: Toggle back on
- **WHEN** the rule is re-enabled
- **THEN** the next zone entry produces the flee reaction again, including
  for a boid that was inside the zone when the rule was toggled off

#### Scenario: Rule processor disabled in the flow configuration
- **GIVEN** a host booted from a flow configuration that disables the rule
  processor
- **WHEN** a client requests the rule list or toggles a rule
- **THEN** the response is 503 with a body saying zone rules are unavailable
  on this substrate

## REMOVED Requirements

### Requirement: Zone steering is suspended until the rule processor returns
**Reason**: #29 registers SemEngine's rule processor and enables it in the shipped flow configuration.
**Migration**: The 503 for a disabled rule processor moves to "Rule toggling changes behavior live".
