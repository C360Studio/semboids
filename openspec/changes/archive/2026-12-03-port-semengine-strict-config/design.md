# Design: Configuration for SemEngine's Strict Decoders

Drafted by claude (opus, high) on 2026-12-03 for #25. SemBoids read at `caba006` (`main` after #24); SemEngine at
tag `v0.1.0-alpha.10` (module cache). Track: `design` — it touches the boot path (`configs/flock.json`,
`cmd/semboids/main.go`) and three capabilities (`flock-egress`, `zone-steering`, `boid-ui`).

## Context

- **Refusals today.** An offline probe (`Registry.Declare` on each component of `configs/flock.json`, the
  `RegisterAll` registry, run through `go test -overlay`, nothing written to the tree) returns:
  `frames-websocket`: `"delivery_mode" was removed`; `graph-clustering`: `batch_size`, `enable_llm`,
  `entity_id_edges`, `min_community_size` removed; `graph-ingest`: `graph mutation provider port "graph_mutations"
  must be a required semengine.graph.mutation v1 nats-request input`; `rule-processor`: `unknown component factory`.
  `sim` and `graph-index` declare cleanly. With `rule.Register` added to the probe's registry, the
  `rule-processor` block also declares cleanly: it carries no `entity_watch_buckets` (#35's note), only
  `pack_id`, `rules_files`, `enable_graph_integration` and `ports`, all fields at the tag
  (`processor/rule/config.go:25-42`).
- **Mutation ports.** `configs/flock.json:123,180,370` name `semstreams.graph.mutation`; graph-ingest refuses any
  other than `semengine.graph.mutation` (`processor/graph-ingest/canonical_mutations.go:121-125`). `:370` is in the
  graph-clustering block, which goes, so two ports change.
- **Websocket.** `configs/flock.json:240` sets `delivery_mode`; the tag refuses it with guidance
  (`output/websocket/config.go:28-33`, `:79-81`). Delivery is at most once with a 256-frame queue per client
  (`output/websocket/client.go:21`). A data frame is `{"type":"data","subject":…,"timestamp":…,"payload":…}` with no
  `id` (`client.go:321-327`). The UI keeps only `type === "data"` and `payload` (`ui/src/lib/types/frame.ts:62-67`);
  its envelope test still builds an `id` (`ui/src/lib/types/frame.test.ts:40-51`).
- **Rule processor.** Not registered since #24 D4 (`componentregistry/register.go:30-33`, shortcut to #29). An enabled
  component the registry cannot build refuses boot (`service/component_manager.go:286-310`); a disabled one is skipped
  before any factory lookup (`:286-290`). The API answers rule requests with 503 `rule processor not available`
  (`internal/api/service.go:130-135`, `:326-330`, `:358-362`). The UI maps any load failure to `error`
  (`ui/src/lib/stores/rules.svelte.ts:26-37`) and leaves the chips clickable in that state (`ui/src/routes/+page.svelte:87`),
  so each click flips, fails and reverts with "toggle failed" (`:94-95`).
- **Environment.** `cmd/semboids/main.go:325-332` reads `SEMBOIDS_NATS_URLS`, then `SEMSTREAMS_NATS_URLS`, then
  `cfg.NATS.URLs`. The tag's loader prefix is `SEMENGINE` (`config/config.go:366`); `LoadFromBytes` applies
  `SEMENGINE_NATS_URLS` into `cfg.NATS.URLs` (`:389-398`, `:579-581`) and refuses a set `SEMENGINE_NATS_USERNAME`,
  `_PASSWORD` or `_TOKEN` (`:589-600`) and NATS credential keys in the document (`:712-735`). `git grep -i streamkit`
  finds nothing; `configs/flock.json` and `.env.example` carry no credential key.
- **Schemas.** The issue's "generated schemas regenerated; no-drift CI job" has no target here: `git ls-files`
  lists no schema file and `.github/workflows/ci.yml` has no drift job. Nothing to do; stated in the PR.
- **Existing guard.** `cmd/semboids/config_test.go:9-20` loads and validates `configs/flock.json` but never decodes
  component configs, so it passes today.

## Goals / Non-Goals

Goals: the binary boots from `configs/flock.json` on SemEngine with no refused key; zone steering says it is off;
a test fails if a refused key returns. Non-goals: as in `proposal.md`.

## Decisions

**D1. The rule-processor block while the factory is absent.** Recommended **(a)**: keep the block with
`"enabled": false`. Boot skips it (`component_manager.go:286`); #29 flips one flag; the guard test (D3) still
declares it against a registry that has `rule.Register`, so the block stays valid for the tag. (b) Delete it: #29
re-adds 35 lines from history and nothing checks them meanwhile. Seam: a developer who enables it before #29
registers the factory gets the boot refusal `unknown component factory 'rule-processor'`, loudly.

**D2. What "unavailable" looks like.** Recommended **(a)**: the API's 503 body becomes `zone rules are unavailable on
this substrate`; the store maps a 503 from `GET /boids/rules` to a new `unavailable` status, `toggle` does nothing in
it, and the page disables the chips and shows `unavailable on this substrate` in place of `toggle failed`. Other
load failures keep `error` and today's revert behavior. (b) Hide the chips: the page stops saying what is missing.
(c) Leave it: the chips look live and fail on every click, which #25's Work list rules out. Seam: #29 needs no UI
change; once `GET /boids/rules` answers 200 the chips come back.

**D3. The guard test.** Recommended **(a)**: a unit test in `componentregistry` reads `../configs/flock.json` through
SemEngine's `config.NewLoader().LoadFromBytes`, then calls `Registry.Declare` for every component: enabled ones on the
`RegisterAll` registry (the same factories the binary builds), disabled ones on a registry that also has
`rule.Register`, and asserts no error and that `graph-clustering` is absent. Offline, no NATS, so it runs in
`task check`. Declarers run each factory's strict decode (`output/websocket/websocket.go:81-86`,
`processor/graph-ingest/component.go:207-212`), which is exactly what refused boot. Oracle: the refusal texts above,
captured before the change; mutation check by restoring one removed key in a copy (`cp` + SHA-256). (b) An integration
boot with the NATS fixture: also catches construction-time refusals, but needs Docker and duplicates (a) for every
key in the issue. A manual boot against `task dev:nats:start` is recorded in the PR instead.

**D4. graph-clustering.** Recommended **(a)**: remove the block from `configs/flock.json` only. The registration
(`componentregistry/register.go:39`, marked "removed by #27"), the community stream and the `flock-communities` spec
stay for #27, which owns the ruling's implementation; the graph pane treats community data as optional
(`flock-communities` "Community data remains optional"). (b) Also drop the registration here: splits #27's change
across two PRs and edits `register_test.go:69` twice.

**D5. Environment.** Recommended **(a)**: delete the `SEMSTREAMS_NATS_URLS` branch (`main.go:328-329`).
`SEMENGINE_NATS_URLS` already reaches `cfg.NATS.URLs` through the loader; `SEMBOIDS_NATS_URLS` keeps priority.
(b) Rename it to `SEMENGINE_NATS_URLS`: a second read of a variable the engine applies. No Taskfile, compose file or
doc names either variable (`git grep`).

## Risks / Trade-offs

- Between this PR and #29, `main` runs without zone steering; between this PR and #27, without community colors.
  The owner put milestone 2 on `main` (#16, 2026-12-03), so these interim states land there.
- Declare does not run factory construction; a refusal only at construction (for example a rule file) would pass
  the guard. The manual boot covers today's file; #29 adds rule-file tests.
- `scripts/qualification/load.py:161` still requires `graph-clustering` and `rule-processor`; qualification is #30's.

## Migration Plan

One PR on `main`: config, `main.go`, API text, UI store, page and tests together, then specs. No data migration;
JetStream streams and KV buckets are unchanged.

## Open Questions

None beyond D1-D5; approving accepts each recommendation.
