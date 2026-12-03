## 1. Approval

- [x] 1.1 Owner approves `proposal.md` and `design.md` together (Q1–Q4).

## 2. Guard first

- [x] 2.1 Flow-file test: `componentregistry/flockconfig_test.go:66-70` asserts `rule-processor` enabled and the
  sim's `steering` input required; `composition.Validate` runs on the `RegisterAll` registry, which now holds the
  rule processor. Premise: design Context, "Out of the build". Check: fails at `a4d96a7`'s `configs/flock.json`,
  passes after 3.1.
- [x] 2.2 Rule-family integration test loading the shipped `configs/rules/zone-steering/*.json` (not fixture copies)
  into a real rule processor with a lifecycle manager: for predator, food and wind, an `entered` event yields the
  family's modifier kind and an `exited` event a `cancel` for the same boid and zone; one boid entering and leaving
  a predator zone five times yields five `flee` and five `cancel` modifiers (literal counts; the default cap
  would give 3). Premise: design Context, "Firing cap". Check: fails on today's rule files, passes after 3.2.
- [x] 2.3 Live-toggle integration test through the API handler bound to the real processor: a boid enters a
  predator zone (`flee`); `flee` is toggled off; the boid leaves; `flee` is toggled on; the boid re-enters and
  gets `flee` (the `while_true` path: its record still says matching). A second boid entering while `flee` is off
  gets nothing. Premise: design Context, "Disabled rules keep records". Check: fails with the publish in
  `on_enter` only, passes after 3.2.

## 3. Configuration

- [x] 3.1 `configs/flock.json:201` `"enabled": true`; `:97-98` `"required": true` and the #29 note removed from
  the description. Check: 2.1 passes.
- [x] 3.2 D2: each steering publish in `predator.json`, `food.json`, `wind.json` gets `"max_iterations": 0` and
  is listed in `on_enter` and `while_true`; `predator-cull` unchanged. Check: 2.2 and 2.3 pass.

- [x] 3.3 Found at the 6.3 boot, not in design: SemEngine's config manager keeps the flow in the configuration
  bucket, and the bucket wins over a file whose `version` is equal or older (`config/README.md`, "Which copy
  wins", at the tag). On a broker that already held the `1.2.0` flow from #25 the host booted the stored copy, with
  the rule processor off and no rule processor composed (`/boids/rules` 503). `configs/flock.json` `version`
  `1.2.0` → `1.3.0`, as earlier flow changes did. Check: the same broker then booted the file (`components=5`,
  `/boids/rules` 200).

## 4. Host and API

- [x] 4.1 `componentregistry/register.go:31-34`: register with `rule.RegisterWith` and the lifecycle manager
  (`rule.Register` when the manager is nil, as `RegisterAll` passes); the shortcut goes. Check: `go vet ./...`, 2.1.
- [x] 4.2 D3: `internal/api/controls.go:7-11` `RuleControl` becomes `Rules() []rule.Definition` and
  `ApplyRules([]rule.Definition) error`; `service.go:141-152` derives kind states from `Definition.Enabled`;
  `:367-390` flips the kind's IDs on the copies and applies the whole set. Check: unit tests on a fake control for
  list, toggle on/off, unknown kind (404), rules not loaded (404) and an apply refusal (400); mutation check
  reports `detection` for the flip.
- [x] 4.3 D1: `cmd/semboids/main.go` after `ConfigureFromServices` (`:455`) binds the one
  `ComponentsImplementing[*rule.Processor]` result; none binds nothing; two or more fail boot. Check: unit test of
  the binding helper over zero, one and two processors.
- [x] 4.4 D4: the API's 503 text and the UI stay; the scenario moves into the spec. Check: the existing
  `service_test.go:235` case still passes.

## 5. Spec and docs

- [x] 5.1 Spec delta: the suspension requirement removed; transition and toggling requirements reworded. Tests
  re-cite: `flockconfig_test.go` drops its citation of the removed requirement. Check: `task spec:check`,
  `task test:spec`.
- [x] 5.2 `docs/migration/semengine-port/README.md:58,199-200`: row 18's consumer column and the cap note name this
  change. Check: read-through.

## 6. Verify

- [x] 6.1 `task verify`; `go test -race -tags=integration ./...`. Check: green, output in the PR body.
- [x] 6.2 File a SemEngine issue: a way to remove a terminal lifecycle entity's `RULE_STATE` records (design Risks).
  Check: issue URL in the PR body. Already filed upstream as C360Studio/semengine#836 (open), which names this
  pack; no duplicate filed.
- [x] 6.3 Boot `task dev` from `configs/flock.json` and toggle each chip in the browser; the flock visibly changes
  for flee, attract, wind and cull. Check: screenshots or a recording linked in the PR. Done on the host binary
  against `semboids-nats` (2026-12-03): with all three chips on, boids in the wind zone show the wind modifier;
  with Predator, Food and Wind off, `semengine_rule_firings_total` for the six steering rules stayed flat while
  zone messages kept arriving, and `predator-cull` fired 7 times (200 → 193 boids, as flee no longer pushed boids
  out); back on, firings resumed. Cull has no UI chip (`ui/src/routes/+page.svelte:27-31`, unchanged) and was
  toggled through `PUT /boids/rules/cull` (200). Screenshots are in the Enjoy session, not the PR: the forge CLI
  has no image upload; the PR body records the metric readings.

## 7. Close

- [ ] 7.1 Archive this change after the approving review record, in a documents-only commit.
