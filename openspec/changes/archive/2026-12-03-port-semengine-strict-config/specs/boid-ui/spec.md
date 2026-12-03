## MODIFIED Requirements

### Requirement: Live rule toggles
The UI SHALL present a toggle per zone rule showing its current enabled
state; toggling SHALL take effect on the running demo without a page reload
or backend restart, and the control SHALL reflect failure if the backend
rejects the change. When the backend reports the rules unavailable, the
toggles SHALL be disabled and say so instead of accepting clicks.

#### Scenario: Toggle changes the flock
- **GIVEN** the demo running with the predator rule enabled
- **WHEN** the user switches the predator toggle off
- **THEN** boids stop reacting to predator zones within a few seconds while
  the page stays live

#### Scenario: Failed toggle surfaces
- **GIVEN** the backend unreachable
- **WHEN** the user flips a toggle
- **THEN** the control reverts and an error state is shown

#### Scenario: Rules unavailable on this substrate
- **GIVEN** the backend answers the rule list with 503
- **WHEN** the page loads
- **THEN** the toggles are disabled, labelled unavailable on this substrate, and a click sends no request
