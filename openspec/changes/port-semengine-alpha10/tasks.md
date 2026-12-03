## 1. Approval

- [ ] 1.1 Owner or judge approves `proposal.md` and `design.md` together, after Q1 is ruled.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Baseline and branch

- [ ] 2.1 Per Q1 (ruled (a)), once the owner has cut `semengine-port` with CI on it, retarget PR #47 there. Check: `gh pr view 47 --json baseRefName`.
- [ ] 2.2 At the base commit, record passing tests by package and full name for `go test -race -count=1 -json ./...`
  and the same with `-tags=integration`, `TZ=UTC` (method of `archive/2026-12-02-add-consumer-nats-fixture` task 2.1).
  Check: totals and commit quoted in the PR body.

## 3. Swap (one commit with 4)

- [ ] 3.1 `go.mod`: `github.com/c360studio/semengine v0.1.0-alpha.10`, `go 1.26.11`, `nats.go v1.55.0`,
  `client_golang v1.25.0`; rename every import; `go mod tidy`. Check: `go list -deps -tags 'integration qualification'
  ./... | grep -c semstreams` prints 0.
- [ ] 3.2 Compile fixes from `docs/migration/semengine-port/compile-evidence.txt` layers 1-3: `metric.RegisterOrGet`
  using the returned collector (`internal/boidgraph/metrics.go:47-150`, `internal/api/graphstream_metrics.go:44,52`,
  `internal/sim/lifecycle.go:350-361`); `UnmarshalEntityState(key, …)` (`internal/api/graphstream_decode.go:32`);
  `component.Metadata` uses (`internal/sim/component.go:370`); drop the nil option (`internal/api/service.go:92`).
  Check: `go build ./...`.

## 4. Composition root

- [ ] 4.1 D1: rewrite `internal/api/graphstream_views.go:90-170` around `Run`. Check: the existing tests in
  `internal/api/graphstream_lifecycle_test.go` pass; new tests with a fake `WatcherSource` (literal oracles: open
  count, published pointer, Stop result) cover the three D1 cases and the stop timeout; mutation check on the
  `ErrWatcherLost` branch reports `detection`.
- [ ] 4.2 D2/D3: sim factory closing over the manager (`internal/sim/factory.go`, `component.go:284-286`);
  `componentregistry` registers directly, binds `SimControl`, drops `rule` (D4) and `api.RuleControl` binding.
  Check: `componentregistry` test asserts the registered factory names (literal list, no `rule-processor`) and that a
  sim built from the registry calls a fake spawner; mutation check reports `detection`.
- [ ] 4.3 D6 in `cmd/semboids/main.go`: manager built before the registry, `MaybeStartPProf(…, logger)` with
  `Shutdown`, `configManager.Stop(ctx)`, no `LifecycleManager` field. Check: `go vet ./cmd/...`; the four
  `cmd/semboids/lifecycle_test.go` tests pass.

## 5. Tests

- [ ] 5.1 Fixtures: `types.PlatformMeta`, `Register` for `GetFactory` helpers, `types.Type` in payload tests,
  `semengine.graph.mutation` in every test config that declares `graph_mutations` (8 files). Check: `go vet -tags=integration ./...`.
- [ ] 5.2 D5: delete LPA tests that cannot compile; skip with `t.Skip("port: restored by #<n>")` each test that fails
  only for #25, #26 or #29 scope. Check: the PR body lists each by full name and owner issue.
- [ ] 5.3 `// spec:` on every new or changed test. Check: `task test:spec`.

## 6. Verification

- [ ] 6.1 `task check:push` and `TZ=UTC task verify` pass on the head. Check: outputs quoted in the PR body.
- [ ] 6.2 Compare 2.2 to the head by name: every baseline pass passes, is listed in 5.2, or the PR explains it.

## 7. Close

- [ ] 7.1 After the approving review record, archive this change in a document-only commit.
