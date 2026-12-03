# Proposal: Flock Colors From Applied Neighbor Relationships

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:7ce1d314044e

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- When the graph pane's stream sends a batch, it works out which boids form a flock from the neighbor links that
  connection has been sent, so each open browser tab does its own small grouping and colors match exactly what that
  tab shows.
- When boids are linked to each other through any chain of neighbors, they count as one flock; a lone boid or a pair
  stays gray, as small groups did before.
- When a new flock appears, the pane gives it a color no other live flock is using and keeps that color while the
  flock lasts; when two flocks merge, one of their two colors carries on. Past eight flocks at once, colors may repeat.

## Why

SemEngine has no label propagation, and its graph-clustering puts every boid in one group by ID prefix, so the graph
pane cannot color flocks today (#19). The owner ruled on #19 (2026-11-22) that SemBoids derives flocks itself from
the applied graph state the pane already reads, and stops composing graph-clustering.

## What Changes

- The graph stream groups boids from their applied neighbor lists at each flush and sends the same
  entity → flock map it sends today; the COMMUNITY_INDEX view and its decoder go (design D1, D2).
- The UI assigns each live flock its own palette color and keeps it (D3); help text and legend say how flocks are
  found.
- graph-clustering leaves `configs/flock.json`, the component registry, the qualification load script and the docs.
- `TestLPADistinguishesDisjointFlocks` is replaced by a test of the grouping over real graph-ingest output;
  `TestDebugDumpOutgoingIndex`, a diagnostic that needed graph-clustering, is deleted.
- Specs: `flock-communities` gains one requirement, changes two and drops two; `graph-pane` gains one and changes two.

Physics hot path: untouched. The grouping runs on the read side and adds no NATS traffic.

## Non-goals

graph-index stays (its write load is measured). Neighbor retraction (#26). Strict configuration keys (#25). The
browser check and `migration-qualification` wording (#30). Historical `docs/perf` and `docs/migration` evidence.

No SemEngine issue to file: the engine owner ruled flock grouping is simulation-domain logic.

Closes #27.
