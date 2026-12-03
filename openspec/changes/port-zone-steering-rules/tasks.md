## 1. Approval

- [ ] 1.1 Owner approves `proposal.md` and `design.md` together (Q1–Q4).
  Hold: OPEN-Q proposal awaits owner approval

## 2. Guard first

- [ ] 2.1 Flow-file test: `componentregistry/flockconfig_test.go:66-70` asserts `rule-processor` enabled and the
  sim's `steering` input required; `composition.Validate` runs on the `RegisterAll` registry, which now holds the
  rule processor. Premise: design Context, "Out of the build". Check: fails at `a4d96a7`'s `configs/flock.json`,
  passes after 3.1.
- [ ] 2.2 Rule-family integration test loading the shipped `configs/rules/zone-steering/*.json` (not fixture copies)
  into a real rule processor with a lifecycle manager: for predator, food and wind, an `entered` event yields the
  family's modifier kind and an `exited` event a `cancel` for the same boid and zone; one boid entering and leaving
  a predator zone five times yields five `flee` and five `cancel` modifiers (literal counts; the default cap
  would give 3). Premise: design Context, "Firing cap". Check: fails on today's rule files, passes after 3.2.
- [ ] 2.3 Live-toggle integration test through the API handler bound to the real processor: a boid enters a
  predator zone (`flee`); `flee` is toggled off; the boid leaves; `flee` is toggled on; the boid re-enters and
  gets `flee` (the `while_true` path: its record still says matching). A second boid entering while `flee` is off
  gets nothing. Premise: design Context, "Disabled rules keep records". Check: fails with the publish in
  `on_enter` only, passes after 3.2.

## 3. Configuration

- [ ] 3.1 `configs/flock.json:201` `"enabled": true`; `:97-98` `"required": true` and the #29 note removed from
  the description. Check: 2.1 passes.
- [ ] 3.2 D2: each steering publish in `predator.json`, `food.json`, `wind.json` gets `"max_iterations": 0` and
  is listed in `on_enter` and `while_true`; `predator-cull` unchanged. Check: 2.2 and 2.3 pass.

## 4. Host and API

- [ ] 4.1 `componentregistry/register.go:31-34`: register with `rule.RegisterWith` and the lifecycle manager
  (`rule.Register` when the manager is nil, as `RegisterAll` passes); the shortcut goes. Check: `go vet ./...`, 2.1.
- [ ] 4.2 D3: `internal/api/controls.go:7-11` `RuleControl` becomes `Rules() []rule.Definition` and
  `ApplyRules([]rule.Definition) error`; `service.go:141-152` derives kind states from `Definition.Enabled`;
  `:367-390` flips the kind's IDs on the copies and applies the whole set. Check: unit tests on a fake control for
  list, toggle on/off, unknown kind (404), rules not loaded (404) and an apply refusal (400); mutation check
  reports `detection` for the flip.
- [ ] 4.3 D1: `cmd/semboids/main.go` after `ConfigureFromServices` (`:455`) binds the one
  `ComponentsImplementing[*rule.Processor]` result; none binds nothing; two or more fail boot. Check: unit test of
  the binding helper over zero, one and two processors.
- [ ] 4.4 D4: the API's 503 text and the UI stay; the scenario moves into the spec. Check: the existing
  `service_test.go:235` case still passes.

## 5. Spec and docs

- [ ] 5.1 Spec delta: the suspension requirement removed; transition and toggling requirements reworded. Tests
  re-cite: `flockconfig_test.go` drops its citation of the removed requirement. Check: `task spec:check`,
  `task test:spec`.
- [ ] 5.2 `docs/migration/semengine-port/README.md:58,199-200`: row 18's consumer column and the cap note name this
  change. Check: read-through.

## 6. Verify

- [ ] 6.1 `task verify`; `go test -race -tags=integration ./...`. Check: green, output in the PR body.
- [ ] 6.2 File a SemEngine issue: a way to remove a terminal lifecycle entity's `RULE_STATE` records (design Risks).
  Check: issue URL in the PR body.
- [ ] 6.3 Boot `task dev` from `configs/flock.json` and toggle each chip in the browser; the flock visibly changes
  for flee, attract, wind and cull. Check: screenshots or a recording linked in the PR.

## 7. Close

- [ ] 7.1 Archive this change after the approving review record, in a documents-only commit.
