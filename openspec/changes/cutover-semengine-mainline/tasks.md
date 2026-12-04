# Tasks

## 1. Approval

- [ ] 1.1 Owner or judge approves `proposal.md`.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Substrate-change ADR (#31 pull request; touches only `docs/adr/` and this change's folder)

- [ ] 2.1 Write `docs/adr/002-semengine-substrate.md` in ADR-001's sections (Status, Context, Decision,
  Consequences). Premises: engine tag and peeled commit from `go.mod` and the qualification report
  (`docs/migration/semengine-port/qualification/README.md`); behavior changes from the archived changes
  `2026-12-03-port-flock-communities`, `2026-12-03-add-cull-fence` and the egress spec (`openspec/specs/flock-egress`);
  waivers from #30 comments 7392580342 (#836, #867) and 7392597411 (#871); the storage break from epic #16's port rules.
  Check: every SHA, tag and issue number in the ADR is read back from its source (`go list -m`, `git cat-file`,
  `gh issue view`), and `git diff --name-only origin/main` lists only `docs/adr/` and this change's folder.
- [ ] 2.2 The #31 pull request: every required check green with no open `class:flake` issue, `implemented-by:`
  recorded, review as the gate requires for its diff. It merges with this change open.

## 3. Post-cutover sweep (#32 pull request; scope per the proposal's sweep decision)

- [ ] 3.1 Agent instructions: `AGENTS.md` (tech stack, diagram labels, substrate relationship and its table, related
  repos, broker image) and `.agents/contracts/` brought to SemEngine; `CLAUDE.md` stays exactly `@AGENTS.md`.
  Check: `task ateam:doctor` green.
- [ ] 3.2 `README.md`, `openspec/project.md`, `openspec/README.md`, runbook and tutorial pages under `docs/`,
  comments and user-visible text brought to SemEngine.
- [ ] 3.3 Perf: every baseline under `docs/perf/` labeled with the substrate it was measured on; metric names in
  `cmd/sweep` and `scripts/qualification` updated where stale. Check: `task verify` green.
- [ ] 3.4 `docs/migration/` index page naming which reports are historical.
- [ ] 3.5 Each SemStreams issue SemBoids filed closed or re-homed, listed with its link in the #32 PR body.
- [ ] 3.6 Final search: `git grep -il semstreams` at the #32 head; every hit outside the proposal's allowed locations
  removed or listed in the #32 PR body with file and reason, and accepted by the approving reviewer.
- [ ] 3.7 The #32 PR body says `Closes #32` and `Closes #16`; its tasks beyond 3.1–3.6 are appended here.

## 4. Close

- [ ] 4.1 After #32's approving review record, archive this change in a documents-only commit before auto-merge is
  armed. Epic closure is not a task here: the #32 merge closes #16, and its post-merge handoff confirms it.
