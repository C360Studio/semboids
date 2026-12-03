## 1. Approval

- [x] 1.1 Owner or judge approves `proposal.md` and `design.md` together, after Q1 is ruled.

## 2. Baseline and branch

- [ ] 2.1 Per Q1 (ruled (a)), once the owner has cut `semengine-port` with CI on it, retarget PR #47 there. Check: `gh pr view 47 --json baseRefName`.
  Superseded 2026-12-03: the owner chose to land milestone 2 on `main` (#16 comment 7377127993), so #47 keeps base
  `main`, merges `origin/main` (never a rebase) and arms there; no retarget.
- [x] 2.2 At the base commit, record passing tests by package and full name for `go test -race -count=1 -json ./...`
  and the same with `-tags=integration`, `TZ=UTC` (method of `archive/2026-12-02-add-consumer-nats-fixture` task 2.1).
  Check: totals and commit quoted in the PR body.
  Done: at `3a68887` (Go files equal the branch base): plain 292 / integration 312 passes, zero fail or skip.

## 3. Swap (one commit with 4)

- [x] 3.1 `go.mod`: `github.com/c360studio/semengine v0.1.0-alpha.10`, `go 1.26.11`, `nats.go v1.55.0`,
  `client_golang v1.25.0`; rename every import; `go mod tidy`. Check: `go list -deps -tags 'integration qualification'
  ./... | grep -c semstreams` prints 0.
  Done: `go list -deps -test -tags 'integration qualification' ./... | grep -c semstreams` prints 0; tidy also moves `testcontainers-go` to v0.45.0.
- [x] 3.2 Compile fixes from `docs/migration/semengine-port/compile-evidence.txt` layers 1-3: `metric.RegisterOrGet`
  using the returned collector (`internal/boidgraph/metrics.go:47-150`, `internal/api/graphstream_metrics.go:44,52`,
  `internal/sim/lifecycle.go:350-361`); `UnmarshalEntityState(key, …)` (`internal/api/graphstream_decode.go:32`);
  `component.Metadata` uses (`internal/sim/component.go:370`); drop the nil option (`internal/api/service.go:92`).
  Check: `go build ./...`.
  Done: plus `tickrate.go` (landed with #40 after the crosswalk) and the sim's `Meta()`.

## 4. Composition root

- [x] 4.1 D1: rewrite `internal/api/graphstream_views.go:90-170` around `Run`. Check: the existing tests in
  `internal/api/graphstream_lifecycle_test.go` pass; new tests with a fake `WatcherSource` (literal oracles: open
  count, published pointer, Stop result) cover the three D1 cases and the stop timeout; mutation check on the
  `ErrWatcherLost` branch reports `detection`.
  Done: three D1 cases plus `TestGraphViewsUnpublishAViewWhoseWatchFailedToOpen`; the fake blocked watcher now closes its updates on Stop as nats.go does. Mutation: `ErrWatcherLost` branch `detection`; dropped unpublish `survivor` against the retry test, `detection` once the unpublish test was added.
- [x] 4.2 D2/D3: sim factory closing over the manager (`internal/sim/factory.go`, `component.go:284-286`);
  `componentregistry` registers directly, binds `SimControl`, drops `rule` (D4) and `api.RuleControl` binding.
  Check: `componentregistry` test asserts the registered factory names (literal list, no `rule-processor`) and that a
  sim built from the registry calls a fake spawner; mutation check reports `detection`.
  Done: the registry test asserts the literal factory list; the spawner is checked in `internal/sim` (`newFactory` with a fake, and `NewFactory((*lifecycle.Manager)(nil))` yields a nil spawner): nil-guard mutant `detection`.
- [x] 4.3 D6 in `cmd/semboids/main.go`: manager built before the registry, `MaybeStartPProf(…, logger)` with
  `Shutdown`, `configManager.Stop(ctx)`, no `LifecycleManager` field. Check: `go vet ./cmd/...`; the four
  `cmd/semboids/lifecycle_test.go` tests pass.
  Done: pprof shuts down after the config manager and before the NATS close; the four lifecycle tests pass.

## 5. Tests

- [x] 5.1 Fixtures: `types.PlatformMeta`, `Register` for `GetFactory` helpers, `types.Type` in payload tests,
  `semengine.graph.mutation` in every test config that declares `graph_mutations` (8 files). Check: `go vet -tags=integration ./...`.
  Done: also statement `source`/`timestamp` on hand-written entity states and KV revision for the removed `EntityState.Version`.
- [x] 5.2 D5: delete LPA tests that cannot compile; skip with `t.Skip("port: restored by #<n>")` each test that fails
  only for #25, #26 or #29 scope. Check: the PR body lists each by full name and owner issue.
  Done: deleted `TestLPALibraryOnDisjointCliques` (#27); skipped `TestLPADistinguishesDisjointFlocks`, `TestDebugDumpOutgoingIndex` (#27), `TestNeighborEmptyGate`, `TestSnapshotsPreserveLifecycleFactsAndRetractDeletedNeighbors` (#26). The rule round trip and cull pass with `rule.RegisterWith`.
- [x] 5.3 `// spec:` on every new or changed test. Check: `task test:spec`.
  Done: `task test:spec`: all discovered supported tests have valid citations.

## 6. Verification

- [x] 6.1 `task check:push` and `TZ=UTC task verify` pass on the head. Check: outputs quoted in the PR body.
  Done: `TZ=UTC task check:push` exit 0; `TZ=UTC task verify`: all Repository CI lanes passed (Go, UI, Governance).
- [x] 6.2 Compare 2.2 to the head by name: every baseline pass passes, is listed in 5.2, or the PR explains it.
  Done: plain 292 → 299 (lost 1, the deleted LPA test; new 8); integration 312 → 315 passes + 4 skips (lost 5, all in
  5.2; new 8); zero failures.

## 7. Review round 1 (REQUEST CHANGES at `398b0eb`, PR #47 comment 7366014471)

- [x] 7.1 Release the profiler on every exit from `run` (`cmd/semboids/main.go:101,143`): a `sync.OnceFunc` deferred
  right after `MaybeStartPProf`, which the broker's deferred close also calls first, keeping D6's order. Check:
  `TestEarlyExitReleasesTheProfilerPort` rebinds the port after a config-read failure; dropping the early defer:
  `detection`.
- [x] 7.2 Route both broker closes through `closeNATS` → `shutdownBounded` (`main.go:139,346`). Check:
  `TestCloseNATSLogsNATSAndCause` with a sentinel close error; discarding the error: `detection`.
- [x] 7.3 `NewComponent` returns `nil, err` on refusal (`internal/sim/component.go:172`). Check:
  `TestNewComponentRefusalReturnsANilComponent` asserts both values; the typed-nil return: `detection`.
- [x] 7.4 Non-blocking: bound the waits in `internal/api/graphstream_supervise_test.go:112,141,158`.
  Done (7.1–7.4): `TZ=UTC task check:push` exit 0; `TZ=UTC task verify` all lanes passed; `task test:spec` ok.

## 8. Review round 2 (REQUEST CHANGES at `502cd9c`, PR #47 comment 7366209474)

- [x] 8.1 `TestEarlyExitReleasesTheProfilerPort` gives `run` a fresh `flag.CommandLine` and restores it with
  `os.Args`, so a rerun no longer panics with `flag redefined: config`. Check: `go test -count=2 ./cmd/semboids -run
  '^TestEarlyExitReleasesTheProfilerPort$' -v` passes twice; the early-defer mutant still reports `detection`.

## 9. Close

- [x] 9.1 After the approving review record (round 3 APPROVE at `8866cee`, PR #47 comment 7366332344), archive this change in a document-only commit.
