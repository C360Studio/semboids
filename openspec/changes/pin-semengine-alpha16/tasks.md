## 1. Approval

- [ ] 1.1 Owner or judge approves `proposal.md` and `design.md` together.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Engine bump and adaptations (one commit; none builds or boots alone)

- [ ] 2.1 `go get github.com/c360studio/semengine@v0.1.0-alpha.16` and `go mod tidy`. Premise: `go.mod:6` pins
  alpha.11. Check: `go list -m github.com/c360studio/semengine` prints alpha.16; a second `go mod tidy` leaves
  `git diff --exit-code go.mod go.sum` clean.
- [ ] 2.2 D2: `tickMeter.health` returns `component.HealthState` with `HealthRunning`/`HealthDegraded`, and
  `Health()` starts from `HealthStopped`. Premise: `internal/sim/tickrate.go:87-100`, `component.go:473,484`.
  Check: `go build ./...`. The existing word tests (`tickrate_test.go:83,107,140`) pass unchanged. `task
  mutate:check` (or `go test -overlay`) on a swapped `HealthDegraded`→`HealthRunning` is reported as detection.
- [ ] 2.3 D1: delete `ports.outputs` from `graph-ingest` and `graph-index` in `configs/flock.json`, keeping the
  inputs. Premise: `configs/flock.json:195-203,292-321`. Check: `TestShippedFlowConfigPassesTheStrictDecoders`
  fails before this edit, naming both refusals, and passes after.
- [ ] 2.4 D1: drop the same `outputs` blocks from the 8 integration fixtures named in design Context. Check: `rg
  kv-write --glob '*.go'` is empty; `go test -race -tags=integration ./...` is green.

## 3. Current-pin docs (separate docs commit)

- [ ] 3.1 D4: `README.md:53` and `docs/migration/README.md:4` name alpha.16 as the current pin, say the
  qualification ran on alpha.11, and link ADR-002. Check: `rg 'alpha\.11'` outside ADR-002, the qualification
  tree, `openspec/changes/archive/` and `cmd/sweep/main_test.go:129` returns nothing.

## 4. Verify

- [ ] 4.1 `task verify` is green (Go, UI, Governance lanes).
- [ ] 4.2 `task dev` boots the shipped `configs/flock.json` on a fresh `task dev:nats:start` broker. The flock
  renders, the graph pane shows boids with community colors, and the logs show graph-ingest and graph-index
  started with no refusal. Record what was observed in the PR.
- [ ] 4.3 The PR body carries `implemented-by:` and offers workload re-qualification as an owner follow-up.

## 5. Close

- [ ] 5.1 After the approving review record, archive this change in a document-only commit.
