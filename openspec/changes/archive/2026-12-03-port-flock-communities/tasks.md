## 1. Approval

- [x] 1.1 The judge approved the proposal and design at `sha256:7ce1d314044e` after confirming Q1–Q3.

## 2. Read side (D1, D2)

- [x] 2.1 Grouping function: connected components over neighbor lists read in either direction, relationships to
  absent boids ignored, components under three unassigned, each named by its smallest member ID. Premise:
  `decodeBoidEntity` already yields `Neighbors` (`internal/api/graphstream_decode.go:27-59`). Check: table test with
  hand-drawn graphs as literal oracles (two disjoint triangles, a bridge edge merging them, a one-way edge, a pair, a
  dangling neighbor); `task mutate:check` reports detection.
  Done: `groupFlocks` in `internal/api/graphstream.go`; `TestGroupFlocks` (literal oracles) and
  `TestGroupFlocksMatchesReferenceModel` (2000 seeded random graphs against a BFS reference model, boundary reach
  asserted). Mutants (threshold, dangling links, max-name): detection.
- [x] 2.2 Bridge keeps the full entity → neighbors map, recomputes at a flush where entities changed, and sends
  the full `communities` map on initial sync and whenever it differs from the last one sent, an empty
  map included when the last flock disappears. Premise: `internal/api/graphstream.go:40-46,120-145`.
  Check: bridge tests for initial sync carrying assignments, a merge delta, an unchanged map being omitted,
  and `"communities":{}` sent when the last flock disappears.
  Done: `TestBridgeSendsFlocksOnSyncAndOnChange`, `TestBridgeInitialSyncOfAnEmptyGraphCarriesAnEmptyMap`; the wire
  field uses `omitzero`. Mutants (never resend, always resend, `omitempty`): detection.
- [x] 2.3 Remove the COMMUNITY_INDEX view, `decodeCommunity` and the per-flush attach. Premise:
  `graphstream_views.go:17,52-55,112-119`, `graphstream.go:207-225,265`. Check: `go build ./...`; fan-out
  integration test counts consumers on ENTITY_STATES only.
  Done: one supervised view; the lifecycle tests now join one pending open; `TestCommunityDataRemainsOptional`
  deleted with its requirement.

## 3. Composition and tests

- [x] 3.1 Drop graph-clustering from `componentregistry/register.go:39`, `configs/flock.json:317-385` and
  `scripts/qualification/load.py:161`. Check: `go test ./componentregistry/... ./cmd/...`; the config test boots.
  Done: also `cmd/sweep/main.go:591`'s lag label drops "clustering".
- [x] 3.2 Replace `TestLPADistinguishesDisjointFlocks` with an integration test: two disjoint neighbor clusters
  through real graph-ingest, read through the entity view, grouped into two flocks; delete
  `TestDebugDumpOutgoingIndex`. Check: `go test -race -tags=integration ./internal/...`.
  Done: `TestFlocksFromGraphIngestOutput` (`internal/api/flocks_integration_test.go`); the spike file keeps only
  `startComponent`, renamed `components_integration_test.go`.

## 4. UI (D3)

- [x] 4.1 Sticky palette slots for live flock IDs in `ui/src/lib/stores/graph.svelte.ts:153-161`, hash fallback
  past eight. Check: vitest for two flocks getting different colors, a merge keeping one, and a freed slot reused.
  Done: `FlockPalette`; vitest covers both, overflow and the stream feeding its palette. Manual cp + SHA-256
  mutants: no slot release and overflow reusing slot 0, detection; the stream skipping the palette survived, then
  detection once the stream test asserted slot 0.
- [x] 4.2 Help text and legend (`HelpModal.svelte:66-67`, `+page.svelte:134-136`) say flocks come from neighbor
  links. Check: `task verify` UI lane.

## 5. Docs

- [x] 5.1 `README.md:14,66`, `openspec/project.md:52`, `internal/api/service.go:103` stop
  naming LPA or graph-clustering. Check: `git grep -n -i 'graph-clustering\|LPA'` outside `docs/`,
  archives and `AGENTS.md` (a gate file, left for a later refresh per design Non-goals).
  Done: `README.md:66` keeps LPA only as history ("until the SemEngine port").

## 7. Review round 1 (codex, `Verdict: REQUEST CHANGES` at `f2798c4`)

- [x] 7.1 Blocking: an overflow flock kept no record, so once a slot freed it was handed the lowest free slot and a
  merged survivor took a third colour (`ui/src/lib/stores/graph.svelte.ts:189-194`). Fix: live overflow ids are
  remembered and reclaim their own hash slot first; new flocks and overflow flocks whose colour is still taken then
  take the lowest free slot. Check: vitest replays the reviewer's three-update history (flock 13 stays pink, six
  distinct colours) and an overflow flock moving to a free slot. cp + SHA-256 mutants (no reclaim, overflow never
  moves): detection.
- [x] 7.2 Non-blocking, fixed here: the first batch after each open replaces the node map, so boids removed while
  disconnected do not linger. Check: vitest with three linked nodes, reconnect, two nodes left; mutant (no clear):
  detection.

## 8. Review round 2 (codex, `Verdict: REQUEST CHANGES` at `e24ee77`)

- [x] 8.1 Blocking: the second allocation pass sorted surviving overflow ids together with same-batch newcomers, so
  overflow flock 13 took a freed slot ahead of new flocks 80 and 81 and lost its pink
  (`ui/src/lib/stores/graph.svelte.ts:220`). Fix, in the reviewer's order: reclaim own colours, then new flocks take
  free slots, then remaining overflow flocks are promoted into whatever is left. Check: vitest replays the round-2
  history (13 stays pink, all eight colours in use); cp + SHA-256 mutant restoring the combined pass: detection.
- [x] 8.2 Generated check: `FlockPalette histories` runs 300 seeded random histories of 25 updates (survivors kept
  with p=0.75, 0-4 new flocks per update) and asserts, in displayed colours only: a flock with an unshared colour
  keeps it; each shared colour stays with at least one survivor; any colour change implies every new flock got a
  colour of its own; live flocks show min(8, count) distinct colours. Boundary reach is asserted (overflow, reclaim
  after the holder dissolves, promotion, overflowing newcomers, shrinking from over eight to under eight). Mutants:
  round-1 no-reclaim, round-2 combined pass, never-promote, forget-all-slots: detection by this test alone; the
  "shared colour" assertion was not isolated (a mutant aimed at it tripped the newcomer assertion first).

## 6. Close

- [x] 6.1 `task verify` green; PR body lists checks, mutation results and `implemented-by: claude (opus, high)`.
- [x] 6.2 Archive this change after the approving review record (codex APPROVE at `f34c898`, 2026-12-03T13:27:25Z).
