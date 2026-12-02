## 1. Approval

- [x] 1.1 Owner approved this proposal and its design ("Approve as proposed") in Enjoy conversation `Plan semengine alpha.10 and ateam migrations` on 2026-12-02 (#34).

## 2. Pin and harness

- [x] 2.1 Bump the pin to `v0.4.12` in `.agents/ateam.json:3`, `Taskfile.yml:12`, `.github/workflows/ci.yml:39,126`, `.github/workflows/merge-check.yml:57,104`, `scripts/doctor.sh:44,55` and `test/contract/workflow_gate_test.go:19`. Check: `scripts/ateam version` prints `v0.4.12`; `go test ./test/contract/` passes.
- [x] 2.2 Run `ateam init` without `--force`, then three-way merge the `v0.4.1` → `v0.4.12` template changes into `.agents/protocol.md`, `.agents/contracts/{architect,developer,reviewer}.md`, the six canonical skills, `.agents/rules-index.md`, `AGENTS.md` and `openspec/config.yaml`; add `coordinator.md`, `judge.md` and the `coordinate` skill. Check: `task ateam:doctor` reports `passed: true` with no violations.
- [x] 2.3 Carry the probe fix into `.github/workflows/merge-check.yml:67` and the matching `probeRun` constant in `test/contract/workflow_gate_test.go:31`. Check: `go test ./test/contract/` passes.

## 3. Review policy

- [x] 3.1 Set `hold_my_beer`, keep `cross_provider` and `review_launch`, and replace the model table in `.agents/review-policy.json`. Check: `task ateam:doctor` prints no `model_tiers` warning.

## 4. Verification and dogfood

- [x] 4.1 `task verify` passes (Go, UI, Governance lanes).
- [x] 4.2 This pull request merges with a review record written by a different agent than the implementer.
