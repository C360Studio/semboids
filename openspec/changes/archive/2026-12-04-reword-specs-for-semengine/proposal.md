# Proposal: Name SemEngine in Three Canonical Specs

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:663b798f5987

Track: `design` — it edits three capabilities under `openspec/specs/` (`flock-egress`, `flock-physics`,
`graph-snapshots`), as the judge required on #32
(https://github.com/C360Studio/semboids/issues/32#issuecomment-7413159485).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- When a reader looks up the requirement for how the simulation joins the substrate, its title and text name
  SemEngine, the substrate it runs on, and the four tests that cite it follow the new title.
- When the physics spec says which substrate the physics package must not import, it names SemEngine, so the rule
  still forbids the import the hybrid split guards against.
- When the snapshot spec explains how one snapshot is sent as a single pipelined batch, it names the SemEngine call
  that does it and drops the closed SemStreams issue number.
- Nothing else in these specs changes: no requirement is added or removed, no scenario changes, and no code
  behavior changes.

## Why

`main` runs on SemEngine (ADR-002), but three canonical specs still state SemStreams as current. #32's final search
(`git grep -in semstreams`, judged match by match) allows surviving matches only in historical migration records and
archived OpenSpec changes, so these sentences must say what is true now. The approved `cutover-semengine-mainline`
change assigned this wording to a separate design-track change so that it could stay `quick`.

## What Changes

- `flock-egress`: *Sim runs as a SemStreams Input component* is renamed *Sim runs as a SemEngine Input component*;
  its body names SemEngine (design D1). `internal/sim/component_test.go`'s four `// spec:` citations follow it.
- `flock-physics`: *In-process simulation loop stays off the substrate* says `internal/flock` SHALL NOT import
  SemEngine packages (D2).
- `graph-snapshots`: *Publication is decoupled and drop-oldest* names SemEngine `natsclient`
  `PublishBatchToStream` (D3).

Physics hot path: untouched. Only spec text and four test comments change.

## Non-goals

`migration-qualification` (the port's own record, judged on content by #32). Any new test, for example an import
guard on `internal/flock`. Any other spec wording that does not name SemStreams.

No SemEngine issue to file.

Addresses #32. Part of #16.
