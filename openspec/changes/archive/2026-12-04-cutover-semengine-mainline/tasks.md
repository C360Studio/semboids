# Tasks

## 1. Approval

- [x] 1.1 Owner or judge approves `proposal.md`.

## 2. Substrate-change ADR (#31 pull request; touches only `docs/adr/` and this change's folder)

- [x] 2.1 Write `docs/adr/002-semengine-substrate.md` in ADR-001's sections (Status, Context, Decision,
  Consequences). Premises: engine tag and peeled commit from `go.mod` and the qualification report
  (`docs/migration/semengine-port/qualification/README.md`); behavior changes from the archived changes
  `2026-12-03-port-flock-communities`, `2026-12-03-add-cull-fence` and the egress spec (`openspec/specs/flock-egress`);
  waivers linked to #30 comments 7392580342 (#836, #867) and 7392597411 (#871); the storage break from epic #16's
  port rules; `9c74e9f` named as the commit to check out to re-run the SemStreams baseline (premise:
  `scripts/qualification/load.py:24` and `campaign.py:13` at `9c74e9f` accept `semstreams`).
  Check: every SHA, tag, issue number and link in the ADR is read back from its source (`go list -m`,
  `git cat-file`, `gh issue view`, `gh api`), and `git diff --name-only origin/main` lists only `docs/adr/` and
  this change's folder.
  Done: tag peeled to `4c91ebf8…` by `git ls-remote`; `go.mod` at `9c74e9f` and HEAD pins `v0.1.0-alpha.11`;
  `f0d9ce7`, `84eb826`, `caba006`, `9c74e9f` full SHAs from `git log`, PR #47 and #55 merge commits from `gh pr
  view`; 18 GitHub links resolved by `gh api`; `GOWORK=off go list -deps ./...` lists 0 `semstreams` packages.
- [x] 2.2 The #31 pull request: every required check green with no open `class:flake` issue, `implemented-by:`
  recorded, review as the gate requires for its diff. It merges with this change open.
  Done: PR #56 merged as `5a421eb` with `implemented-by:` in its body and this change open; the push run at that
  commit concluded `success` (judge ruling on #32, comment 7413159485); `gh issue list --label class:flake` is empty.

## 3. Post-cutover sweep (#32 pull request; scope per the proposal's sweep decision)

- [x] 3.1 Agent instructions: `AGENTS.md` (tech stack, diagram labels, substrate relationship and its table, related
  repos, broker image) and `.agents/contracts/` brought to SemEngine; `CLAUDE.md` stays exactly `@AGENTS.md`.
  Check: `task ateam:doctor` green.
  Done: tech stack, diagram, substrate section and table (from the `semengine/` imports in `*.go`), related repos and
  `go-reviewer.md` name SemEngine; broker image unchanged (`taskfiles/dev.yml:52`, `nats:2.12-alpine`); `CLAUDE.md`
  untouched; `task ateam:doctor` exit 0.
- [x] 3.2 `README.md`, `openspec/project.md`, `openspec/README.md`, runbook and tutorial pages under `docs/`,
  comments and user-visible text brought to SemEngine.
  Done: README status rewritten for SemEngine, SemStreams-era status moved to `docs/migration/README.md`; `docs/`
  has no runbook or tutorial pages beyond `perf/`, `migration/` and `adr/`; Go comments, UI copy, Caddyfile,
  `configs/flock.json` description, `openspec/config.yaml`, Taskfile, revive and demo comments updated.
- [x] 3.3 Perf: every baseline under `docs/perf/` labeled with the substrate it was measured on; metric names in
  `cmd/sweep` updated where stale. Check: `task verify` green.
  Done: all eight `docs/perf/` reports labeled with the SemStreams build pinned when each was added (`go.mod` at each
  report's adding commit); `cmd/sweep` metric names were already `semengine_*`, one stale issue reference dropped;
  `task verify` green.
- [x] 3.4 Strip SemStreams baseline support from `scripts/qualification` (owner ruling on #32, comment 7412776306):
  `campaign.py`'s `--baseline-substrate` default `semstreams` (`:13`), `load.py`'s `MODULES` key (`:24`), the
  SemStreams cases in `test_review_guards.py` (`:86-143`), and every other live reference. Check: the harness's
  Python tests pass (`python3 -m unittest discover -s scripts/qualification -p 'test_*.py'`), and
  `git grep -in semstreams scripts/qualification` returns nothing.
  Done: 17 Python tests OK; search empty; non-destructive `cp` + SHA-256 mutation of `load.py` (three mutants):
  3 detection after adding the refusal case `('other', engine)`.
- [x] 3.5 `docs/migration/` index page naming which reports are historical and `9c74e9f` as the baseline re-run
  commit.
  Done: `docs/migration/README.md`.
- [x] 3.6 Each SemStreams issue SemBoids filed closed or re-homed, listed with its link in the #32 PR body.
  Done: the three still open (semstreams#465, #498, #1447) closed with reasons; listed in the PR body and
  `docs/migration/README.md`.
- [x] 3.7 In the #32 PR, open a separate design-track change for the wording in `flock-egress`, `flock-physics`
  and `graph-snapshots`. Obtain its proposal and design approval before applying the deltas, and archive it in #32.
  Done: `reword-specs-for-semengine`, judged at `sha256:663b798f5987` (PR #57 comment 7413485684, recorded in
  `dad7f2d`); deltas and the four test citations applied in `9177aaa`; archived with this change.
- [x] 3.8 Final search: `git grep -in semstreams` at the #32 head, judged match by match; each surviving match is a
  historical migration record or an archived OpenSpec change, and the #32 PR body lists every surviving match
  outside `docs/migration/` and `openspec/changes/archive/` with the content that makes it historical.
  Done: survivors outside those two homes and the two open changes (archived in this PR) are ADR-001 (7; the
  judge ruled them historical on content, PR #57 comment 7413485684), ADR-002 (14), the eight labeled
  `docs/perf/` reports (45) and `migration-qualification` (10); each listed per match in the PR body.
- [x] 3.9 The #32 PR body says `Closes #32` and `Closes #16`; its tasks beyond 3.1–3.8 are appended here.
  Done: the PR body carries both lines; tasks 3.10–3.11 below come from review round 1.
- [x] 3.10 Review round 1 (PR #57 comment 7413701424, REQUEST CHANGES at `08351f2`), blocking: keep refusing a
  binary that links both SemEngine and the retired substrate. Check: an engine-only build with ordinary
  dependencies passes, a mixed build fails `check_substrate` (which `load.py` and `operations.py` run before launch),
  and the retired arm is not a CLI choice of `load.py`, `operations.py` or `campaign.py`.
  Done: `load.RETIRED` read from the shared-pin migration record (`pins.json` origin evidence) and included in the
  linked-module set; 18 Python tests OK; `cp` + SHA-256 mutation of copies: 6 mutants, 6 detection.
- [x] 3.11 Review round 1, labels and wording: `graph-dial-first-look.md` banner names beta.137 and beta.138 with
  their sections; `docs/migration/README.md` drops "last"; `README.md` counts six steering rules and leaves the cull
  to the lifecycle bullet.

## 4. Close

- [x] 4.1 After #32's approving review record, archive this change in a documents-only commit before auto-merge is
  armed. Epic closure is not a task here: the #32 merge closes #16, and its post-merge handoff confirms it.
  Done: archived after the round-2 APPROVE at `a256910` (PR #57 comment 7413920930), with
  `reword-specs-for-semengine`, in one documents-only commit.
