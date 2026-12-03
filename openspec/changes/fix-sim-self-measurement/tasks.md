## 1. Approval

- [ ] 1.1 Hold: OPEN-Q proposal awaits owner approval. The owner (or, under hold-my-beer, a judge) approves `proposal.md` and `design.md` at the digest `task spec:queue` prints, ruling D1–D4. Q1 and Q2 were ruled by the design judge (PR #40, 2026-12-03).

## 2. Missed-tick detection (D1)

- [ ] 2.1 Add a test-owned tick-window type fed explicit timestamps: dropped ticks from wall-clock gaps (`g ≥ 1.5` intervals counts `round(g) − 1`) and a one-second achieved rate. Premise: `internal/sim/component.go:578` ticker drops ticks. Check: table test with hand-derived literals (exact 30 Hz, one 3-interval gap = 2 dropped, half speed = 15 Hz); mutation check reports `detection`.
- [ ] 2.2 Feed it from `run` (`component.go:586`); report measured values from `Health()` (`component.go:429-446`, `Status: "degraded"` under 95% or no tick for 1 s) and `DataFlow()` (`component.go:448-460`, measured frame rate). Check: a component test drives a loop slower than its target and sees `Healthy: false`.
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

## 6. Follow-up, verification and close

- [x] 6.1 File the flock-wide-measures issue (Q2): #41, unplaced, linked from #33.
- [ ] 6.2 `task verify` passes; `task test:spec` resolves every new test's `// spec:`.
- [ ] 6.3 Archive this change after the approving review record.
