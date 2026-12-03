## Context

Ruled in #19 (option 1, 2026-11-22): SemBoids groups boids into flocks from the applied neighbor relationships the
graph pane already reads, and stops composing graph-clustering. All lines below were read on `caba006`.

- Read side today. `internal/api/graphstream_views.go:17` names `COMMUNITY_INDEX`; `:52-55` hold one view per bucket;
  `:112-119` supervise the community view. `internal/api/graphstream_decode.go:57-87` decodes level-0 member lists.
- Per-client bridge. `internal/api/graphstream.go:40-46` keeps only dirty entities, not the full state; `:70-78`
  seeds communities; `:102-117` folds community deltas; `:133-140` inverts members to entity → community at flush;
  `:207-225,265` attach the community view on every flush tick. The wire field `communities` (`:30`) maps entity ID to
  community ID and stays as it is.
- Neighbor source. `decodeBoidEntity` (`graphstream_decode.go:27-59`) already gives each boid its applied
  `flock.neighbor.of` list; that list is all the grouping needs.
- Composition. `componentregistry/register.go:39` registers graph-clustering ("removed by #27");
  `configs/flock.json:317-385` configures it with keys SemEngine now refuses (#19). `scripts/qualification/load.py:161`
  requires a `graph-clustering` component.
- UI. `ui/src/lib/stores/graph.svelte.ts:153-161` hashes a community ID onto 8 colors, so two flocks share a color one
  time in eight. `GraphCanvas.svelte:53-75` colors nodes from `stream.communities`.
- Tests set aside by #24 (PR #47): `TestLPADistinguishesDisjointFlocks`
  (`internal/boidgraph/clustering_spike_integration_test.go:138`) and `TestDebugDumpOutgoingIndex`
  (`internal/boidgraph/debug_index_integration_test.go:25`), both skipped.
- Docs naming LPA or graph-clustering: `AGENTS.md:36,49-50`, `README.md:14,66`, `openspec/project.md:52`,
  `ui/src/lib/components/HelpModal.svelte:66-67`, `internal/api/service.go:103`.

## Goals / Non-Goals

Goals: flock colors from applied neighbor relationships; two separate flocks show two colors and merge to one;
graph-clustering and COMMUNITY_INDEX leave the code, config and docs; the set-aside tests are replaced or removed.

Non-goals: graph-index stays (the sweep measures its write load, `cmd/sweep/main.go:476-553`); physics and the
publisher do not change; neighbor retraction is #26's; `migration-qualification` wording is #30's; historical
`docs/perf` and `docs/migration` evidence is not rewritten.

## Decisions

### D1. Where the grouping runs

- **A (recommended): in each client's bridge, at flush.** The bridge keeps the full entity → neighbors map it has
  been sent (snapshot plus deltas) and, when any entity changed, recomputes flocks and sends the map if it differs.
  Cost: one pass over boids and edges per changed flush per client, microseconds at 200 boids. Blast radius:
  `graphstream.go` only; no new goroutine or lifecycle. Colors follow exactly what that client was sent.
  Forecloses nothing: a shared grouper can replace it later. Tagged `// shortcut:` with that upgrade trigger.
- **B: one shared grouper subscribed to the entity view.** Computed once for all clients, but adds a supervised
  goroutine, its own watcher-loss handling and a second consistency point between entity batches and assignments.

Adopter seam: none outside this repository; the wire format is unchanged, so an old UI still renders.

### D2. What counts as a flock

- **A (recommended): connected components** over neighbor relationships read in either direction, ignoring
  relationships to boids absent from the state; components under three boids stay unassigned (the old
  `min_community_size: 3`). Exact for "visibly separate flocks"; a single touching pair joins two flocks, which is
  what "merges when the flocks merge" asks for.
- **B: color every component, singletons included.** Stray boids then take palette colors and crowd out the flocks.
- **C: reimplement label propagation in SemBoids.** More code for splits nobody asked for; SemEngine's owner ruled
  label propagation out of the engine, and copying it here works against that ruling.

### D3. Flock identity and color

- **A (recommended): the server names a flock by its smallest member ID; the UI gives each live flock a free palette
  slot and keeps it while the flock lives.** Distinct colors for up to 8 live flocks; a merge keeps one of the two
  colors; past 8 the extra flocks fall back to the hash. UI change in `graph.svelte.ts` only.
- **B: keep hash coloring.** No UI change, but two flocks share a color one time in eight, so the done-when check
  fails by chance.

## Risks / Trade-offs

- Until #26 retracts emptied neighbor sets on SemEngine, a stale relationship can keep two separated flocks joined
  in the pane. The grouping is correct for the applied state; the browser check (#30) should run after #26 lands.
- Per-client recompute (D1 A) grows with clients times boids; the load dial raises write rate, not boid count.

## Migration Plan

One PR on `main`. Deploying it removes graph-clustering, so COMMUNITY_INDEX stops updating; nothing reads it
afterwards. Rollback is a revert. Shared files with siblings: `configs/flock.json` (#25, PR #49).

## Open Questions

- **Q1 (owner): D1 placement.** Recommended: A, per-client grouping in the bridge.
- **Q2 (owner): D2 threshold.** Recommended: A, connected components with flocks of three or more.
- **Q3 (owner): D3 coloring.** Recommended: A, sticky palette slots in the UI.
