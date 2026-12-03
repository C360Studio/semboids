## ADDED Requirements

### Requirement: Zone steering is suspended until the rule processor returns
While the host is built without the rule processor, the flow configuration SHALL keep the rule-processor
component disabled and the sim's steering input not required, the host SHALL boot without it, and rule requests SHALL answer 503 saying zone rules are
unavailable on this substrate. The other requirements of this capability do not hold during the suspension.
Owner: epic #16. Exit: #29 registers the rule processor and removes this requirement.

#### Scenario: Rule list while suspended
- **GIVEN** the host booted from the shipped flow configuration
- **WHEN** a client requests the rule list or toggles a rule
- **THEN** the response is 503 with a body saying zone rules are unavailable on this substrate
