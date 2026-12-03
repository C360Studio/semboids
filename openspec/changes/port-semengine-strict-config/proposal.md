# Proposal: Configuration for SemEngine's Strict Decoders

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:c5bfb21babbd

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- While zone rules are out of the build, the flow file keeps their component switched off rather than deleted, so
  bringing zone steering back later is one switch and the file is still checked against the new decoder today.
- While zone rules are out of the build, the rule chips in the browser are greyed out and say "unavailable on this
  substrate" instead of looking clickable and then failing; nothing else on the page changes.
- A fast test, run with every check, reads the real flow file and asks the engine to decode every component in it,
  so a removed setting coming back fails before anyone boots the binary.
- Flock clustering leaves the flow file now; removing it from the program and the community colors is left to the
  flock-communities issue, so until then the graph pane shows no community colors.
- The old SemStreams environment variable for the broker address is dropped; the SemEngine one is read by the engine
  itself, and the SemBoids one still wins over both.

## Why

SemEngine `v0.1.0-alpha.10` decodes component configuration strictly and refuses unknown or removed keys at boot.
Since #24 (PR #47, `caba006`) `main` builds on SemEngine but `configs/flock.json` fails to boot: an offline
`Registry.Declare` of it refuses four of its six components (design Context).

## What Changes

- `configs/flock.json`: graph mutation ports name `semengine.graph.mutation`; the websocket output drops
  `delivery_mode`; the `graph-clustering` block goes (#19 ruling); the `rule-processor` block is switched off.
- `cmd/semboids/main.go`: the `SEMSTREAMS_NATS_URLS` fallback goes.
- `internal/api`: rule requests without a rule processor answer 503 with "unavailable on this substrate".
- UI: a 503 from the rule list puts the chips in an `unavailable` state; the frame parser test uses SemEngine's
  envelope (`type`, `subject`, `timestamp`, `payload`, no `id`).
- A unit test declares every component in `configs/flock.json` through the engine's strict decoders.
- Specs: `flock-egress` broadcast reworded for SemEngine; `zone-steering` gains a suspension requirement that #29
  removes; `boid-ui` rule toggles gain the unavailable state.

## Non-goals

Registering the rule processor or migrating `configs/rules/` (#29); removing graph-clustering from the registry,
the community stream or the `flock-communities` spec (#27); neighbor reconcile (#26); metric names, `cmd/sweep` and
the qualification scripts, which still list `graph-clustering` and `rule-processor` (#30); `AGENTS.md` and
`openspec/project.md` prose. Physics does not move: no change touches the tick loop. No upstream gap found.

Closes #25.
