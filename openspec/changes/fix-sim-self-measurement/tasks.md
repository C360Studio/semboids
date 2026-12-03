## 1. Approval

- [ ] 1.1 Hold: OPEN-Q proposal awaits owner approval. The owner (or, under hold-my-beer, a judge) approves `proposal.md` and `design.md` at the digest `task spec:queue` prints, ruling D1–D5. Q1 and Q2 were ruled by the design judge (PR #40, 2026-12-03).

## 2. Missed-tick detection (D1)

- [ ] 2.1 Add a tick-window type fed explicit timestamps: dropped ticks from wall-clock gaps (`g ≥ 1.5` periods counts `round(g) − 1`), tick-bounded rate windows of `W = max(1 s, 3p)`, and a stall check `now − last > W`. Premise: `internal/sim/component.go:578` ticker drops ticks; `component.go:173-175` accepts any positive `tick_hz`. Check: table test with hand-derived literals (exact 30 Hz; one 3-period gap = 2 dropped; half speed = 15 Hz; 0.5 Hz punctual ticks 0/2/4/6 s = 0.5 Hz and healthy at 7 s; 0.5 Hz with no tick after 6 s degraded at 12.1 s); mutation check reports `detection`.
- [ ] 2.2 Feed it from `run` (`component.go:586`); report measured values from `Health()` (`component.go:429-446`, `Status: "degraded"` under 95% or no tick for longer than `W`) and `DataFlow()` (`component.go:448-460`, measured frame rate). Check: a component test drives a loop slower than its target and sees `Healthy: false`.
- [ ] 2.3 Register `boids_physics_ticks_total`, `boids_physics_missed_ticks_total` and `boids_physics_tick_rate_hz` beside `newLifecycleMetrics` (`component.go:235`); nil registry no-ops. Check: unit test reads the counters from a test registry.

## 3. Sweep verdict (D2)

- [ ] 3.1 Read the tick counters in `summarize` (`cmd/sweep/main.go:435-496`), require both rates at 95% for `ValidWindow` (`main.go:494`), treat an absent counter as invalid, add `sim_tick_hz` and `missed_ticks` to the summary. Check: table test over `summarize` with literal scrapes (healthy, starved sim, starved egress, counter absent).
- [ ] 3.2 Exit 3 after printing on an invalid window (`main.go:113-118`). Check: test of the exit decision; `task sweep` help text names the exit code.

## 4. Remove `expired` (D3)

- [ ] 4.1 Drop `PhaseExpired` and its edge (`internal/boidgraph/lifecycle.go:24-36,73`). Check: `internal/boidgraph/lifecycle_test.go` asserts the two-phase workflow; `go build ./...`.

## 5. Population ceiling (D4)

- [ ] 5.1 Add `max_boids` (default 1000, Q1) to `Config` (`internal/sim/component.go:38-60`) and its schema; reject `boids > max_boids`. Check: config test.
- [ ] 5.2 Trim `stageSpawn` (`internal/sim/population.go:24-31`) to the ceiling counting live, staged and in-flight boids; the loop records the live count in `applyPopulation` (`component.go:671-683`). Check: reference-model property test over random spawn/drain/apply histories (`testing/quick` or `testing.F`): population never exceeds the ceiling and refused equals requested minus applied; mutation check reports `detection`.
- [ ] 5.3 Count refused boids in `boids_lifecycle_spawns_refused_total`; replace the `churnCap` comment (`internal/sim/lifecycle.go:308-310`). Check: unit test.
- [ ] 5.4 `SpawnBoids` returns the admitted count (`internal/api/controls.go:19`, `internal/api/service.go:56`); `handleSpawn` (`service.go:267-287`) answers 200 `{"requested","admitted","refused"}`. Check: handler test with a fake sim admitting 10 of 50 and 0 of 50, literal expected bodies.

## 6. Follow-up, verification and close

- [x] 6.1 File the flock-wide-measures issue (Q2): #41, unplaced, linked from #33.
- [ ] 6.2 `task verify` passes; `task test:spec` resolves every new test's `// spec:`.
- [ ] 6.3 Archive this change after the approving review record.
