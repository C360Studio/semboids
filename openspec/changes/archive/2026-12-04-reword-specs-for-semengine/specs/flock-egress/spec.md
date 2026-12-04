## RENAMED Requirements

- FROM: `### Requirement: Sim runs as a SemStreams Input component`
- TO: `### Requirement: Sim runs as a SemEngine Input component`

## MODIFIED Requirements

### Requirement: Sim runs as a SemEngine Input component
The physics engine SHALL be owned by a SemEngine Input component registered
in the component registry and wired via flow config, so ServiceManager governs
its lifecycle; context cancellation SHALL stop the tick loop cleanly.

#### Scenario: Clean shutdown
- **GIVEN** a running sim component
- **WHEN** its context is cancelled
- **THEN** the tick goroutine exits without publishing further frames
