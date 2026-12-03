# SemEngine port: import crosswalk and acceptance floor

Ledger for #20, part of epic #16. It maps every SemStreams import path SemBoids uses to its SemEngine
`v0.1.0-alpha.10` destination (commit `4f67d24913ff9c7d6a1e5431f96b538811b994c3`; annotated tag object
`9587d3ecc2c963fabf0a087ead93dd94a67e35e6`; tagged 2026-12-02, re-targeted from
alpha.6 by #35), records the dependency closure and broker image the port inherits, and fixes the acceptance floor
the port is measured against. SemBoids is read at `1fbc86a`. The SemStreams side is the frozen pin
`v1.0.0-beta.162.0.20260930150212-8b99efe9c66a` (`docs/migration/shared-pin/pins.json`).

Nothing here changes code on `main`: milestone 1 keeps zero SemEngine dependency.

## Method

The first read of alpha.6 on 2026-11-21 was "read, not compiled". This ledger is compiled.

1. **Symbols.** A `go/ast` walk over every `.go` file at `1fbc86a` listed each selector on a SemStreams import
   (column *Symbols SemBoids calls*; `(t)` marks test-only use). Methods reached through returned values are not in
   that list; the compile step below covers them.
2. **Compile.** A scratch copy (`git archive` to `/tmp`) had its imports renamed `semstreams` → `semengine`, a
   `replace` to `git archive v0.1.0-alpha.10` of `../semengine`, and a one-function stub for the absent
   `payloadbuiltins`. It was type-checked with go1.26.11 and `-gcflags=-e` under
   `-tags 'integration qualification'`. A package whose dependency fails is not checked, so each failing production
   layer was stubbed in the scratch copy and the next compiled. All four layers' errors are in
   [compile-evidence.txt](compile-evidence.txt): 29 production errors, and 61 test errors once production
   compiles (40 of them the removed broker fixture).
3. **Declarations.** `go doc` of every listed symbol at both pins, normalized for the module path, comment lines
   and whitespace: 81 identical, 48 different. Every difference that touches SemBoids is a row below.
4. **Configuration.** `configs/flock.json` went through SemEngine's loader and `Registry.Declare` for each
   component ([config-probe.txt](config-probe.txt)).

What this does not prove: behavior. A clean compile or an identical declaration says nothing about runtime
semantics. The behavior changes below come from source reading at the tag and are what #24–#30 test.

## Crosswalk: 21 import paths

SemEngine keeps every path suffix except `payloadbuiltins`. Destination is `github.com/c360studio/semengine/<path>`
unless the row says otherwise. File:line references are to SemEngine at the tag; SemBoids call sites are at `1fbc86a`.

| # | Path | Symbols SemBoids calls | Status at alpha.10 | What changed (SemEngine file:line) | SemBoids sites | Issue |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | `component` | `Registry`, `NewRegistry`, `Registration`, `Factory`, `Dependencies`, `Discoverable`, `Metadata`, `FlowMetrics`, `HealthStatus`, `Port*`, `NATSPort`, `JetStreamPort`, `ConfigSchema`, `PropertySchema`, `Direction*`, `AsLifecycleComponent`(t), `PlatformMeta`(t) | Changed | `RegisterFactory(name, *Registration)` → `Register(Registration)` (`component/registry.go:128`); `GetFactory` removed, and `ListFactories` now returns registrations with `Factory = nil` (`registry.go:453`); `Registration.Type` is `types.ComponentType` (`registry.go:46`); `Discoverable` drops `Meta()` and `ConfigSchema()` (`discovery.go:17`); `Metadata` removed; `Dependencies.LifecycleManager` removed (`dependencies.go:42`); `component.PlatformMeta` alias removed, use `types.PlatformMeta` (`types/component.go:145`); `FlowMetrics` gains `Messages`, `Bytes` (`discovery.go:88`) | `internal/sim/factory.go:27`; `internal/sim/component.go:268,370`; `componentregistry/register.go:48-75`; 15 test files | #24 |
| 2 | `config` | `Config`, `NewConfigManager`, `NewLoader`, `NewStreamsManager` | Changed | `Manager.Stop(ctx)` replaces `Stop(time.Duration)` (`config/manager.go:594`); environment prefix `SEMENGINE` (`config/config.go:366`); `Config` loses `StreamMigrationOverrides`, gains `ValidateDocument` (`config.go:46,212`). `flock.json` passes `LoadFromBytes` and `ValidateDocument` | `cmd/semboids/main.go:160` | #24 (Stop), #25 (prefix) |
| 3 | `graph` | `EntityState`, `ExactEntity`, `UnmarshalEntityState` | Changed | `UnmarshalEntityState(key, data, entity)` takes the key (`graph/entity_predicate_contract.go:288`); `EntityState.Version` removed (`graph/types.go:23`); `ExactEntity.KVRevision` JSON tag `kvRevision` → `kv_revision` (`graph/exact_entity.go:17`) | `internal/api/graphstream_decode.go:32`; `Version` in `internal/boidgraph/neighbor_empty_verify_test.go:155`, `snapshot_integration_test.go:148` (masked in the compile by fixture errors) | #24 |
| 4 | `graph/clustering` | `Community`(t), `NewLPADetector`(t) | Changed | `NewLPADetector` removed; `Community.Members` → `MemberCount` (`graph/clustering/types.go:26`) | `internal/boidgraph/lpa_unit_test.go:89,158`, `clustering_spike_integration_test.go:253` | #27 |
| 5 | `message` | `NewBaseMessage`, `NewGenericJSON`, `Triple`, `Type`, `NewDecoder`(t) | Compatible | `Triple.IsExpired` removed; SemBoids does not call it | — | — |
| 6 | `metric` | `MetricsRegistry`, `NewMetricsRegistry` | Changed | `RegisterCounter`, `RegisterGauge`, `RegisterHistogram` and the `*Vec` forms removed; use `metric.RegisterOrGet[C]` (`metric/registry.go:29`). Substrate metrics are renamed `semengine_*`, which breaks SemBoids' metric consumers silently (see *Metric consumers* below) | `internal/boidgraph/metrics.go:47-150`; `internal/api/graphstream_metrics.go:44,52`; `internal/sim/lifecycle.go:350-358`; consumers `cmd/sweep/main.go`, `scripts/qualification/{load,analyze,operations,test_review_guards}.py` (lines under *Metric consumers*) | #24 (registration), #30 (consumer mapping) |
| 7 | `natsclient` | `Client`, `NewClient`, `ClientOption`, `WithMetrics`, `Subscription`; test: `NewTestClient`, `TestClient`, `WithE2EDefaults`, `WithStreams`, `TestStreamConfig` | Changed | All five test helpers removed; SemEngine's broker fixture is internal (`internal/harness/natsfixture`). Production methods SemBoids calls all compile; removed `Client` methods (`Request*`, `PublishToStreamAsync*`, `OnHealthChange`, …) are not called | 12 test files (not 23 as #21 estimated) | #21 |
| 8 | `output/websocket` | `Register` | Changed (config) | `Register` unchanged (`output/websocket/websocket.go:125`); `delivery_mode` is refused (`output/websocket/config.go:29`) | `configs/flock.json:240` | #25 |
| 9 | `payloadbuiltins` | `Register` | **Absent** | Aggregator not ported. Per-package calls exist at **both** pins, so #22 can land on `main`: `message.RegisterPayloads` (pin `message/generic_json.go:28`; tag `:33`), `lifecycle.RegisterPayloads` (pin `pkg/lifecycle/harness_entity.go:65`; tag `:67`), `inference.RegisterPayloads` (`graph/inference/container_entity.go:62` at both). The pin aggregator also registers agentic, gated-DAG, objectstore and governance payloads, which SemBoids never decodes | `cmd/semboids/main.go:173`; 9 test files (not 19 as #22 estimated) | #22 |
| 10 | `payloadregistry` | `New`, `Registry`, `Registration` | Changed (tests) | `GetRegistration` and `IndexingProfileFor` take `types.Type`, not `string` (`payloadregistry/registry.go:341`) | `internal/boidgraph/payload_test.go:118`; `internal/zone/payload_test.go:110` | #24 |
| 11 | `pkg/graphview` | `New`, `View`, `Snapshot`, `Subscription`, `Delta*`, `DecodeFunc`, `EntryMeta`, `Hooks`, `WatcherSource`, `WithHooks`, `WithTickInterval`, `Entry`(t) | Changed | `Start`/`Stop` → blocking `Run(ctx)` (`pkg/graphview/view.go:225`); `CaughtUp`, `AppliedRevision`, `Poisoned` removed (SemBoids uses `WaitCaughtUp`, kept at `view.go:336`); `Hooks.OnTick` removed (`view.go:62`), `EntryMeta.Revision` removed (`view.go:25`), `Snapshot.Sequence` removed (`delta.go:80`); none of the three is read | `internal/api/graphstream_views.go:121,124,164,166` | #24 |
| 12 | `pkg/lifecycle` | `NewManager`, `Participant`, `Transitions`, `Workflow`, `ErrAlreadyExists`, `Manager`(t), `TransitionSourceComponent`(t) | Compatible | `Manager.Watch`/`WatchEvents` take a callback (`pkg/lifecycle/manager_query.go:165,197`); SemBoids uses a raw KV watch instead. `ErrUpdateRetriesExhausted` becomes classified transient (`errors.go:129`); not matched. The manager now reaches components through a closure (row 1) and the rule processor through `rule.Extensions` (row 18) | — | — |
| 13 | `pkg/projection` | `NewMutationClient`, `MutationClient`(t), `MutationClientConfig`, `Contract`, `PredicateGroup`, `ModeReconcile`, `ReconcileMutation`, `DeleteMutation`, `CreateMutation`(t), `MutationReceipt`, `MutationError*`, `MutationMetadata`(t) | Changed (behavior) | Create, Append and Reconcile refuse an empty `Metadata.Source` (`canonicalizeTriples`, `pkg/projection/mutation_client.go:342-346`, reached from Create at `:136` and Reconcile/Append at `:287`), and Reconcile replaces only that source's statements; the fenced `Delete` sends entity and expected revision only and never reaches that check (`:231-238`), so the cull reclaim at `internal/sim/lifecycle.go:191` is unaffected; `MutationReceipt.Commit` removed (`mutation_types.go:89`), not read; `ReconcileMutation.ExpectedRevision` added (`mutation_types.go:44`) | `internal/boidgraph/publisher.go:207` (`clearNeighbors` reconcile, no metadata) | #26 |
| 14 | `pkg/types` | `EntityDomainDelegation` | Compatible | — | — | — |
| 15 | `processor/graph-clustering` | `Register` | Changed (config, semantics) | `Register` unchanged (`processor/graph-clustering/component.go:136`); `batch_size`, `enable_llm`, `entity_id_edges`, `min_community_size` refused (`config.go:172`); communities are entity-ID prefix groups with no members (ADR-099) | `configs/flock.json` graph-clustering; `internal/api/graphstream_decode.go:72-87` reads `members` into a local struct and would get none, silently | #27 (removed, ruled in #19) |
| 16 | `processor/graph-index` | `Register` | Compatible | `Register` unchanged (`processor/graph-index/component.go:176`); `coalesce_ms` and `ports` declare cleanly | — | — |
| 17 | `processor/graph-ingest` | `Register` | Changed (config) | `Register` unchanged (`processor/graph-ingest/component.go:329`); mutation ports must declare `semengine.graph.mutation` v1 (`internal/graphmutation/protocol.go:14`, checked at `canonical_mutations.go:124`); `flock.json` says `semstreams.graph.mutation` and is refused | `configs/flock.json:123,180,370` | #25 |
| 18 | `processor/rule` | `Register` | Changed (present since alpha.10) | Absent at alpha.6, present at the tag. `Register` unchanged (`processor/rule/register.go:34`); the lifecycle manager goes in `RegisterWith(registry, Extensions{LifecycleManager})` (`register.go:45`); `GetRuntimeConfig`, `ValidateConfigUpdate`, `ApplyConfigUpdate` removed, replaced by `Processor.Rules`/`ApplyRules` (`apply.go:76,111`); firing cap 3 per rule, entity and action, never reset, unless the action sets `max_iterations: 0` (`action_id.go:15`); only `core.json.v1` messages with a string `entity_id` are keyed; metrics renamed `semengine_rule_*`. See `processor/rule/MIGRATION.md` | `componentregistry/register.go` (`registerRules`); `cmd/semboids/main.go` (`bindRuleControl`); `internal/api/controls.go` (`RuleControl`); `configs/rules/` (every steering publish uncapped, in `on_enter` and `while_true`; `port-zone-steering-rules` D1–D3) | #29 |
| 19 | `service` | `Manager`, `NewServiceManager`, `NewServiceRegistry`, `RegisterAll`, `Service`, `BaseService`, `NewBaseServiceWithOptions`, `Dependencies`, `MaybeStartPProf`, `OpenAPISpec` and its parts, `With*`, `StatusRunning`(t) | Changed | `MaybeStartPProf(debug, port, logger) *PProfServer` (`service/pprof.go:41`); `NewBaseServiceWithOptions(name, opts...)` drops the config argument (`base.go:97`); `Dependencies` drops `LifecycleManager` (`dependencies.go:17`); `Service` drops `RegisterMetrics`; `ConfigureFromServices` takes `types.ServiceConfigs`; `service.ComponentsImplementing[T]` is the way to reach built components (`rule_pack_bind.go:33`) | `cmd/semboids/main.go:101,200`; `internal/api/service.go:90-95` | #24 |
| 20 | `types` | `PlatformMeta`, `ServiceConfig`, `ServiceConfigs`, `ComponentConfig`(t), `ComponentType*`(t) | Compatible | — | — | — |
| 21 | `vocabulary` | `Register`, `WithDataType`, `WithDescription`, `DataTypeEntityID`, `IndexingProfileControl`, `DataTypeFloat`(t) | Compatible | — | — | — |

Corrections to the alpha.6 starting table: `payloadregistry` changed (test call sites); `processor/rule` is present and
changed, not absent; `message` and `pkg/lifecycle` stay compatible for what SemBoids calls.

### Changes that compile and fail at run time

Each of these passes the compiler. #24 must change them deliberately, and its review should check them by name.

- **`internal/api/service.go:90-92`** passes `nil` as the old config argument. At the tag that `nil` is an
  `Option`, and `NewBaseServiceWithOptions` calls every option (`service/base.go:104-105`): a nil function call,
  so the API service panics at construction.
- **`componentregistry/register.go:48-75`** copies each registration out of a source registry and re-registers it.
  At the tag `ListFactories` returns `Factory = nil` (`component/registry.go:453`), so `Register` refuses every
  copy: the scratch probe's first run, through `componentregistry.RegisterAll`, failed with `factory "rule-processor":
  nil Factory`, so `config-probe.txt` registers each upstream component directly. The live-control capture also asserts
  `api.RuleControl` on the rule processor, which no longer has those methods, so boot would refuse even after the
  copy was fixed. `MIGRATION.md` points to `service.ComponentsImplementing[*rule.Processor]` and
  `Processor.ApplyRules`.
- **`internal/api/graphstream_decode.go:72-87`** decodes community `members` into its own struct; SemEngine
  records carry `member_count` only, so the graph pane would color nothing. #27 removes this reader.
- **`internal/boidgraph/publisher.go:207`** reconciles without `Metadata.Source`: refused at the tag (Create, Append
  and Reconcile check it; the fenced Delete does not), and a source
  that does not match the snapshot lane's would remove nothing, silently (#26).

### Metric consumers that lose measurements silently

None of the substrate series SemBoids' measurement tools read keeps its SemStreams name at the tag: the namespace
is `semengine`. Each consumer below matches families by exact name, so it records nothing and raises no error:

- `cmd/sweep/main.go:417,442,448,466-476`. `sumSeries` (`:289`) returns 0 for an absent family, so a working graph
  reports zero ingest and index throughput.
- `scripts/qualification/load.py:26-37` (counter map) and `:174-175` (admission readiness check).
- `scripts/qualification/analyze.py:131-132`, `scripts/qualification/operations.py:133` and
  `scripts/qualification/test_review_guards.py:89,95`.

Name map at the tag. Each SemEngine family was found by its declaration and registration; a renamed family is not
proof that its meaning is unchanged.

| SemStreams family read | SemEngine family at alpha.10 | Declared / registered |
| --- | --- | --- |
| `semstreams_datamanager_entities_updated_total` | `semengine_datamanager_entities_updated_total` | `processor/graph-ingest/metrics.go:11-13`, `:301` |
| `semstreams_graph_ingest_mutation_rejections_total` | `semengine_graph_ingest_mutation_rejections_total` | `processor/graph-ingest/metrics.go:48-50`, `:307` |
| `semstreams_graph_ingest_predicate_contract_rejections_total` | `semengine_graph_ingest_predicate_contract_rejections_total` | `processor/graph-ingest/metrics.go:70`, `:316` |
| `semstreams_graph_ingest_entity_state_contract_rejections_total` | `semengine_graph_ingest_entity_state_contract_rejections_total` | `processor/graph-ingest/metrics.go:80`, `:319` |
| `semstreams_graph_ingest_poisoned_entities` | `semengine_graph_ingest_poisoned_entities` | `processor/graph-ingest/poison_inventory.go:65-67`, `metrics.go:352` |
| `semstreams_graph_index_events_processed_total` | `semengine_graph_index_events_processed_total` | `processor/graph-index/metrics.go:12,28-30,47` |
| `semstreams_graph_index_kv_operations_total` | `semengine_graph_index_kv_operations_total` (labels `operation`, `kv_bucket`) | `processor/graph-index/metrics.go:49`, `:70` |
| `semstreams_jetstream_consumer_pending_messages` | `semengine_jetstream_consumer_pending_messages` | `natsclient/jetstream_metrics.go:85-87` |
| `semstreams_websocket_{messages_received,messages_sent,errors}_total` | `semengine_websocket_{messages_received,messages_sent,errors}_total`, each with a `listener` label | `output/websocket/websocket.go:27`, `metrics.go:62,64,83` |
| `semstreams_{graph_ingest,graph_index}_{bootstrap_complete,readiness,lag}` | `semengine_{graph_ingest,graph_index}_{bootstrap_complete,readiness,lag}` | `graph/readiness/gauges.go:33,41-59`; graph-ingest registers at `processor/graph-ingest/metrics.go:293-294`; graph-index through its follower (`processor/graph-index/component.go:245-248` → `graph/follower/follower.go:209-210`) |

SemEngine's own test `TestGauges_FullyQualifiedNamesPreserveTheWireContract` (`./graph/readiness`) gathers the
registry and asserts the six readiness names; it passed on an archive of the tag for this ledger. The `GRAPH_STATUS`
record also carries bootstrap state (`graph/index_status.go:55`), but the Prometheus gauges are the direct mapping
`load.py`'s admission check already expects.

**#30 owns this mapping** for every consumer above. Its acceptance:

- A mapping test exercises each active counter with a positive sample, so a wrong name cannot pass as zero.
- A qualification run accepts an observed zero where the signal calls for it: `load.py:174-175` requires lag 0 and
  readiness and bootstrap 1 at admission, and a healthy run can show 0 for the rejection and poison series.
  In both stable and both churn runs at the frozen pin, all three rejection counters were absent at both endpoints.
  The poison gauge measured zero at both endpoints in every run
  (`performance/summaries/steady-state--target-*-cross-checks.json`).
- A missing family is reported as missing, distinct from a present zero, in every consumer, including `sumSeries`.

### Configuration probe

`configs/flock.json` loads and validates. Component declaration refuses three of six: `frames-websocket`
(`delivery_mode`), `graph-clustering` (four keys) and `graph-ingest` (mutation interface type). `graph-index`,
`rule-processor` and `sim` declare. Rule files are checked only when the processor is built, which needs a broker;
#29 covers them.

## Dependency closure a consumer inherits

| Item | SemBoids at `1fbc86a` | Required by alpha.10 | Source |
| --- | --- | --- | --- |
| `go` directive | `1.26.3` (built with go1.26.4) | `1.26.11` | SemEngine `go.mod` |
| `nats-io/nats.go` | `v1.52.0` | `v1.55.0` | SemEngine `go.mod` |
| `prometheus/client_golang` | `v1.23.2` | `v1.25.0` | SemEngine `go.mod` |
| Modules in `go list -m all` | 303 | 115 | scratch build after `go mod tidy` |
| Upstream packages in `cmd/semboids` closure | 62 SemStreams | 54 SemEngine (55 less the scratch stub) | `go list -deps ./cmd/semboids` |
| testcontainers / Docker client in closure | yes, via `natsclient/test_client.go` | no | scratch `go.mod` |

CI's Go version and cross-compile job move with the `go` directive in #24.

## Broker image

| Where | Image |
| --- | --- |
| SemEngine's single fixture pin at the tag | `nats:2.15.0-alpine@sha256:ac8f88a6494bffc2c2a5289a0ca61cb28a9145c11ba5677cf24265d07f46d8d4` (`internal/harness/natsfixture/nats-image:6`) |
| Frozen-pin integration suite (`NewTestClient`) | `nats:2.14-alpine@sha256:4063edae0717ba5f7501bfde75f97fd9b57f5b93597b92c70b6a6fbbf6a74e06` (`shared-pin/target/README.md`) |
| Frozen-pin stable and churn workloads | `nats@sha256:b270f5e2428354c0335612694d7dd2fb588148e567a5757fdff325ef9c9332e6`, the local `nats:2.12-alpine` (`shared-pin/performance/metrics.md:102-103`; `image` in all eight `performance/summaries/steady-state--*-manifest.json`) |
| `task dev:nats:start`, CI `docker pull` | `nats:2.12-alpine` (`taskfiles/dev.yml:52`, `.github/workflows/ci.yml:48`) |

**Planned matched-run image: `nats:2.15.0-alpine@sha256:ac8f88a6…d8d4`**, the image SemEngine tests on. #21's
fixture pins that digest on `main`, which also checks that the frozen SemStreams pin runs on it. #30 runs both
interleaved arms on that one image, so the ratio measures the substrate and not the broker (shared-pin measurement
obligation: "immutable broker image constant"). The floor's test counts were taken on 2.14 and its workload numbers
on 2.12 (`b270f5e2…`). They are the floor's reference, not #30's comparison arm; reproducing them means using those
images.

## Acceptance floor

Taken from `docs/migration/shared-pin/` at the frozen pin (arm B there).

**Ordinary gates** (`target/README.md`): native and Linux/amd64 builds, gofmt, revive, vet and integration vet pass;
uncached race unit suite **203** test and subtest passes, no skips; uncached real-NATS race integration suite at
default parallelism **221** passes, no skips (both under `TZ=UTC`). Tests a ruling removes (the LPA and clustering
tests, #27) leave these counts; #30 reconciles the counts by test name, not by total.

**Stable workload** (`performance/results.md`): seed 1, 200 boids, physics and graph at 30Hz, no zones, 20s warmup,
45s measured.

| Signal | Frozen pin, run 1 / run 2 |
| --- | --- |
| Offered boid entities/s | 6,006.02 / 6,003.52 |
| Committed entity writes/s | 988.82 / 2,303.85 (beta.160: 1,386.16 / 2,123.39; ratios 0.713 and 1.085, no repeatable direction) |
| Outstanding work, start → end | 97,635 → 322,989 / 71,579 → 238,062 |
| Physics FPS; max frame gap | 30.030, 92.0ms / 30.018, 40.5ms |
| Sampled KV latency p50 / p99 | 38.5s / 65.0s ; 25.8s / 64.2s |
| Missed NATS frame ticks | 0 / 0 |
| Boid-state SHA-256 at ticks 300…1800 | identical across all four stable runs |

**Churn workload**: graph 1Hz, three zones, cull on, churn 1Hz × 5 boids.

| Signal | Frozen pin, run 1 / run 2 |
| --- | --- |
| Offered / committed entity writes/s | 409.77 / 414.79 ; 408.78 / 412.95 |
| Outstanding work, start → end | 0 → 0 / 0 → 36 |
| Physics FPS; KV latency p50 / p99 | 29.995, 0.117s / 0.401s ; 29.997, 0.117s / 0.445s |
| Successful spawns; observed culls | 225, 1 / 225, 6 |

**Baseline behavior the port may carry** (observed on both pins; the port must not make it worse):

- WebSocket observers close with code 1006 at about 60s of connection age and reconnect after 0.50s, missing
  **15** expected ticks per measured window (max WebSocket gap 0.53–0.54s).
- `predator-flee` publish actions hit the firing cap (3/3) in every churn run. At the tag the cap never resets
  (row 18); #29 sets `"max_iterations": 0` on every steering publish (`port-zone-steering-rules` D2).

**Qualification holds, not tolerated.** #17 carried both forward. #30 is done only when each is closed, or filed in
SemEngine and waived by the owner by number (#30: "every hold is either closed or filed in SemEngine and waived by
the owner by number"; "no open hold").

- **Hold 1, delayed-snapshot resurrection**, observed on **both** pins: a pre-cull snapshot held past the fenced
  delete recreates the reclaimed boid (`shared-pin/target/README.md:11-13`; the separately tagged qualification test
  fails on both). Design #23, implementation #37.
- **Hold 2, cold start at load**, observed on the **frozen target pin only**: the first 30Hz cold start opened the
  shared NATS circuit breaker before graph providers finished starting (`shared-pin/target/README.md:10-11`,
  design D8; `performance/results.md` § Aborted load campaign). The beta.160 trial just before it started cold at
  load and completed; no corresponding failure is recorded on beta.160. #30 measures it on SemEngine.

## D7 capabilities and the issue that qualifies each

From `openspec/changes/archive/2026-12-02-migrate-semstreams-shared-pin/design.md` D7. Each lands in the issues
named and is proven by #30's full workload qualification.

| Capability | Lands in | Ledger rows |
| --- | --- | --- |
| Graph mutation/ingest | #24, #25, #22 with #13 (registered births) | 9, 10, 13, 17 |
| Relationship correctness | #26 (source-scoped reconcile), #23 then #37 (applied-input fence) | 13 |
| Rules | #29 | 18 |
| Lifecycle | #24 (manager closure), #37 | 1, 12, 18, 19 |
| Clustering | #27 (flocks derived in SemBoids, ruled in #19) | 4, 15 |
| Transport | #21 (fixture), #24 (`graphview.Run`), #25 (WebSocket config) | 7, 8, 11 |
| Host/operations | #24 (composition root, pprof, config stop), #25 (strict decoders); hold 2 in #30 | 1, 2, 19 |
| Measurement | #24 (`RegisterOrGet`), #33 (sim self-measurement), #30 (sweep and qualification metric-name mapping) | 6 |
