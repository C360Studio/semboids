## 1. Approval

- [x] 1.1 Owner or judge approves `proposal.md` and `design.md` together.

## 2. Engine bump and adaptations (one commit; none builds or boots alone)

- [x] 2.1 `go get github.com/c360studio/semengine@v0.1.0-alpha.16` and `go mod tidy`. Premise: `go.mod:6` pins
  alpha.11. Check: `go list -m github.com/c360studio/semengine` prints alpha.16; a second `go mod tidy` leaves
  `git diff --exit-code go.mod go.sum` clean.
  Done: `f2a53cc`; `go list -m` prints `v0.1.0-alpha.16`; the post-commit `go mod tidy` left go.mod/go.sum clean.
- [x] 2.2 D2: `tickMeter.health` returns `component.HealthState` with `HealthRunning`/`HealthDegraded`, and
  `Health()` starts from `HealthStopped`. Premise: `internal/sim/tickrate.go:87-100`, `component.go:473,484`.
  Check: `go build ./...`. The existing word tests (`tickrate_test.go:83,107,140`) pass unchanged. `task
  mutate:check` (or `go test -overlay`) on a swapped `HealthDegraded`→`HealthRunning` is reported as detection.
  Done: `f2a53cc`; build and the word tests pass. `ateam mutate` on `TestTickMeterRateAndHealth`: 3/3
  `detection` (stale-window `HealthDegraded`→`HealthRunning` at `tickrate_test.go:141`, rate branch at `:108`,
  `HealthRunning`→`HealthDegraded` at `:84`); `tickrate.go` SHA-256 unchanged after. The pre-start
  `HealthStopped` word is a `survivor` (no test reads an unstarted `Health()`; its behaviour did not change).
- [x] 2.3 D1: delete `ports.outputs` from `graph-ingest` and `graph-index` in `configs/flock.json`, keeping the
  inputs. Premise: `configs/flock.json:195-203,292-321`. Check: `TestShippedFlowConfigPassesTheStrictDecoders`
  fails before this edit, naming both refusals, and passes after.
  Done: `f2a53cc`; before the edit it reported `graph-index` and `graph-ingest` `remove ports.outputs`; after, `ok`.
- [x] 2.4 D1: drop the same `outputs` blocks from the 8 integration fixtures named in design Context. Check: `rg
  kv-write --glob '*.go'` is empty; `go test -race -tags=integration ./...` is green.
  Done: `f2a53cc`; no `kv-write` in any `.go` file; vet (plain and integration) and race+integration green.

## 3. Current-pin docs (separate docs commit)

- [x] 3.1 D4: `README.md:53` and `docs/migration/README.md:4` name alpha.16 as the current pin, say the
  qualification ran on alpha.11, and link ADR-002. Check: `rg 'alpha\.11'` outside ADR-002, the qualification
  tree, `openspec/changes/archive/` and `cmd/sweep/main_test.go:129` returns nothing.
  Done: the docs commit. Remaining hits are intended: the new "qualified on alpha.11" wording
  (`README.md:55`, `docs/migration/README.md:4`), the historical qualification row (`docs/migration/README.md:11`)
  and `scripts/qualification/test_review_guards.py:112,139`, a historical oracle for the retired qualification
  tooling.

## 4. Verify

- [x] 4.1 `task verify` is green (Go, UI, Governance lanes).
  Done: at `64d5dd9`, "validate: all Repository CI lanes passed (Go, UI, Governance)" (after `npm --prefix ui ci`).
- [x] 4.2 `task dev` boots the shipped `configs/flock.json` on a fresh `task dev:nats:start` broker. The flock
  renders, the graph pane shows boids with community colors, and the logs show graph-ingest and graph-index
  started with no refusal. Record what was observed in the PR.
  Done: at `64d5dd9`, on a throwaway fresh `nats:2.12-alpine -js` container on :4223 instead of the
  `semboids-nats` dev broker, which was left untouched (`SEMBOIDS_NATS_URLS`, the binary from `go build ./cmd/semboids`
  with `--config configs/flock.json --debug`, and `npm run dev`). Composition validated with 0 errors and 8
  `optional_index_unwatched` warnings (semengine#886). All 5 components started. The log had no ERROR. All 5
  sub-statuses on `/components/health` were healthy, at a tick rate of 30.0 Hz. Graph-ingest and graph-index
  bootstrap were complete, with staleness at 0.012 s and 0.504 s while readiness read `building`. That is the
  #871 shape the gauge replaces. The browser at :5173 showed 200 boids flocking and the graph pane colored by
  community.
- [x] 4.3 The PR body carries `implemented-by:` and offers workload re-qualification as an owner follow-up.
  Done: PR #61 body.

## 5. Close

- [x] 5.1 After the approving review record, archive this change in a document-only commit.
  Done: after the APPROVE record by codex (gpt-6.2-astra, high) at `3d6f331`.
