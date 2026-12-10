# SemBoids

A classic [Reynolds boids](https://www.red3d.com/cwr/boids/) simulator for the
C360 `sem*` family — a celebration of simple-yet-detailed over complex: three
steering rules (separation, cohesion, alignment) producing emergent flocking.

![SemBoids split screen: flock and its live graph](docs/images/graph-pane-demo.png)

Built on [SemEngine](https://github.com/c360studio/semengine). Physics runs
in-process at 30Hz; the substrate does what it's good at — **rule-driven zone
steering** (boids flee predator zones, pool at food, drift in wind — each a
SemEngine JSON rule you can toggle live from the UI), zones as graph
entities, live graph snapshots at a tunable cadence feeding a sigma.js pane
where flocks grouped from the applied neighbor links color the nodes, and websocket egress to the
split-screen UI. Boids are also born and reclaimed **through the graph** — a
predator-cull rule decides existence and a spawn/churn dial is a second load
axis.

SemBoids is also a calibrated load generator: the graph-ingest cadence is a
dial we crank to profile SemEngine under a fast-moving graph (pprof +
Prometheus). Substrate findings are filed upstream. Perf reports under
[docs/perf/](docs/perf/) each name the substrate they were measured on.

## Quick start

One command — starts NATS, the backend, and the UI, then opens the demo:

```bash
task demo
```

Then open <http://localhost:5173>; Ctrl-C stops the backend and UI. Needs
[Task](https://taskfile.dev/installation/), Docker, Go 1.26+, and Node 22+ (it
installs UI deps on first run). Don't have Task? Run the script directly — it's
plain bash: `bash scripts/demo.sh`. The demo runs an **isolated** NATS on :24222
(container `semboids-demo-nats`) so it never collides with a sibling sem\* stack
on :4222.

Or run the pieces yourself (three terminals):

```bash
task dev:nats:start                  # NATS 2.12 with JetStream on :4222
task dev:backend                     # backend: API :8080, frames :8081, metrics :9090
cd ui && npm install && npm run dev  # UI on http://localhost:5173
```

Flags: `--boids N --tick-hz HZ --seed N` override the config;
`--debug` enables pprof on :6060. Metrics on :9090, API on :8080,
frame stream on :8081/ws.

## Status

SemBoids runs on SemEngine `v0.1.0-alpha.16`
([ADR-002](docs/adr/002-semengine-substrate.md)). The port was qualified as a
whole workload on `v0.1.0-alpha.11` before the cutover
([report](docs/migration/semengine-port/qualification/README.md)); the move to
alpha.16 (#60) was not re-qualified. Running
the SemEngine build needs a fresh dev broker once — see ADR-002.

What the demo does today:

- **Zone steering** (`add-zone-steering`): predator/food/wind zones live as
  graph entities via graph-ingest; the sim publishes edge-triggered transition
  events, and six expression rules translate them into TTL'd steering
  modifiers applied inside the physics force budget, with live rule toggles
  in the UI.
- **Split screen**: Canvas 2D flock on the left, the substrate's own graph on
  the right (sigma.js at real positions, flocks colored from applied
  `flock.neighbor.of` links, a runtime load dial).
- **Load dial** (`load-dial`): the snapshot publisher batches a whole snapshot
  as one async publish; JetStream consumer-lag and end-to-end ingest-latency
  metrics on :9090 and a `task sweep` harness make the attribution
  reproducible.
- **Lifecycle population** (`add-lifecycle-population`,
  `parallel-lifecycle-drain`): boids are lifecycle participants under one
  `flock.boid` workflow. A predator-zone overstay emits a `lingered` fact, the
  `predator-cull` rule transitions the boid to `culled`, and the sim reclaims
  it with a fenced graph delete — the boid dies *through the graph*.
  `POST /boids/population/spawn` and a `churn-hz` dial add a create/delete
  load axis, drained off the physics loop by a bounded worker pool.

Architecture is fixed in
[ADR-001](docs/adr/001-hybrid-physics-substrate-split.md); work proceeds
through [OpenSpec](openspec/README.md) changes. Earlier history, including the
upstream findings filed while SemBoids ran on its previous substrate, is in
[docs/migration/](docs/migration/README.md).

## Development

See [CLAUDE.md](CLAUDE.md) for architecture, conventions, and common tasks.
`task check` before pushing; `task check:push` mirrors CI.
