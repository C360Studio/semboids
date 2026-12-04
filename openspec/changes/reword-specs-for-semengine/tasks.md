# Tasks

## 1. Approval

- [ ] 1.1 Owner or judge approves `proposal.md` and `design.md`.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Apply (#32 pull request)

- [ ] 2.1 Update the four `// spec:` citations in `internal/sim/component_test.go:95,137,157,258` to
  `flock-egress / Sim runs as a SemEngine Input component` (D1). Check: `task test:spec` passes with the deltas in
  flight and again after the archive.
- [ ] 2.2 Archive this change with its deltas synced to `openspec/specs/` (D1–D3). Check: `task spec:check` passes,
  `git diff` on the three canonical specs shows only the D1–D3 phrases and the D1 heading, and
  `git grep -in semstreams openspec/specs/flock-egress openspec/specs/flock-physics openspec/specs/graph-snapshots`
  returns nothing.
