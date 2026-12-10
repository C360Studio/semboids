# Migration records

Everything under `docs/migration/` is a **historical record**. SemBoids runs on SemEngine
`v0.1.0-alpha.16`, qualified on `v0.1.0-alpha.11` ([ADR-002](../adr/002-semengine-substrate.md)); these pages record
how it got there and are not current guidance. Commands, pins and metric names inside them are true of the commit each page names, not of `main`.

| Record | What it records | State |
| --- | --- | --- |
| [`shared-pin/`](shared-pin/README.md) | The move from SemStreams `v1.0.0-beta.160` to the frozen shared SemStreams pin `v1.0.0-beta.162.0.20260930150212-8b99efe9c66a` (PR #12): baseline, target, CI, performance and independent review evidence | Historical; superseded by the SemEngine port |
| [`semengine-port/`](semengine-port/README.md) | The import crosswalk from SemStreams to SemEngine and the port's acceptance floor (#20, epic #16) | Historical; the port is complete |
| [`semengine-port/qualification/`](semengine-port/qualification/README.md) | Whole-workload qualification of SemEngine `v0.1.0-alpha.11` against the frozen SemStreams baseline `f0d9ce7` (#30, PR #55) | Historical; the evidence ADR-002 rests on |

The perf reports under [`docs/perf/`](../perf/) each say which substrate they were measured on. Numbers measured on
SemStreams and numbers measured on SemEngine are not comparable as like for like; only the interleaved A/B pairs in
the qualification report compare the two.

## Re-running the frozen SemStreams baseline

`main` no longer measures a SemStreams arm: the post-cutover sweep (#32) removed SemStreams support from
`scripts/qualification`. To re-run the comparison, check out
`9c74e9f48e69f43cf69095807c17be856796bb66`, a `main` commit whose `scripts/qualification` accepts
`--baseline-substrate semstreams`, and follow the qualification report's *Reproduce* section from that checkout. The
baseline arm is built from `f0d9ce772ebcac1181a5acec2932587ee229be4f`.

## SemStreams-era status (moved from `README.md` at the cutover)

Kept as written before the port. Every number below was measured on SemStreams, and the `beta.N` fixes are SemStreams
releases.

Zone steering complete (`add-zone-steering`): predator/food/wind zones live
as graph entities via graph-ingest, the sim publishes edge-triggered
transition events, six SemStreams expression rules translate them into
TTL'd steering modifiers applied inside the physics force budget, and the
UI renders zone overlays, modifier-tinted boids, and live rule toggles.
Rule-engine performance under the demo:
[docs/perf/zone-steering-rules.md](../perf/zone-steering-rules.md)
(~3.9µs/rule evaluation). Earlier: walking skeleton (`add-flock-core`) with
the in-process engine (~114µs/tick at 200 boids) and baseline profile.
Architecture fixed in
[ADR-001](../adr/001-hybrid-physics-substrate-split.md); work proceeds
through [OpenSpec](../../openspec/README.md) changes.

Complete: the split screen — Canvas 2D flock on the left, the substrate's own graph on the right (sigma.js at real positions, flocks colored from applied neighbor links — LPA communities until the SemEngine port, #27 — a runtime load dial). semstreams beta.137 fixed [#466](https://github.com/C360Studio/semstreams/issues/466) (predicate-level Graphable merge), verified live.

Complete (`load-dial`): the dial now outruns the thing it measures. The
snapshot publisher batches a whole snapshot as one async publish
([semstreams#470](https://github.com/C360Studio/semstreams/issues/470),
adopted in beta.138), lifting the old ~22 snapshots/s *instrument* ceiling —
200 boids at 30Hz now hits 30/30 with zero drops, and holds zero drops to
2000 boids. With the instrument out of the way, the formal campaign
([docs/perf/melt-campaign-2026-07-05.md](../perf/melt-campaign-2026-07-05.md))
found the *substrate's* wall: graph-ingest saturates at ~500 entity/s,
round-trip-latency bound with the box 92% idle — filed as
[#480](https://github.com/C360Studio/semstreams/issues/480). JetStream
consumer-lag + end-to-end ingest-latency metrics on :9090 and a `task sweep`
harness make the attribution reproducible.

Complete (`add-lifecycle-population`): boids are lifecycle participants under
one `flock.boid` workflow. A predator-zone overstay makes the sim emit a
`lingered` fact; a `predator-cull` rule decides the consequence
(`lifecycle_transition → culled`); the sim observes `phase=culled` in
`ENTITY_STATES` and reclaims the node (`graph.mutation.entity.delete`, since
lifecycle has no despawn) — the boid dies *through the graph*, verified in a
testcontainer full-chain test. `POST /boids/population/spawn` + a
`churn-hz` dial add a second, create/delete load axis. The churn campaign
([docs/perf/churn-lifecycle-2026-07-06.md](../perf/churn-lifecycle-2026-07-06.md))
found it tops out at ~150–340 create/s and ~40–135 cull/s — ~7–15× below the
2,331 entity/s *batched* snapshot ceiling, because lifecycle Create/Transition
are single-entity synchronous request/reply (no batch API).

Complete (`parallel-lifecycle-drain`): the sim's off-loop Create/delete drain
now dispatches through a bounded worker pool (`lifecycle_drain_concurrency`,
default 8 = graph-ingest's `ingest_lanes`; 1 = serial) instead of one blocking
call at a time — physics hot path untouched (still 30fps under a concurrent
burst). A/B on the isolated create drain: **928 → 1,424 create/s (~1.5×) at 8,
flat at 16** — the ceiling moved off the app's serial dispatch onto the shared
NATS connection + single KV write path (#480's sublinear wall), so the batch
API ([#498](https://github.com/C360Studio/semstreams/issues/498)), not more
concurrency, is the next lever.

Roadmap: population-target controller (`GET/PUT /boids/population` with
despawn-to-target), richer population UI, and wave-provenance entities — all
deferred Non-goals of the lifecycle slice.

Upstream findings filed from this repo:
[semstreams#452](https://github.com/C360Studio/semstreams/issues/452) (docs),
[#455](https://github.com/C360Studio/semstreams/issues/455) (rule hot-reload
unreachable over HTTP — **fixed in beta.135**),
[#459](https://github.com/C360Studio/semstreams/issues/459) (config bucket
collision on shared NATS),
[#461](https://github.com/C360Studio/semstreams/issues/461) (clustering
virtual edges not configurable — **fixed in beta.136**),
[#470](https://github.com/C360Studio/semstreams/issues/470) (async/pipelined
publish — **landed beta.138**, adopted),
[#480](https://github.com/C360Studio/semstreams/issues/480) (graph-ingest
ingest caps ~500 msg/s — serial dispatch + 2-RTT CAS write; **keyed-concurrent
fix in beta.142 lifts it ~3.5× to ~2,331/s**),
[#497](https://github.com/C360Studio/semstreams/issues/497) (lifecycle has no
despawn primitive; `Manager.Watch` skips deletes — **open**),
[#498](https://github.com/C360Studio/semstreams/issues/498) (no batch
lifecycle Create/Transition — the churn axis is N×RTT bound — **open**; the
[parallel-lifecycle-drain](../perf/churn-lifecycle-2026-07-06.md) A/B is the
evidence that batching, not concurrency, is the lever),
[#499](https://github.com/C360Studio/semstreams/issues/499) (stale
`$entity.lifecycle.*` O(N)-scan doc comment — actually O(workflows)+direct-key
Get — **fixed beta.143**),
[#500](https://github.com/C360Studio/semstreams/issues/500) (websocket output
concurrent-write panic under load — **fixed beta.143**, verified live:
per-conn write mutex now serializes the ping and frame paths),
[#562](https://github.com/C360Studio/semstreams/issues/562) (the pre-v1
canonical-contract wave cost ~9% ingest throughput — localized via the firehose
A/B to three live `ENTITY_STATES` contract-guard watchers fanning every write
back over the shared connection, ~+3 msgs/entity read tax — **fixed beta.152**
via #570 write-path collapse + #572 watcher retirement; read tax → 0 verified
live, ~14× lower index write amplification the offsetting win).

## Open SemStreams issues at the cutover

SemStreams is frozen, so the shared pin will not fix the issues SemBoids filed that were still open. Each was closed
with a reason in the #32 sweep:

| Issue | Disposition |
| --- | --- |
| [semstreams#465](https://github.com/C360Studio/semstreams/issues/465) adaptive EntityID edge synthesis | Closed, not planned: SemBoids no longer composes graph-clustering (#19, #27), and SemEngine has no label propagation |
| [semstreams#498](https://github.com/C360Studio/semstreams/issues/498) batch lifecycle Create/Transition | Closed, not planned: SemEngine's `pkg/lifecycle` is still one entity per call, but the churn ceiling is unmeasured on SemEngine; re-filed against SemEngine only with SemEngine numbers |
| [semstreams#1447](https://github.com/C360Studio/semstreams/issues/1447) startup breaker before mutation providers are ready | Closed, not planned: not reproduced on SemEngine (3/3 cold starts at graph 30Hz, no circuit log); the adjacent readiness gap is [semengine#871](https://github.com/C360Studio/semengine/issues/871) |
