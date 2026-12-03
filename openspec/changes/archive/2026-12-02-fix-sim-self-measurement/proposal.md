# Proposal: The Simulator Measures Itself

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:975a3431cadc

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- When the physics loop falls behind, the simulator reports itself unhealthy and counts every tick it skipped, so a
  half-speed run no longer looks like a full-speed one on the health page, the metrics page or the dashboard.
- When a sweep window ran with the physics loop below speed, the sweep command fails instead of printing a result, so
  a campaign script stops rather than recording a melt point from a starved run.
- When boids would age out, nothing happens: the unused "expired" end state is removed, and boids leave the flock only
  by being culled, as today.
- When spawn requests or the churn dial would push the flock past a ceiling (1000 boids unless configured), the extra
  boids are not added and a counter says how many were refused, so a load run cannot grow the flock without limit.
- When you ask for a spawn wave, the answer says how many boids you asked for, how many were added and how many
  were refused, and a fully refused wave is still a normal answer rather than an error.
- Health waits in proportion to the tick rate: a slow-ticking simulator is judged over several of its own ticks, so a
  punctual slow loop stays healthy and a stalled one is flagged.

## Why

SemBoids is a load generator, so its own measurements are its main result (#33). Today a slow or skipped tick is
invisible: health says "running" and the data-flow rate is the configured rate, whatever the loop achieves. The
sweep notices a starved window but only prints it. Two bounds are named and never built. #33 sits in milestone 1 so
the measuring is fixed before qualification (#30) measures.

## What Changes

- The tick loop measures its achieved tick rate and the ticks the ticker dropped over windows scaled to the tick
  period; `Health()` and `DataFlow()` report measured values, and three Prometheus series expose them.
- The sweep reads the simulator's own tick counters alongside the frames it observes, and exits non-zero on an
  invalid window after printing the summary.
- The boid workflow keeps two phases, `active → culled`.
- A `max_boids` configuration ceiling bounds spawn waves and churn; refused boids are counted, and the spawn
  endpoint answers requested, admitted and refused counts.
- Specs: `flock-physics` (ADDED), `ingest-telemetry` (MODIFIED), `boid-lifecycle` (MODIFIED), `population-control`
  (ADDED, MODIFIED: spawn and churn).

## Physics hot path

Touched: each tick compares its wall-clock time to the previous tick's and updates in-process counters and the
population count. It stays off NATS, rules, lifecycle and graph-ingest; the substrate already publishes `Health()`.

## Non-goals

- Flock-wide measures (cohesion, order, population against target), item 3 of #33: split to #41 by the design ruling.
- Rules that react to the tick rate or the ceiling; a deadline timer (C360Studio/semengine#703).
- Any SemStreams or SemEngine dependency change. No substrate gap found, so no upstream issue to file.

Closes #33 (items 1, 2 and 4; item 3 is #41).
