## 1. Approval

- [ ] 1.1 Owner approves `proposal.md` and `design.md` together, ruling Q1-Q3.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Read side (D1, D2)

- [ ] 2.1 Grouping function: connected components over neighbor lists read in either direction, relationships to
  absent boids ignored, components under three unassigned, each named by its smallest member ID. Premise:
  `decodeBoidEntity` already yields `Neighbors` (`internal/api/graphstream_decode.go:27-59`). Check: table test with
  hand-drawn graphs as literal oracles (two disjoint triangles, a bridge edge merging them, a one-way edge, a pair, a
  dangling neighbor); `task mutate:check` reports detection.
- [ ] 2.2 Bridge keeps the full entity → neighbors map, recomputes at a flush where entities changed, and sends
  the full `communities` map on initial sync and whenever it differs from the last one sent, an empty
  map included when the last flock disappears. Premise: `internal/api/graphstream.go:40-46,120-145`.
  Check: bridge tests for initial sync carrying assignments, a merge delta, an unchanged map being omitted,
  and `"communities":{}` sent when the last flock disappears.
- [ ] 2.3 Remove the COMMUNITY_INDEX view, `decodeCommunity` and the per-flush attach. Premise:
  `graphstream_views.go:17,52-55,112-119`, `graphstream.go:207-225,265`. Check: `go build ./...`; fan-out
  integration test counts consumers on ENTITY_STATES only.

## 3. Composition and tests

- [ ] 3.1 Drop graph-clustering from `componentregistry/register.go:39`, `configs/flock.json:317-385` and
  `scripts/qualification/load.py:161`. Check: `go test ./componentregistry/... ./cmd/...`; the config test boots.
- [ ] 3.2 Replace `TestLPADistinguishesDisjointFlocks` with an integration test: two disjoint neighbor clusters
  through real graph-ingest, read through the entity view, grouped into two flocks; delete
  `TestDebugDumpOutgoingIndex`. Check: `go test -race -tags=integration ./internal/...`.

## 4. UI (D3)

- [ ] 4.1 Sticky palette slots for live flock IDs in `ui/src/lib/stores/graph.svelte.ts:153-161`, hash fallback
  past eight. Check: vitest for two flocks getting different colors, a merge keeping one, and a freed slot reused.
- [ ] 4.2 Help text and legend (`HelpModal.svelte:66-67`, `+page.svelte:134-136`) say flocks come from neighbor
  links. Check: `task verify` UI lane.

## 5. Docs

- [ ] 5.1 `README.md:14,66`, `openspec/project.md:52`, `internal/api/service.go:103` stop
  naming LPA or graph-clustering. Check: `git grep -n -i 'graph-clustering\|LPA'` outside `docs/`,
  archives and `AGENTS.md` (a gate file, left for a later refresh per design Non-goals).

## 6. Close

- [ ] 6.1 `task verify` green; PR body lists checks, mutation results and `implemented-by: claude (opus, high)`.
- [ ] 6.2 Archive this change after the approving review record.
