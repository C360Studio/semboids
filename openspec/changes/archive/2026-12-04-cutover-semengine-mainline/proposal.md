# Proposal: Record the Mainline SemEngine Cutover and Close the Port

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:5d51ec4d21bf

Track: `quick` — adds no Requirement and edits no capability under `openspec/specs/`, adds no surface an adopting
repository can reach, and touches no boot path, ack or durability behavior, or gate file: `main` already runs on
SemEngine (#24–#30); this change records the cutover, sweeps stale SemStreams references, and closes the epic.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- One OpenSpec change carries milestone 4 across two pull requests, as epic #16 asks. The #31 pull request adds
  the ADR and merges with this change still open. The #32 pull request finishes the sweep, gets its approving
  review, then archives this change in a documents-only commit before auto-merge is armed.
- The #31 pull request touches only `docs/adr/` and this change's folder. It adds `docs/adr/002-semengine-substrate.md`,
  status Accepted; ADR-001 is not edited (its physics/substrate split holds with SemEngine as the substrate).
- ADR-002 pins SemEngine `v0.1.0-alpha.11` at `4c91ebf8fb82f348639bf336aed0d04ebb8fd18e`, qualified with SemBoids
  `84eb826` against the frozen SemStreams baseline `f0d9ce7` (report
  `docs/migration/semengine-port/qualification/README.md`), and names `9c74e9f` as the commit to check out to re-run
  that baseline, the last `main` commit whose `scripts/qualification` still measures SemStreams. It names three
  behavior changes: flock communities are connected groups of applied `flock.neighbor.of` links computed in SemBoids
  (#19, #27); an app-owned fence stops a queued snapshot recreating a culled boid (#23, #37); browser WebSocket
  frames are read by envelope `type` and `payload`, with no `id` required. It links your three waivers recorded on
  #30: SemEngine #836 and #867 (comment 7392580342) and #871 (comment 7392597411).
- The storage break is documented, not automated: existing NATS streams and buckets are not migrated; anyone on the
  old build recreates the dev broker once (`task dev:nats:clean`, then `task dev:nats:start`). No migration script,
  and no agent touches the owner's `semboids-nats` container.
- The #32 pull request may edit documents, agent instructions, comments, user-visible text, and the measuring tools.
  Per your ruling on #32, it strips SemStreams baseline support from `scripts/qualification` (the `semstreams`
  default in `campaign.py`, the module key in `load.py`, and every other live reference) with its tests passing;
  that code is covered by #32's review. No other behavior, dependency or Requirement changes. It carries #32's
  items: agent instructions (`CLAUDE.md` stays exactly `@AGENTS.md`), a substrate label on every perf baseline, an
  index in `docs/migration/` naming the historical reports, a linked disposition for each SemStreams issue SemBoids
  filed, and the final search.
- The final search is `git grep -in semstreams` at the #32 head, judged match by match, not by directory: each
  surviving match must be a historical migration record or an archived OpenSpec change. A historical explanation
  in ADR-002 or a perf baseline labeled as SemStreams-measured qualifies on its content; a current-use claim does
  not, wherever it sits.
- Three canonical specs still state SemStreams as current (`flock-egress` "Sim runs as a SemStreams Input
  component", `flock-physics`, `graph-snapshots`), so the search requires rewording them. Recommended: #32 opens
  a separate design-track change for that wording-only rewrite, approved under its own hold and archived in the
  #32 pull request, so this change stays quick. (Alternative: this change takes those deltas and moves to the
  design track now, adding `design.md`.) `migration-qualification` is the port's own record, judged on content.
- Closing epic #16 is not a task in this change, so the archive can be complete: the #32 pull request body says
  `Closes #32` and `Closes #16`, and its post-merge handoff (reason `closed`) confirms both closed.

## Why

Epic #16's milestone 4 cuts `main` over with a one-time fresh-storage break. The cutover already happened: PR #55
merged as `9c74e9f` with zero SemStreams packages and CI green (judge ruling on #31, comment 7412213596). What
remains is the record (#31), the sweep (#32), and closing the epic. No spec delta: milestone 2 synced every
SemEngine behavior to `openspec/specs/`.

## Non-goals

A storage migration tool; recreating or cleaning any local broker; the sweep inside the #31 pull request.

Addresses #16 and #32. Closes #31.
