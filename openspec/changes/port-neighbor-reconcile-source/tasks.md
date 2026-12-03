# Tasks

## 1. Approval

- [x] 1.1 Owner or judge approves `proposal.md`.

## 2. Implementation

- [x] 2.1 One source identity. Premise: the literal `semboids-sim` is written at `internal/boidgraph/payload.go:66`
  (statements) and `internal/boidgraph/publisher.go:152` (envelope), and `clearNeighbors` sends no metadata
  (`publisher.go:207-211`). Add one constant in `internal/boidgraph`, read it at all three, and set
  `Metadata.Source` on the clear. Check: `publisher_test.go` asserts, against the literal `"semboids-sim"`, that a
  recorded clear's `Metadata.Source` equals the `Source` of the same boid's `flock.neighbor.of` statements;
  `go test -race ./internal/boidgraph`.
- [x] 2.2 Restore #24's set-aside tests (PR #47 body). Remove the skip from `TestNeighborEmptyGate`
  (`neighbor_empty_verify_test.go:50`) and set the source on its own clear (`:235-239`); remove the skip from
  `TestSnapshotsPreserveLifecycleFactsAndRetractDeletedNeighbors` (`migration_integration_test.go:125`), which clears
  through `Publisher`. Check: both pass under `go test -race -tags=integration ./internal/boidgraph`.
- [x] 2.3 New integration test against real graph-ingest: write boid 0 with neighbors {1,2,3} through the snapshot
  lane; reconcile the group under `semboids-sim` to {1}, then to empty, reading back exactly {1}, then none, in
  ENTITY_STATES (literal expected sets). Then write {1,2,3} again, reconcile to empty under `semboids-other`, and read
  back that {1,2,3} remain and the call returned no error, proving the read-back catches the silent case.
  Check: passes with `-race -tags=integration`; cites `graph-snapshots / Neighbor sets replace on each snapshot`.
- [x] 2.4 Mutation check (`task mutate:check`, non-destructive): replace the source `clearNeighbors` sends with a
  different literal; the unit test in 2.1 and the publisher-path test in 2.2 report `detection`. Generated checks:
  none; the inputs are one identity and three named transitions (shrink, empty, mismatched), with no laws or
  interacting inputs a generator would reach beyond them.
  Result: `detection` on both mutants. Source `semboids-other` in `clearNeighbors` (`scripts/ateam mutate`, unit
  test, `clear source = "semboids-other"`; `TestSnapshotsPreserveLifecycleFactsAndRetractDeletedNeighbors` via
  `go test -overlay`, `empty neighbors preserve terminal phase`); `SnapshotSource` renamed (new integration test,
  `after reconcile to {1}` kept all four edges; unit test). `publisher.go` sha256 unchanged before and after.
- [x] 2.5 `task verify` and `task test:spec` green; the PR body lists the restored tests against #24's table.
- [ ] 2.6 Once the review record approves, comment on #30 that neighbor replacement and empty clearing are proved,
  naming the tests and the reviewed commit.

## 4. Review round 1 (REQUEST CHANGES at 2fe622e, codex gpt-6.2-astra high)

- [x] 4.1 A failed authoritative read passed the empty-set assertion
  (`neighbor_source_integration_test.go:36-39`, `:97`). `neighbors` now returns its read error; the stream-arrival
  poll retries failed reads within its deadline; each immediate post-reconcile read must succeed before its set is
  compared. Check (`go test -overlay`, test file sha256 unchanged): the reviewer's overlay (first empty reconcile
  under `semboids-other`, its read redirected to absent boid 999) reports `detection`
  (`read after reconcile to empty: ... not found`); the same overlay on the 2fe622e test passes (the false pass);
  the unmodified test passes.

## 3. Close

- [ ] 3.1 Archive this change in a document-only commit after the approving review record.
