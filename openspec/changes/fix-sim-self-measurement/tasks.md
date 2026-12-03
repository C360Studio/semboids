## 1. Approval

- [x] 1.1 The judge approved the recommended options for D1–D5 in the proposal and design at `sha256:975a3431cadc`.

## 2. Missed-tick detection (D1)

- [x] 2.1 Add a tick-window type fed explicit timestamps: dropped ticks from wall-clock gaps (`g ≥ 1.5` periods counts `round(g) − 1`), tick-bounded rate windows of `W = max(1 s, 3p)`, and a stall check `now − last > W`. Premise: `internal/sim/component.go:578` ticker drops ticks; `component.go:173-175` accepts any positive `tick_hz`. Check: table test with hand-derived literals (exact 30 Hz; one 3-period gap = 2 dropped; half speed = 15 Hz; 0.5 Hz punctual ticks 0/2/4/6 s = 0.5 Hz and healthy at 7 s; 0.5 Hz with no tick after 6 s degraded at 12.1 s); mutation check reports `detection`.
- [x] 2.2 Feed it from `run` (`component.go:586`); report measured values from `Health()` (`component.go:429-446`, `Status: "degraded"` under 95% or no tick for longer than `W`) and `DataFlow()` (`component.go:448-460`, measured frame rate). Check: a component test drives a loop slower than its target and sees `Healthy: false`.
- [x] 2.3 Register `boids_physics_ticks_total`, `boids_physics_missed_ticks_total` and `boids_physics_tick_rate_hz` beside `newLifecycleMetrics` (`component.go:235`); nil registry no-ops. Check: unit test reads the counters from a test registry.

## 3. Sweep verdict (D2)

- [x] 3.1 Read the tick counters in `summarize` (`cmd/sweep/main.go:435-496`), require both rates at 95% for `ValidWindow` (`main.go:494`), treat an absent counter as invalid, add `sim_tick_hz` and `missed_ticks` to the summary. Check: table test over `summarize` with literal scrapes (healthy, starved sim, starved egress, counter absent).
- [x] 3.2 Exit 3 after printing on an invalid window (`main.go:113-118`). Check: test of the exit decision; `task sweep` help text names the exit code.

## 4. Remove `expired` (D3)

- [x] 4.1 Drop `PhaseExpired` and its edge (`internal/boidgraph/lifecycle.go:24-36,73`). Check: `internal/boidgraph/lifecycle_test.go` asserts the two-phase workflow; `go build ./...`.

## 5. Population ceiling (D4)

- [x] 5.1 Add `max_boids` (default 1000, Q1) to `Config` (`internal/sim/component.go:38-60`) and its schema; reject `boids > max_boids`. Check: config test.
- [x] 5.2 Trim `stageSpawn` (`internal/sim/population.go:24-31`) to the ceiling counting live, staged and in-flight boids; the loop records the live count in `applyPopulation` (`component.go:671-683`). Check: reference-model property test over random spawn/drain/apply histories (`testing/quick` or `testing.F`): population never exceeds the ceiling and refused equals requested minus applied; mutation check reports `detection`.
- [x] 5.3 Count refused boids in `boids_lifecycle_spawns_refused_total`; replace the `churnCap` comment (`internal/sim/lifecycle.go:308-310`). Check: unit test.
- [x] 5.4 `SpawnBoids` returns the admitted count (`internal/api/controls.go:19`, `internal/api/service.go:56`); `handleSpawn` (`service.go:267-287`) answers 200 `{"requested","admitted","refused"}`. Check: handler test with a fake sim admitting 10 of 50 and 0 of 50, literal expected bodies.

## 7. Review round 1 (REQUEST CHANGES at `38d7b3b`, codex gpt-6.2-astra high)

- [x] 7.1 Sweep rejects a nonpositive `-tick-hz` before subscribing or setting the dial, and every valid window requires the tick counter (`cmd/sweep/main.go` `validate`, `summarize`). Check: `TestNonpositiveTargetIsNeverValid` (0 and −30, empty and full-speed evidence); mutation `detection` ×2.
- [x] 7.2 The tick meter anchors gaps and the first rate window at the first delivered tick; `begin` keeps only the pre-first-tick stall deadline (`internal/sim/tickrate.go`). Check: `TestTickMeterIgnoresStartupDelay` (100 ms startup delay then punctual ticks = 0 dropped, rate 30, later 3-period gap = 2); mutation `detection` ×2.
- [x] 7.3 `task sweep` runs the built binary instead of `go run`; `task -x sweep` passes status 3 through, plain `task sweep` fails nonzero (Task maps failures to 201), as its description says. Check: `TestBuiltBinaryExitsThreeOnInvalidWindow` (integration: built binary, real broker, starved window = exit 3; `-tick-hz 0` = exit 1 with no dial PUT); cp + SHA-256 mutant `return 1` = `detection`.

## 6. Follow-up, verification and close

- [x] 6.1 File the flock-wide-measures issue (Q2): #41, unplaced, linked from #33.
- [ ] 6.2 `task verify` passes; `task test:spec` resolves every new test's `// spec:`.
- [ ] 6.3 Archive this change after the approving review record.
