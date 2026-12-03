# Design: Swap to SemEngine alpha.10 and Rewrite the Composition Root

Drafted by claude (opus, high) on 2026-12-02 for #24. SemBoids read at `3a68887`; SemEngine at tag `v0.1.0-alpha.10`
(`4f67d24913ff`); SemStreams pin `8b99efe9c66a` (module cache). The compiled crosswalk is
`docs/migration/semengine-port/README.md` (#20); `compile-evidence.txt` lists every compile error by layer.

## Context

- **Graph views.** `internal/api/graphstream_views.go:90-129` starts one supervisor per bucket; `attach` (`:151-170`)
  calls `view.Start(ctx)`, retries on failure, and a cleanup goroutine calls `view.Stop()` after `wg.Wait()`.
  At the pin, Start spawns the watcher and ticker and returns (`semstreams pkg/graphview/view.go` `Start`); a view
  lost later stays failed and is never re-attached. At the tag, `Run(ctx)` blocks until ctx ends or the watch is
  lost, then joins its own goroutines (`semengine pkg/graphview/view.go:225-268`); a returned view is spent
  (`ErrViewStopped`). Reads answer `ErrNotReady` until caught up (`:604-613`), so a view may be published before Run.
- **Lifecycle manager.** `cmd/semboids/main.go:181-195` builds it after the registries and passes it in
  `service.Dependencies`; the sim reads `deps.LifecycleManager` (`internal/sim/component.go:284-286`). At the tag
  neither `component.Dependencies` nor `service.Dependencies` carries it (`component/dependencies.go:31-33`): the host
  passes it at registration or construction. `lifecycle.NewManager` starts no goroutine (`pkg/lifecycle/manager.go:87`).
- **Registration.** `componentregistry/register.go:28-78` copies each registration out of a source registry. At the
  tag `ListFactories` returns `Factory = nil` (`component/registry.go:453`), `GetFactory` and `RegisterFactory` are
  gone, and `Register(Registration)` refuses a nil factory (`:128`). The live controls are bound by wrapping the
  `sim` and `rule-processor` factories (`:51-73`); `api.RuleControl` (`internal/api/controls.go:7-11`) names three
  methods the tag's rule processor no longer has (`processor/rule/apply.go:76,111`).
- **Other compile breaks** (crosswalk rows 2, 3, 6, 10, 19): `MaybeStartPProf(debug, port, logger) *PProfServer`
  whose `Shutdown` the host owes on exit (`service/pprof.go:41`); `config.Manager.Stop(ctx)`; `metric.RegisterOrGet`
  returning the canonical collector (`metric/registry.go:29`); `UnmarshalEntityState(key, data, e)`; the nil
  config argument to `NewBaseServiceWithOptions` that would panic at the tag (`internal/api/service.go:90-92`).
- **Tests that the tag breaks for reasons other units own:** LPA (`internal/boidgraph/lpa_unit_test.go`,
  `clustering_spike_integration_test.go`; #27), the rule round trip and rule-driven cull
  (`internal/sim/roundtrip_integration_test.go`, `cull_integration_test.go`; #29), and any neighbor clear refused for
  an empty `Metadata.Source` (`internal/boidgraph/publisher.go:207`; #26). `configs/flock.json` itself is #25's.
- CI reads the toolchain from `go.mod` (`.github/workflows/ci.yml:33,106`) and runs only for `main`
  (`ci.yml:4-9`, `merge-check.yml:10-11`); the only ruleset, `main-required-checks`, targets `main`.

## Goals / Non-Goals

Goals: one commit set that builds and passes `task check:push` against SemEngine only; every goroutine the host or
API service starts has an owner and a join; no silent behavior change beyond what this design names.
Non-goals: `configs/flock.json`, environment prefix and schemas (#25); neighbor source identity (#26); flock
communities (#27); rule processor and zone steering (#29); metric consumer name mapping (#30); cull fence (#37).

## Decisions

**D1. Graph view ownership.** Recommended **(a)**: each bucket's supervisor goroutine (already in `g.wg`) loops
open → `New` → publish → `Run(ctx)`. A Run that returns before going live without `ErrWatcherLost` (WatchAll failed)
unpublishes that view and retries after `viewRetryInterval`, as `attach` does today. A Run that returns
`ErrWatcherLost` leaves the failed view published and exits, as today. The cleanup goroutine only waits `g.wg` and
closes `stopped`; `stop(ctx)` keeps its contract (cancel, then join or report `ctx.Err()`). (b) Re-attach after a loss:
a new behavior nobody asked for, and the frozen-pin baseline never had it. (c) Run in a goroutine owned by `attach`:
two goroutines per view and a second join. Adopter seam: a reader still gets `nil` (503) or `ErrNotReady` until the
view catches up; doing nothing leaves the package uncompilable.

**D2. Lifecycle manager reaches the sim through a closure.** Recommended **(a)**: `main` builds the manager (and
registers `BoidWorkflow`) before the component registry, and passes it to `componentregistry`, which registers the
`sim` with a factory closing over it; a nil manager keeps today's no-op spawner in unit tests. (b) A setter called
after `service.ComponentsImplementing` (`service/rule_pack_bind.go:33`): mutable component state written between
construction and Start. (c) The sim builds its own manager: two managers for one workflow.

**D3. Registration and live controls.** Recommended **(a)**: `componentregistry` calls each upstream `Register`
directly on the target registry and registers the `sim` with the D2 closure, which also binds `api.SimControl` as the
wrapper does today. The copy loop goes. (b) Bind controls with `ComponentsImplementing[api.SimControl]` after
`ConfigureFromServices`: a second binding mechanism beside the closure D2 already needs.

**D4. Rule processor out of the build until #29.** Recommended **(a)**, as #24 and #25 state: `rule.Register` and
`api.RuleControl` binding go; the API's existing `rule processor not available` path (`internal/api/service.go:131-136`)
answers rule requests; #25 words it for the UI and suspends `zone-steering`; #29 brings the processor back with
`RegisterWith(Extensions{LifecycleManager})` and `Rules`/`ApplyRules`. (b) Keep it with `RegisterWith` now: half of
#29 without its rule-file migration or tests.

**D5. Tests a sibling unit owns.** Recommended **(a)**: a test that cannot compile at the tag because its capability
is gone (LPA) is deleted here and named in the PR; a test that compiles but fails because of a sibling unit's scope
(#25, #26, #29) gets `t.Skip("port: restored by #<n>")` as its first statement, so it keeps compiling against
SemEngine and is listed by name. Any other failure is this unit's bug. (b) Build-tag the files out: they stop
compiling, so API drift goes unseen until the owner restores them. (c) Pull the sibling fixes in: one unreviewable PR.

**D6. Shutdown order in `main`.** Recommended: services stop, then `configManager.Stop(ctx)` with a fresh 5 s
context, then the pprof server's `Shutdown` with a fresh bounded context, then the NATS client closes; each error is
logged, none masks the run's own error. Only one order keeps the host from closing NATS under a live consumer.

## Risks / Trade-offs

- The binary does not boot from `configs/flock.json` until #25 lands (three components refuse their config). This is
  why milestone 2 needs its own branch (Q1).
- Substrate metrics become `semengine_*`; `cmd/sweep` and the qualification scripts read zero until #30 maps them.
- Skipped tests are a debt list; #30 reconciles by test name against the floor (`README.md` § Acceptance floor).

## Migration Plan

One PR on the port branch: `go.mod` to `github.com/c360studio/semengine v0.1.0-alpha.10`, `go 1.26.11`,
`nats.go v1.55.0`, `client_golang v1.25.0`, `go mod tidy`; imports renamed in the same commit. `main` is untouched
until milestone 4. Rollback is not merging.

## Open Questions

- **Q1 — ruled 2026-12-03** on PR #47 (judge, codex gpt-6.2-astra, high; comment 7365407086): **(a)**. The owner
  lands a gate-file PR on `main` adding `semengine-port` to `ci.yml` (push and pull_request branches) and
  `merge-check.yml` (pull_request branches), cuts `semengine-port` from that commit, and extends
  `main-required-checks` to it while keeping `main`. Then #47 retargets there, and the coordinator closes each issue
  by hand after its port-branch merge, starting with #24. No questions remain open.
  **Superseded 2026-12-03** by the owner ("Yes, run it off main (recommended)", #16 comment 7377127993):
  milestone 2 lands directly on `main`; `f0d9ce7` (PR #48's merge) is the SemStreams baseline; milestone 4's cutover
  of `main` becomes a no-op.
