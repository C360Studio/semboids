# Design: Zone Steering on SemEngine's Rule Processor

Drafted by claude (opus, high) on 2026-12-03 for #29. SemBoids read at `a4d96a7` (`main` after #25); SemEngine at
tag `v0.1.0-alpha.10` (`git show v0.1.0-alpha.10:<path>` in the SemEngine checkout). Track: `design` — the boot
path (`componentregistry`, `cmd/semboids/main.go`, `configs/flock.json`); one capability (`zone-steering`).

## Context

- **Out of the build.** `componentregistry/register.go:31-33` leaves the rule processor unregistered (shortcut to
  #29); `configs/flock.json:201` has `"enabled": false`, `:97-98` the sim's `steering` input `required: false`.
  `componentregistry/flockconfig_test.go:66-70` asserts the block stays disabled.
- **Registration at the tag.** `rule.RegisterWith(registry, rule.Extensions{LifecycleManager: m})`
  (`processor/rule/register.go:45`) refuses a nil pointer manager (`:48-51`) and refuses, when the processor is
  built, a rule with a lifecycle action and no manager. `predator-cull` is one
  (`configs/rules/zone-steering/predator.json`). The host builds the manager before the registry
  (`cmd/semboids/main.go:176-181`).
- **Rule control.** The API's contract is SemStreams' runtime config (`internal/api/controls.go:7-11`:
  `GetRuntimeConfig`, `ValidateConfigUpdate`, `ApplyConfigUpdate`), used at `internal/api/service.go:141-152`
  and `:367-390`. The tag removed it; `Processor.Rules` and `Processor.ApplyRules` (`processor/rule/apply.go:76,111`)
  read and replace the live set whole, disabled rules included, with no I/O. `Controls.BindRules` exists
  (`controls.go:34`) but nothing calls it; with no binding the API answers 503 (`service.go:130-135`).
- **Reaching the processor.** MIGRATION.md names `service.ComponentsImplementing[*rule.Processor](manager)`
  (`service/rule_pack_bind.go:33`), valid after `ConfigureFromServices` (`cmd/semboids/main.go:455`), which returns
  nothing for a disabled component. `component.Registry.ListFactories` (`component/registry.go:445`) returns
  copies with `Factory` set to nil (`:453`), so there is no registered rule factory to wrap as the sim's binding
  wraps its own (`register.go:47-62`).
- **Keying.** Both zone-event publishers send `core.json.v1` with a string `entity_id` naming the boid
  (`internal/sim/component.go:668-670`, `:715-717`, #13), so every event is keyed: each rule keeps one record per
  boid in `RULE_STATE` and runs `on_enter` on a non-match → match change, `while_true` on match → match
  (`processor/rule/docs/state-tracking.md`, the table). Unkeyed messages would run `on_enter` on every match but
  could not carry the cull's `lifecycle_transition` (MIGRATION.md, "Keyed").
- **Firing cap.** Each action runs at most 3 times per rule and key, never reset (`processor/rule/action_id.go:15`);
  `"max_iterations": 0` on the action lifts it. No rule file sets it, so a boid stops reacting to a zone after
  its third entry. The crosswalk saw `predator-flee` capped 3/3 in every churn run
  (`docs/migration/semengine-port/README.md:199-200`).
- **Disabled rules keep records.** A disabled rule is not evaluated (`apply.go:32-33`), so a boid that entered a
  zone before its rule was switched off, and left while it was off, still reads "matching": if its first event
  after the switch back on is a new entry, that entry runs `while_true`, not `on_enter`. Two overlapping zones of
  one type do the same. Records never expire (`state-tracking.md:53`).
- **Baseline.** `go test -race -tags=integration -run 'TestRuleRoundTrip|TestDisabledRule|Cull' ./internal/sim/`
  passes at `a4d96a7` (fixture copies of two rules, one entry per boid; `roundtrip_integration_test.go:27-58`).

## Goals / Non-Goals

Goals: the seven shipped rules load and steer on the host built from `configs/flock.json`; each rule toggles live;
the boot gate holds with `steering` required. Non-goals: in the proposal.

## Decisions

### D1 — How the API's rule control reaches the processor

- **A (ruled):** in `main.go`, after `ConfigureFromServices`, take
  `service.ComponentsImplementing[*rule.Processor](manager)`; bind the sole instance; zero instances leave the
  control unbound (the API answers 503, D4); two or more fail boot, as the API cannot choose one. ~10 lines; the
  upstream-named seam. Forecloses nothing.
- **B:** wrap the rule factory to call `BindRules`, as the sim's binding does. Not available at the tag:
  `ListFactories` returns registrations with a nil `Factory` (`component/registry.go:453`), and `RegisterWith`
  builds its factory privately (`processor/rule/register.go:56-66`), so SemBoids would have to rebuild the
  processor's registration itself.

Adopter seam: none outside SemBoids. If nothing is done, the API keeps answering 503 with the processor running.

### D2 — Firing cap and keying for the steering rules

- **A (ruled):** keep the boid's string `entity_id` on both events; each steering publish, exit `cancel` included,
  appears in `on_enter` and `while_true` with action-level `"max_iterations": 0` on both copies — MIGRATION.md's
  own recipe. JSON only; fixes the cap, and the two cases where the stored match is still true when a distinct
  edge arrives (a second zone of one type; leaving while the rule is off and re-entering after it is back on),
  which `while_true` handles. Physics still runs locally each tick. Cost: seven `RULE_STATE` records per boid that ever crosses a zone (~5 events/s,
  `docs/perf/zone-steering-rules.md:18`).
- **B:** drop `entity_id` from transition events only; steering rules run unkeyed (`on_enter` on every match, no
  record, no cap). Fewer records, but reverses #13's stated reason, warns once per rule, and a later keying of
  these events would silently cap them again.

The lingered event stays keyed for the lifecycle action and `predator-cull` keeps the default cap: a boid is
culled once. Trade-off accepted: per-rule, per-boid records retained under churn (Risks).

### D3 — What a toggle writes

- **A (ruled):** `Rules()` (copies), flip `Enabled` on the selected kind's IDs, `ApplyRules` the complete set;
  a successful apply takes effect from the next delivery. Live only: a restart loads the rule files. No `SaveRule`. `RuleControl` becomes `Rules() []rule.Definition` and
  `ApplyRules([]rule.Definition) error`, which `*rule.Processor` satisfies.
- **B:** `ConfigManager.SaveRule` to the configuration bucket, surviving restarts. Durable overrides beside the
  rule files, and a watch step between a successful save and activation.

### D4 — The 503 path

- **A (ruled):** keep 503 for list and toggle when a valid flow deliberately disables the rule processor; the
  suspension requirement goes and a scenario under live toggling states it. The UI already greys its chips on it
  (`boid-ui` spec). The shipped flow enables the processor and restores the sim's `steering` input to
  `required: true` (#29, note after PR #49).
- **B:** remove it; a disabled processor then looks like an internal error.

## Risks / Trade-offs

- `RULE_STATE` grows with every boid that crossed a zone, churn included; nothing removes records. Mitigation: file
  a SemEngine issue for removing a terminal entity's records (task 6.2); no app-side deletion.
- `#27` (PR #51) edits `configs/flock.json` too; whichever merges second resolves the file.
- `while_true` doubles the publish list; a later edit must change both copies (the integration test loads the
  shipped files, so a drift between them shows as a failing family).

## Migration Plan

One PR on `main`. Rollback: revert it; the flow file then disables the processor again.

## Open Questions

None open. Q1–Q4 (D1–D4) were ruled option A by the judge, codex (gpt-6.2-astra, high), on PR #54
(2026-12-03T12:44:02Z) at `bb6c3cc`; the specifics are recorded in each decision above.
