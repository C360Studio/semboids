# Proposal: Record the Mainline SemEngine Cutover and Close the Port

Approved-by:

Track: `quick` — adds no Requirement and edits no capability under `openspec/specs/` in this PR, adds no surface an
adopting repository can reach, and touches no boot path, ack or durability behavior, or gate file: `main` already
runs on SemEngine (#24–#30); this change writes down what happened and closes the epic.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- One OpenSpec change carries milestone 4, as epic #16 asks. The #31 pull request adds the ADR and lands with this
  change still open; the #32 pull request appends and does the sweep, then archives the change; the epic closes
  after. (Alternative: #31 archives this change and #32 opens its own; milestone 4 then has two changes.)
- The substrate change is recorded as a new `docs/adr/002-semengine-substrate.md`, status Accepted. ADR-001 is not
  edited: its physics/substrate split holds unchanged with SemEngine as the substrate, and the new ADR says so.
- The ADR pins the qualified engine exactly: SemEngine `v0.1.0-alpha.11` at commit
  `4c91ebf8fb82f348639bf336aed0d04ebb8fd18e`, qualified with SemBoids `84eb826` against the frozen SemStreams
  baseline `f0d9ce7` (report: `docs/migration/semengine-port/qualification/README.md`).
- It names three behavior changes a reader would notice: flock communities are connected groups of applied
  `flock.neighbor.of` links computed in SemBoids (#19, #27), not label-propagation clusters; an app-owned fence stops a
  queued snapshot from recreating a culled boid (#23, #37); browser WebSocket frames are read by envelope `type` and
  `payload`, and an `id` is no longer required.
- The storage break is documented, not automated: existing NATS streams and buckets are not migrated, and anyone
  running the old build recreates the dev broker once with `task dev:nats:clean` then `task dev:nats:start`. No
  migration script is written, and no agent touches the owner's `semboids-nats` container.
- The ADR lists, by number and with links, your waivers of SemEngine #836, #867 and #871 recorded on #30, so the
  three known upstream defects are visible as accepted risk, not forgotten holds.

## Why

Epic #16's milestone 4 cuts `main` over with a one-time fresh-storage break. The cutover itself already happened:
PR #55 merged as `9c74e9f` with zero SemStreams packages and CI green (judge ruling on #31, comment 7412213596).
What remains is the record (#31), the sweep of stale SemStreams wording (#32), and closing the epic.

## What Changes

- `docs/adr/002-semengine-substrate.md` (new), in the #31 pull request.
- #32's sweep (`AGENTS.md`, `README.md`, `openspec/project.md`, `docs/`, perf documents) in its own pull request,
  scoped by #32 and appended to `tasks.md` there.
- No spec delta: milestone 2 already synced every SemEngine behavior to `openspec/specs/`.

## Non-goals

Any code, configuration or dependency change; a storage migration tool; recreating or cleaning any local broker;
#32's sweep inside the #31 pull request. Physics does not move.

Addresses #16. Closes #31.
