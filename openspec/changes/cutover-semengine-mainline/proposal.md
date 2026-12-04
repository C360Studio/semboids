# Proposal: Record the Mainline SemEngine Cutover and Close the Port

Approved-by:

Track: `quick` — adds no Requirement and edits no capability under `openspec/specs/`, adds no surface an adopting
repository can reach, and touches no boot path, ack or durability behavior, or gate file: `main` already runs on
SemEngine (#24–#30); this change records the cutover, sweeps stale SemStreams wording, and closes the epic.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- One OpenSpec change carries milestone 4 across two pull requests, as epic #16 asks. The #31 pull request adds
  the ADR and merges with this change still open. The #32 pull request finishes the sweep, gets its approving
  review, then archives this change in a documents-only commit before auto-merge is armed. (Alternative: each issue
  gets its own change.)
- The #31 pull request touches only `docs/adr/` and this change's folder. It records the substrate change in a new
  `docs/adr/002-semengine-substrate.md`, status Accepted; ADR-001 is not edited, since its physics/substrate split
  holds unchanged with SemEngine as the substrate.
- The ADR pins the qualified engine exactly: SemEngine `v0.1.0-alpha.11` at
  `4c91ebf8fb82f348639bf336aed0d04ebb8fd18e`, qualified with SemBoids `84eb826` against the frozen SemStreams
  baseline `f0d9ce7` (report `docs/migration/semengine-port/qualification/README.md`). It names three behavior
  changes: flock communities are connected groups of applied `flock.neighbor.of` links computed in SemBoids (#19,
  #27); an app-owned fence stops a queued snapshot recreating a culled boid (#23, #37); browser WebSocket frames are
  read by envelope `type` and `payload`, with no `id` required. It lists your waivers of SemEngine #836, #867 and
  #871 recorded on #30.
- The storage break is documented, not automated: existing NATS streams and buckets are not migrated; anyone on the
  old build recreates the dev broker once (`task dev:nats:clean`, then `task dev:nats:start`). No migration script,
  and no agent touches the owner's `semboids-nats` container.
- The #32 pull request may edit documents, agent instructions and comments, user-visible text, and the metric names
  in the measuring tools (`cmd/sweep`, `scripts/qualification`) where stale; it changes no other behavior, no
  dependency and no spec Requirement. It carries #32's five items: agent instructions (`AGENTS.md`, contracts; and
  `CLAUDE.md` stays exactly the `@AGENTS.md` import), a substrate label on every perf baseline so SemStreams and
  SemEngine numbers are never compared as like for like, an index page in `docs/migration/` naming the historical
  reports, a disposition (closed or re-homed, with a link) for each SemStreams issue SemBoids filed, and the final
  search.
- The final search is `git grep -il semstreams` at the #32 head. Hits are allowed in `docs/migration/`,
  `openspec/changes/archive/`, `docs/adr/` (decision records name their substrate and are never rewritten), perf
  pages labeled as SemStreams-measured, `openspec/specs/migration-qualification/` (the port's own record), and
  `scripts/qualification/` (it measures against the SemStreams baseline by design). Any other hit is either removed
  or listed in the #32 pull request body with its file and reason, and the search passes only if the approving
  reviewer accepts each listed hit.
- Closing epic #16 is not a task in this change, so the archive can be complete: the #32 pull request body says
  `Closes #32` and `Closes #16`, and its post-merge handoff (reason `closed`) confirms both closed and notes that the
  whole-repository review is due.

## Why

Epic #16's milestone 4 cuts `main` over with a one-time fresh-storage break. The cutover itself already happened:
PR #55 merged as `9c74e9f` with zero SemStreams packages and CI green (judge ruling on #31, comment 7412213596).
What remains is the record (#31), the sweep of stale SemStreams wording (#32), and closing the epic. No spec delta:
milestone 2 already synced every SemEngine behavior to `openspec/specs/`.

## Non-goals

A storage migration tool; recreating or cleaning any local broker; the sweep inside the #31 pull request; any
physics, dependency or Requirement change in either pull request.

Addresses #16 and #32. Closes #31.
