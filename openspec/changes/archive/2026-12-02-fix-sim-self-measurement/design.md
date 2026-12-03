# Design: The Simulator Measures Itself

Drafted by claude (opus, high) as the developer run on #33, read at `1fbc86a`. Track: `design` (adds spec
Requirements and touches four capabilities).

## Context

- `Health()` returns `Healthy: c.started` and `Status: "running"` (`internal/sim/component.go:429-446`).
- `DataFlow()` returns `config.TickHz` as `MessagesPerSecond` and discards the counter (`_ = c.frames`,
  `component.go:448-460`); `frames` is incremented after each successful publish (`component.go:631-633`).
- The loop runs on `time.NewTicker` (`component.go:578`), which "will adjust the time interval or drop ticks to make
  up for slow receivers" (`go doc time.NewTicker`). Frames carry `engine.TickCount()` (`component.go:618`,
  `internal/flock/engine.go:131`), which counts processed ticks, so a dropped tick leaves no gap in frame numbers:
  qualification's `missing_ticks` (`scripts/qualification/load.py:391`) counts lost frames, not dropped ticks.
- The substrate publishes every component's `Health()` on `health.component.<name>`
  (semstreams `service/component_manager.go:1498-1524`), so a measured health is stored where others can read it.
- The sweep counts frames on egress (`cmd/sweep/main.go:82-84`), sets `ValidWindow` at 95% of target
  (`main.go:494`), labels it (`main.go:505`), prints, and returns `nil` (`main.go:113-118`). `task sweep` passes
  `-json` (`Taskfile.yml:114-119`).
- `PhaseExpired` is declared, given an edge and registered (`internal/boidgraph/lifecycle.go:24-36,73`); `git log -S
  PhaseExpired` shows it added in `fd896e1` and nothing writing it since.
- `runChurn` cites a `churnCap` (`internal/sim/lifecycle.go:308-310`); `git log -S churnCap` shows only the comment.
  `stageSpawn` adds any `n > 0` (`internal/sim/population.go:24-31`); the API stages any `n`
  (`internal/api/service.go:267-285`) and answers `{"spawned": N}` from the request (`service.go:286`); the only
  caller, the UI, reads only the status (`ui/src/routes/+page.svelte:65-70`).
- `tick_hz` accepts any positive value (`internal/sim/component.go:173-175` defaults only `<= 0`).

## Goals / Non-Goals

Goals: a slow or dropped tick is visible in health, data flow and metrics; a starved sweep window stops the caller;
the two half-built bounds are finished or removed. Non-goals: flock-wide measures (split to #41), rules acting on any
of this, the SemEngine port.

## Decisions

### D1. How the loop detects a missed tick

- **A (recommended): wall-clock gap per tick, windows scaled to the period.** With period `p = 1/tick_hz`, let
  `W = max(1 s, 3p)`. Each tick compares `now` with the previous tick; a gap of `g` periods with `g ≥ 1.5` counts
  `round(g) − 1` dropped ticks. A rate window opens on a tick and closes on the first tick at least `W` later, so
  it always spans at least one interval: rate = intervals ÷ elapsed. `Health()` is unhealthy
  (`Status: "degraded"`) when the last window's rate is under 95% of `tick_hz` or no tick has run for longer than
  `W`. At 30 Hz `W` is 1 s; at 0.5 Hz it is 6 s. Worked example at 0.5 Hz: punctual ticks at 0, 2, 4, 6 s close a
  window at 6 s with 3 ÷ 6 = 0.5 Hz, and a health read at 7 s (1 s since a tick) is healthy; if no tick follows the
  one at 6 s, a read at 12.1 s (6.1 s > `W`) is degraded. Exposed as `boids_physics_ticks_total`,
  `boids_physics_missed_ticks_total` and `boids_physics_tick_rate_hz`; `DataFlow()` reports the window's measured
  frame rate. Cost: one subtraction and two atomic adds per tick; blast radius `internal/sim`.
  Why `3p` and not `1.5p` for the stall: at 30 Hz, 50 ms would flip health on any GC pause; a dropped tick is still
  counted at `1.5p` when the next tick arrives.
- **B: tick work duration against the budget.** Explains *why* (work overran) but misses drops caused outside the
  tick (GC, scheduler), and still needs A to say how many ticks were lost.
- **C: leave it to external observers.** Status quo; the sim stays unable to say it is behind.
- Adopter seam: anything reading `health.component.sim` sees `healthy: false` during a slow window, where it saw
  `true` before. Doing nothing elsewhere is safe; nothing in the repository restarts on health.

### D2. Where the sweep's verdict goes

- **A (recommended): sim-owned measurement, sweep exits non-zero.** The sweep reads the D1 counters from its two
  scrapes and requires both the sim's tick rate and the egress frame rate at 95%; a missing counter makes the window
  invalid, not valid (migration-qualification: unknown is never a pass). It prints the summary and JSON as now, then
  exits 3. Cost: ~30 lines in `cmd/sweep`. The measurement lives in the sim (D1), where every reader sees it.
- **B: publish the verdict on a NATS subject.** Lets a rule react, but couples a test tool to the substrate during
  the port and no consumer exists yet.
- **C: write a JSON-lines file and keep exit 0.** Stores it but nothing acts on it.
- Adopter seam: `task sweep` fails on a starved window; a campaign loop that ignored the exit code keeps going.

### D3. The `expired` phase

- **A (recommended): remove it.** Two phases, `active → culled`. No code writes `expired`, so no retained entity
  holds it; the port re-declares the workflow, so less to carry. Re-adding is one phase and one edge.
- **B: finish it as a boid age limit.** A new feature (age tracking, a sim-side lifecycle transition, reclaim of
  expired boids) that no requirement asks for, and a second writer of lifecycle phases.
- Adopter seam: none outside this repository; the workflow is registered by `cmd/semboids`.

### D4. The churn and spawn ceiling

- **A (recommended): a `max_boids` ceiling, default 1000 (Q1, ruled).** `stageSpawn` trims a wave to
  `max_boids − live − staged − in-flight` and counts refused boids in `boids_lifecycle_spawns_refused_total`; the
  loop records the live count when it applies a drain, under the same mutex, so the bound is exact. A seed
  population above the ceiling fails configuration. Cost: ~40 lines; blast radius `internal/sim`.
- **B: remove the comment and mark a `// shortcut:`.** Smallest, but a churn run can still grow the flock until
  physics starves, and D1 would then only report the damage.
- **C: ceiling with default 0 (unbounded).** Keeps today's behavior unless configured, so the bound is still absent
  by default.
- Adopter seam: a sweep that offered more than 1000 boids now sees the refused counter rise and must raise
  `max_boids` to restore the old load; offered and applied load stay distinguishable.

### D5. What the spawn endpoint answers under the ceiling

- **A (recommended): always 200 with three counts.** `SpawnBoids` returns how many it admitted; the response is
  `{"requested": N, "admitted": A, "refused": N − A}`. At 990 live, `{"n": 50}` answers 50 / 10 / 40; at 1000
  live it answers 50 / 0 / 50, still 200. `admitted` means staged into physics; graph creation follows as today.
  The `spawned` key goes. Cost: an `int` return on `SpawnBoids` (`internal/api/controls.go:19`,
  `service.go:56`) and the handler; churn ignores the return. Refusals are counted once, in the sim.
- **B: 409 when nothing is admitted.** The UI would show an error, but callers parse two shapes for one cause.
- **C: all-or-nothing waves.** Simpler to read, but a churn wave of 5 at 998 live is refused forever.
- Adopter seam: a script that read `spawned` breaks loudly (missing key); none exists in this repository.

## Risks / Trade-offs

- Health flaps once per window near 95%: accepted; it is a reading, not a restart trigger.
- A stall shorter than `W` shows in health only once the next tick lands (as missed ticks and a low rate).
- 1000 boids is a judgement: it is 5× the default population and 2× the benchmarked 500 (`flock-physics`).

## Migration Plan

No data migration: `expired` was never written. Qualification (#30) runs both arms from this main.

## Open Questions

None open; the approval ruling (PR #40, 2026-12-03T00:14:17Z) asked for D1's period scaling and D5. Both
questions were ruled by the judge ruling on PR #40 (codex gpt-6.2-astra, high; https://github.com/C360Studio/semboids/pull/40#issuecomment-7362883889) on 2026-12-03:

- Q1 (closed): ceiling default is 1000. 2000 lacks evidence a baseline campaign needs it; 0 leaves the unbounded
  path open by default. It is an operating limit, not a measured capacity claim.
- Q2 (closed): item 3 (flock-wide measures) is split to #41, filed unplaced and linked from #33.
