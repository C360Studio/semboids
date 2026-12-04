# Tasks

## 1. Approval

- [ ] 1.1 Owner or judge approves `proposal.md`.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Substrate-change ADR (#31)

- [ ] 2.1 Write `docs/adr/002-semengine-substrate.md` in ADR-001's sections (Status, Context, Decision,
  Consequences). Premises: engine tag and peeled commit from `go.mod` and the qualification report
  (`docs/migration/semengine-port/qualification/README.md`); behavior changes from the archived changes
  `2026-12-03-port-flock-communities`, `2026-12-03-add-cull-fence` and the egress spec (`openspec/specs/flock-egress`);
  waivers from #30 comments 7392580342 (#836, #867) and 7392597411 (#871); the storage break from epic #16's port rules.
  Check: every SHA, tag and issue number in the ADR is read back from its source (`go list -m`, `git cat-file`,
  `gh issue view`), and no file outside `docs/adr/` and this change is touched.
- [ ] 2.2 The #31 pull request: every required check green with no open `class:flake` issue, `implemented-by:`
  recorded, review as the gate requires for its diff.

## 3. Post-cutover sweep (#32)

- [ ] 3.1 The #32 pull request appends its tasks here from #32's Work list.

## 4. Close

- [ ] 4.1 Archive this change in a document-only commit after #32's approving review record.
- [ ] 4.2 Close epic #16 once #32 has merged.
