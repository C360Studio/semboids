## MODIFIED Requirements

### Requirement: At-most-once browser broadcast
Frames SHALL reach browsers via the SemEngine `output/websocket` component, which delivers each frame at most once
from a bounded per-client queue that drops the oldest frame when full. A slow or stalled client SHALL only lose its
own frames; it SHALL NOT delay other clients or the physics loop. The UI SHALL read a frame from the data envelope's
`type` and `payload` only.

#### Scenario: Slow client sheds frames
- **GIVEN** one healthy client and one stalled client
- **WHEN** frames broadcast at 30Hz
- **THEN** the healthy client keeps receiving ~30 frames/s and physics tick
  timing is unaffected

#### Scenario: Mid-run join
- **WHEN** a client connects while the simulation is running
- **THEN** it begins receiving complete frames from the next broadcast with no
  replay required

#### Scenario: Envelope without a message id
- **GIVEN** a data envelope carrying `type`, `subject`, `timestamp` and a frame `payload`, and no `id`
- **WHEN** the UI parses it
- **THEN** it yields the frame in `payload`
