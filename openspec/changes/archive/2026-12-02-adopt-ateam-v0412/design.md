# Design: Upgrade ATeam to v0.4.12 and Turn On Hold-My-Beer

## Context

- The pin is `v0.4.1` (`.agents/ateam.json:3`, `Taskfile.yml:12`), installed into the main checkout's `.tools/bin` and
  reached through `scripts/ateam`.
- `.agents/review-policy.json` on `main` sets `cross_provider: true` and `review_launch: "agent"` and has no
  `hold_my_beer` key; its model table predates `claude-fable-5-2` and ranks `codex:gpt-6-sol` frontier.
- `.github/workflows/merge-check.yml:8` records that ateam's `Gate files` workflow is a non-goal here, and the job
  requires `Required,Merge check` (`:108`).
- The reference adoptions are the `ateam` repository at `v0.4.12` and `semengine` at `main`; both set
  `cross_provider`, `review_launch: "agent"` and `hold_my_beer`. `semengine` has no `Gate files` workflow.
- Since `v0.4.10`, `ateam review compare` and `review request` rank runs by the default branch's committed policy,
  so the new model table applies to pull requests only after this one merges.

## Goals / Non-Goals

Goals: the `v0.4.12` harness with `ateam doctor` passing, hold-my-beer on, a model table that ranks the models in use.
Non-goals: a `Gate files` check, SemEngine-specific skills, any runtime change.

## Decisions

### D1. How to move the generated harness documents

- **A (recommended): `ateam init` without `--force`, then a three-way merge per file** (base: a pristine `v0.4.1`
  scaffold; theirs: a pristine `v0.4.12` scaffold). Files identical to the `v0.4.1` scaffold take the new text whole;
  `rules-index.md`, `AGENTS.md` and `openspec/config.yaml`, which carry SemBoids rules, are merged by hand.
  Cost: one pass over 14 files. Forecloses nothing; ateam's adoption guide names this as the migration path.
- **B: `ateam init --force`.** Backs up and replaces the documents, dropping the SemBoids-specific rule rows until
  they are re-added by hand. Rejected: larger blast radius for the same result.

Adopter seam: none. A developer who does nothing gets the new contracts on their next session start.

### D2. Hold-my-beer

- **A (recommended): set `"hold_my_beer": true`.** In default mode a coordinator starts a judge for a proposal and its
  design, a design or developer question, a third rejected review, milestone scope or order, and a status-labelled
  issue. The judge must not be weaker than the run it rules on and, under `cross_provider`, is a different agent.
  Cost: a `Judged-by:` line is self-reported; nothing checks it after the fact. Forecloses nothing: removing the key
  restores owner-only approval, and a filled `Judged-by:` then fails `spec-check`.
- **B: leave it off.** Every such decision waits for the owner. Rejected by the owner's request on #34.

Adopter seam: a gate-file change still needs the owner's own yes naming the pull request and its head.

### D3. Model table

- **A (recommended): ateam's `v0.4.12` reference table, plus `claude:claude-fable-5-2` and `codex:gpt-6.2-astra` in
  frontier and `codex:gpt-6.2-sol` in workhorse.** Moves `codex:gpt-6-sol`, `codex:gpt-6.1-sol` and
  `gemini:gemini-4-argon` from frontier to workhorse, and drops retired entries. Cost: a `sol` reviewer no longer
  passes against a frontier author. `ateam doctor` stops warning about the table.
- **B: `semengine`'s table**, which keeps `gpt-6-sol` and `gpt-6.1-sol` in frontier. Rejected: it disagrees with
  ateam's reference table, so `doctor` warns on it.

Adopter seam: write the model as the table names it in `implemented-by:` and `reviewed-by:` lines.

### D4. Gate files check

- **A (recommended): keep it a non-goal.** Review stays the only control on a change to the policy, the contracts
  or the workflows. Cost: with hold-my-beer on, the policy file matters more and has no mechanical guard.
- **B: add ateam's `gate-files.yml` and `scripts/gate-files.sh`.** Needs the `main` ruleset to require a new
  `Gate files` check and a script listing this repository's gate files. Deferred, not rejected: file it if the
  dogfood run shows the need.

## Risks

- The pinned binary in the main checkout's `.tools/bin` is shared by every worktree. Other worktrees still on the
  `v0.4.1` pin fail `ateam doctor` on the pin check until they merge `main`; hooks keep working.
- Codex must trust the project hooks in each checkout before a Codex reviewer can launch under herdr.

## Open Questions

- None needing an owner ruling beyond the four decisions in the proposal.
