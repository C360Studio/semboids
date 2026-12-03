# Proposal: Zone Steering on SemEngine's Rule Processor

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:6c9d2188be48

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- The browser's rule switches reach the running rule engine through the engine's own lookup after the host has
  composed its components, rather than through a wrapper SemBoids writes around the engine's constructor.
- Every steering rule is marked to fire on every zone crossing, forever, even when the engine remembers the boid as
  already inside, so a boid that has crossed a zone three times keeps reacting and a rule switched back on reacts
  at once.
  The cull rule keeps the engine's default limit, as a boid is culled only once.
- A rule switched in the browser changes the running engine only; a restart starts again from the rule files.
- When the flow file switches the rule engine off, the rule switches still answer "unavailable" and the page greys
  them out, as today; this becomes a stated behavior instead of a temporary one.
- The engine keeps a small record per boid and rule that nothing removes; SemBoids lives with that and asks
  SemEngine for a way to remove a culled boid's records instead of deleting them itself.

## Why

Since #25 (PR #49, `a4d96a7`) the rule processor is out of the build: `configs/flock.json` switches it off, the
sim's `steering` input is not required, rule requests answer 503 and the UI greys the rule chips. Predators, food
and wind do nothing. SemEngine `v0.1.0-alpha.10`, already pinned, carries the rule core (#35), so #29 brings
zone steering back. Two upstream changes start without an error and would silently break it (design Context).

## What Changes

- `componentregistry`: register the rule processor with the boid lifecycle manager; the #24 shortcut goes.
- `cmd/semboids`: after composition, bind the one rule processor to the API's rule control.
- `internal/api`: the rule control reads and replaces the live rule set (`Rules`/`ApplyRules`); toggles flip the
  kind's rules on copies and apply the whole set.
- `configs/flock.json`: `rule-processor` enabled; the sim's `steering` input required again.
- `configs/rules/zone-steering/*.json`: each steering publish uncapped and listed in `on_enter` and `while_true`.
- Tests: integration tests loading the shipped rule files for each family, repeated entries past the cap, and a
  live toggle off and back on; the flow-file test asserts the enabled block.
- Docs: crosswalk row 18 and its firing-cap note point at this change.
- Spec: `zone-steering` loses its suspension requirement; two requirements are reworded for SemEngine.

## Non-goals

UI code (the chips already enable when `/boids/rules` answers 200); typed zone-event payloads (#13's shortcuts stay,
semengine#837); metric names, `cmd/sweep` and qualification scripts (#30); flock communities (#27, PR #51, which
also edits `configs/flock.json`); `AGENTS.md` prose. Physics does not move: modifiers keep arriving on
`boids.steering` and per-tick state stays off the rule path. No re-pin: alpha.10 is the tag with the rule core.

Track: `design` (registers a component on the boot path and changes the flow file the host boots from).

Closes #29.
